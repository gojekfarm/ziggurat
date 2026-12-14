package ziggurat

import (
	"context"
	"fmt"
	"runtime/debug"

	"github.com/gojekfarm/ziggurat/v2/internal/nack"
)

// PanicHandler is called with the value recovered from a panic raised while a Handler
// processed an event.
//
// Returning normally means the panic is absorbed. The consumer then treats the event as
// done, so the offset is stored (Kafka) or the delivery is acked (RabbitMQ). The event is
// skipped, not retried. Calling panic(r) inside the handler re-raises it, as if nothing
// had recovered it.
//
// Only panics are covered. Fatal runtime errors (concurrent map writes, out of memory,
// stack overflow, SIGSEGV outside Go code) cannot be recovered by anyone.
// Panics outside Handle (consumer start up, setup) are also not covered.
type PanicHandler func(r any, ev *Event)

// Recover returns a Middleware that sends panics from the wrapped Handler to ph.
// A nil ph returns the Handler untouched, so a panic crashes the process as usual.
//
// Wrap only what you need: a Router, one route, or the whole chain. A panic raised by
// a middleware outside Recover is not seen by it. Ziggurat.PanicHandler applies this to
// the whole handler given to Ziggurat.Run.
func Recover(ph PanicHandler) Middleware {
	return func(next Handler) Handler {
		if ph == nil {
			return next
		}
		return HandlerFunc(func(ctx context.Context, event *Event) {
			defer func() {
				if r := recover(); r != nil {
					// ManualCommit: an error returned by a HandlerFuncErr handler is held, not
					// crashed on, unless ph absorbs it. ph re-panicking means "not mine".
					if he, ok := r.(*HandlerError); ok {
						if sig := nack.From(ctx); sig != nil {
							if !absorbs(ph, r, event) {
								sig.Set(he.Err)
							}
							return
						}
					}
					ph(r, event)
				}
			}()
			next.Handle(nack.WithRecover(ctx), event)
		})
	}
}

// absorbs runs ph and reports whether it returned normally, false if it panicked.
func absorbs(ph PanicHandler, r any, ev *Event) (ok bool) {
	defer func() {
		if recover() != nil {
			ok = false
		}
	}()
	ph(r, ev)
	return true
}

// LogAndSkipPanics returns a PanicHandler that logs the panic value and stack trace at
// error level and skips the event. Pair it with an alert on that log line.
func LogAndSkipPanics(l StructuredLogger) PanicHandler {
	return func(r any, ev *Event) {
		l.Error("panic recovered, skipping event", fmt.Errorf("%v", r), map[string]any{
			"panic_value":  fmt.Sprint(r),
			"routing_path": ev.RoutingPath,
			"event_type":   ev.EventType,
			"stack":        string(debug.Stack()),
		})
	}
}

// RecoverIf returns a PanicHandler that passes only the panics for which match returns
// true to next, and re-panics for the rest. Use it to absorb known, per-message
// failures and still crash on anything else, so a restart can clear systemic faults.
// next must not be nil: a matching panic is always handled by it, never dropped silently.
//
//	ziggurat.RecoverIf(func(r any) bool {
//	    _, ok := r.(*json.SyntaxError)
//	    return ok
//	}, ziggurat.LogAndSkipPanics(logger))
func RecoverIf(match func(r any) bool, next PanicHandler) PanicHandler {
	if next == nil {
		// a nil next would absorb matching panics with no log at all
		panic("ziggurat: RecoverIf needs a non-nil next PanicHandler, e.g. LogAndSkipPanics(logger)")
	}
	return func(r any, ev *Event) {
		if match == nil || !match(r) {
			panic(r)
		}
		next(r, ev)
	}
}
