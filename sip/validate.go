package sip

import (
	"errors"
	"fmt"
	"log/slog"

	sipgo "github.com/emiago/sipgo/sip"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
)

// ErrInvalidMessage indicates that a SIP message is invalid.
var ErrInvalidMessage = errors.New("sip: invalid message")

var invalidMessages = promauto.NewCounterVec(prometheus.CounterOpts{
	Namespace: "sipgo",
	Subsystem: "sip",
	Name:      "invalid_messages_total",
	Help:      "Messages with CR or LF in the start line or a header",
}, nil)

// ValidateRequest rejects CR and LF in a request's start line and headers.
func ValidateRequest(r *Request) error {
	return wrapInvalidMessageErr(sipgo.ValidateRequest(r))
}

// ValidateResponse rejects CR and LF in a response's status line and headers.
func ValidateResponse(r *Response) error {
	return wrapInvalidMessageErr(sipgo.ValidateResponse(r))
}

// ValidateMessage validates a request or a response.
func ValidateMessage(m Message) error {
	switch m := m.(type) {
	case *Request:
		return ValidateRequest(m)
	case *Response:
		return ValidateResponse(m)
	}
	return nil
}

// ValidateOutgoingMessage validates m like ValidateMessage, and also logs a
// warning and counts the message if it is invalid. An invalid message must not
// be sent.
func ValidateOutgoingMessage(log *slog.Logger, m Message) error {
	err := ValidateMessage(m)
	if err == nil {
		return nil
	}
	if log == nil {
		log = slog.Default()
	}
	attrs := []any{"err", err, "transport", m.Transport(), "dst", m.Destination()}
	if id := m.CallID(); id != nil {
		attrs = append(attrs, "sipCallID", id.Value())
	}
	if cseq := m.CSeq(); cseq != nil {
		attrs = append(attrs, "cseq", cseq.Value())
	}
	log.Warn("invalid SIP message", attrs...)
	invalidMessages.WithLabelValues().Inc()
	return err
}

func wrapInvalidMessageErr(err error) error {
	if err == nil {
		return nil
	}
	return fmt.Errorf("%w: %w", ErrInvalidMessage, err)
}
