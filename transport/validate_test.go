package transport

import (
	"io"
	"log/slog"
	"net"
	"strings"
	"testing"
	"time"

	sipgo "github.com/emiago/sipgo/sip"
	"github.com/stretchr/testify/require"

	"github.com/livekit/sipgo/sip"
)

func validateTestRequest(dst string, injected bool) *sipgo.Request {
	req := sipgo.NewRequest(sipgo.OPTIONS, sipgo.Uri{Scheme: "sip", Host: "127.0.0.1"})
	callID := "validate"
	if injected {
		callID += "\nX-Bad: 1"
	}
	req.AppendHeader(sipgo.NewHeader("Call-ID", callID))
	if dst != "" {
		req.SetDestination(dst)
	}
	return req
}

func validateTestLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

// An invalid message is not written, and the stream stays usable for the next one.
func TestWriteMsgValidatesTCP(t *testing.T) {
	tr := NewTCPTransport(validateTestLogger(), sipgo.NewParser(), nil)
	t.Cleanup(func() { _ = tr.Close() })

	local, remote := net.Pipe()
	t.Cleanup(func() { _ = remote.Close() })
	c := tr.initConnection(local, "10.2.2.2:5060", 1, true, "peer.example.com", func(sipgo.Message) {})

	require.ErrorIs(t, c.WriteMsg(validateTestRequest("", true)), sip.ErrInvalidMessage)

	// Nothing reached the peer: the next bytes it reads are the valid message.
	got := make(chan string, 1)
	go func() {
		buf := make([]byte, 4096)
		n, _ := remote.Read(buf)
		got <- string(buf[:n])
	}()
	require.NoError(t, c.WriteMsg(validateTestRequest("", false)))
	select {
	case data := <-got:
		require.True(t, strings.HasPrefix(data, "OPTIONS sip:127.0.0.1 SIP/2.0\r\n"), data)
		require.NotContains(t, data, "X-Bad")
	case <-time.After(2 * time.Second):
		t.Fatal("valid message not written")
	}
	require.Equal(t, 1, tr.pool.Size(), "a refused write must not drop the connection")
}

func TestWriteMsgValidatesUDP(t *testing.T) {
	tr := NewUDPTransport(validateTestLogger(), sipgo.NewParser())
	t.Cleanup(func() { _ = tr.Close() })

	lis, err := net.ListenPacket("udp", "127.0.0.1:0")
	require.NoError(t, err)
	go tr.Serve(lis, func(sipgo.Message) {})
	require.Eventually(t, func() bool {
		tr.mu.Lock()
		defer tr.mu.Unlock()
		return len(tr.listeners) == 1
	}, 2*time.Second, 5*time.Millisecond)
	tr.mu.Lock()
	c := tr.listeners[0]
	tr.mu.Unlock()

	peer, err := net.ListenPacket("udp", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { _ = peer.Close() })
	dst := peer.LocalAddr().String()

	require.ErrorIs(t, c.WriteMsg(validateTestRequest(dst, true)), sip.ErrInvalidMessage)
	require.NoError(t, c.WriteMsg(validateTestRequest(dst, false)))

	buf := make([]byte, 4096)
	require.NoError(t, peer.SetReadDeadline(time.Now().Add(2*time.Second)))
	n, _, err := peer.ReadFrom(buf)
	require.NoError(t, err)
	require.NotContains(t, string(buf[:n]), "X-Bad", "the invalid message must not be sent")
}

func TestWriteMsgValidatesWS(t *testing.T) {
	tr := NewWSTransport(validateTestLogger(), sipgo.NewParser())
	t.Cleanup(func() { _ = tr.Close() })

	local, remote := net.Pipe()
	t.Cleanup(func() { _ = remote.Close() })
	c := tr.initConnection(local, "10.2.2.2:5060", false, 1, func(sipgo.Message) {})

	require.ErrorIs(t, c.WriteMsg(validateTestRequest("", true)), sip.ErrInvalidMessage)
}

// rawOptions is an OPTIONS request as a peer would send it, with from as the
// From display name.
func rawOptions(callID, from string) string {
	return "OPTIONS sip:127.0.0.1 SIP/2.0\r\n" +
		"Via: SIP/2.0/UDP 127.0.0.1:5070;branch=z9hG4bK." + callID + "\r\n" +
		"From: \"" + from + "\" <sip:peer@127.0.0.1>;tag=1\r\n" +
		"To: <sip:127.0.0.1>\r\n" +
		"Call-ID: " + callID + "\r\n" +
		"CSeq: 1 OPTIONS\r\n" +
		"Content-Length: 0\r\n\r\n"
}

// The parser ends lines at CR only, so a bare LF reaches a header value.
func TestParserKeepsBareLF(t *testing.T) {
	msg, err := sipgo.NewParser().ParseSIP([]byte(rawOptions("bare-lf", "a\nb")))
	require.NoError(t, err)
	require.ErrorIs(t, sip.ValidateMessage(msg), sip.ErrInvalidMessage)
}

// receiveTestLayer returns a layer serving transport on a local listener, the
// messages it delivers, and a connection to it.
func receiveTestLayer(t *testing.T, transport string) (<-chan sip.Message, net.Conn) {
	l := NewLayer(validateTestLogger(), net.DefaultResolver, sipgo.NewParser(), nil, nil)
	t.Cleanup(func() { _ = l.Close() })
	got := make(chan sip.Message, 10)
	l.OnMessage(func(msg sip.Message) { got <- msg })

	var addr string
	switch transport {
	case "udp":
		lis, err := net.ListenPacket("udp", "127.0.0.1:0")
		require.NoError(t, err)
		go l.ServeUDP(lis)
		addr = lis.LocalAddr().String()
	case "tcp":
		lis, err := net.Listen("tcp", "127.0.0.1:0")
		require.NoError(t, err)
		go l.ServeTCP(lis)
		addr = lis.Addr().String()
	}
	conn, err := net.Dial(transport, addr)
	require.NoError(t, err)
	t.Cleanup(func() { _ = conn.Close() })
	return got, conn
}

// An invalid message is dropped and the next one is still delivered. On a
// stream, both arrive in one write, so the invalid one is consumed whole.
func TestLayerDropsInvalidMessage(t *testing.T) {
	for _, transport := range []string{"udp", "tcp"} {
		t.Run(transport, func(t *testing.T) {
			got, conn := receiveTestLayer(t, transport)
			invalid, valid := rawOptions("invalid", "a\nX-Bad: 1"), rawOptions("valid", "a")
			if transport == "tcp" {
				_, err := conn.Write([]byte(invalid + valid))
				require.NoError(t, err)
			} else {
				_, err := conn.Write([]byte(invalid))
				require.NoError(t, err)
				_, err = conn.Write([]byte(valid))
				require.NoError(t, err)
			}

			select {
			case msg := <-got:
				require.Equal(t, "valid", msg.(*sip.Request).CallID().Value())
			case <-time.After(2 * time.Second):
				t.Fatal("valid message not delivered")
			}
			select {
			case msg := <-got:
				t.Fatalf("unexpected message delivered: %s", msg.(*sip.Request).CallID().Value())
			case <-time.After(50 * time.Millisecond):
			}
		})
	}
}
