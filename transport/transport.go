package transport

import (
	"net"
	"strconv"
	"time"

	"github.com/livekit/sipgo/sip"
)

var (
	SIPDebug bool

	// TCPReadTimeout closes a TCP or TLS connection that receives nothing for
	// this long. CRLF keep alives count as a read, so this mostly catches a
	// peer that went away without a FIN or RST. 0 disables it.
	TCPReadTimeout = 5 * time.Minute

	// TCPWriteTimeout fails a write on a TCP or TLS connection that cannot
	// finish in this long, which drops the connection. 0 disables it.
	TCPWriteTimeout = 10 * time.Second
)

const (
	// Transport for different sip messages. GO uses lowercase, but for message parsing, we should
	// use this constants for setting message Transport
	TransportUDP = "UDP"
	TransportTCP = "TCP"
	TransportTLS = "TLS"
	TransportWS  = "WS"
	TransportWSS = "WSS"

	transportBufferSize uint16 = 65535

	// TransportFixedLengthMessage sets message size limit for parsing and avoids stream parsing
	TransportFixedLengthMessage uint16 = 0
)

// ConnInfo describes the connection a message was read from. It is fixed for the
// connection's life, except Remote on a UDP listening socket.
type ConnInfo struct {
	// Local is the local address of the socket.
	Local net.Addr
	// Remote is the peer's address. A UDP listening socket reads from any
	// peer, so there it is the sender of the packet the message came in.
	Remote net.Addr
	// Dialed is true when we created the connection (CreateConnection), and
	// false when we accepted it or it is a listening socket.
	Dialed bool
	// Host is the host a dialed connection was created for, if any, e.g. the
	// TLS server name. It is empty otherwise.
	Host string
}

// MessageFn is called for every message read from a connection, before the
// message is handled, with the connection it was read from.
type MessageFn func(msg sip.Message, conn ConnInfo)

// withMessageHook returns handler, preceded by hook for messages read on conn.
func withMessageHook(hook MessageFn, conn ConnInfo, handler sip.MessageHandler) sip.MessageHandler {
	if hook == nil {
		return handler
	}
	return func(msg sip.Message) {
		hook(msg, conn)
		handler(msg)
	}
}

// Protocol implements network specific features.
type Transport interface {
	Network() string
	// GetConnection and CreateConnection return a connection holding one
	// reference for the caller, released with TryClose.
	GetConnection(addr string) (Connection, error)
	CreateConnection(laddr Addr, host string, raddr Addr, handler sip.MessageHandler) (Connection, error)
	String() string
	Close() error
}

type Addr struct {
	IP   net.IP // Must be in IP format
	Port int
}

func (a *Addr) String() string {
	return net.JoinHostPort(a.IP.String(), strconv.Itoa(a.Port))
}
