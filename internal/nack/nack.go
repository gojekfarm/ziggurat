// Package nack carries a "do not commit this message" signal from a handler back to
// the consumer that called it, through the context. It is internal so the public
// surface stays ziggurat.HandlerFuncErr and ziggurat.Recover.
package nack

import (
	"context"
	"sync"
)

type ctxKey struct{}

// Signal records the first error a handler reported for one message.
// It is safe for concurrent use, so a handler may report from a goroutine it waits on.
type Signal struct {
	mu  sync.Mutex
	err error
}

// Set records err. The first non-nil error wins.
func (s *Signal) Set(err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.err == nil {
		s.err = err
	}
}

// Err returns the recorded error, or nil if the handler succeeded.
func (s *Signal) Err() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.err
}

// With returns a context that carries s.
func With(ctx context.Context, s *Signal) context.Context {
	return context.WithValue(ctx, ctxKey{}, s)
}

// From returns the Signal in ctx, or nil if the consumer did not set one.
func From(ctx context.Context) *Signal {
	s, _ := ctx.Value(ctxKey{}).(*Signal)
	return s
}

type recoverKey struct{}

// WithRecover marks ctx as running under a PanicHandler (see ziggurat.Recover).
func WithRecover(ctx context.Context) context.Context {
	return context.WithValue(ctx, recoverKey{}, true)
}

// Recovered reports whether ctx runs under a PanicHandler.
func Recovered(ctx context.Context) bool {
	v, _ := ctx.Value(recoverKey{}).(bool)
	return v
}
