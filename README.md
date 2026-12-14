# Ziggurat Golang

Consumer Orchestration made easy. Consume events from Kafka without hassles. Ziggurat Golang is a library that aims to simplify the consumer orchestration and lets you focus on your business logic. Define simple functions to handle events from Kafka.

<!-- TOC -->
* [Ziggurat Golang](#ziggurat-golang)
  * [Requirements](#requirements)
  * [Install the ziggurat CLI](#install-the-ziggurat-cli)
    * [Using with an existing application](#using-with-an-existing-application)
    * [Creating a new app using the CLI](#creating-a-new-app-using-the-cli)
    * [Building from source](#building-from-source)
    * [Running unit tests](#running-unit-tests)
    * [Running integration tests](#running-integration-tests)
    * [Coverage Report in HTML](#coverage-report-in-html)
    * [Contribution guidelines](#contribution-guidelines)
  * [Observability](#observability)
    * [Scrape each pod through one path only](#scrape-each-pod-through-one-path-only)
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

## Requirements

Ziggurat Go v2.1.0 and later require **Go 1.26 or newer** (`go 1.26.0` in `go.mod`), because of its OpenTelemetry and
`golang.org/x` dependencies. Releases up to v2.0.24 need Go 1.22. If you cannot move to Go 1.26 yet, stay on v2.0.24,
Go does not upgrade a pinned version on its own. The Kafka consumer uses CGO (librdkafka), so a C toolchain is needed too.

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

The monitoring server serves the metrics on every path, not just `/metrics`. Who scrapes it is decided by your deployment, not by Ziggurat. If a pod is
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
router.HandlerFuncErr("orders-group/orders/.*", func(ctx context.Context, ev *ziggurat.Event) error {
	return saveToRedis(ctx, ev) // nil: done. error: panic, see the table below
})

// without a Router: wrap any function
h := ziggurat.HandlerFuncErr(func(ctx context.Context, ev *ziggurat.Event) error { return saveToRedis(ctx, ev) })
```

`HandlerFuncErr(p, fn)` is the same as `HandlerFunc(p, ziggurat.HandlerFuncErr(fn).Handle)`. Both kinds of route can live in one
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
- `HandlerFuncErr(nil)` panics at construction.

### Manual commit: hold a partition instead of crashing

`HandlerFuncErr` (above) crashes on an error unless a `PanicHandler` skips it. Crashing takes every partition of the pod down with it,
and skipping loses the message. If you want to **keep the message, not commit its offset and carry on with the other partitions**,
turn on manual commit. There is no new handler function: you keep `HandlerFuncErr` and set one option on the Kafka consumer.

```go
GroupConfig: kafka.ConsumerConfig{
	// ...
	ManualCommit:  true, // default false
	NackBackoffMS: 2000, // default 1000
}
```

With `ManualCommit` a message's offset is stored only when its handler succeeds. When the handler returns an error, the consumer
rewinds **that partition** to the message, pauses it for `NackBackoffMS`, resumes it and delivers the message again.
The other partitions, including the ones owned by the same pod, keep running. Nothing crashes.

What a returned error does, by setting:

| `ManualCommit` | `PanicHandler` | Returned error |
|---|---|---|
| off (default) | none (default) | Process crashes, message redelivered after the restart |
| off | set | `PanicHandler` decides: return to skip the message, `panic(r)` to crash |
| on | none | Partition held, message delivered again after `NackBackoffMS` |
| on | set | `PanicHandler` decides first: return to **skip** the message, `panic(r)` to **hold** the partition (instead of a crash) |

Only `Router.HandlerFuncErr` / `ziggurat.HandlerFuncErr` handlers can return an error. A route registered with `HandlerFunc` is not touched by any of this.
A consumer that cannot hold a message (RabbitMQ) always takes the panic path, whatever `ManualCommit` says.

#### The five ways to write a route

**1. Keep using `HandlerFunc`. Nothing changes.** No error return, no `ManualCommit`: the offset is stored after every call, a panic crashes
the process, as in every earlier version. You do not need to change a line.

```go
router.HandlerFunc("orders-group/orders/.*", func(ctx context.Context, ev *ziggurat.Event) {
	if err := saveToRedis(ctx, ev); err != nil {
		log.Error("save failed", err) // the message is considered done, its offset is stored
	}
})
```

**2. Switch to `HandlerFuncErr`, no panic handling, auto commit.** Return the error. It panics, the process crashes and the message
is redelivered after the restart (at-least-once). Every partition of the pod pauses while it restarts.

```go
router.HandlerFuncErr("orders-group/orders/.*", func(ctx context.Context, ev *ziggurat.Event) error {
	return saveToRedis(ctx, ev) // nil: done. error: panic(*ziggurat.HandlerError), crash
})
z := ziggurat.Ziggurat{Logger: log} // PanicHandler is nil
```

**3. `HandlerFuncErr`, no panic handling, manual commit.** Same handler. Turn on `ManualCommit` and the error holds the partition instead of
crashing. Every error is held and retried until it succeeds.

```go
router.HandlerFuncErr("orders-group/orders/.*", func(ctx context.Context, ev *ziggurat.Event) error {
	return saveToRedis(ctx, ev) // nil: committed. error: this partition is held, message delivered again
})
cg := kafka.ConsumerGroup{GroupConfig: kafka.ConsumerConfig{ /* ... */ ManualCommit: true, NackBackoffMS: 2000}}
z := ziggurat.Ziggurat{Logger: log} // PanicHandler is nil
```

**4. `HandlerFuncErr`, panic handling, auto commit.** The panic handler decides per error: skip the ones that are bad messages, crash on the rest.

```go
router.HandlerFuncErr("orders-group/orders/.*", func(ctx context.Context, ev *ziggurat.Event) error {
	return saveToRedis(ctx, ev)
})
z := ziggurat.Ziggurat{
	Logger: log,
	PanicHandler: ziggurat.RecoverIf(func(r any) bool {
		err, _ := r.(error) // *HandlerError is an error
		var se *json.SyntaxError
		return errors.As(err, &se) // a malformed payload: skip. Anything else: the process crashes
	}, ziggurat.LogAndSkipPanics(log)),
}
```

**5. `HandlerFuncErr`, panic handling, manual commit.** Best of both: errors that you say are permanent are skipped, every other error holds
the partition and is retried. Nothing crashes.

```go
router.HandlerFuncErr("orders-group/orders/.*", func(ctx context.Context, ev *ziggurat.Event) error {
	return saveToRedis(ctx, ev)
})
cg := kafka.ConsumerGroup{GroupConfig: kafka.ConsumerConfig{ /* ... */ ManualCommit: true, NackBackoffMS: 2000}}
z := ziggurat.Ziggurat{
	Logger: log,
	PanicHandler: ziggurat.RecoverIf(func(r any) bool {
		err, _ := r.(error)
		var se *json.SyntaxError
		return errors.As(err, &se) // malformed payload: skipped and committed
		// a Redis outage does not match: the partition is held and the message delivered again
	}, ziggurat.LogAndSkipPanics(log)),
}
```

Notes for manual commit:

- A `PanicHandler` that re-panics (as `RecoverIf` does for no match) means "hold" here, not "crash". Real panics (a nil pointer in your code)
  still reach the `PanicHandler` as before, and crash if it re-panics.
- A held partition makes no progress until its message succeeds, so a message that never succeeds blocks it. Skip permanent errors
  (case 5) or hand failures to RabbitMQ (below).
- `PublishHandlerMetrics` records a held message as `outcome="success"`, because the handler returned normally. Use
  `ziggurat_go_kafka_nacks_total` to see holds.

#### Pair it with RabbitMQ retry (recommended)

Hand failed messages to the RabbitMQ retry queues (see [Retries using RabbitMQ](#retries-using-rabbitmq)) and return an error
only when that hand-off itself fails, so the partition is held only while RabbitMQ is down:

```go
router.HandlerFuncErr("orders-group/orders/.*", func(ctx context.Context, ev *ziggurat.Event) error {
	err := process(ctx, ev)
	if err == nil {
		return nil // committed
	}
	if perr := ar.Retry(ctx, ev, "orders"); perr != nil {
		return perr // RabbitMQ is unreachable: hold the partition, deliver again
	}
	return nil // RabbitMQ has it: commit and move on. It is retried there, then dead-lettered
})
zig.Run(ctx, router, cg, ar) // ar also consumes the retry queue and calls the same handler
```

Use `rabbitmq.WithPublisherConfirms(0)` here: without confirms a nil error from `Retry` does not prove that RabbitMQ has the message,
and the offset would then be committed for a message that exists nowhere else.

Trade-offs:

- **A held partition stops.** Lag grows on it until the message succeeds. Alert on `ziggurat_go_kafka_nacks_total` and on lag.
- **Ordering is lost for messages sent to RabbitMQ.** They are processed after later messages of the same key.
- **At-least-once.** A message can be delivered again after a hold, a rebalance or a crash. Make the handler idempotent.
- **The commit is not per message.** Stored offsets are flushed by the auto-commit timer (`AutoCommitInterval`) as before.
- **If the rewind fails** the worker stops with an error, so the process restarts and reads from the last committed offset.
  A partition revoked at that moment is not an error: the next owner reads the message again.
- The backoff is fixed, not exponential. Redelivery comes about 1s after it.

A longer guide is in `.local-notes/manual-commit.md`.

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
	var zig ziggurat.Ziggurat
	router := ziggurat.NewRouter()

	ctx := context.Background()
	l := logger.NewLogger(logger.LevelInfo)

	kcg := kafka.ConsumerGroup{
		Logger: nil,
		GroupConfig: kafka.ConsumerConfig{
			BootstrapServers: "localhost:9092",
			GroupID:          "foo.id",
			Topics:           []string{"foo"},
		},
	}

	router.HandlerFunc("foo.id/*", func(ctx context.Context, event *ziggurat.Event)  {
		
	})

	h := ziggurat.Use(router)

	if runErr := zig.Run(ctx, h, &kcg); runErr != nil {
		l.Error("error running consumers", runErr)
	}

}
```

## Configuring the `Ziggurat` struct

```go
ziggurat.Ziggurat{
    Logger            StructuredLogger  // a logger implementation of ziggurat.StructuredLogger
    ShutdownTimeout  time.Duration      // wait timeout when consumers are shutdown, default value: 6 seconds
    ErrorHandler     func(err error)    // a notifier for when one of the message consumers is shutdown abruptly
    PanicHandler     ziggurat.PanicHandler // opt-in, nil (default) means a handler panic crashes the process, see "Panic handling"
}
```
> [!NOTE]
> Some message consumer implementations might not honor the context timeout/cancelation and this can cause your application to hangup when it is killed, use the shutdown timeout value to exit the application even if the message consunmers misbehave. The default value is 6 seconds.

> [!NOTE]  
> The zero value of `ziggurat.Ziggurat` is perfectly valid and can be used without any issues

### Ziggurat Run method

The `ziggurat.Run` method is used to start the consumer orchestration. It takes in a `context.Context` implementation,
a `ziggurat.Handler` and a variable number of message consumer implementations.

```go
ctx := context.Background()
h := ziggurat.HandlerFunc(func (context.Context, *ziggurat.Event)  {...})
groupOne := kafka.ConsumerGroup{...}
groupTwo := kafka.ConsumerGroup{...}
if runErr := zig.Run(ctx, h, &groupOne, &groupTwo); runErr != nil {
    logger.Error("error running consumers", runErr)
}
```
> [!NOTE]
> The `Run` method returns a `ziggurat.ErrCleanShutdown` incase of a clean shutdown, and `ziggurat.ErrShutdownTimeout` when the consumers did not stop within `ShutdownTimeout`

## Ziggurat Handler interface

The `ziggurat.Handler` is an interface for handling ziggurat events, an event is just something that happens in a finite
timeframe. This event can come from
any source (kafka,redis,rabbitmq). The handler's job is to handle the event, i.e... the handler contains your
application's business logic

```go
type Handler interface {
    Handle(ctx context.Context, event *Event) 
}
type HandlerFunc func (ctx context.Context, event *Event)  // serves as an adapter for normal functions to be used as handlers
```
> Any function / struct which implements the above handler interface can be used in the ziggurat.Run method. The
> ziggurat.Router also implements the above interface.

### Writing custom re-usable middlewares
Middlewares are a good way to run specific code before every handler is run. They provide a neat way to abstract common code which can be composed with other middlewares

Any function/Method of the signature
```go
type Middelware func(ziggurat.Handler) ziggurat.Handler
```
Can be used as a middleware in the `ziggurat.Use` function to compose middlewares

#### A practical example
I want to authenticate a certain user before I run my handler, if the auth succeeds only then I want to execute my business logic 

Code snippet
```go
type Auther interface {
	Authenticate(user string) bool
}

type GoogleAuth struct{}

func (g GoogleAuth) Authenticate(user string) bool {
	return user == "foo"
}

type AuthMiddleware struct {
	Authenticator Auther
}

func (a *AuthMiddleware) Authenticate(next ziggurat.Handler) ziggurat.Handler {
	return ziggurat.HandlerFunc(func(ctx context.Context, event *ziggurat.Event) {
		type user struct{ Username string }
		var u user
		if err := json.Unmarshal(event.Value, &u); err != nil {
			// handle error
			return // do not execute the next handler
		}
		if a.Authenticator.Authenticate(u.Username) {
			// if auth succeeds call the next handler
			next.Handle(ctx, event)
			return
		}
		// handle the failed auth
	})
}

func main() {
	var zig Ziggurat
	kcg := kafka.ConsumerGroup{
		Logger: logger.NewLogger(logger.LevelInfo),
		GroupConfig: kafka.ConsumerConfig{
			BootstrapServers: "localhost:9092",
			GroupID:          "foo.id",
			ConsumerCount:    1,
			Topics:           []string{"^.*auth-log"},
		},
	}
	
	authMW := &AuthMiddleware{Authenticator: &GoogleAuth{}}
	router := ziggurat.NewRouter()
	router.HandlerFunc("foo.id/india-auth-log$",func(ctx context.Context,e *ziggurat.Event){...})
	router.HandlerFunc("foo.id/usa-auth-log$",func(ctx context.Context,e *ziggurat.Event){...})
	router.HandlerFunc("foo.id/uk-auth-log$",func(ctx context.Context,e *ziggurat.Event){...})
	router.HandlerFunc("foo.id/aus-auth-log$",func(ctx context.Context,e *ziggurat.Event){...})
	router.HandlerFunc("foo.id/spain-auth-log$",func(ctx context.Context,e *ziggurat.Event){...})
	
	// Authenticate using the AuthMiddleware
	ziggurat.Use(router,authMW.Authenticate)
	handler := ziggurat.Use(router, authMW.Authenticate)
	_ = zig.Run(context.Background(),handler,&kcg)
	
}
```

#### Bundled middlewares with Ziggurat-go

Ziggurat Go includes two middlewares out of the box. 
- Event Logger middleware
  - The event logger middleware logs to the STDOUT whenever an event is received.
  - Usage
```go
hf := ziggurat.HandlerFunc(func(context.Context,*ziggurat.Event){...})
l := someLogger() // must implement the ziggurat.StructuredLogger interface
eventLoggerMW := event.Logger(l)
handler := ziggurat.Use(hf,eventLoggerMW)
ziggurat.Run(context.Background(),handler)
```  
- Prometheus middleware
  - The Prometheus middleware emits handler metrics using the Prometheus exporter server
  - Usage
```go
hf := ziggurat.HandlerFunc(func(context.Context,*ziggurat.Event){...})
prometheus.Register() // registers promethues registry handlers
go func() {
	prometheus.StartMonitoringServer(context.Background(),....)
}
handler := ziggurat.Use(hf,promtheues.PublishHandlerMetrics)
ziggurat.Run(context.Background(),handler)
```
To get the metrics 
```shell
curl -vv "http://localhost:9090/metrics"

ziggurat_go_handler_duration_seconds_bucket{route="<some_string_value>",le="0.05"} 228
ziggurat_go_handler_duration_seconds_bucket{route="<some_string_value>",le="0.1"} 228
ziggurat_go_handler_events_total{route="<some_string_value>"} 460
```
- OpenTelemetry tracing middleware
  - The `mw/otelemetry` middleware starts a distributed tracing span for every message handled, as a child of any
    trace context found in the message's headers (so a message republished via the RabbitMQ retry/DLQ middleware
    stays part of the same trace as its original consume, instead of starting a disconnected new one).
  - **Tracing is opt-in and off by default.** `otelemetry.Setup`'s last argument, `enabled bool`, controls whether
    it does anything at all - pass `false` (or, for a real off-by-default posture, source it from your own
    config/env var, e.g. `os.Getenv("TRACING_ENABLED") == "true"`, so an unset env var disables it) and `Setup`
    does no OTLP dial and registers nothing, returning a safe no-op shutdown. It is always safe to call `Setup`
    unconditionally from `main` and let the `enabled` flag decide.
  - A local OpenTelemetry Collector + Jaeger stack for development is in `docker-compose-tracing.yml` - after
    `docker compose -f docker-compose-tracing.yml up`, traces are visible at `http://localhost:16686`.
  - Usage
```go
hf := ziggurat.HandlerFunc(func(context.Context,*ziggurat.Event){...})
tracingEnabled := os.Getenv("TRACING_ENABLED") == "true" // off unless explicitly enabled
shutdown, err := otelemetry.Setup(context.Background(), "my-service", "localhost:4317", tracingEnabled) // OTLP gRPC endpoint
if err != nil { ... }
defer shutdown(context.Background())
handler := ziggurat.Use(hf, otelemetry.TraceHandler("my-service"))
ziggurat.Run(context.Background(),handler)
```

## Ziggurat Event struct

The `ziggurat.Event` struct is a generic event struct that is passed to the handler. This is a pointer value and should
not be modified by handlers as it is not thread safe. The struct can be cloned and modified.

### Description

```go
ziggurat.Event{
    Metadata            map[string]any     `json:"meta"` // metadata is a generic map for storing event related info
    Value               []byte             `json:"value"` // a byte slice value which contains the actual message 
    Key                 []byte             `json:"key"`   // a byte slice value which contains the actual key
    RoutingPath         string             `json:"routing_path"`       // an arbitrary string set by the message consumer implementation
    ProducerTimestamp   time.Time          `json:"producer_timestamp"` // the producer timestamp set by the message consumer implementation
    ReceivedTimestamp   time.Time          `json:"received_timestamp"` // the timestamp at which the message was ingested by the system, this is also set by the message consumer implementation
    EventType           string             `json:"event_type"`         // the type of event, ex:= kafka,rabbitmq, this is also set by the message consumer implementation
}
```

> [!NOTE]
> A note for message consumer implementations, the Metadata field is not a dumping ground for all sort of key values, it should be sparingly used and should contain only the most required fields

> [!NOTE]
> `Metadata[ziggurat.MetadataKeyHeaders]` (`map[string]string`) carries the native transport message headers (Kafka
> record headers, AMQP message headers) when the consumer implementation captures them - this is how the
> `mw/otelemetry` tracing middleware reads/writes a W3C `traceparent` to propagate trace context across
> consume/republish hops.

## Ziggurat MessageConsumer interface

The `ziggurat.MessageConsumer` interface is the interface used for implementing message consumers which can be passed to
the ziggurat.Run method for orchestration.

```go
type MessageConsumer interface {
    Consume(ctx context.Context, handler Handler) error
}
```

The `kafka.ConsumerGroup` and `rabbitmq.AutoRetry` implement the above interface.

A sample implementation which consumes infinite numbers
```go

type NumberConsumer struct {}

func (nc *NumberConsumer) Consume(ctx context.Context, h Handler) error {
	var i int64
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		default:
			time.Sleep(1000 * time.Millisecond)
			e := &Event{
				Value:       strconv.AppendInt(make([]byte, 8), i, 10),
				Key:         strconv.AppendInt(make([]byte, 8), i, 10),
				RoutingPath: "numpath",
				EventType:   "numbergen"}
			h.Handle(ctx, e)
		}
	}
}
```


## Using Kafka Consumer

### ConsumerConfig
```go
type ConsumerConfig struct {
    BootstrapServers      string // A required comma separated list of broker addresses
    DebugLevel            string // empty (default) = off. generic, broker, topic, metadata, feature, queue, msg, protocol, cgrp, security, fetch, interceptor, plugin, consumer, admin, eos, mock, assignor, conf, all
    StatisticsIntervalMS  int    // librdkafka stats interval (ms) feeding the consumer_lag gauge. 0 = 15000, negative disables
    GroupID               string // A required string 
    Topics                []string // A required non-empty list of topics to consume from
    AutoCommitInterval    int      // A commit Interval time in milliseconds
    ConsumerCount         int      // Number of concurrent consumer instances to consume from Kafka
    PollTimeout           int    // Kafka Poll timeout in milliseconds
    AutoOffsetReset       string // earliest or latest
    PartitionAssignment   string // empty (default) = librdkafka's eager range,roundrobin. kafka.CooperativeStickyAssignment opts in, see below
    MaxPollIntervalMS     int    // Kafka Failure detection interval in milliseconds
    ManualCommit          bool   // commit an offset only when the handler succeeds, see "Manual commit" above
    NackBackoffMS         int    // pause of a nacked partition in milliseconds. 0 = 1000. Only with ManualCommit

    // SASL authentication (e.g. for a cluster enforcing ACLs) - see "SASL/SCRAM
    // authentication" below
    SecurityProtocol string // kafka.SecurityProtocolSASLPlaintext (default) or kafka.SecurityProtocolSASLSSL
    SASLMechanism    string // kafka.SASLMechanismScramSHA512 (default) or kafka.SASLMechanismScramSHA256
    SASLUsername     string
    SASLPassword     string
    SSLCALocation    string // optional, path to a CA bundle; defaults to the system CA store

    // Rack-aware consumption - see "Rack-aware consumption" below
    ClientRack string // e.g. "us-east-1a"; empty disables rack awareness (default)
}
```
> For more info on what the config keys and values mean please check the below link ( not all config keys are included in Ziggurat, they might be added in the future )
https://github.com/confluentinc/librdkafka/blob/master/CONFIGURATION.md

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

### SASL/SCRAM authentication

If your Kafka cluster enforces ACLs, the consumer needs to authenticate before those
ACLs can apply to it at all. Set at least `SASLUsername` and `SASLPassword` to
authenticate via SASL - `SASLMechanismScramSHA256`/`SASLMechanismScramSHA512` are the
mechanisms this has been tested against (librdkafka implements SCRAM natively, so no
extra system dependency like cyrus-sasl is needed).

```go
cg := &kafka.ConsumerGroup{
    GroupConfig: kafka.ConsumerConfig{
        BootstrapServers: "broker1:9095,broker2:9095",
        GroupID:          "my-consumer-group",
        Topics:           []string{"my-topic"},
        SASLUsername:     os.Getenv("KAFKA_SASL_USERNAME"),
        // TODO: Securely load this value from an environment variable or secrets vault. Do not hardcode.
        SASLPassword:     os.Getenv("KAFKA_SASL_PASSWORD"),
        // SASLMechanism and SecurityProtocol are both optional here - see the
        // defaults called out below. Set them explicitly to override, e.g.:
        // SASLMechanism:    kafka.SASLMechanismScramSHA256,
        // SecurityProtocol: kafka.SecurityProtocolSASLSSL,
    },
}
```

> [!NOTE]
> Kafka ACLs are authorized by the broker against the authenticated principal - this
> package has no ACL logic of its own, and can't: granting or denying an operation is
> the broker's job, configured there (e.g. via `kafka-acls.sh`). What `SASLMechanism`
> etc. provide is the client-side authentication step that lets those broker-side ACLs
> apply to this consumer's principal in the first place.
>
> Defaults, both overridable by setting the field explicitly:
> - `SASLMechanism` defaults to `kafka.SASLMechanismScramSHA512` when `SASLUsername`
>   and/or `SASLPassword` are set but `SASLMechanism` is left empty.
> - `SecurityProtocol` defaults to `kafka.SecurityProtocolSASLPlaintext` (SASL without
>   TLS) whenever SASL is configured (i.e. any of `SASLMechanism`/`SASLUsername`/
>   `SASLPassword` are set) and `SecurityProtocol` is left empty. Set it to
>   `kafka.SecurityProtocolSASLSSL` explicitly if your cluster terminates TLS and you
>   want the connection encrypted too (set `SSLCALocation` as well if it uses a private
>   CA).
>
> Leaving `SecurityProtocol`, `SASLMechanism`, `SASLUsername`, and `SASLPassword` all
> unset is unchanged from before - no security properties are added to the Kafka
> client config.

`ConsumerGroup.Consume` validates these fields before doing anything else - before
starting any worker or attempting a connection - and returns an error immediately if
SASL looks misconfigured, rather than letting it surface later as an opaque
authentication failure from librdkafka. It rejects:
- Setting only one of `SASLUsername`/`SASLPassword` (or setting `SASLMechanism` with
  neither) - both are required once any SASL field is set.
- An `SASLMechanism` other than `kafka.SASLMechanismScramSHA256`/`ScramSHA512`.
- A `SecurityProtocol` other than `kafka.SecurityProtocolSASLPlaintext`/`SASLSSL` when
  SASL is configured (a `SecurityProtocol` set without any SASL fields at all, e.g. for
  plain TLS, is unaffected - this only applies once SASL is in the picture).

You can also call `kafka.ConsumerConfig{...}.Validate() error` directly to check
configuration at application startup, before ever calling `Consume`.

### Rack-aware consumption

Set `ClientRack` to the availability zone/rack the consumer process itself is running in
(e.g. the pod's node `topology.kubernetes.io/zone` label, or `AWS_AVAILABILITY_ZONE`) to
enable rack-aware consumption:

```go
cg := &kafka.ConsumerGroup{
    GroupConfig: kafka.ConsumerConfig{
        BootstrapServers: "broker1:9095,broker2:9095",
        GroupID:          "my-consumer-group",
        Topics:           []string{"my-topic"},
        ClientRack:       os.Getenv("AWS_AVAILABILITY_ZONE"),
    },
}
```

This sets librdkafka's `client.rack` property, which enables "follower fetching"
([KIP-392](https://cwiki.apache.org/confluence/display/KAFKA/KIP-392%3A+Allow+consumers+to+fetch+from+closest+replica)):
the broker can serve a consumer's fetch from a replica in the same rack instead of
always routing it to the partition leader, which can cut cross-zone network traffic/cost
and latency in a multi-AZ cluster.

> [!NOTE]
> This only has an effect if the brokers are also configured with a matching
> `broker.rack` - that's a broker-side setting this package has no control over. If the
> cluster's brokers don't set `broker.rack`, setting `ClientRack` here is harmless but
> does nothing. Leaving `ClientRack` empty (the default) is unchanged from before - no
> `client.rack` property is added to the Kafka client config.

#### Practical example on setting the `ConsumerCount` value
The `ConsumerCount` value is used to control the concurrency of your handler execution, a higher value does not mean better performance, for an optimum performance please set it to the number of partitions you are consuming from.
> If you are consuming from 12 partitions using 4 individual VMs / Pods then each VM / Pod should have a ConsumerCount of 3. This adds upto 4(VM/Pods) * 3(Consumers) = 12(Consumers)
> Please follow the above rule for optimising concurrency.
> Golang Goroutines are multiplexed across multiple OS threads, ConsumerCount doesn't imply they will run in parallel.

> [!NOTE]
> We don't support manual commits at the moment, as it can lead to unwanted bugs, if need be in the future we can expose it as a feature.
> We also use the `CONSUMER` protocol and not the `STREAMS` protocol as it is not supported by the client and also since we just deal with stateless events consumption, `CONSUMER` protocol is better suited for such workloads.

### Events emitted by the kafka.ConsumerGroup implementation
```go
ziggurat.Event{
    Metadata map[string]any  // map[string]any{"kafka-partition":1,"kafka-topic":"foo-log"}
    Value    []byte         `json:"value"` // byte slice 
    Key      []byte         `json:"key"`   // byte slice
    RoutingPath       string    `json:"routing_path"`  // <consumer_group_id>/<topic_name>/<parition_num> can be used in routing
    ProducerTimestamp time.Time `json:"producer_timestamp"`  // A normal time.Time struct
    ReceivedTimestamp time.Time `json:"received_timestamp"` // A normal time.Time struct
    EventType         string    `json:"event_type"`         // kafka
}
```

## How to use the ziggurat Event Router
First of all understand if you need a router, a router is required only if you have different handlers for different type of events, if your application
just consumes from one topic, and you just want to handle all events in the same way then a router is not required, you can just pass a `ziggurat.HandlerFunc` OR a type that implements the `ziggurat.Handler` interface directly. A router lets you handle different events in a different ways by defining regex rules.
```go
ctx := context.Background()
h := ziggurat.HandlerFunc(func (context.Context, *ziggurat.Event)  {
	// handle all events 
})
groupOne := kafka.ConsumerGroup{...}
if runErr := zig.Run(ctx, h, &groupOne); runErr != nil {
    logger.Error("error running consumers", runErr)
}
```

A router enables you to handle complex routing problems by defining handler functions for predefined regex paths.

### A practical example

I am consuming from the kafka topic `mobile-application-logs` which has 12 partitions. All the even partitions contain
logs for android devices and all the odd partitions contain logs for iOS devices. I want to execute different logic for
logs from different platforms.

The `ziggurat.Event` struct contains a field called `RoutingPath` this field is set by the `MessageConsumer`
implementation, the Kafka implementation uses the following format

```text
<consumer_group_id>/<topic_name>/<partition> 
ex: mobile_app_log_consumer/mobile-application-logs/1
```

```go
router := ziggurat.NewRouter()
// to execute logic for iOS logs I would use this
router.HandlerFunc("mobile_app_log_consumer/mobile-application-logs/(1|3|5|7|9|11)$", func (ctx, *ziggurat.Event) {....})
// to execute logic for Android logs I would use this
router.HandlerFunc("mobile_app_log_consumer/mobile-application-logs/(2|4|6|8|10|12)$", func (ctx, *ziggurat.Event) {....})
```

Based on how the routing path is set by the message consumer implementation, you can define your regex patterns.

## Retries using RabbitMQ
Ziggurat-Go includes rabbitmq as the backend for message retries. Message retries are useful when message processing from one message consumer fails and needs to be retried.

The `rabbitmq.AutoRetry(qc Queues, opts ...Opts)` function creates an instance of the `rabbitmq.ARetry` struct

> [!NOTE]
> By default, RabbitMQ publish does not use publisher confirms (https://www.rabbitmq.com/docs/confirms#publisher-confirms).
> Without confirms, a nil error from `ar.Publish`/`ar.Retry` only means the message was written to the TCP connection -
> it says nothing about whether the broker actually accepted and routed it. The message could be lost and will not be
> retried if there is an error in the network layer. For most use cases this should not matter.
>
> Pass `rabbitmq.WithPublisherConfirms(buffer)` to `rabbitmq.AutoRetry` to opt in to publisher confirms for every
> publish this `ARetry` makes (`Publish`, `Retry`/the delay-DLQ republish it triggers, and DLQ replay). With this on,
> the broker acknowledges (or negatively acknowledges) each message, and a broker-level nack now surfaces as a
> returned error. `buffer` caps how many confirms can be in flight at once across the publisher pool; pass `0` to use
> a default of 100. Using publisher confirms adds latency to every publish call (it now waits for the broker's
> acknowledgement) in exchange for that reliability guarantee - reliability over throughput, enable it if your use
> case needs the stronger guarantee.
>
> ```go
> ar := rabbitmq.AutoRetry(rabbitmq.Queues{...},
> 	rabbitmq.WithUsername("guest"),
> 	rabbitmq.WithPassword("guest"),
> 	rabbitmq.WithPublisherConfirms(0), // use the default buffer of 100
> )
> ```

### RabbitMQ Queue config
```go
type QueueConfig struct {
	QueueKey              string  // A queue key to be used for retries, any arbitrary string would do
	DelayExpirationInMS   string  // The time in milliseconds after which to reconsume the message for processing
	RetryCount            int     // The number of times to retry the message
	ConsumerPrefetchCount int     // The number of messages in batch to be consumed from RabbitMQ 
	ConsumerCount         int     // Number of concurrent consumer instances
}

type Queues []QueueConfig
```

### Code sample to retry a message
```go
ar := rabbitmq.AutoRetry(rabbitmq.Queues{
		{
			QueueKey:              "foo",
			DelayExpirationInMS:   "100",
			RetryCount:            4,
			ConsumerPrefetchCount: 300,
			ConsumerCount:         10,
		},
	},
		rabbitmq.WithUsername("guest"),
		rabbitmq.WithPassword("guest"))
hf := ziggurat.HandlerFunc(func(ctx context.Context, event *ziggurat.Event) {
		err := ar.Retry(ctx, event, "foo") 
		// Retry always pushes to the delay queue
		// OR FOR A MORE GRANULAR CONTROL USE
		err = ar.Publish(ctx,event,"foo",rabbitmq.QueueTypeDL,"200")
		// handle error
	})
// important pass the auto retry struct as a message consumer to ziggurat.Run
zig.Run(ctx, hf, ar)
```
The `rabbitmq.AutoRetry` struct implements the `ziggurat.MessageConsumer` interface which makes it a viable candidate for consumer orchestration! Passing this to `ziggurat.Run` will consume the messages from the retry queue and feed it to your handler for re-consumption.
### Events emitted by the `rabbitmq.AutoRetry`

```go
ziggurat.Event{
    Metadata map[string]any  // map[string]any{... source key values + "rabbitmqAutoRetryCount":3}
    Value    []byte         `json:"value"` // byte slice 
    Key      []byte         `json:"key"`   // byte slice
    RoutingPath       string    `json:"routing_path"`  // <consumer_group_id>/<topic_name>/<parition_num> same as source path
    ProducerTimestamp time.Time `json:"producer_timestamp"`  // A normal time.Time struct
    ReceivedTimestamp time.Time `json:"received_timestamp"` // A normal time.Time struct
    EventType         string    `json:"event_type"`         // source path
}
```
> [!NOTE]
> The `rabbitmq.AutoRetry` consumer does not modify the `*ziggurat.Event` struct in any way apart from storing the rabbitmq metadata, the reason being that the RabbitMQ consumer is not the origin / source of the event, it is just a re-consumption of the original message.
> Message Consumer implementations should keep this in mind before modifying the event struct.

### How do I know if my message has been retried ?
```go
router.HandlerFunc("foo.id/*", func(ctx context.Context, event *ziggurat.Event) {
		if rabbitmq.RetryCountFor(event) > 0 {
			fmt.Println("message has been retried")
		} else {
			fmt.Println("new message")
		}
	})
```
The `rabbitmq.RetryCountFor` function infers the RabbitMQ metadata and provides an integer value which gives the retry count

### How does a queue key work?

#### A practical example

Suppose your queue key is called `foo_retries`. The RabbitMQ retry module will automatically create 3 queues namely 
- `foo_retries_instant_queue`
- `foo_retries_delay_queue`
- `foo_retries_dlq`
- It will also create an exchange by the name `foo_retries_exchange`. 
- This exchange is internally used to send messages to the right queue.

> [!NOTE]
> Consumption only happens from the instant queue. The delay queue is where the retried message is sent and once the retries are exhausted they are sent to the dlq.

> [!CAUTION]
> Using a Prefetch of 1 is not beneficial for consumption and can fill up the RabbitMQ queues, use a higher value from 10 to 300.

## I have a lot of messages in my dead letter queue, how do I replay them
The RabbitMQ package provides HTTP handlers which clear the messages on the RabbitMQ queues. These handlers can be used with any HTTP server.

Example usage:
```go
router := http.NewServeMux()
ar := rabbitmq.AutoRetry()
router.Handle("POST /ds_replay", ar.DSReplayHandler(context.Background()))
router.Handle("POST /ds_view", ar.DSViewHandler(context.Background()))
http.ListenAndServe("localhost:8080", router)
```
Just invoke the API with the following query params
| Param   | Example   | Description                                                  |
| ------- | --------- | -----------------------------------------------------------  |
| count\* | 100       | integer value                                                |
| queue\* | foo_retry | the `queue_key` **only** as specified in you rabbitmq config   |

> [!NOTE]
> \* indicates a required param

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
