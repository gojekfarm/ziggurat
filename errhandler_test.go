package ziggurat

import (
	"context"
	"errors"
	"testing"

	"github.com/gojekfarm/ziggurat/v2/internal/nack"
	"github.com/stretchr/testify/assert"
)

func TestHandlerFuncErrNilErrorNoPanic(t *testing.T) {
	h := HandlerFuncErr(func(context.Context, *Event) error { return nil })
	assert.NotPanics(t, func() { h.Handle(context.Background(), &Event{}) })
}

func TestHandlerFuncErrPanicsWithHandlerError(t *testing.T) {
	boomErr := errors.New("redis down")
	ev := &Event{RoutingPath: "g/t/0"}
	h := HandlerFuncErr(func(context.Context, *Event) error { return boomErr })
	defer func() {
		r := recover()
		he, ok := r.(*HandlerError)
		assert.True(t, ok)
		assert.Same(t, ev, he.Event)
		assert.ErrorIs(t, he, boomErr)
	}()
	h.Handle(context.Background(), ev)
}

func TestHandlerFuncErrRecoverIfMatchesByType(t *testing.T) {
	boomErr := errors.New("bad payload")
	h := HandlerFuncErr(func(context.Context, *Event) error { return boomErr })
	skipped := 0
	ph := RecoverIf(func(r any) bool {
		he, ok := r.(*HandlerError)
		return ok && errors.Is(he, boomErr)
	}, func(any, *Event) { skipped++ })
	assert.NotPanics(t, func() { Recover(ph)(h).Handle(context.Background(), &Event{}) })
	assert.Equal(t, 1, skipped)
}

func TestRouterHandlerFuncErr(t *testing.T) {
	r := NewRouter()
	r.HandlerFuncErr("a/.*", func(context.Context, *Event) error { return errors.New("x") })
	assert.Panics(t, func() { r.Handle(context.Background(), &Event{RoutingPath: "a/b"}) })
}

// manual commit: a consumer that can hold a message puts a nack.Signal in the context
func manualCtx(recovered bool) (context.Context, *nack.Signal) {
	sig := &nack.Signal{}
	ctx := nack.With(context.Background(), sig)
	if recovered {
		ctx = nack.WithRecover(ctx)
	}
	return ctx, sig
}

func TestHandlerFuncErrManualCommitNoPanicHandlerHolds(t *testing.T) {
	boom := errors.New("boom")
	ctx, sig := manualCtx(false)
	HandlerFuncErr(func(context.Context, *Event) error { return boom }).Handle(ctx, &Event{})
	if !errors.Is(sig.Err(), boom) {
		t.Fatalf("want the error held, got %v", sig.Err())
	}
}

func TestHandlerFuncErrManualCommitNilErrorDoesNotHold(t *testing.T) {
	ctx, sig := manualCtx(false)
	HandlerFuncErr(func(context.Context, *Event) error { return nil }).Handle(ctx, &Event{})
	if sig.Err() != nil {
		t.Fatalf("want no hold, got %v", sig.Err())
	}
}

func TestRecoverManualCommit(t *testing.T) {
	boom := errors.New("boom")
	h := HandlerFuncErr(func(context.Context, *Event) error { return boom })
	skipAll := func(r any, ev *Event) {}
	skipNone := func(r any, ev *Event) { panic(r) }

	t.Run("PanicHandler absorbs: skipped, not held", func(t *testing.T) {
		ctx, sig := manualCtx(false)
		Recover(skipAll)(h).Handle(ctx, &Event{})
		if sig.Err() != nil {
			t.Fatalf("an absorbed error must not be held, got %v", sig.Err())
		}
	})

	t.Run("PanicHandler re-panics: held, no crash", func(t *testing.T) {
		ctx, sig := manualCtx(false)
		Recover(skipNone)(h).Handle(ctx, &Event{})
		if !errors.Is(sig.Err(), boom) {
			t.Fatalf("want the error held, got %v", sig.Err())
		}
	})

	t.Run("RecoverIf: matching error skipped, other held", func(t *testing.T) {
		skippable := errors.New("skippable")
		ph := RecoverIf(func(r any) bool {
			err, _ := r.(error)
			return errors.Is(err, skippable)
		}, func(any, *Event) {})
		ctx1, sig1 := manualCtx(false)
		Recover(ph)(HandlerFuncErr(func(context.Context, *Event) error { return skippable })).Handle(ctx1, &Event{})
		ctx2, sig2 := manualCtx(false)
		Recover(ph)(h).Handle(ctx2, &Event{})
		if sig1.Err() != nil || !errors.Is(sig2.Err(), boom) {
			t.Fatalf("want skippable skipped and boom held, got %v / %v", sig1.Err(), sig2.Err())
		}
	})

	t.Run("a real panic still goes to the PanicHandler", func(t *testing.T) {
		ctx, sig := manualCtx(false)
		var got any
		Recover(func(r any, ev *Event) { got = r })(HandlerFunc(func(context.Context, *Event) { panic("oops") })).Handle(ctx, &Event{})
		if got != "oops" || sig.Err() != nil {
			t.Fatalf("want the panic handled by ph and nothing held, got %v / %v", got, sig.Err())
		}
	})
}

func TestHandlerFuncErrAutoCommitStillPanics(t *testing.T) {
	// no signal in the context (auto commit, RabbitMQ): unchanged behaviour
	defer func() {
		if _, ok := recover().(*HandlerError); !ok {
			t.Fatal("want *HandlerError panic")
		}
	}()
	HandlerFuncErr(func(context.Context, *Event) error { return errors.New("x") }).Handle(context.Background(), &Event{})
}
