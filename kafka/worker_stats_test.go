package kafka

import (
	"context"
	"reflect"
	"testing"
	"time"
	"unsafe"

	"github.com/confluentinc/confluent-kafka-go/v2/kafka"
	"github.com/gojekfarm/ziggurat/v2/logger"
	"github.com/gojekfarm/ziggurat/v2/mw/prometheus"
	"github.com/prometheus/client_golang/prometheus/testutil"
	"github.com/stretchr/testify/mock"
)

// newStatsEvent builds the *kafka.Stats that confluent-kafka-go's Poll returns. Its only
// field is unexported, so it is set through reflection.
func newStatsEvent(statsJSON string) *kafka.Stats {
	s := &kafka.Stats{}
	f := reflect.ValueOf(s).Elem().Field(0)
	*(*string)(unsafe.Pointer(f.UnsafeAddr())) = statsJSON
	return s
}

// Regression test: Poll yields *kafka.Stats, and the worker once matched on kafka.Stats
// (a value), so consumer_lag was never populated.
func TestWorker_StatsEventUpdatesConsumerLag(t *testing.T) {
	mc := MockConsumer{}
	w := worker{
		handler:     &mockHandler{},
		logger:      logger.NOOP,
		consumer:    &mc,
		routeGroup:  "stats-group",
		pollTimeout: 10,
		killSig:     make(chan struct{}),
		id:          "stats-worker",
	}
	mc.On("Logs").Return(make(chan kafka.LogEvent))
	mc.On("Poll", 10).Return(newStatsEvent(statsTwoPartitions))
	mc.On("Commit").Return([]kafka.TopicPartition{}, nil)
	mc.On("StoreOffsets", mock.Anything).Return([]kafka.TopicPartition{}, nil)
	mc.On("Close").Return(nil)

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { w.run(ctx); close(done) }()

	deadline := time.Now().Add(2 * time.Second)
	for testutil.CollectAndCount(prometheus.ConsumerLagGauge) == 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	got := testutil.ToFloat64(prometheus.ConsumerLagGauge.WithLabelValues("stats-group", "orders", "0"))
	cancel()
	<-done
	if got != 42 {
		t.Errorf("lag for orders/0 = %v, want 42 (stats event was not handled)", got)
	}
}
