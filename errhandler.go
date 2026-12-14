package ziggurat

import (
	"context"
	"fmt"

	"github.com/gojekfarm/ziggurat/v2/internal/nack"
)

// HandlerError is the value panicked by HandlerFuncErr when a handler returns an error.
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

// HandlerFuncErr adapts a function that returns an error into a Handler. A nil error means
// the message is done. What a non-nil error does depends on the consumer and on the
// PanicHandler (Ziggurat.PanicHandler or Recover):
//
//	auto commit (default), no PanicHandler:  panic(*HandlerError), the process crashes and
//	                                         the message is redelivered after the restart.
//	auto commit, PanicHandler:               the PanicHandler gets the panic. Returning skips the
//	                                         message, calling panic(r) crashes.
//	ConsumerConfig.ManualCommit, no PanicHandler:
//	                                         the offset is not committed. The partition is held,
//	                                         rewound to the message and the message is delivered
//	                                         again after ConsumerConfig.NackBackoffMS. Other
//	                                         partitions keep running.
//	ManualCommit, PanicHandler:              the PanicHandler gets the panic first. Returning skips
//	                                         the message, calling panic(r) holds the partition as
//	                                         above instead of crashing.
//
// A consumer that cannot hold a message (RabbitMQ) always takes the panic path.
// There is no backoff or retry limit on the panic path. Hold the partition only for
// failures that can recover, or the partition stays blocked, see ConsumerConfig.ManualCommit.
func HandlerFuncErr(fn func(ctx context.Context, event *Event) error) Handler {
	if fn == nil {
		panic("ziggurat: HandlerFuncErr needs a non-nil func")
	}
	return HandlerFunc(func(ctx context.Context, event *Event) {
		err := fn(ctx, event)
		if err == nil {
			return
		}
		// Manual commit and nothing to ask: hold the partition. With a PanicHandler the
		// panic goes to it first, see Recover.
		if sig := nack.From(ctx); sig != nil && !nack.Recovered(ctx) {
			sig.Set(err)
			return
		}
		panic(&HandlerError{Err: err, Event: event})
	})
}
