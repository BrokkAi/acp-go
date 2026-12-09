package acp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sync"
	"testing"
	"time"
)

func request(id int, method string) string {
	return fmt.Sprintf(`{"jsonrpc":"2.0","id":%d,"method":%q}`, id, method)
}

// respondOutcome is what a handler's Respond call returned.
type respondOutcome struct {
	err   error
	again error
}

func TestRespondWritesFrameOnceAndReportsSuccess(t *testing.T) {
	for name, options := range shutdownOptions() {
		t.Run(name, func(t *testing.T) {
			outcomes := make(chan respondOutcome, 1)
			p := newShutdownPeer(t, func(ctx context.Context, method string, _ json.RawMessage) (any, error) {
				if method == "plain" {
					return map[string]int{"plain": 1}, nil
				}
				r := ResponderFrom(ctx)
				first := r.Respond(map[string]int{"ok": 1}, nil)
				again := r.Respond("second", nil)
				outcomes <- respondOutcome{first, again}
				return "ignored", errors.New("ignored")
			}, options...)
			p.send(request(1, "respond"))
			// The write blocks until the peer reads, so Respond has not returned.
			select {
			case <-outcomes:
				t.Fatal("Respond returned before its frame was read")
			case <-time.After(20 * time.Millisecond):
			}
			if got, want := p.readLine(), `{"jsonrpc":"2.0","id":1,"result":{"ok":1}}`; got != want {
				t.Fatalf("frame = %s, want %s", got, want)
			}
			outcome := <-outcomes
			if outcome.err != nil {
				t.Fatalf("Respond = %v, want nil", outcome.err)
			}
			if !errors.Is(outcome.again, ErrAlreadyResponded) {
				t.Fatalf("second Respond = %v, want ErrAlreadyResponded", outcome.again)
			}
			// The handler's return values add no second response: the next
			// frame answers the next request.
			p.send(request(2, "plain"))
			if got, want := p.readLine(), `{"jsonrpc":"2.0","id":2,"result":{"plain":1}}`; got != want {
				t.Fatalf("next frame = %s, want %s", got, want)
			}
		})
	}
}

func TestRespondWithErrorWritesErrorResponse(t *testing.T) {
	outcomes := make(chan error, 1)
	p := newShutdownPeer(t, func(ctx context.Context, _ string, _ json.RawMessage) (any, error) {
		outcomes <- ResponderFrom(ctx).Respond("ignored", &RPCError{Code: -32000, Message: "no"})
		return nil, nil
	})
	p.send(request(7, "m"))
	if got, want := p.readLine(), `{"jsonrpc":"2.0","id":7,"error":{"code":-32000,"message":"no"}}`; got != want {
		t.Fatalf("frame = %s, want %s", got, want)
	}
	if err := <-outcomes; err != nil {
		t.Fatalf("Respond = %v, want nil", err)
	}
}

func TestRespondReportsWriteFailure(t *testing.T) {
	for name, options := range shutdownOptions() {
		t.Run(name, func(t *testing.T) {
			outcomes := make(chan error, 1)
			release := make(chan struct{})
			p := newShutdownPeer(t, func(ctx context.Context, _ string, _ json.RawMessage) (any, error) {
				<-release
				outcomes <- ResponderFrom(ctx).Respond("answer", nil)
				return nil, nil
			}, options...)
			p.send(request(1, "m"))
			failure := errors.New("peer gone")
			_ = p.outputPipe.CloseWithError(failure)
			close(release)
			if err := <-outcomes; !errors.Is(err, failure) {
				t.Fatalf("Respond = %v, want %v", err, failure)
			}
		})
	}
}

func TestRespondAfterConnectionClosedReportsError(t *testing.T) {
	proceed := make(chan struct{})
	outcomes := make(chan error, 1)
	p := newShutdownPeer(t, func(ctx context.Context, _ string, _ json.RawMessage) (any, error) {
		r := ResponderFrom(ctx)
		<-proceed
		outcomes <- r.Respond("answer", nil)
		return nil, nil
	})
	p.send(request(1, "m"))
	p.connection.stop(io.ErrClosedPipe)
	close(proceed)
	if err := <-outcomes; !errors.Is(err, io.ErrClosedPipe) {
		t.Fatalf("Respond = %v, want io.ErrClosedPipe", err)
	}
}

func TestRespondDuringShutdownAndCloseNeverDeadlocks(t *testing.T) {
	for _, mode := range []string{"close", "shutdown", "shutdown-sealed"} {
		t.Run(mode, func(t *testing.T) {
			var mu sync.Mutex
			started := make(chan struct{})
			sealed := make(chan struct{})
			outcomes := make(chan error, 1)
			var p *shutdownPeer
			p = newShutdownPeer(t, func(ctx context.Context, _ string, _ json.RawMessage) (any, error) {
				r := ResponderFrom(ctx)
				// The handler answers while holding its own lock, as a caller
				// recording the answer might.
				mu.Lock()
				defer mu.Unlock()
				if mode == "shutdown-sealed" {
					close(started)
					<-sealed
				} else {
					close(started)
				}
				outcomes <- r.Respond("answer", nil)
				return nil, nil
			})
			p.send(request(1, "m"))
			<-started
			finished := make(chan error, 1)
			switch mode {
			case "close":
				// The peer is not reading, so the answer cannot be written.
				go func() { finished <- p.connection.Close() }()
			case "shutdown":
				ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
				defer cancel()
				go func() { finished <- p.connection.Shutdown(ctx) }()
			case "shutdown-sealed":
				ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
				defer cancel()
				go func() { finished <- p.connection.Shutdown(ctx) }()
				waitUntil(t, "shutdown to seal", p.connection.shuttingDown.Load)
				close(sealed)
			}
			select {
			case err := <-outcomes:
				if err == nil {
					t.Fatal("Respond succeeded though nothing could be written")
				}
				if mode == "shutdown-sealed" && !errors.Is(err, io.ErrClosedPipe) {
					t.Fatalf("Respond = %v, want io.ErrClosedPipe", err)
				}
			case <-time.After(5 * time.Second):
				t.Fatal("Respond deadlocked")
			}
			select {
			case <-finished:
			case <-time.After(5 * time.Second):
				t.Fatal("connection shutdown deadlocked")
			}
		})
	}
}

func TestRespondAnswersCancelledRequest(t *testing.T) {
	cancelled := make(chan struct{})
	outcomes := make(chan error, 1)
	p := newShutdownPeer(t, func(ctx context.Context, _ string, _ json.RawMessage) (any, error) {
		<-ctx.Done()
		close(cancelled)
		outcomes <- ResponderFrom(ctx).Respond(nil, ctx.Err())
		return nil, nil
	})
	p.send(request(1, "m"))
	p.send(`{"jsonrpc":"2.0","method":"$/cancel_request","params":{"requestId":1}}`)
	if got, want := p.readLine(), `{"jsonrpc":"2.0","id":1,"error":{"code":-32800,"message":"Request cancelled"}}`; got != want {
		t.Fatalf("frame = %s, want %s", got, want)
	}
	if err := <-outcomes; err != nil {
		t.Fatalf("Respond = %v, want nil", err)
	}
	<-cancelled
}

func TestRespondUnencodableValueAnswersInternalError(t *testing.T) {
	outcomes := make(chan error, 1)
	p := newShutdownPeer(t, func(ctx context.Context, _ string, _ json.RawMessage) (any, error) {
		outcomes <- ResponderFrom(ctx).Respond(make(chan int), nil)
		return nil, nil
	})
	p.send(request(1, "m"))
	var response struct {
		ID    int       `json:"id"`
		Error *RPCError `json:"error"`
	}
	if err := json.Unmarshal([]byte(p.readLine()), &response); err != nil {
		t.Fatal(err)
	}
	if response.ID != 1 || response.Error == nil || response.Error.Code != -32603 {
		t.Fatalf("response = %+v, want -32603 for id 1", response)
	}
	if err := <-outcomes; err == nil {
		t.Fatal("Respond = nil, but the peer received an error, not the value")
	}
}

func TestRespondLateAfterHandlerReturnedFails(t *testing.T) {
	responders := make(chan *Responder, 1)
	p := newShutdownPeer(t, func(ctx context.Context, _ string, _ json.RawMessage) (any, error) {
		responders <- ResponderFrom(ctx)
		return "returned", nil
	})
	p.send(request(1, "m"))
	if got, want := p.readLine(), `{"jsonrpc":"2.0","id":1,"result":"returned"}`; got != want {
		t.Fatalf("frame = %s, want %s", got, want)
	}
	if err := (<-responders).Respond("late", nil); !errors.Is(err, ErrAlreadyResponded) {
		t.Fatalf("late Respond = %v, want ErrAlreadyResponded", err)
	}
}

func TestRespondThenPanicSendsNoSecondResponse(t *testing.T) {
	var reported sync.WaitGroup
	reported.Add(1)
	p := newShutdownPeer(t, func(ctx context.Context, method string, _ json.RawMessage) (any, error) {
		if method == "next" {
			return "next", nil
		}
		_ = ResponderFrom(ctx).Respond("first", nil)
		panic("after respond")
	}, WithErrorHandler(func(err error) {
		var panicked *HandlerPanic
		if errors.As(err, &panicked) {
			reported.Done()
		}
	}))
	p.send(request(1, "m"))
	if got, want := p.readLine(), `{"jsonrpc":"2.0","id":1,"result":"first"}`; got != want {
		t.Fatalf("frame = %s, want %s", got, want)
	}
	reported.Wait()
	p.send(request(2, "next"))
	if got, want := p.readLine(), `{"jsonrpc":"2.0","id":2,"result":"next"}`; got != want {
		t.Fatalf("next frame = %s, want %s", got, want)
	}
}

func TestHandlersWithoutRespondAreUnchanged(t *testing.T) {
	if ResponderFrom(context.Background()) != nil {
		t.Fatal("ResponderFrom(context.Background()) != nil")
	}
	p := newShutdownPeer(t, func(ctx context.Context, method string, _ json.RawMessage) (any, error) {
		if ResponderFrom(ctx) == nil {
			return nil, errors.New("no responder in a handler context")
		}
		if method == "fail" {
			return nil, &RPCError{Code: -32001, Message: "failed"}
		}
		return map[string]string{"method": method}, nil
	})
	p.send(request(1, "ok"))
	p.send(request(2, "fail"))
	got := map[string]bool{p.readLine(): true, p.readLine(): true}
	for _, want := range []string{
		`{"jsonrpc":"2.0","id":1,"result":{"method":"ok"}}`,
		`{"jsonrpc":"2.0","id":2,"error":{"code":-32001,"message":"failed"}}`,
	} {
		if !got[want] {
			t.Fatalf("missing frame %s in %v", want, got)
		}
	}
}

func TestRespondConcurrentRequests(t *testing.T) {
	const requests = 64
	var failures sync.Map
	p := newShutdownPeer(t, func(ctx context.Context, _ string, params json.RawMessage) (any, error) {
		if err := ResponderFrom(ctx).Respond(map[string]bool{"done": true}, nil); err != nil {
			failures.Store(string(params), err)
		}
		return nil, nil
	})
	go func() {
		for i := 1; i <= requests; i++ {
			p.send(fmt.Sprintf(`{"jsonrpc":"2.0","id":%d,"method":"m","params":[%d]}`, i, i))
		}
	}()
	seen := map[int]bool{}
	for i := 0; i < requests; i++ {
		var response struct {
			ID int `json:"id"`
		}
		if err := json.Unmarshal([]byte(p.readLine()), &response); err != nil {
			t.Fatal(err)
		}
		if seen[response.ID] {
			t.Fatalf("duplicate response for id %d", response.ID)
		}
		seen[response.ID] = true
	}
	failures.Range(func(key, value any) bool {
		t.Errorf("Respond failed for %v: %v", key, value)
		return true
	})
}
