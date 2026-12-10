package ziggurat

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestPanicOnErrorNilErrorNoPanic(t *testing.T) {
	h := PanicOnError(func(context.Context, *Event) error { return nil })
	assert.NotPanics(t, func() { h.Handle(context.Background(), &Event{}) })
}

func TestPanicOnErrorPanicsWithHandlerError(t *testing.T) {
	boomErr := errors.New("redis down")
	ev := &Event{RoutingPath: "g/t/0"}
	h := PanicOnError(func(context.Context, *Event) error { return boomErr })
	defer func() {
		r := recover()
		he, ok := r.(*HandlerError)
		assert.True(t, ok)
		assert.Same(t, ev, he.Event)
		assert.ErrorIs(t, he, boomErr)
	}()
	h.Handle(context.Background(), ev)
}

func TestPanicOnErrorRecoverIfMatchesByType(t *testing.T) {
	boomErr := errors.New("bad payload")
	h := PanicOnError(func(context.Context, *Event) error { return boomErr })
	skipped := 0
	ph := RecoverIf(func(r any) bool {
		he, ok := r.(*HandlerError)
		return ok && errors.Is(he, boomErr)
	}, func(any, *Event) { skipped++ })
	assert.NotPanics(t, func() { Recover(ph)(h).Handle(context.Background(), &Event{}) })
	assert.Equal(t, 1, skipped)
}

func TestRouterHandlerFuncE(t *testing.T) {
	r := NewRouter()
	r.HandlerFuncE("a/.*", func(context.Context, *Event) error { return errors.New("x") })
	assert.Panics(t, func() { r.Handle(context.Background(), &Event{RoutingPath: "a/b"}) })
}
