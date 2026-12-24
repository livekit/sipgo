package sip

import (
	"testing"

	"github.com/prometheus/client_golang/prometheus/testutil"
	"github.com/stretchr/testify/require"
)

func TestValidateMessage(t *testing.T) {
	newReq := func(user, header string) *Request {
		req := NewRequest(INVITE, Uri{Scheme: "sip", User: user, Host: "example.com"})
		req.AppendHeader(NewHeader("X-Test", header))
		return req
	}
	for _, tc := range []struct {
		name    string
		msg     Message
		invalid bool
	}{
		{name: "valid request", msg: newReq("alice", "value")},
		{name: "CRLF in header", msg: newReq("alice", "value\r\nBYE sip:x SIP/2.0"), invalid: true},
		{name: "bare LF in header", msg: newReq("alice", "value\nX-Bad: 1"), invalid: true},
		{name: "bare CR in header", msg: newReq("alice", "value\rX-Bad: 1"), invalid: true},
		{name: "CRLF in request URI", msg: newReq("alice\r\nX-Bad: 1", "value"), invalid: true},
		{name: "valid response", msg: NewResponseFromRequest(newReq("alice", "value"), StatusOK, "OK", nil)},
		{name: "CRLF in reason", msg: NewResponseFromRequest(newReq("alice", "value"), StatusOK, "OK\r\nX-Bad: 1", nil), invalid: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := ValidateMessage(tc.msg)
			if !tc.invalid {
				require.NoError(t, err)
				return
			}
			require.ErrorIs(t, err, ErrInvalidMessage)
		})
		t.Run(tc.name+" outgoing", func(t *testing.T) {
			counter := invalidMessages.WithLabelValues()
			want := testutil.ToFloat64(counter)
			if tc.invalid {
				want++
			}
			err := ValidateOutgoingMessage(nil, tc.msg)
			if tc.invalid {
				require.ErrorIs(t, err, ErrInvalidMessage)
			} else {
				require.NoError(t, err)
			}
			require.Equal(t, want, testutil.ToFloat64(counter))
		})
	}
}
