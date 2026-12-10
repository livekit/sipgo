package sipgo

import (
	"io"
	"log/slog"
	"net"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/livekit/sipgo/sip"
	"github.com/livekit/sipgo/transport"
)

// The hook passed with WithUserAgentMessageHook sees a TCP message with the
// accepted connection's info before the handler, and the handler gets the
// message as the hook left it.
func TestUserAgentMessageHookTCP(t *testing.T) {
	const header = "X-Hook-Test"
	hooks := make(chan transport.ConnInfo, 1)
	ua, err := NewUA(
		WithUserAgentLogger(slog.New(slog.NewTextHandler(io.Discard, nil))),
		WithUserAgentMessageHook(func(msg sip.Message, conn transport.ConnInfo) {
			hooks <- conn
			msg.(*sip.Request).RemoveHeader(header)
		}),
	)
	require.NoError(t, err)
	defer ua.Close()
	srv, err := NewServer(ua)
	require.NoError(t, err)

	handled := make(chan bool, 1)
	srv.OnOptions(func(_ *slog.Logger, req *sip.Request, tx sip.ServerTransaction) {
		handled <- len(req.GetHeaders(header)) > 0
	})

	lis, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	defer lis.Close()
	go srv.ServeTCP(lis)

	conn, err := net.Dial("tcp", lis.Addr().String())
	require.NoError(t, err)
	defer conn.Close()
	_, err = conn.Write([]byte("OPTIONS sip:127.0.0.1 SIP/2.0\r\n" +
		"Via: SIP/2.0/TCP " + conn.LocalAddr().String() + ";branch=z9hG4bKhook\r\n" +
		"From: <sip:a@127.0.0.1>;tag=1\r\n" +
		"To: <sip:b@127.0.0.1>\r\n" +
		"Call-ID: hook\r\n" +
		"CSeq: 1 OPTIONS\r\n" +
		"Max-Forwards: 70\r\n" +
		header + ": header-value\r\n" +
		"Content-Length: 0\r\n\r\n"))
	require.NoError(t, err)

	select {
	case info := <-hooks:
		require.Equal(t, lis.Addr().String(), info.Local.String())
		require.Equal(t, conn.LocalAddr().String(), info.Remote.String())
		require.False(t, info.Dialed)
		require.Empty(t, info.Host)
	case <-time.After(2 * time.Second):
		t.Fatal("hook not called")
	}
	select {
	case hasHeader := <-handled:
		require.False(t, hasHeader, "handler saw the header the hook removed")
	case <-time.After(2 * time.Second):
		t.Fatal("handler not called")
	}
}
