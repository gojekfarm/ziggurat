package nack

import (
	"context"
	"errors"
	"sync"
	"testing"
)

func TestSignal_FirstErrorWins(t *testing.T) {
	s := &Signal{}
	if s.Err() != nil {
		t.Fatal("a new Signal must have no error")
	}
	first, second := errors.New("first"), errors.New("second")
	s.Set(first)
	s.Set(second)
	if !errors.Is(s.Err(), first) {
		t.Fatalf("want first error, got %v", s.Err())
	}
}

func TestSignal_SetNilKeepsItEmpty(t *testing.T) {
	s := &Signal{}
	s.Set(nil)
	if s.Err() != nil {
		t.Fatalf("want no error, got %v", s.Err())
	}
}

func TestSignal_ConcurrentSet(t *testing.T) {
	s := &Signal{}
	var wg sync.WaitGroup
	for i := 0; i < 50; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			s.Set(errors.New("x"))
			_ = s.Err()
		}()
	}
	wg.Wait()
	if s.Err() == nil {
		t.Fatal("want an error recorded")
	}
}

func TestWithFrom(t *testing.T) {
	if From(context.Background()) != nil {
		t.Fatal("From must return nil when no Signal is in the context")
	}
	s := &Signal{}
	if From(With(context.Background(), s)) != s {
		t.Fatal("From must return the Signal put in by With")
	}
}

func TestWithRecoverRecovered(t *testing.T) {
	if Recovered(context.Background()) {
		t.Fatal("Recovered must be false by default")
	}
	if !Recovered(WithRecover(context.Background())) {
		t.Fatal("Recovered must be true after WithRecover")
	}
}
