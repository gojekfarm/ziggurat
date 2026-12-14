package ziggurat

import (
	"context"
	"fmt"
)

// HandlerError is the value panicked by PanicOnError when a handler returns an error.
// It carries the event, so a PanicHandler (or RecoverIf) can see which message failed.
// Use errors.Is / errors.As on it to reach the original error.
type HandlerError struct {
	Err   error
	Event *Event
}

func (e *HandlerError) Error() string {
	return fmt.Sprintf("ziggurat: handler returned error: %v", e.Err)
}

func (e *HandlerError) Unwrap() error { return e.Err }

// PanicOnError adapts a function that returns an error into a Handler.
// A non-nil error becomes panic(*HandlerError). There is no retry and no backoff.
//
// With no Ziggurat.PanicHandler the process crashes, the offset is not stored and the
// message is redelivered after restart (at-least-once). A PanicHandler or Recover
// middleware sees the same panic, so it can still absorb it. Absorbing it stores the
// offset, so the message is skipped.
func PanicOnError(fn func(ctx context.Context, event *Event) error) Handler {
	if fn == nil {
		panic("ziggurat: PanicOnError needs a non-nil func")
	}
	return HandlerFunc(func(ctx context.Context, event *Event) {
		if err := fn(ctx, event); err != nil {
			panic(&HandlerError{Err: err, Event: event})
		}
	})
}
