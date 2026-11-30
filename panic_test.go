package ziggurat

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
)

func boom(v any) Handler {
	return HandlerFunc(func(ctx context.Context, e *Event) { panic(v) })
}

func TestRecoverNilHandlerCrashes(t *testing.T) {
	h := Recover(nil)(boom("x"))
	assert.PanicsWithValue(t, "x", func() { h.Handle(context.Background(), &Event{}) })
}

func TestRecoverAbsorbs(t *testing.T) {
	var got any
	h := Recover(func(r any, ev *Event) { got = r })(boom("x"))
	assert.NotPanics(t, func() { h.Handle(context.Background(), &Event{}) })
	assert.Equal(t, "x", got)
}

func TestRecoverIfSelective(t *testing.T) {
	known := errors.New("known")
	skipped := 0
	ph := RecoverIf(func(r any) bool { return r == known }, func(any, *Event) { skipped++ })

	assert.NotPanics(t, func() { Recover(ph)(boom(known)).Handle(context.Background(), &Event{}) })
	assert.Equal(t, 1, skipped)
	assert.PanicsWithValue(t, "other", func() { Recover(ph)(boom("other")).Handle(context.Background(), &Event{}) })
	assert.Equal(t, 1, skipped)
}

type recLogger struct {
	StructuredLogger
	n int
}

func (l *recLogger) Error(string, error, ...map[string]any) { l.n++ }

func TestLogAndSkipPanics(t *testing.T) {
	l := &recLogger{}
	h := Recover(LogAndSkipPanics(l))(boom("x"))
	assert.NotPanics(t, func() { h.Handle(context.Background(), &Event{}) })
	assert.Equal(t, 1, l.n)
}

type panicConsumer struct{}

func (panicConsumer) Consume(ctx context.Context, h Handler) error {
	h.Handle(ctx, &Event{})
	return nil
}

func TestRunPanicHandlerField(t *testing.T) {
	t.Run("default crashes", func(t *testing.T) {
		z := Ziggurat{}
		assert.Panics(t, func() { panicConsumer{}.Consume(context.Background(), Recover(z.PanicHandler)(boom("x"))) })
	})
	t.Run("recovers via Run", func(t *testing.T) {
		called := false
		z := Ziggurat{PanicHandler: func(any, *Event) { called = true }}
		err := z.Run(context.Background(), boom("x"), panicConsumer{})
		assert.ErrorIs(t, err, ErrCleanShutdown)
		assert.True(t, called)
	})
}
