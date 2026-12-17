package sip

import (
	"errors"
	"fmt"

	sipgo "github.com/emiago/sipgo/sip"
)

// ErrInvalidMessage indicates that a SIP message is invalid.
var ErrInvalidMessage = errors.New("sip: invalid message")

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

func wrapInvalidMessageErr(err error) error {
	if err == nil {
		return nil
	}
	return fmt.Errorf("%w: %w", ErrInvalidMessage, err)
}
