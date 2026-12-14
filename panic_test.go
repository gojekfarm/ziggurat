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

// ptrHandler is comparable, so the tests below can tell whether Run handed the consumer the
// exact handler it was given or a wrapper around it.
type ptrHandler struct{}

func (*ptrHandler) Handle(context.Context, *Event) {}

type captureConsumer struct{ got Handler }

func (c *captureConsumer) Consume(_ context.Context, h Handler) error {
	c.got = h
	return nil
}

func TestRunNilPanicHandlerDoesNotWrap(t *testing.T) {
	h := &ptrHandler{}
	c := &captureConsumer{}
	z := Ziggurat{}
	assert.ErrorIs(t, z.Run(context.Background(), h, c), ErrCleanShutdown)
	assert.Same(t, h, c.got, "nil PanicHandler must leave the handler untouched")

	// and with a handler set, the consumer gets a wrapper instead
	c2 := &captureConsumer{}
	z2 := Ziggurat{PanicHandler: func(any, *Event) {}}
	assert.ErrorIs(t, z2.Run(context.Background(), h, c2), ErrCleanShutdown)
	_, unwrapped := c2.got.(*ptrHandler)
	assert.False(t, unwrapped, "a PanicHandler must wrap the handler")
}

func TestRecoverPanicNil(t *testing.T) {
	// since Go 1.21 panic(nil) becomes a *runtime.PanicNilError, so it is still recovered and
	// passed on, not swallowed
	var got any
	h := Recover(func(r any, _ *Event) { got = r })(boom(nil))
	assert.NotPanics(t, func() { h.Handle(context.Background(), &Event{}) })
	assert.NotNil(t, got)
}

func TestPanicHandlerThatPanicsPropagates(t *testing.T) {
	h := Recover(func(r any, _ *Event) { panic("from handler") })(boom("x"))
	assert.PanicsWithValue(t, "from handler", func() { h.Handle(context.Background(), &Event{}) })
}

func TestRecoverIfRequiresNext(t *testing.T) {
	assert.Panics(t, func() { RecoverIf(func(any) bool { return true }, nil) })
}
