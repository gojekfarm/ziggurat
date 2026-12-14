package kafka

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/confluentinc/confluent-kafka-go/v2/kafka"
	"github.com/gojekfarm/ziggurat/v2"
	"github.com/gojekfarm/ziggurat/v2/logger"
	"github.com/stretchr/testify/mock"
)

func msgAt(topic string, partition int32, offset int64) *kafka.Message {
	return &kafka.Message{TopicPartition: kafka.TopicPartition{Topic: &topic, Partition: partition, Offset: kafka.Offset(offset)}}
}

func tpAt(topic string, partition int32, offset int64) kafka.TopicPartition {
	return kafka.TopicPartition{Topic: &topic, Partition: partition, Offset: kafka.Offset(offset)}
}

// inert is an event the poll loop ignores, used to end a scripted Poll sequence.
var inert = kafka.OffsetsCommitted{}

func newManualWorker(mc *MockConsumer, h ziggurat.Handler, backoff time.Duration) *worker {
	return &worker{
		handler:      h,
		logger:       logger.NOOP,
		consumer:     mc,
		routeGroup:   "g",
		pollTimeout:  1,
		killSig:      make(chan struct{}),
		id:           "w",
		manualCommit: true,
		nackBackoff:  backoff,
	}
}

func baseMock() *MockConsumer {
	mc := &MockConsumer{}
	mc.On("Logs").Return(make(chan kafka.LogEvent))
	mc.On("Commit").Return([]kafka.TopicPartition{}, nil)
	mc.On("Close").Return(nil)
	return mc
}

func TestManualCommit_SuccessStoresOffset(t *testing.T) {
	mc := baseMock()
	mc.On("Poll", 1).Return(msgAt("foo", 0, 5)).Once()
	mc.On("Poll", 1).Return(inert)
	mc.On("StoreOffsets", []kafka.TopicPartition{tpAt("foo", 0, 6)}).Return([]kafka.TopicPartition{}, nil).Once()

	h := ziggurat.HandlerFuncErr(func(ctx context.Context, e *ziggurat.Event) error { return nil })
	w := newManualWorker(mc, h, time.Millisecond)
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	w.run(ctx)

	mc.AssertExpectations(t)
	mc.AssertNotCalled(t, "SeekPartitions", mock.Anything)
}

func TestManualCommit_NackHoldsPartitionThenRecovers(t *testing.T) {
	mc := baseMock()
	// offset 5 on p0 fails once, p1 is unaffected, offset 6 on p0 was prefetched before the seek
	mc.On("Poll", 1).Return(msgAt("foo", 0, 5)).Once()
	mc.On("Poll", 1).Return(msgAt("foo", 1, 9)).Once()
	mc.On("Poll", 1).Return(msgAt("foo", 0, 6)).Once()
	mc.On("Poll", 1).Return(inert).Times(60) // lets the backoff end
	mc.On("Poll", 1).Return(msgAt("foo", 0, 5)).Once()
	mc.On("Poll", 1).Return(msgAt("foo", 0, 6)).Once()
	mc.On("Poll", 1).Return(inert)

	mc.On("SeekPartitions", []kafka.TopicPartition{tpAt("foo", 0, 5)}).Return([]kafka.TopicPartition{tpAt("foo", 0, 5)}, nil) // once to hold, once for the prefetched offset 6
	mc.On("Pause", []kafka.TopicPartition{tpAt("foo", 0, 5)}).Return(nil).Once()
	mc.On("Resume", []kafka.TopicPartition{tpAt("foo", 0, 0)}).Return(nil).Once()

	// stored: p1 offset 9 -> 10, then p0 5 -> 6 and 6 -> 7. Never p0 6 while held.
	var stored []kafka.TopicPartition
	mc.On("StoreOffsets", mock.Anything).Run(func(a mock.Arguments) {
		stored = append(stored, a.Get(0).([]kafka.TopicPartition)...)
	}).Return([]kafka.TopicPartition{}, nil)

	var p0Calls atomic.Int32
	h := ziggurat.HandlerFuncErr(func(ctx context.Context, e *ziggurat.Event) error {
		if e.RoutingPath == "g/foo/0" && p0Calls.Add(1) == 1 {
			return errors.New("downstream down")
		}
		return nil
	})
	w := newManualWorker(mc, h, 20*time.Millisecond)
	ctx, cancel := context.WithTimeout(context.Background(), 400*time.Millisecond)
	defer cancel()
	w.run(ctx)

	mc.AssertCalled(t, "Resume", mock.Anything)
	want := []kafka.TopicPartition{tpAt("foo", 1, 10), tpAt("foo", 0, 6), tpAt("foo", 0, 7)}
	if len(stored) != len(want) {
		t.Fatalf("stored %v, want %v", stored, want)
	}
	for i := range want {
		if stored[i].Partition != want[i].Partition || stored[i].Offset != want[i].Offset {
			t.Fatalf("stored[%d]=%v, want %v", i, stored[i], want[i])
		}
	}
	if len(w.held) != 0 {
		t.Fatalf("hold must clear after the message succeeds, got %v", w.held)
	}
	if got := p0Calls.Load(); got != 3 {
		t.Fatalf("p0 handler calls = %d, want 3 (fail, retry, next). The prefetched offset 6 must be skipped, not handled", got)
	}
	mc.AssertNumberOfCalls(t, "SeekPartitions", 2)
}

// A partition that left this worker while held and came back at a later offset (another
// member committed past the nacked message) must not lose its messages.
func TestManualCommit_LaterAssignmentIsNotDropped(t *testing.T) {
	mc := baseMock()
	mc.On("Poll", 1).Return(msgAt("foo", 0, 20)).Once() // fresh assignment, past the held offset 5
	mc.On("Poll", 1).Return(inert)
	mc.On("SeekPartitions", []kafka.TopicPartition{tpAt("foo", 0, 5)}).Return([]kafka.TopicPartition{tpAt("foo", 0, 5)}, nil).Once()

	var calls atomic.Int32
	h := ziggurat.HandlerFuncErr(func(ctx context.Context, e *ziggurat.Event) error { calls.Add(1); return nil })
	w := newManualWorker(mc, h, time.Millisecond)
	w.held = map[partKey]*heldPartition{{topic: "foo", partition: 0}: {offset: 5}}
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	w.run(ctx)

	if calls.Load() != 0 {
		t.Fatal("a message after the held offset must not be handled before the held one")
	}
	mc.AssertNotCalled(t, "StoreOffsets", mock.Anything)
	mc.AssertCalled(t, "SeekPartitions", []kafka.TopicPartition{tpAt("foo", 0, 5)})
}

func TestManualCommit_SeekFailureStopsWorker(t *testing.T) {
	mc := baseMock()
	mc.On("Poll", 1).Return(msgAt("foo", 0, 5))
	boom := kafka.NewError(kafka.ErrTransport, "seek failed", false)
	mc.On("SeekPartitions", mock.Anything).Return([]kafka.TopicPartition(nil), boom)

	h := ziggurat.HandlerFuncErr(func(ctx context.Context, e *ziggurat.Event) error { return errors.New("x") })
	w := newManualWorker(mc, h, time.Millisecond)
	w.run(context.Background())

	if w.err == nil || !errors.Is(w.err, boom) {
		t.Fatalf("want worker to stop with the seek error, got %v", w.err)
	}
	mc.AssertNotCalled(t, "StoreOffsets", mock.Anything)
}

func TestManualCommit_SeekOnRevokedPartitionIsNotFatal(t *testing.T) {
	mc := baseMock()
	mc.On("Poll", 1).Return(msgAt("foo", 0, 5)).Once()
	mc.On("Poll", 1).Return(inert)
	mc.On("SeekPartitions", mock.Anything).Return([]kafka.TopicPartition(nil), kafka.NewError(kafka.ErrState, "not assigned", false))

	h := ziggurat.HandlerFuncErr(func(ctx context.Context, e *ziggurat.Event) error { return errors.New("x") })
	w := newManualWorker(mc, h, time.Millisecond)
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	w.run(ctx)

	if !errors.Is(w.err, context.DeadlineExceeded) {
		t.Fatalf("want a clean stop, got %v", w.err)
	}
	mc.AssertNotCalled(t, "StoreOffsets", mock.Anything)
	mc.AssertNotCalled(t, "Pause", mock.Anything)
}

func TestManualCommit_Off_NackIsNotTaken(t *testing.T) {
	// without ManualCommit HandlerFuncErr panics, so a failure is never dropped
	mc := baseMock()
	mc.On("Poll", 1).Return(msgAt("foo", 0, 5))
	h := ziggurat.HandlerFuncErr(func(ctx context.Context, e *ziggurat.Event) error { return errors.New("x") })
	w := newManualWorker(mc, h, time.Millisecond)
	w.manualCommit = false

	defer func() {
		if _, ok := recover().(*ziggurat.HandlerError); !ok {
			t.Fatal("expected a *HandlerError panic")
		}
		mc.AssertNotCalled(t, "StoreOffsets", mock.Anything)
	}()
	w.run(context.Background())
}
