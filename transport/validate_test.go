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
		callID += "\nX-Injected: 1"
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
		require.NotContains(t, data, "X-Injected")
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
	require.NotContains(t, string(buf[:n]), "X-Injected", "the invalid message must not be sent")
}

func TestWriteMsgValidatesWS(t *testing.T) {
	tr := NewWSTransport(validateTestLogger(), sipgo.NewParser())
	t.Cleanup(func() { _ = tr.Close() })

	local, remote := net.Pipe()
	t.Cleanup(func() { _ = remote.Close() })
	c := tr.initConnection(local, "10.2.2.2:5060", false, 1, func(sipgo.Message) {})

	require.ErrorIs(t, c.WriteMsg(validateTestRequest("", true)), sip.ErrInvalidMessage)
}
