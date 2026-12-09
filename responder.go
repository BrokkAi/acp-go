package acp

import (
	"context"
	"errors"
	"fmt"
	"sync/atomic"
)

// ErrAlreadyResponded is returned by Responder.Respond when the request was
// already answered, by an earlier Respond or by the handler's return.
var ErrAlreadyResponded = errors.New("acp: request already answered")

// Responder answers one incoming request and reports whether the answer was
// written, as the reference SDK's Responder.respond does. A Handler that only
// returns its answer learns nothing about the write, because the connection
// writes the answer after the handler returns; one that must act only on an
// answer the peer's transport accepted, such as recording that a permission
// was granted, answers with Respond instead.
type Responder struct {
	c       *Connection
	request packet
	claimed atomic.Bool
}

type responderKey struct{}

func withResponder(ctx context.Context, r *Responder) context.Context {
	return context.WithValue(ctx, responderKey{}, r)
}

// ResponderFrom returns the Responder of the request a Handler's ctx belongs
// to, or nil for any other context. The context passed to a Handler is
// derived from the one ResponderFrom accepts.
func ResponderFrom(ctx context.Context) *Responder {
	r, _ := ctx.Value(responderKey{}).(*Responder)
	return r
}

// claim reports whether the caller is the one to answer the request.
func (r *Responder) claim() bool { return r.claimed.CompareAndSwap(false, true) }

// Respond answers the request with value, or with err when err is not nil,
// exactly as the Handler's return values would be, and returns once the
// response frame is written to the connection's output. The request is then
// answered, and the Handler's own return values are ignored, as is a panic
// after Respond returns.
//
// Respond returns nil only when the frame carrying exactly this answer was
// written, so a caller that records the answer's side effects after a nil
// return never records one the peer cannot have received. Otherwise it returns
// why the peer did not receive it:
//
//   - the write error, or io.ErrClosedPipe or the connection's failure, when the
//     connection is closed, shut down, or fails before the frame is written;
//   - the marshal error when value cannot be encoded, in which case a -32603
//     error is answered instead; and
//   - ErrAlreadyResponded when the request was already answered, in which case
//     nothing is written.
//
// Respond waits for the write for as long as the connection is open and
// writes, and never past its end: Close, Shutdown, a failed write, or the
// peer closing the pipe unblocks it. It does not take the handler's context,
// because a cancelled request is still answered, as its returned error is
// (-32800). It is safe to call while holding the caller's own locks, since
// it never calls back into the Handler, the Notifications function, or the
// RequestObserver. Call it before the Handler returns: the connection answers
// with the Handler's return values as soon as it does, and a later Respond
// returns ErrAlreadyResponded.
func (r *Responder) Respond(value any, err error) error {
	if !r.claim() {
		return ErrAlreadyResponded
	}
	response, marshalErr := buildResponse(r.request, value, err)
	if sendErr := r.c.sendResponse(r.request, response); sendErr != nil {
		return sendErr
	}
	if marshalErr != nil {
		return fmt.Errorf("acp: encode %s result: %w", r.request.Method, marshalErr)
	}
	return nil
}
