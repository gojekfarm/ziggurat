# Changelog

All notable changes to this project will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.0.0/), and this project adheres
to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

# Changed

- **Cooperative-sticky is no longer the default assignor.** `ConsumerConfig.PartitionAssignment` left empty now leaves
  `partition.assignment.strategy` unset, so librdkafka's eager `range,roundrobin` applies (as before v2.0.26). Opt in
  with `PartitionAssignment: kafka.CooperativeStickyAssignment`. `DefaultPartitionAssignmentStrategy` is removed.
  The rebalance callback still supports both protocols.

# Added

- **Manual commit (opt-in).** `kafka.ConsumerConfig.ManualCommit` stores an offset only when the handler succeeds. There is no
  new handler function: a `Router.HandlerFuncErr` / `ziggurat.HandlerFuncErr` handler that returns an error now holds the partition when
  `ManualCommit` is on. The consumer rewinds that partition to the message, pauses it for `ConsumerConfig.NackBackoffMS`
  (default 1000) and delivers the message again. Other partitions keep running and nothing crashes.
  - Default is unchanged: with `ManualCommit` off the offset is stored after every handler call, and `HandlerFunc` routes are
    not affected at all.
  - With a `PanicHandler` set, it sees the error first. Returning skips the message (offset committed). Calling `panic(r)`
    (for example `RecoverIf` with no match) holds the partition instead of crashing.
  - A consumer that cannot hold a message (RabbitMQ) takes the panic path as before.
  - A held partition makes no progress until the message succeeds. Pair it with `rabbitmq.AutoRetry`, or skip permanent
    errors with a `PanicHandler`. See the README for five worked cases and the trade-offs.
  - New metric `ziggurat_go_kafka_nacks_total{group,topic,partition}`.
  - If the rewind fails, the worker stops with an error and the restart redelivers from the last committed offset.
- **Error-returning handlers.** `ziggurat.HandlerFuncErr(fn)` and `Router.HandlerFuncErr` accept
  `func(ctx, *Event) error`. A non-nil error panics with `*HandlerError` (no retry). Without a `PanicHandler` the process
  crashes and the message is redelivered. `Handler` itself is unchanged. With `ManualCommit` the error holds the partition
  instead, see below.
- **Opt-in panic handling.** Default is unchanged: a panic in a handler crashes the process.
  - `Ziggurat.PanicHandler` (`func(r any, ev *Event)`) covers the whole handler for every consumer (Kafka, RabbitMQ).
    Returning normally skips the event (offset stored / acked); calling `panic(r)` again re-raises.
  - `ziggurat.Recover(ph)` is a `Middleware`, so one route or one chain can be covered alone.
  - Built-ins: `LogAndSkipPanics(logger)` (all panics) and `RecoverIf(match, next)` (only panics you choose,
    re-panic on the rest).
  - Not covered: start up panics and Go fatal runtime errors.
- **Kafka metrics** (all `ziggurat_go_kafka_*`, registered by `prometheus.Register()`):
  - `rebalance_total{group,protocol,event}` and `rebalance_pause_seconds{group,protocol}`: how long a partition
    was unowned between being revoked and re-assigned on the same member.
  - `revoke_commit_errors_total{group,kind}` (`error` / `no_offset`).
  - `errors_total{group,code,fatal}`: errors from the poll loop, by librdkafka error code.
  - `worker_exits_total{group,reason}` and `workers_running{group}`.
  - `consumer_lag{group,topic,partition}`: fed by librdkafka statistics. New `ConsumerConfig.StatisticsIntervalMS`
    (default 15000; negative disables statistics and the gauge). Series of partitions a member no longer owns are removed.
- **RabbitMQ metrics**: `ziggurat_go_retry_publish_errors_total{queue,reason}` (`nack` / `marshal` / `publish`),
  `ziggurat_go_retry_publish_duration_seconds{queue,result}` (includes the confirm wait when publisher confirms are on)
  and `ziggurat_go_retry_publisher_pool_in_use`.
- **Handler metrics**: `topic` and `group` labels; `prometheus.HandlerMetrics(WithoutPartitionInRoute())` drops the
  partition from the `route` label to cut cardinality; `prometheus.SetHandlerDurationBuckets`; the duration histogram
  carries a `trace_id` exemplar for sampled traces (`/metrics` now serves OpenMetrics when the scraper asks for it);
  `prometheus.SetAppVersion` exports `ziggurat_go_app_info{version}`.
- **Tracing**: `otelemetry.Setup` takes options: `WithSampleRatio`, `WithSampler`, `WithTLSConfig`,
  `WithServiceVersion`, `WithEnvironment`, `WithResourceAttributes`, `WithBatchOptions`. Resources now include
  `host.name` and anything in `OTEL_RESOURCE_ATTRIBUTES`. Retry/DLQ publishes get their own PRODUCER span
  (`<queue> publish`, `ziggurat.retry.outcome`, `ziggurat.retry.count`). A DLQ replay starts a new trace linked to
  the original (`ziggurat-replay` header) instead of extending it.
- `event.Logger` adds `trace_id` / `span_id` when a span is active.
- `ziggurat.ErrShutdownTimeout`; the shutdown timeout is now logged at Warn with its settings.
- `ziggurat.MetadataKeyKafkaTopic`, `MetadataKeyKafkaPartition`, `MetadataKeyRabbitMQQueue`.

# Changed

- **Tracing sampling default is now `ParentBased(TraceIDRatioBased(0.1))`** (was `AlwaysSample`). Pass
  `otelemetry.WithSampler(sdktrace.AlwaysSample())` to keep the old behaviour. Tracing is still off unless enabled.
- **Span names are now `<topic> process` / `<queue> process`** (were the full routing path, which includes the
  partition). Spans are kind CONSUMER, carry `messaging.destination.name`, `messaging.kafka.consumer.group` and
  `messaging.kafka.destination.partition`, and set `error.type=panic` on a panic. The old `messaging.destination`
  attribute is kept for now.
- Events delivered by `mw/rabbitmq` have `Metadata["rabbitmq-queue"]` set, so a retried Kafka event is reported
  as `messaging.system=rabbitmq` while `Event.EventType` still names where it came from.
- `ziggurat_go_retry_published_total` and `..._dlq_published_total` now count only publishes that succeeded.
  Failures are in `publish_errors_total`.
- The rebalance pause is tracked per partition and a revoke older than 5 minutes is dropped, so a partition that
  returns to the same member much later is no longer reported as a long pause. The `pause_duration_ms` log field is
  the longest pause among the regained partitions; logs also carry `group`, `protocol` and `regained_count`.
- **librdkafka `debug` is no longer set by default** (was `consumer`). Set `ConsumerConfig.DebugLevel` to get it back.
- Default handler duration buckets are now 5ms to ~41s (were 5ms to 10s).
- `prometheus.Register()` can be called more than once. `StartMonitoringServer` still listens on `localhost:9090`
  unless `WithAddr` is given, so a scraper outside the pod needs `WithAddr(":9090")`.
- `go.opentelemetry.io` / `google.golang.org/grpc` are direct dependencies of the root module.

## [v2.0.26] 2026-11-03

# Added

- **Incremental Cooperative Rebalancing for Kafka**: `kafka.ConsumerConfig` gained `PartitionAssignment`, 
  defaulting to `cooperative-sticky` (replacing `librdkafka`'s eager `range,roundrobin` default; **no longer the
  default, see Unreleased**). This enables Kafka's incremental cooperative rebalance protocol, ensuring unaffected partitions continue message consumption 
  uninterrupted during rolling updates, canaries, and scaling events.
  - **Structured rebalance pause logging**: The rebalance callback now logs `partitions_assigned` and 
    `partitions_revoked` events with sub-millisecond precision (`timestamp_ns`, `timestamp`, `member_id`, 
    assigned/revoked partitions). When regaining partitions, it records `pause_duration_ms`/`pause_duration_ns` 
    to directly measure stop-the-world pause latency at the source instead of relying on coarse CLI polling.
- **Synchronous Rebalance Callback & Offset Commit**: Registered a dedicated `rebalanceCb` in `SubscribeTopics`. 
  On `kafka.RevokedPartitions`, pending in-memory stored offsets are flushed and committed synchronously before 
  partitions are unassigned, eliminating the duplicate processing window inherent in asynchronous commit timers 
  during pod lifecycle transitions.
- Rack-aware consumption for Kafka: `kafka.ConsumerConfig` gained `ClientRack`, which
  sets librdkafka's `client.rack` property. Combined with a matching `broker.rack` on
  the brokers (not something this package controls), this enables KIP-392 follower
  fetching, letting the broker serve a consumer's fetch from a same-rack replica instead
  of always the partition leader - reduces cross-zone traffic/cost and latency in
  multi-AZ clusters. Off by default (`ClientRack` empty) - zero config-map difference
  for existing callers. Not applicable to `mw/rabbitmq` - RabbitMQ has no partition
  replica/follower-fetch concept for this to map to.
- New `mw/otelemetry` package: OpenTelemetry-based distributed tracing middleware
  (`TraceHandler`), following the same `ziggurat.Use`-compatible shape as
  `mw/prometheus`/`mw/event`. It extracts/starts a span as a child of any trace context
  found in a message's headers; a panic is recorded on the span as an error and then
  re-panicked, same never-swallow contract as the metrics middleware.
  - `otelemetry.Setup(ctx, serviceName, otlpEndpoint string, enabled bool)` wires a
    `TracerProvider` exporting via OTLP/gRPC (sampling: `AlwaysSample` - revisit if
    Kafka throughput makes this too expensive). Tracing is opt-in and off by default:
    when `enabled` is `false`, `Setup` does no OTLP dial and registers nothing,
    returning a no-op shutdown - safe to call unconditionally from `main`, gated purely
    by the `enabled` flag (e.g. sourced from a `TRACING_ENABLED` env var, so an unset
    var disables it by default).
  - Nothing in this package runs unless the application explicitly imports it and adds
    `TraceHandler` to its own `ziggurat.Use(...)` chain.
  - `go.opentelemetry.io/otel` (and its SDK/OTLP-exporter submodules) added as a direct
    dependency of the root module.
  - `docker-compose-tracing.yml` + `otel-collector-config.yml`: a local OTel Collector +
    Jaeger stack for development (`docker compose -f docker-compose-tracing.yml up`,
    traces visible at `http://localhost:16686`), mirroring the existing
    `docker-compose-metrics.yml`.
- RabbitMQ publisher confirms: new `rabbitmq.WithPublisherConfirms(buffer uint)` option
  on `AutoRetry`, applied uniformly to every publisher an `ARetry` creates (`Publish`,
  `Retry` and the delay/DLQ republish it triggers, and DLQ replay). With this enabled, a
  broker-level nack surfaces as a returned error instead of being indistinguishable from
  a successful hand-off to the TCP connection. `buffer` caps in-flight confirms across
  the publisher pool; `0` defaults to 100. Off by default - no behavior change for
  existing callers unless they opt in. The README's old `[!WARNING]` about missing
  publisher confirms is replaced with a `[!NOTE]` documenting this.
- Kafka SASL/SCRAM authentication: `kafka.ConsumerConfig` gained `SecurityProtocol`,
  `SASLMechanism`, `SASLUsername`, `SASLPassword`, and `SSLCALocation` fields (plus
  `kafka.SecurityProtocolSASLPlaintext`/`SecurityProtocolSASLSSL` and
  `kafka.SASLMechanismScramSHA256`/`SASLMechanismScramSHA512` constants), letting a
  `kafka.ConsumerGroup` authenticate via SASL/SCRAM so that broker-side ACLs configured
  for that principal actually apply. This package has no ACL logic of its own - ACLs
  are authorized by the broker; this only handles client-side authentication.
  - Defaults, both overridable: `SASLMechanism` defaults to `SASLMechanismScramSHA512`
    when `SASLUsername`/`SASLPassword` are set but `SASLMechanism` is left empty;
    `SecurityProtocol` defaults to `SecurityProtocolSASLPlaintext` whenever SASL is
    configured and left empty.
  - `kafka.ConsumerConfig.Validate() error`: validates these fields before
    `ConsumerGroup.Consume` starts any worker or attempts a connection, rejecting an
    incomplete SASL config (only one of `SASLUsername`/`SASLPassword` set, or
    `SASLMechanism` set with neither credential), an unsupported `SASLMechanism`, or a
    `SecurityProtocol` incompatible with SASL once SASL is configured. Exported so
    callers can also validate configuration at startup, ahead of calling `Consume`.
  - No behavior change for existing callers that don't set any of these fields.
- `mw/prometheus`: new `ziggurat_go_retry_published_total{queue}`,
  `ziggurat_go_retry_dlq_published_total{queue}`, and
  `ziggurat_go_retry_replay_total{queue,result}` counters, wired into `mw/rabbitmq`'s
  retry/DLQ publish and DLQ-replay paths (previously uninstrumented).

### Changed

- `mw/prometheus` handler metrics now carry an `outcome` label (`success`/`panic` -
  `ziggurat.Handler.Handle` has no error return, so "error" isn't an outcome this
  middleware can observe). A panic is recorded (outcome=panic) and then re-panicked,
  per the decision to revert blanket panic recovery.
  This affects any existing caller of `mw/prometheus.PublishHandlerMetrics` - the
  metric gains a new label dimension with no way to opt out.
- `kafka` and `mw/rabbitmq` consumers now capture native transport message headers
  (Kafka record headers, AMQP headers) into `Event.Metadata[ziggurat.MetadataKeyHeaders]`
  (`map[string]string`) - previously read by nothing. This is unconditional: for
  RabbitMQ consumers specifically, a message that previously arrived with a `nil`
  `Metadata` can now arrive with a non-nil map, if the producer set native AMQP headers
  - worth checking any code that does `Metadata == nil`/`len(Metadata) == 0`.
- `mw/rabbitmq`'s retry/DLQ republish paths (`ARetry.Publish`, and the delay/DLQ
  republish `Retry` triggers) now inject the active span's trace context into the
  outgoing message's headers alongside the existing `retry-origin` header, so a
  republished message continues the same trace as its original consume. This runs
  unconditionally on every retry/DLQ publish, but is a true no-op when the application
  never set up `mw/otelemetry` (OTel's default no-op propagator adds nothing).
  `mw/rabbitmq` now has a direct import dependency on `mw/otelemetry`.
- The new retry/DLQ/replay prometheus counters above increment unconditionally whenever
  `AutoRetry` publishes/replays, regardless of whether the application calls
  `prometheus.Register()` - harmless no-op if it doesn't, since an unregistered counter
  is never scraped.
- **Minimum Go version is now 1.26** (`go 1.26.0` in `go.mod`, was `go 1.22`), first released in v2.1.0. It is
  required by `go.opentelemetry.io/otel` and recent `golang.org/x/net` / `x/sys`. Applications pinned to v2.0.24 or
  older are not affected until they upgrade; building with an older toolchain fails with
  `requires go >= 1.26.0`.

## [v2.0.24] 2026-10-01

# Fixed

- Fixed a race in `Ziggurat.Run` where two goroutines (context-cancellation/shutdown-timeout
  handling and consumer completion) could both close or send on the same `errChan`/timeout
  channels, causing a `panic: send on closed channel` or `panic: close of closed channel`
  during shutdown
- Fixed an error-swallowing bug in `kafka.ConsumerGroup.Consume`'s worker-error aggregation,
  where a buggy `switch` matched almost any real Kafka error via unintended OR-logic and
  silently treated it as a clean shutdown instead of surfacing it
- Fixed `kafka.ConsumerGroup` creating a single Kafka consumer client shared across all
  `ConsumerCount` worker goroutines; each worker now gets its own independent consumer
  instance. The shared client meant concurrent, unsynchronized `Poll`/`Commit`/
  `StoreOffsets`/`Close` calls on a single non-thread-safe librdkafka handle — observed
  under test to cause a native `SIGSEGV` inside cgo, not just a Go-level data race

# Added

- Unit tests: `TestConsumerGroup_EachWorkerGetsOwnConsumerInstance`,
  `TestRun_DoubleCloseRace`, and a tightened `TestConsumerGroup_FatalErrorIsNotSwallowed`
  regression test

## [v2.0.21] 2024-03-25

- Manually commit uncommitted offsets before closing the Kafka Consumer

## [v2.0.18] 2024-03-25

# Removed

- StatsD client
- kafka.Streams

# Changes

- Internal interface changes for reliablity
- Improved test cases
- Smaller API surface area

# Breaking changes

- Streams struct is replaced by kafka.MessageConsumer
- Streams interface is replaced by MessageConsumer interface
- StatsD package has been removed
- Go 1.22 is the min version required
- ziggurat.RunAll has been removed
- ziggurat.StartFunc and StopFunc have been removed
- ziggurat.Event struct has been cleaned up
- ziggurat.Handler does not return an error anymore

## [v1.7.4] 2023-11-01

# Changes

- Upgrades Confluent Kafka client to `v2.2.0`
- Fixes RabbitMQ connection URL bug

## [1.7.1] 2022-08-05

# Changes

- Update Update github.com/confluentinc/confluent-kafka-go
  to [v1.9.2](https://github.com/confluentinc/confluent-kafka-go/releases/tag/v1.9.2)

## [1.7.0] 2022-07-12

# Changes

- Update github.com/confluentinc/confluent-kafka-go
  to [v1.9.1](https://github.com/confluentinc/confluent-kafka-go/releases/tag/v1.9.1)
- Built-in support for Mac OSX M1 / arm64.

## [1.6.5] 2022-05-11

# Changes

- Fixes goroutine publisher loop in statsd

## [1.6.3] 2022-05-10

# Changes

- Fixes goroutine leak in statsd publisher

## [1.6.2] 2022-05-10

# Changes

- Uses RabbitMQ publisher pooling for publish operations. This significantly improves the publish throughput

## [1.6.1] 2022-02-17

# Added

- The function `rabbitmq.GetRetryCount` is now exposed and can be used to get the retry count without having to do
  manual assertions

## [1.6.0] 2022-02-13

# Changes

- changes internal retry structure for RabbitMQ

# Breaking Changes

- The RabbitMQ `QueueConfig` now uses `QueueKey` instead of `QueueName`

## [1.5.1] 2022-01-28

# Added

- consumer config now takes in a new option called `PartititionAssignment` which is used to configure how kafka
  partitions are assigned to a consumer

## [1.5.0] 2022-01-07

# Changes

- Kafka consumer default `PollTimeout` is `100 ms`
- `ConsumerGroupID` is renamed to `GroupID` and `OriginTopics` is renamed to `Topics` to keep it consistent with kafka
  terminology
- The run loop for kafka consumer polling has been restructured.

# Removed

- The server package only exposes a Run method which orchestrates an HTTP Server rather than providing a full web server
  implementation
- `httprouter` dependency has been removed

## [1.4.5] 2021-12-16

# Changes

- Exposes the ARetry struct from RabbitMQ

## [1.4.4] 2021-12-16

# Added

- RabbitMQ MW adds a header `retry-origin:ziggurat-go` to identify the message retry source
- Adds a `WithHandler` option function inside the server package to pass in custom handlers
- Adds a deprecation comment for `ConfigureHandler` and `ConfigureHTTPEndpoints` as this is implementation specific
- Internal code refactoring
- Exposes a close method on the statsd client to prevent early closes due to context cancellation
- StatsD Run method takes in an Option to configure the goroutine publish interval. a negative value will not publish
  goroutines

## [1.4.3] 2021-10-20

# Changes

- fixes go-routine leak in the Dead set replay handler

## [1.4.2] 2021-10-19

# Breaking changes

- kafka messages now use the route group to route messages, `<route_group>/<topic>/<partition>`. Usage
  of `<bootstrap_server>/<consumer_group>/<topic>/<partition>` is deprecated as this makes the path very long and routes
  become difficult to configure.

## [1.4.1] 2021-09-09

# Breaking changes

- `Compose` methods are removed from the router API(s)

# Changes

- uses `go v1.17`
- various bug fixes and panic fixes
- more descriptive errors
- RabbitMQ's consumers do not use go-routine based workers anymore
- uses go embed to embed templates to render
- RabbitMQ WorkerCount is removed from QueueConfig
- Uses sync.Once to initialize publishers in the Wrap method

# Added

- integration tests for kafka streams and RabbitMQ
- `ziggurat.Use` API to compose middleware
- all packages use the `logger.Noop` as the default implementation for logging
- `rabbitmq.WithConnectionTimeout` to specify a timeout for queue creation
- Parallelize RabbitMQ consumption using the `ConsumerCount`

## [1.3.5] 2021-08-27

- adds a rabbitmq dead set replay handler
- fixes RabbitMQ panic

## [1.3.2] 2021-08-25

# Added

- RabbitMQ middleware for auto retrying messages
- A human friendly logger

# Changes

- Event now includes a metadata map of type `map[string]interface{}`
- kafka key values are copied to a new slice before passing it on
- statsD middleware no longer sends the `route` label
- loggers use the `logger.DiscardLogger` as the default logger

## [1.2.2] 2021-07-06

# Changes

- Adds headers to maintain backwards compatibility

## [1.2.0] 2021-07-05

# Added

- Regex based kafka router

# Changes

- Moves PipeHandlers to util pkg

## [1.1.2] 2021-06-01

# Added

- Makes Prometheus server port configurable

## [1.1.1] 2021-05-31

# Changes

- Fixes Prometheus server port

# Added

- An error for streams clean shutdown

## [1.0.9] 2021-05-19

# Changes

- fixes parent context propagation in the `ziggurat.RunAll` method

## [1.0.9] 2021-05-14

# Changes

- retract v1.0.8 due to tagging in pipelines

## [1.0.8] 2021-05-03

# Changes

- fixes statsD middleware handler metrics publish unit

## [1.0.6] 2021-05-02

# Added

- statsD middleware now publishes a generic event delay

## [1.0.5] 2021-05-02

# Changes

- statsD middleware only publishes kafka lag and not all events lag
- fixes handler execution calculation in the statsD middleware

## [1.0.4] 2021-04-24

# Changes

- Handler signature now uses the `*Event` as the second arg
- Includes a `RunAll` method to run multiple streams
- The Run methods returns an error and blocks, leaving concurrency to the caller
- Kafka polling uses the `Poll` method instead of the  `readMessage` method

# Added

- statsD middleware
- Prometheus middleware
- logging middleware

## [1.0.0-alpha.16] 2021-02-23

# Added

- an error for processing failed

## [1.0.0-alpha.15] 2021-02-19

# Changes

- streams kafka logs using channels
- removes rabbitmq middleware
- removes statsd middleware
- handler interface is expected to return an error
- changes the handler signature
- moves http-server to a new package
- renames the command from `zig` to `ziggurat`

# Added

- interface for structured logging
- streamer interface
- event interface

## [0.9.0] 2020-12-01

# Added

- consumers process messages concurrently
- Smaller app API
- Middleware composition

## Changes

- Refines interface methods
- fixes tests

## [0.8.0] 2020-11-18

## Added

- support for rabbitmq clusters
- a safer amqp implementation which eliminates the race conditions while re-connecting
- improves test coverage

## Changes

- reorganised packages
- provides a message decode hook on MessageEvent

## [0.7.1] 2020-11-07

## Changes

- fixes templates

## [0.7.0] 2020-11-07

## Added

- updates the `kakfa-client` lib

## Changes

- uses `http.Handler` to configure http-routes
- updates main template
- defines an interface for App

## [0.6.1] 2020-11-06 UNRELEASED

## Changes

- fixes template not found bug
- uses raw strings instead of tempalte files

## [v0.6.0] 20202-11-06

## Added

- adds a sandbox to test out metric publishing,kafka production and retry flow

## Changes

- fixes CLI bugs

## [v0.5.2] 2020-11-04

## Changes

- updates ziggurat version in the CLI

## [v0.5.1] 2020-11-04

## Changes

- fixes bug in CLI where `<-` was being escaped

## [v0.5.0] 2020-11-04

## Added

- adds new make tasks
- CLI now generates new compose files for sandbox-ing

### Changes

- renames the `MessageRetrier` interface to `MessageRetry`
- exports `handlerFn` in the `topicEntity` struct
- removes `rabbitmq.go`
- uses a thread-safe rabbitmq implementation
- runs app in async mode

## [v0.4.4] 2020-10-28

### Changes

- fixes CLI related issues

## [v0.4.0] 2020-10-27

### Added

- Adds a zig CLI to scaffold apps

## [v0.3.2] 2020-10-25

### Changes

- fixes httpserver not starting up

## [v0.3.1] 2020-10-25

### Changes

- fixes httpserver bug which caused configured routes to be lost

## [v0.3.0] 2020-10-25

### Added

- Adds a new middleware to publish message metrics
- Adds thread safety to `MessageAttributes` in `MessageEvent`
- Adds a metric to measure the `handlerFunc` exec time
- Adds a make task to start the app
- Adds a make task to start-up the metrics containers
- Adds a make task to produce messages to kafka

### Changes

- halts the app if retries are disabled, and a message is retried
- changes the `--zigurat-config` to `-config`
- `app.Run` accepts a `zig.RunOptions` type
- fixes race conditions when starting-up the app
- uses constructors functions to initialize components

## [v0.2.0] 2020-10-20

### Added

- Sends `app_name` as a tag in StatsD

### Changes

- `RabbitRetrier` uses app context to exit the replay delivery loop
- App components are not mutable
- Disables Kafka broker logs

## [v0.1.6] - 2020-10-19

### Added

- Add tests for app
- Add tests for middleware

### Changes

- Passes all middleware args by value
- Fixes race condition in pipe handlers
- Makes stop function a part of the `app.Run` method

## [v0.1.5] - 2020-10-16

### Added

- Add tests for util

### Changes

- Fixes middleware execution order
- Fixes log formatting
- Disables colored output for logs

## [v0.1.4] - 2020-10-15

### Added

- Adds function to DefaultHTTPServer to attach routes
- Adds ping endpoint to DefaultHTTPServer

## [v0.1.3] - 2020-10-14

### Changes

- Retrier interface Start method returns a channel to wait on
- Rabbit Retrier's consumer polling is moved into Start method

## [v0.1.1] - 2020-10-12

### Changes

- Fixes go mod module path

## [v0.1.0] - 2020-10-12

Initial release of Ziggurat-golang

### Added

- Kafka consumer group support
- Middleware support
- Message retries using RabbitMQ
- At least once delivery semantics
- Override config using ENV variables
- Adds HTTP server for replaying dead set messages
- Default middleware to deserialize protobuf messages and JSON messages
- Publish StatsD style counters
