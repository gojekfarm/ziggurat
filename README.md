# Ziggurat Golang

Consumer Orchestration made easy. Consume events from Kafka without hassles. Ziggurat Golang is a library that aims to simplify the consumer orchestration and lets you focus on your business logic. Define simple functions to handle events from Kafka.

<!-- TOC -->
* [Ziggurat Golang](#ziggurat-golang)
  * [Install the ziggurat CLI](#install-the-ziggurat-cli)
    * [Using with an existing application](#using-with-an-existing-application)
    * [Creating a new app using the CLI](#creating-a-new-app-using-the-cli)
    * [Building from source](#building-from-source)
    * [Running unit tests](#running-unit-tests)
    * [Running integration tests](#running-integration-tests)
    * [Coverage Report in HTML](#coverage-report-in-html)
    * [Contribution guidelines](#contribution-guidelines)
  * [Panic handling](#panic-handling)
    * [Returning errors from a handler](#returning-errors-from-a-handler)
  * [Features](#features)
  * [How to consume messages from Kafka](#how-to-consume-messages-from-kafka)
  * [Configuring the `Ziggurat` struct](#configuring-the-ziggurat-struct)
    * [Ziggurat Run method](#ziggurat-run-method)
  * [Ziggurat Handler interface](#ziggurat-handler-interface)
    * [Writing custom re-usable middlewares](#writing-custom-re-usable-middlewares)
      * [A practical example](#a-practical-example)
      * [Bundled middlewares with Ziggurat-go](#bundled-middlewares-with-ziggurat-go)
  * [Ziggurat Event struct](#ziggurat-event-struct)
    * [Description](#description)
  * [Ziggurat MessageConsumer interface](#ziggurat-messageconsumer-interface)
  * [Using Kafka Consumer](#using-kafka-consumer)
    * [ConsumerConfig](#consumerconfig)
      * [Practical example on setting the `ConsumerCount` value](#practical-example-on-setting-the-consumercount-value)
    * [Cooperative incremental rebalancing](#cooperative-incremental-rebalancing)
    * [SASL/SCRAM authentication](#saslscram-authentication)
    * [Rack-aware consumption](#rack-aware-consumption)
    * [Events emitted by the kafka.ConsumerGroup implementation](#events-emitted-by-the-kafkaconsumergroup-implementation)
  * [How to use the ziggurat Event Router](#how-to-use-the-ziggurat-event-router)
    * [A practical example](#a-practical-example-1)
  * [Retries using RabbitMQ](#retries-using-rabbitmq)
    * [RabbitMQ Queue config](#rabbitmq-queue-config)
    * [Code sample to retry a message](#code-sample-to-retry-a-message)
    * [Events emitted by the `rabbitmq.AutoRetry`](#events-emitted-by-the-rabbitmqautoretry)
    * [How do I know if my message has been retried ?](#how-do-i-know-if-my-message-has-been-retried-)
    * [How does a queue key work?](#how-does-a-queue-key-work)
      * [A practical example](#a-practical-example-2)
  * [I have a lot of messages in my dead letter queue, how do I replay them](#i-have-a-lot-of-messages-in-my-dead-letter-queue-how-do-i-replay-them)
<!-- TOC -->

## Install the ziggurat CLI

```shell script
go install github.com/gojekfarm/ziggurat/v2/cmd/ziggurat@latest                                                                                                                                                    
```

### Using with an existing application

```shell
go get github.com/gojekfarm/ziggurat/v2
```

### Creating a new app using the CLI

```shell
ziggurat new <app_name>
go mod tidy -v  # cleans up dependencies
```
### Building from source

```shell
make lib.build
```

### Running unit tests

```shell
make lib.test
```

### Running integration tests

```shell
docker-compose up -d # starts up the RabbitMQ and Kafka containers
make lib.test-integration
```

> [!NOTE]
> There are no integration tests for Kafka, only for RabbitMQ

### Coverage Report in HTML

```shell
lib.test-coverage-html
```

> [!NOTE]
> For other make tests refer to the Makefile

### Contribution guidelines

- Avoid exposing unwanted APIs publicly
- Make sure the APIs provide certain guarantees about what they return
- Leave concurrency to the caller, an API if using concurrency internally must leave the decision to invoke it concurrently to the caller. Your APIs should be as simple as a function / method which takes in args and returns a value. Make sure to document it if an API blocks forever, like the `ziggurat.Run` function.
- Keep configuration minimum and leave the decisions on the user
- Do not write an interface first and then implement, write a struct first and add your methods, **discover interfaces do not invent them**. A premature abstraction is mostly going to be a leaky one.
- Last but not the least, Keep it simple stupid.

## Observability

Ziggurat ships Prometheus metrics (`mw/prometheus`), OpenTelemetry tracing (`mw/otelemetry`) and an event logger
(`mw/event`). All of it is opt-in.

```go
prometheus.Register()                      // safe to call more than once
prometheus.SetAppVersion("v1.2.3")         // ziggurat_go_app_info{version}
go prometheus.StartMonitoringServer(ctx, prometheus.WithAddr(":9090")) // default is localhost:9090

shutdown, _ := otelemetry.Setup(ctx, "my-service", "otel-collector.example.com:4317", true,
	otelemetry.WithSampleRatio(0.05),
	otelemetry.WithServiceVersion("v1.2.3"),
	otelemetry.WithEnvironment("production"),
)
defer shutdown(ctx)

handler := ziggurat.Use(router,
	otelemetry.TraceHandler("my-service"),                           // outermost: starts the span
	event.Logger(log),                                               // logs get trace_id/span_id
	prometheus.HandlerMetrics(prometheus.WithoutPartitionInRoute()), // exemplars link to the span
)
```

Metrics worth alerting on: `ziggurat_go_handler_events_total{outcome="panic"}` (by default a panic ends the process, so also watch
pod restarts, or see [Panic handling](#panic-handling)), `ziggurat_go_kafka_consumer_lag`, `ziggurat_go_kafka_rebalance_pause_seconds`,
`ziggurat_go_kafka_revoke_commit_errors_total`, `ziggurat_go_kafka_errors_total`, `ziggurat_go_retry_dlq_published_total`
and `ziggurat_go_retry_publish_errors_total`. Trace exemplars need an OpenMetrics scrape and Prometheus exemplar storage.

### Scrape each pod through one path only

The monitoring server only serves `/metrics`. Who scrapes it is decided by your deployment, not by Ziggurat. If a pod is
reachable by two collectors, every series is stored twice, once per collector, under different `job` values. Typical
setups that cause this on Kubernetes:

- the pod has `prometheus.io/scrape: "true"` annotations (picked up by cluster-level autodiscovery) **and**
- a sidecar agent (for example Grafana Alloy) is configured to scrape `localhost:<port>` itself.

The effect is silent. Every `sum(...)` and `rate(...)` without a `job` filter counts each event twice, and a `job`
dropdown shows two values for one application. Pick one path:

- keep the sidecar and remove the `prometheus.io/*` annotations, or
- keep the annotations and turn the sidecar's metrics scrape off.

To check, query `count by (job) (ziggurat_go_app_info)`. You should see one `job` per application. If you see two, you are
scraping twice. Dashboards should also filter on a label that your collector sets for the application (not on `job`),
so that series from another path do not leak in.

## Panic handling

By default a panic in a handler is **not** recovered: it crashes the process, as in any Go program, and
the message is redelivered after the restart. Recovery is opt-in. Set `Ziggurat.PanicHandler` to choose what
happens, and leave it `nil` to keep the default.

```go
z := ziggurat.Ziggurat{
	Logger: log,
	// nil (default): no recovery, a panic crashes the process
	PanicHandler: ziggurat.LogAndSkipPanics(log), // log the panic with a stack trace and skip the message
}
z.Run(ctx, handler, consumers...)
```

| `PanicHandler` | Behaviour |
|---|---|
| `nil` (default) | Nothing is added. A handler panic crashes the process, exactly as before. |
| `ziggurat.LogAndSkipPanics(log)` | Every panic is logged at error level with its stack trace and the message is skipped. |
| `ziggurat.RecoverIf(match, next)` | Only panics for which `match` returns true go to `next`. Any other panic is re-raised and crashes the process. `next` must not be nil (it panics at construction), so a matching panic is never dropped silently. |
| your own `func(r any, ev *ziggurat.Event)` | Return to skip the message. Call `panic(r)` to crash. |

When a `PanicHandler` returns, the message counts as done: the Kafka offset is stored, or the RabbitMQ delivery is
acked. It is **skipped, not retried and not dead-lettered**, so alert on the log line
(`panic recovered, skipping event`).

Skip only the failures you know are tied to one message, and let anything else crash so a restart can clear it:

```go
z := ziggurat.Ziggurat{
	PanicHandler: ziggurat.RecoverIf(func(r any) bool {
		switch r.(type) {
		case *json.SyntaxError, *json.UnmarshalTypeError: // a malformed payload
			return true
		}
		return false // anything else, e.g. a lost database connection: crash
	}, ziggurat.LogAndSkipPanics(log)),
}
```

To cover only part of the handler chain, such as one route, use the `ziggurat.Recover(ph)` middleware instead:

```go
router.HandlerFunc("orders-group/orders/.*", ziggurat.Use(ordersHandler, ziggurat.Recover(ziggurat.LogAndSkipPanics(log))).Handle)
```

Notes:

- `Ziggurat.Run` wraps the whole handler you give it, so every consumer (Kafka, RabbitMQ and RabbitMQ retries) is covered.
  A panic in a middleware that sits outside `Recover` is not seen by it.
- Not covered: panics outside the handler (consumer start up, setup), panics in goroutines the handler starts itself,
  and Go fatal runtime errors (`fatal error: concurrent map writes`, out of memory, stack overflow), which no
  `recover()` can catch.
- `PublishHandlerMetrics` records `outcome="panic"` for a recovered panic too, and then re-raises it, so the
  panic reaches your `PanicHandler`.

### Returning errors from a handler

`Handler.Handle` has no return value, so a handler that fails and just returns looks like a success: the Kafka offset
is stored and the message is lost. To report a failure, write the handler so that it returns an `error`.
A non-nil error becomes a panic (`*ziggurat.HandlerError`) and follows the rules above. There is **no retry and no
backoff**. `Handler` itself is unchanged and this is optional: if you do not use it, nothing changes for you.

```go
router.HandlerFuncE("orders-group/orders/.*", func(ctx context.Context, ev *ziggurat.Event) error {
	return saveToRedis(ctx, ev) // nil: done. error: panic, see the table below
})

// without a Router: wrap any function
h := ziggurat.PanicOnError(func(ctx context.Context, ev *ziggurat.Event) error { return saveToRedis(ctx, ev) })
```

`HandlerFuncE(p, fn)` is the same as `HandlerFunc(p, ziggurat.PanicOnError(fn).Handle)`. Both kinds of route can live in one
router. `HandlerFunc` is not deprecated.

| `PanicHandler` | A returned error leads to |
|---|---|
| `nil` (default) | The process crashes. The offset is not stored and the message is redelivered after the restart (at-least-once). |
| `ziggurat.LogAndSkipPanics(log)` | The error is logged and the message is **skipped**, so it is lost. Use `RecoverIf` unless you accept that. |
| `ziggurat.RecoverIf(match, next)` | Only errors for which `match` returns true are skipped. Any other error crashes the process. |
| your own `func(r any, ev *ziggurat.Event)` | Your choice. Return to skip, call `panic(r)` to crash. Save the event first if you need it. |

`*HandlerError` carries the original error (`Err`) and the `Event`, and has `Unwrap`, so `errors.Is` and `errors.As` work
on it. Skip a known per-message error and crash on a dependency error:

```go
z := ziggurat.Ziggurat{
	PanicHandler: ziggurat.RecoverIf(func(r any) bool {
		err, ok := r.(error) // *HandlerError is an error
		if !ok {
			return false
		}
		var se *json.SyntaxError
		return errors.As(err, &se) // a malformed payload: skip
		// a lost Redis connection is not matched: the process crashes and the message is redelivered
	}, ziggurat.LogAndSkipPanics(log)),
}
```

Notes:

- Crash and redeliver needs the process to restart, so run it under a supervisor such as Kubernetes.
- `PublishHandlerMetrics` counts a returned error as `outcome="panic"`.
- Only the goroutine that calls `Handle` is covered. Return errors from your function, do not drop them in goroutines you start.
- `PanicOnError(nil)` panics at construction.

## Features

- Ziggurat-Go enables you to orchestrate multiple message consumers by decoupling the consumer implementation from the
  orchestration
- A small and simple API footprint
- Ziggurat Go currently supports only Kafka as a message consumer implementation
- Ziggurat Go includes a regex based router to support complex routing patterns
- Ziggurat Go provides a RabbitMQ middleware for retrying messages
- Ziggurat Go provides a RabbitMQ message consumer implementation to consume "retried" messages from RabbitMQ
- Ziggurat Go also includes a Prometheus middleware and exposes a Prometheus exporter server for instrumentation

## How to consume messages from Kafka

```go
package main

import (
	"context"
	"github.com/gojekfarm/ziggurat/v2"
	"github.com/gojekfarm/ziggurat/v2/kafka"
	"github.com/gojekfarm/ziggurat/v2/logger"
)

func main() {
	router := ziggurat.NewStreamRouter()
	router.HandlerFunc("booking", func(messageEvent ziggurat.MessageEvent) ziggurat.ProcessStatus {
		fmt.Println("Message -> ", messageEvent)
		return ziggurat.ProcessingSuccess
	})

	ziggurat.Start(router, ziggurat.StartupOptions{
		StartFunction: func(config ziggurat.Config) {
			fmt.Println("Start function called...")
		},
		StopFunction: func() {
			fmt.Println("Stopping app...")
		},
		Retrier: nil,
	})

}
```
 


### Cooperative incremental rebalancing

Cooperative rebalancing is **opt-in**. By default `ConsumerConfig.PartitionAssignment` is empty and librdkafka's
eager `range,roundrobin` assignor is used. To avoid stop-the-world rebalances, set it explicitly:

```go
kafka.ConsumerConfig{
	// ...
	PartitionAssignment: kafka.CooperativeStickyAssignment, // "cooperative-sticky"
}
```

Switching an existing group needs a rolling deploy: while old and new members share the group, Kafka does one
eager rebalance, then goes cooperative. All members must use a cooperative assignor. To roll back, set
`PartitionAssignment` to the previous value (e.g. `range,roundrobin`) or leave it empty.

#### TODO
- [x] Balanced Consumer groups
- [x] RabbitMQ retries
- [x] At least once delivery semantics
- [x] Retry interface
- [x] Default middleware to deserialize messages
- [x] Env vars Config override
- [x] HTTP server
- [x] Replay RabbitMQ deadset messages
- [x] Log formatting
- [ ] Metrics
- [ ] Configurable RabbitMQ consumer count
- [ ] Unit tests
