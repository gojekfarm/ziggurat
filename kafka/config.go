package kafka

import (
	"fmt"

	"github.com/confluentinc/confluent-kafka-go/v2/kafka"
)

// Kafka security.protocol values relevant to SASL authentication. Set
// ConsumerConfig.SecurityProtocol to one of these explicitly, or leave it empty and
// set SASLMechanism (or just SASLUsername/SASLPassword) alone - toConfigMap then
// defaults to SecurityProtocolSASLPlaintext (see below).
//
// SASL_PLAINTEXT sends the SASL handshake (and therefore the SCRAM credentials, salted
// rather than in cleartext, but still over an unencrypted channel) without TLS. If your
// cluster terminates TLS and you want the connection itself encrypted too, set
// SecurityProtocol to SecurityProtocolSASLSSL explicitly (and set SSLCALocation if
// needed) - it is not the default here.
const (
	SecurityProtocolSASLPlaintext = "SASL_PLAINTEXT"
	SecurityProtocolSASLSSL       = "SASL_SSL"
)

// DefaultSASLMechanism is used by toConfigMap when SASLUsername/SASLPassword are set
// but SASLMechanism is left empty.
const DefaultSASLMechanism = SASLMechanismScramSHA512

// CooperativeStickyAssignment is the value to set ConsumerConfig.PartitionAssignment
// to for opting in to incremental cooperative rebalancing. It is NOT the default:
// when PartitionAssignment is empty, partition.assignment.strategy is left unset and
// librdkafka's own default (eager "range,roundrobin") applies.
//
// "cooperative-sticky" (COOPERATIVE_STICKY in the Kafka protocol) avoids
// stop-the-world rebalances: only partitions that actually move are revoked, the
// rest keep being consumed.
//
// Rolling-upgrade note: a consumer group can only use cooperative rebalancing once
// ALL members have switched to a cooperative assignor. Switching an existing group
// causes one transitional eager rebalance (all partitions revoked), then cooperative
// mode applies to later rebalances.
const CooperativeStickyAssignment = "cooperative-sticky"

// DefaultNackBackoffMS is the pause of a nacked partition when ConsumerConfig.NackBackoffMS is 0.
const DefaultNackBackoffMS = 1000

// SASL mechanisms this package has been exercised against. librdkafka (the C library
// confluent-kafka-go binds to) implements SCRAM natively, so no extra system
// dependency (e.g. cyrus-sasl, needed for GSSAPI/Kerberos) is required to use these.
const (
	SASLMechanismScramSHA256 = "SCRAM-SHA-256"
	SASLMechanismScramSHA512 = "SCRAM-SHA-512"
)

type ConsumerConfig struct {
	BootstrapServers string
	// DebugLevel sets librdkafka's "debug" contexts (e.g. "consumer,cgrp"). Empty (the
	// default) leaves debug logging off; earlier versions defaulted to "consumer".
	DebugLevel string
	// StatisticsIntervalMS is how often (ms) librdkafka emits statistics, which feed the
	// ziggurat_go_kafka_consumer_lag gauge. 0 uses DefaultStatisticsIntervalMS (15s) and a
	// negative value disables statistics and therefore the lag gauge.
	StatisticsIntervalMS int
	GroupID              string
	Topics               []string
	AutoCommitInterval   int
	ConsumerCount        int
	PollTimeout          int
	AutoOffsetReset      string
	// PartitionAssignment sets partition.assignment.strategy. Empty (default) keeps
	// librdkafka's eager "range,roundrobin". Set to CooperativeStickyAssignment to opt in
	// to incremental cooperative rebalancing.
	PartitionAssignment   string
	MaxPollIntervalMS     int
	AllowAutoCreateTopics bool

	// ManualCommit makes the offset of a message commit only when its handler succeeds.
	// A handler built with Router.HandlerFuncErr / ziggurat.HandlerFuncErr fails a message by
	// returning an error (a PanicHandler that absorbs the error skips it instead, see
	// HandlerFuncErr). The partition is then rewound to that message and paused for NackBackoffMS, and the message is
	// delivered again. Other partitions are not affected. Default false: the offset is
	// stored after every handler call, whatever the handler did.
	//
	// The partition makes no progress until the message succeeds, so a message that
	// never succeeds blocks its partition. Pair it with a bounded retry (RabbitMQ
	// AutoRetry) so a nack is rare. Offsets are still flushed by the auto-commit timer,
	// not one commit call per message.
	ManualCommit bool
	// NackBackoffMS is how long a nacked partition is paused before the message is
	// delivered again. 0 uses DefaultNackBackoffMS. Used only with ManualCommit.
	NackBackoffMS int

	// SecurityProtocol, SASLMechanism, SASLUsername, SASLPassword, and SSLCALocation
	// configure SASL authentication (SCRAM-SHA-256/512) against a Kafka cluster that
	// enforces ACLs.
	//
	// Kafka ACLs are a broker-side concept: the broker authorizes operations against
	// the *authenticated principal* derived from the SASL handshake. This package has
	// no ACL logic of its own and can't - authorizing or denying an operation is the
	// broker's job. What this config does is let a ziggurat-go consumer authenticate
	// via SASL/SCRAM in the first place, so that whatever ACLs the cluster operator
	// has already configured for that principal actually apply to it, instead of the
	// client failing to connect at all (or connecting anonymously/unauthenticated,
	// if the broker allows that) and never reaching the ACL check.
	//
	// Leaving SASLMechanism empty while setting SASLUsername/SASLPassword defaults the
	// mechanism to DefaultSASLMechanism (SCRAM-SHA-512); leaving SecurityProtocol empty
	// defaults it to SecurityProtocolSASLPlaintext. Set either explicitly to override.
	//
	// SASLUsername/SASLPassword are credentials, not something to hardcode: read them
	// from an environment variable or your secrets manager of choice at startup, e.g.
	// os.Getenv("KAFKA_SASL_PASSWORD"). See the README for a full usage example.
	SecurityProtocol string
	SASLMechanism    string
	SASLUsername     string
	SASLPassword     string
	// SSLCALocation is the path to a CA certificate bundle used to verify the
	// broker's TLS certificate when SecurityProtocol is SecurityProtocolSASLSSL.
	// Leave empty to use librdkafka/OpenSSL's system default CA bundle, which is
	// correct for brokers with a certificate from a public CA; set it explicitly for
	// a private/internal CA.
	SSLCALocation string

	// ClientRack enables rack-aware consumption by setting librdkafka's
	// "client.rack" property. It should match the availability zone/rack the
	// consumer process is running in (e.g. "us-east-1a" or the value of the
	// Kubernetes topology.kubernetes.io/zone label on the node).
	//
	// Rack awareness lets the broker-side "follower fetching" feature
	// (KIP-392) prefer serving a fetch from a replica in the same rack as the
	// consumer, instead of always routing it to the partition leader. This can
	// reduce cross-zone network traffic/cost and latency, but only takes
	// effect when the brokers themselves are also configured with a matching
	// broker.rack. If the cluster's brokers have no broker.rack configured,
	// setting ClientRack here is harmless but has no effect.
	//
	// Leave empty to disable rack-aware consumption (the default - fetches
	// always go to the partition leader).
	ClientRack string
}

// saslConfigured reports whether SASL is considered "configured" on c - true if any of
// SASLMechanism/SASLUsername/SASLPassword is set, not just SASLMechanism, so that a
// caller who sets only SASLUsername/SASLPassword still gets SASL wired up (with
// DefaultSASLMechanism) rather than silently getting no SASL config at all. Shared by
// toConfigMap and Validate so the two can never disagree about what "SASL is on" means.
func (c ConsumerConfig) saslConfigured() bool {
	return c.SASLMechanism != "" || c.SASLUsername != "" || c.SASLPassword != ""
}

// Validate reports whether c's SASL-related fields are internally consistent, without
// requiring a broker connection. It is called automatically by ConsumerGroup.Consume
// before any worker is started or any connection is attempted, so a bad SASL config
// fails fast with a clear, local error instead of surfacing later as a cryptic
// authentication failure from librdkafka. Callers may also call it directly - e.g. to
// validate configuration at application startup, before ever calling Consume.
//
// A ConsumerConfig that leaves every SASL field empty always passes - Validate only
// rejects configs that look like SASL was intended but is incomplete or contradictory.
func (c ConsumerConfig) Validate() error {
	if c.saslConfigured() {
		if c.SASLUsername == "" || c.SASLPassword == "" {
			return fmt.Errorf(
				"kafka: incomplete SASL config: both SASLUsername and SASLPassword are required once SASL is configured (SASLMechanism, SASLUsername, or SASLPassword is set) - got SASLUsername set=%t, SASLPassword set=%t",
				c.SASLUsername != "", c.SASLPassword != "",
			)
		}

		if c.SASLMechanism != "" && c.SASLMechanism != SASLMechanismScramSHA256 && c.SASLMechanism != SASLMechanismScramSHA512 {
			return fmt.Errorf(
				"kafka: unsupported SASLMechanism %q - supported values are %q and %q",
				c.SASLMechanism, SASLMechanismScramSHA256, SASLMechanismScramSHA512,
			)
		}

		if c.SecurityProtocol != "" && c.SecurityProtocol != SecurityProtocolSASLPlaintext && c.SecurityProtocol != SecurityProtocolSASLSSL {
			return fmt.Errorf(
				"kafka: SecurityProtocol %q is not compatible with SASL authentication - use %q or %q, or leave SecurityProtocol empty to default to %q",
				c.SecurityProtocol, SecurityProtocolSASLPlaintext, SecurityProtocolSASLSSL, SecurityProtocolSASLPlaintext,
			)
		}
	}

	return nil
}

func (c ConsumerConfig) toConfigMap() kafka.ConfigMap {

	kafkaConfMap := kafka.ConfigMap{
		"bootstrap.servers":        c.BootstrapServers,
		"group.id":                 c.GroupID,
		"enable.auto.commit":       true,
		"go.logs.channel.enable":   true,
		"enable.auto.offset.store": false,
		"auto.commit.interval.ms":  5000,
		"auto.offset.reset":        "latest",
	}

	if c.AutoOffsetReset != "" {
		kafkaConfMap["auto.offset.reset"] = c.AutoOffsetReset
	}

	if c.PartitionAssignment != "" {
		// Opt-in only: left unset, librdkafka's default assignor applies.
		kafkaConfMap["partition.assignment.strategy"] = c.PartitionAssignment
	}

	// librdkafka debug contexts are verbose (one line per fetch/commit/state change), so
	// they are off unless explicitly requested via DebugLevel.
	if c.DebugLevel != "" {
		kafkaConfMap["debug"] = c.DebugLevel
	}

	// statistics.interval.ms drives the consumer_lag gauge (see lag.go). 0 means the
	// default, a negative value disables statistics (and therefore the lag gauge).
	switch {
	case c.StatisticsIntervalMS > 0:
		kafkaConfMap["statistics.interval.ms"] = c.StatisticsIntervalMS
	case c.StatisticsIntervalMS == 0:
		kafkaConfMap["statistics.interval.ms"] = DefaultStatisticsIntervalMS
	}

	if c.AutoCommitInterval > 0 {
		kafkaConfMap["auto.commit.interval.ms"] = c.AutoCommitInterval
	}

	if c.MaxPollIntervalMS > 0 {
		kafkaConfMap["max.poll.interval.ms"] = c.MaxPollIntervalMS
	}

	kafkaConfMap["allow.auto.create.topics"] = c.AllowAutoCreateTopics

	saslConfigured := c.saslConfigured()

	if saslConfigured {
		mechanism := c.SASLMechanism
		if mechanism == "" {
			mechanism = DefaultSASLMechanism
		}
		kafkaConfMap["sasl.mechanisms"] = mechanism
		kafkaConfMap["sasl.username"] = c.SASLUsername
		kafkaConfMap["sasl.password"] = c.SASLPassword
	}

	switch {
	case c.SecurityProtocol != "":
		// Explicit setting always wins - e.g. SecurityProtocolSASLSSL for a cluster that
		// terminates TLS, without having to also touch the default below for every
		// environment that isn't using plain SASL_PLAINTEXT.
		kafkaConfMap["security.protocol"] = c.SecurityProtocol
	case saslConfigured:
		kafkaConfMap["security.protocol"] = SecurityProtocolSASLPlaintext
	}
	// If neither is set, security.protocol is left unset entirely, so librdkafka's own
	// default (PLAINTEXT) applies - zero config-map difference for existing callers
	// who don't use any of the fields above.

	if c.SSLCALocation != "" {
		kafkaConfMap["ssl.ca.location"] = c.SSLCALocation
	}

	if c.ClientRack != "" {
		kafkaConfMap["client.rack"] = c.ClientRack
	}

	return kafkaConfMap
}
