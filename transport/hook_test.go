package transport

import (
	"io"
	"log/slog"
	"net"
	"testing"
	"time"

	sipgo "github.com/emiago/sipgo/sip"
	"github.com/stretchr/testify/require"
)

func hookTestMessage(callID string) []byte {
	return []byte("OPTIONS sip:127.0.0.1 SIP/2.0\r\n" +
		"Via: SIP/2.0/TCP 127.0.0.1:5060;branch=z9hG4bK." + callID + "\r\n" +
		"From: <sip:a@127.0.0.1>;tag=1\r\n" +
		"To: <sip:b@127.0.0.1>\r\n" +
		"Call-ID: " + callID + "\r\n" +
		"CSeq: 1 OPTIONS\r\n" +
		"Max-Forwards: 70\r\n" +
		"Content-Length: 0\r\n\r\n")
}

func waitConnInfo(t *testing.T, hooks <-chan ConnInfo) ConnInfo {
	t.Helper()
	select {
	case info := <-hooks:
		return info
	case <-time.After(2 * time.Second):
		t.Fatal("hook not called")
		return ConnInfo{}
	}
}

func newHookTestTCP(t *testing.T) (*TCPTransport, chan ConnInfo) {
	hooks := make(chan ConnInfo, 1)
	tr := NewTCPTransport(slog.New(slog.NewTextHandler(io.Discard, nil)), sipgo.NewParser(), nil)
	tr.hook = func(_ sipgo.Message, conn ConnInfo) { hooks <- conn }
	t.Cleanup(func() { _ = tr.Close() })
	return tr, hooks
}

// A connection we accepted is reported as not dialed, from the peer's address.
func TestMessageHookConnInfoTCPAccepted(t *testing.T) {
	tr, hooks := newHookTestTCP(t)
	lis, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { _ = lis.Close() })
	go tr.Serve(lis, func(sipgo.Message) {})

	peer, err := net.Dial("tcp", lis.Addr().String())
	require.NoError(t, err)
	t.Cleanup(func() { _ = peer.Close() })
	_, err = peer.Write(hookTestMessage("accepted"))
	require.NoError(t, err)

	info := waitConnInfo(t, hooks)
	require.Equal(t, lis.Addr().String(), info.Local.String())
	require.Equal(t, peer.LocalAddr().String(), info.Remote.String())
	require.False(t, info.Dialed)
	require.Empty(t, info.Host)
}

// A connection we dialed is reported as dialed, to the address and for the host
// it was created for.
func TestMessageHookConnInfoTCPDialed(t *testing.T) {
	tr, hooks := newHookTestTCP(t)
	lis, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { _ = lis.Close() })
	accepted := make(chan net.Conn, 1)
	go func() {
		if c, err := lis.Accept(); err == nil {
			accepted <- c
		}
	}()

	raddr := lis.Addr().(*net.TCPAddr)
	c, err := tr.CreateConnection(Addr{}, "sipfe.example.com", Addr{IP: raddr.IP, Port: raddr.Port}, func(sipgo.Message) {})
	require.NoError(t, err)
	t.Cleanup(func() { _, _ = c.TryClose() })

	var peer net.Conn
	select {
	case peer = <-accepted:
	case <-time.After(2 * time.Second):
		t.Fatal("dial not accepted")
	}
	t.Cleanup(func() { _ = peer.Close() })
	_, err = peer.Write(hookTestMessage("dialed"))
	require.NoError(t, err)

	info := waitConnInfo(t, hooks)
	require.Equal(t, peer.RemoteAddr().String(), info.Local.String())
	require.Equal(t, lis.Addr().String(), info.Remote.String())
	require.True(t, info.Dialed)
	require.Equal(t, "sipfe.example.com", info.Host)
}

// A UDP listener reads from any peer, so it reports each packet's sender.
func TestMessageHookConnInfoUDPListener(t *testing.T) {
	hooks := make(chan ConnInfo, 1)
	tr := NewUDPTransport(slog.New(slog.NewTextHandler(io.Discard, nil)), sipgo.NewParser())
	tr.hook = func(_ sipgo.Message, conn ConnInfo) { hooks <- conn }
	t.Cleanup(func() { _ = tr.Close() })
	lis, err := net.ListenPacket("udp", "127.0.0.1:0")
	require.NoError(t, err)
	go tr.Serve(lis, func(sipgo.Message) {})

	peer, err := net.Dial("udp", lis.LocalAddr().String())
	require.NoError(t, err)
	t.Cleanup(func() { _ = peer.Close() })
	_, err = peer.Write(hookTestMessage("udp-listener"))
	require.NoError(t, err)

	info := waitConnInfo(t, hooks)
	require.Equal(t, lis.LocalAddr().String(), info.Local.String())
	require.Equal(t, peer.LocalAddr().String(), info.Remote.String())
	require.False(t, info.Dialed)
	require.Empty(t, info.Host)

	// A second peer on the same socket is reported as itself.
	peer2, err := net.Dial("udp", lis.LocalAddr().String())
	require.NoError(t, err)
	t.Cleanup(func() { _ = peer2.Close() })
	_, err = peer2.Write(hookTestMessage("udp-listener-2"))
	require.NoError(t, err)

	info = waitConnInfo(t, hooks)
	require.Equal(t, peer2.LocalAddr().String(), info.Remote.String())
}

// A UDP connection we created is reported as dialed, to its peer and host.
func TestMessageHookConnInfoUDPDialed(t *testing.T) {
	hooks := make(chan ConnInfo, 1)
	tr := NewUDPTransport(slog.New(slog.NewTextHandler(io.Discard, nil)), sipgo.NewParser())
	tr.hook = func(_ sipgo.Message, conn ConnInfo) { hooks <- conn }
	t.Cleanup(func() { _ = tr.Close() })
	peer, err := net.ListenPacket("udp", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { _ = peer.Close() })

	paddr := peer.LocalAddr().(*net.UDPAddr)
	c, err := tr.CreateConnection(Addr{IP: net.IPv4(127, 0, 0, 1)}, "peer.example.com", Addr{IP: paddr.IP, Port: paddr.Port}, func(sipgo.Message) {})
	require.NoError(t, err)
	t.Cleanup(func() { _, _ = c.TryClose() })

	local := c.(*UDPConnection).LocalAddr()
	_, err = peer.WriteTo(hookTestMessage("udp-dialed"), local)
	require.NoError(t, err)

	info := waitConnInfo(t, hooks)
	require.Equal(t, local.String(), info.Local.String())
	require.Equal(t, peer.LocalAddr().String(), info.Remote.String())
	require.True(t, info.Dialed)
	require.Equal(t, "peer.example.com", info.Host)
}
