package transport

import (
	"io"
	"log/slog"
	"net"
	"testing"
	"time"

	sipgo "github.com/emiago/sipgo/sip"
	"github.com/stretchr/testify/require"

	"github.com/livekit/sipgo/sip"
)

// An invalid message is refused before anything is written, and the connection
// stays usable for the next message.
func TestWriteMsgRefusesInvalidMessage(t *testing.T) {
	log := slog.New(slog.NewTextHandler(io.Discard, nil))

	newReq := func(user string) *sip.Request {
		return sip.NewRequest(sip.OPTIONS, sip.Uri{Scheme: "sip", User: user, Host: "127.0.0.1"})
	}
	check := func(t *testing.T, c Connection, read func([]byte) (int, error)) {
		require.ErrorIs(t, c.WriteMsg(newReq("alice\r\nX-Bad: 1")), sip.ErrInvalidMessage)

		// The first bytes to arrive belong to the valid message.
		errc := make(chan error, 1)
		go func() { errc <- c.WriteMsg(newReq("bob")) }()
		buf := make([]byte, 1500)
		n, err := read(buf)
		require.NoError(t, err)
		require.NoError(t, <-errc)
		require.Contains(t, string(buf[:n]), "OPTIONS sip:bob@127.0.0.1 SIP/2.0\r\n")
		require.NotContains(t, string(buf[:n]), "X-Bad")
	}

	t.Run("tcp", func(t *testing.T) {
		tr := NewTCPTransport(log, sipgo.NewParser(), nil)
		defer tr.Close()
		local, remote := net.Pipe()
		defer remote.Close()
		require.NoError(t, remote.SetReadDeadline(time.Now().Add(2*time.Second)))

		c := tr.initConnection(local, "10.2.2.2:5060", 1, false, "", func(sip.Message) {})
		check(t, c, remote.Read)
		require.Equal(t, 1, tr.pool.Size())
	})

	t.Run("udp", func(t *testing.T) {
		remote, err := net.ListenPacket("udp", "127.0.0.1:0")
		require.NoError(t, err)
		defer remote.Close()
		require.NoError(t, remote.SetReadDeadline(time.Now().Add(2*time.Second)))
		local, err := net.ListenPacket("udp", "127.0.0.1:0")
		require.NoError(t, err)
		defer local.Close()

		c := &UDPConnection{PacketConn: local, raddr: remote.LocalAddr().(*net.UDPAddr), log: log}
		check(t, c, func(b []byte) (int, error) {
			n, _, err := remote.ReadFrom(b)
			return n, err
		})
	})

	t.Run("ws", func(t *testing.T) {
		local, remote := net.Pipe()
		defer local.Close()
		defer remote.Close()
		require.NoError(t, remote.SetReadDeadline(time.Now().Add(2*time.Second)))

		c := &WSConnection{Conn: local, log: log}
		check(t, c, func(b []byte) (int, error) {
			// The frame header and payload may arrive in separate writes.
			n := 0
			for {
				m, err := remote.Read(b[n:])
				n += m
				if err != nil || n > 4 {
					return n, err
				}
			}
		})
	})
}
