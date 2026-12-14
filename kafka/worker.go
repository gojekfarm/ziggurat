package kafka

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/gojekfarm/ziggurat/v2"
	"github.com/gojekfarm/ziggurat/v2/internal/nack"
	"github.com/gojekfarm/ziggurat/v2/mw/prometheus"

	"github.com/confluentinc/confluent-kafka-go/v2/kafka"
)

type ErrorWorkerKilled struct {
	workerID string
}

func (e ErrorWorkerKilled) Error() string {
	return fmt.Sprintf("%s consumer killed", e.workerID)
}

type worker struct {
	handler     ziggurat.Handler
	logger      ziggurat.StructuredLogger
	consumer    confluentConsumer
	routeGroup  string
	pollTimeout int
	killSig     chan struct{}
	id          string
	err         error

	// manualCommit and nackBackoff come from ConsumerConfig. held is touched only by the
	// worker goroutine, so it needs no lock.
	manualCommit bool
	nackBackoff  time.Duration
	held         map[partKey]*heldPartition
}

type partKey struct {
	topic     string
	partition int32
}

// heldPartition is a partition whose message at offset was nacked. Until a message at or
// after offset succeeds, nothing later on the partition may be stored: an offset commit
// covers every earlier offset, so storing a later one would silently skip the nacked message.
type heldPartition struct {
	offset   kafka.Offset
	resumeAt time.Time
	paused   bool
}

// exitReason maps the error a worker stopped with to a WorkerExitsCounter reason.
func exitReason(err error) string {
	var killed ErrorWorkerKilled
	switch {
	case errors.As(err, &killed):
		return prometheus.WorkerExitKilled
	case err == nil, errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		return prometheus.WorkerExitContextDone
	default:
		return prometheus.WorkerExitFatalError
	}
}

func (w *worker) run(ctx context.Context) {
	prometheus.WorkersRunningGauge.WithLabelValues(w.routeGroup).Inc()
	lag := newLagReporter(w.routeGroup)
	defer func() {
		lag.clear()
		prometheus.WorkersRunningGauge.WithLabelValues(w.routeGroup).Dec()
		prometheus.WorkerExitsCounter.WithLabelValues(w.routeGroup, exitReason(w.err)).Inc()
	}()
	defer func() {
		_, err := w.consumer.Commit()
		if err != nil {
			w.logger.Error("pre-close commit error", err, map[string]interface{}{"Worker-ID": w.id})
		}
		err = w.consumer.Close()
		w.logger.Error("error closing kafka consumer", err, map[string]interface{}{"Worker-ID": w.id})
	}()

	lch := w.consumer.Logs()
	go func() {
		for evt := range lch {
			w.logger.Debug(evt.Message, map[string]any{
				"client": evt.Name,
				"lvl":    evt.Level,
			})
		}
	}()

	done := ctx.Done()
	run := true

	for run {
		select {
		case <-done:
			w.err = ctx.Err()
			run = false
		case <-w.killSig:
			w.err = ErrorWorkerKilled{workerID: w.id}
			run = false
		default:
			timeout := w.pollTimeout
			if w.manualCommit && len(w.held) > 0 {
				w.resumeDue(time.Now())
				// a paused partition is resumed from this loop, so never block in Poll for long
				if timeout < 0 || timeout > heldPollTimeoutMS {
					timeout = heldPollTimeoutMS
				}
			}
			ev := w.consumer.Poll(timeout)
			switch e := ev.(type) {
			case *kafka.Message:
				if w.manualCommit {
					if err := w.handleManual(ctx, e); err != nil {
						w.err = err
						run = false
					}
					continue
				}
				processMessage(ctx, e, w.handler, w.routeGroup)
				if err := storeOffsets(w.consumer, e.TopicPartition); err != nil {
					w.logger.Error("error storing offsets locally", err)
				}
			// confluent-kafka-go returns statistics events as *kafka.Stats, a value case would never match
			case *kafka.Stats:
				if err := lag.update(e.String()); err != nil {
					w.logger.Error("kafka statistics error", err, map[string]interface{}{"Worker-ID": w.id})
				}
			case kafka.Error:
				prometheus.KafkaErrorsCounter.WithLabelValues(w.routeGroup, e.Code().String(), strconv.FormatBool(e.IsFatal())).Inc()
				if e.IsFatal() {
					w.err = e
					run = false
				}
				w.logger.Error("kafka poll error", e)
			default:
				// do nothing
			}
		}
	}
}

// heldPollTimeoutMS caps Poll while a partition is held, so its resume is not delayed.
const heldPollTimeoutMS = 100

func keyOf(tp kafka.TopicPartition) partKey {
	k := partKey{partition: tp.Partition}
	if tp.Topic != nil {
		k.topic = *tp.Topic
	}
	return k
}

// handleManual runs the handler for one message and stores its offset only if the
// handler did not nack. It returns an error only when the worker can no longer keep the
// guarantee (the seek back failed), and the caller then stops the worker: a restart
// redelivers from the last committed offset.
func (w *worker) handleManual(ctx context.Context, e *kafka.Message) error {
	key := keyOf(e.TopicPartition)
	h := w.held[key]
	if h != nil && e.TopicPartition.Offset > h.offset {
		// A message after the nacked one. Normally it was fetched before the seek took
		// effect. After a rebalance it can also be a fresh assignment that starts later
		// than the nacked offset. Either way do not process it and do not store it:
		// seek back to the nacked message again, so nothing is skipped. Dropping it
		// without the seek would lose it in the second case.
		return w.reseek(key, h, e.TopicPartition)
	}

	sig := &nack.Signal{}
	processMessage(nack.With(ctx, sig), e, w.handler, w.routeGroup)

	if nackErr := sig.Err(); nackErr != nil {
		return w.hold(e, nackErr)
	}
	if h != nil && e.TopicPartition.Offset >= h.offset {
		delete(w.held, key) // the nacked message got through
	}
	if err := storeOffsets(w.consumer, e.TopicPartition); err != nil {
		w.logger.Error("error storing offsets locally", err)
	}
	return nil
}

// reseek moves the partition back to the held offset. A revoked partition is not an error:
// the hold is dropped, and whoever owns the partition reads from the committed offset.
func (w *worker) reseek(key partKey, h *heldPartition, at kafka.TopicPartition) error {
	tp := kafka.TopicPartition{Topic: at.Topic, Partition: at.Partition, Offset: h.offset}
	res, err := w.consumer.SeekPartitions([]kafka.TopicPartition{tp})
	if err == nil && len(res) > 0 {
		err = res[0].Error
	}
	if err == nil {
		return nil
	}
	if kErr, ok := err.(kafka.Error); ok && kErr.Code() == kafka.ErrState {
		delete(w.held, key)
		return nil
	}
	return fmt.Errorf("%s could not rewind %s/%d to offset %d: %w", w.id, key.topic, key.partition, h.offset, err)
}

// hold rewinds the partition to the nacked message and pauses it for nackBackoff.
func (w *worker) hold(e *kafka.Message, nackErr error) error {
	tp := kafka.TopicPartition{Topic: e.TopicPartition.Topic, Partition: e.TopicPartition.Partition, Offset: e.TopicPartition.Offset}
	key := keyOf(tp)
	prometheus.NackCounter.WithLabelValues(w.routeGroup, key.topic, strconv.Itoa(int(key.partition))).Inc()
	w.logger.Error("handler nacked message, holding partition", nackErr, map[string]interface{}{
		"Worker-ID": w.id,
		"topic":     key.topic,
		"partition": key.partition,
		"offset":    int64(tp.Offset),
		"backoff":   w.nackBackoff.String(),
	})

	res, err := w.consumer.SeekPartitions([]kafka.TopicPartition{tp})
	if err == nil && len(res) > 0 {
		err = res[0].Error
	}
	if err != nil {
		if kErr, ok := err.(kafka.Error); ok && kErr.Code() == kafka.ErrState {
			// The partition was revoked meanwhile. Its offset was never stored, so the new
			// owner reads this message again. Nothing to hold here.
			w.logger.Info("nacked partition no longer assigned, nothing to hold", map[string]interface{}{"Worker-ID": w.id})
			delete(w.held, key)
			return nil
		}
		return fmt.Errorf("%s could not rewind %s/%d to offset %d after a nack: %w", w.id, key.topic, key.partition, tp.Offset, err)
	}

	if w.held == nil {
		w.held = make(map[partKey]*heldPartition)
	}
	hp := &heldPartition{offset: tp.Offset, resumeAt: time.Now().Add(w.nackBackoff)}
	w.held[key] = hp
	if err := w.consumer.Pause([]kafka.TopicPartition{tp}); err != nil {
		// Not fatal: the message is still redelivered, only without a pause (a retry loop
		// with no backoff). The stale-message guard in handleManual still holds.
		w.logger.Error("could not pause nacked partition", err, map[string]interface{}{"Worker-ID": w.id})
		return nil
	}
	hp.paused = true
	return nil
}

// resumeDue resumes every held partition whose backoff has ended. The entry stays until
// a message at or after its offset succeeds.
func (w *worker) resumeDue(now time.Time) {
	for key, hp := range w.held {
		if !hp.paused || now.Before(hp.resumeAt) {
			continue
		}
		topic := key.topic
		tp := kafka.TopicPartition{Topic: &topic, Partition: key.partition}
		if err := w.consumer.Resume([]kafka.TopicPartition{tp}); err != nil {
			// most likely revoked while paused: the new owner starts from the committed offset
			w.logger.Error("could not resume nacked partition, dropping hold", err, map[string]interface{}{"Worker-ID": w.id, "topic": key.topic, "partition": key.partition})
			delete(w.held, key)
			continue
		}
		hp.paused = false
	}
}

func (w *worker) kill() {
	w.killSig <- struct{}{}
}
