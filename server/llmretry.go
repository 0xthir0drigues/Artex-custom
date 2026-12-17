package server

import (
	"time"

	"artex.local/artex/agent"
	"artex.local/artex/db"
)

// Server-side parsing of the retry policy; see docs/LLMRetryDesign.md. Of its five layers:
//   - Connection, empty-response, and same-provider safety-window retries follow the endpoint.
//     Each LLM profile can override the global defaults; unset values inherit the global
//     policy, and built-in defaults apply when the global policy is also unset.
//   - Circuit breaking and intent reruns are process-wide and have one global policy.
//
// Reading the global policy is a single settings-row query. Call sites are all low-frequency
// paths (provider construction, work finalization, and configuration saves), so another cache
// is unnecessary. Circuit-breaker parameters are the exception: failure paths need them on
// every call, so applyRetryPolicy pushes them into the registry.

// retryPolicy reads the global policy; a nil DB yields the zero policy (all
// layers on their built-in defaults).
func (s *Server) retryPolicy() db.LLMRetryPolicy {
	if s.m == nil || s.m.pg == nil {
		return db.LLMRetryPolicy{}
	}
	return s.m.pg.LLMRetryPolicy()
}

// resolveRetry layers one profile's override on top of the global policy and
// converts the result into the form agent.Config carries. Rules combine field by
// field, so a profile that only pins an interval still inherits the global count.
func resolveRetry(o db.RetryOverride, pol db.LLMRetryPolicy) agent.RetryConfig {
	connect := o.Connect.Or(pol.Connect)
	empty := o.Empty.Or(pol.Empty)
	stream := o.Stream.Or(pol.Stream)
	return agent.RetryConfig{
		// Preserve the original "0 = default, negative = disabled" semantics here.
		// SDK MaxRetries and EmptyResponseRetries use the same convention and parse it themselves.
		ConnectAttempts: connect.Attempts, ConnectInterval: connect.Interval(),
		EmptyAttempts: empty.Attempts, EmptyInterval: empty.Interval(),
		StreamAttempts: stream.Attempts, StreamInterval: stream.Interval(),
	}
}

// applyProfileRetry fills cfg.Retry for a profile read from the DB.
func (s *Server) applyProfileRetry(cfg *agent.Config, p *db.LLMProfile) {
	if p == nil {
		return
	}
	cfg.Retry = resolveRetry(p.Retry, s.retryPolicy())
}

// The circuit-breaker (PollingCooldown) default matches the llmpool built-in; only explicit
// user values override it here. Intent-rerun defaults are modelErrorRetries and
// modelErrorRetryBackoff in engine.go.

// applyRetryPolicy pushes the process-wide layers of the policy into the objects
// that consume them on a hot path: the circuit-breaker registry. Called at
// startup and whenever the policy is saved.
func (s *Server) applyRetryPolicy() {
	pol := s.retryPolicy()
	if s.llmHealth != nil {
		s.llmHealth.SetPolicy(pol.Breaker.Attempts, pol.Breaker.Interval())
	}
}

// modelErrorRetryPolicy resolves the intent-level replay knobs (layer ⑤): how
// many times a model_error work is re-run and how long to back off between runs.
func (e *Engine) modelErrorRetryPolicy() (retries int, backoff time.Duration) {
	retries, backoff = modelErrorRetries, modelErrorRetryBackoff
	if e == nil || e.m == nil || e.m.pg == nil {
		return retries, backoff
	}
	rule := e.m.pg.LLMRetryPolicy().Intent
	if rule.Attempts != 0 {
		retries = max(rule.Attempts, 0)
	}
	if d := rule.Interval(); d > 0 {
		backoff = d
	}
	return retries, backoff
}

// emptyTurnNudgeLimit resolves how many empty-turn continuations one work may
// inject (see steerHooks.Stop). It deliberately reuses layer ②'s "empty-response retry count"
// setting because these are two mechanisms for the same condition. The SDK layer handles a
// response with no content blocks by resending the same request. This layer handles a response
// containing reasoning but neither text nor tool calls by adding an instruction to continue
// from the existing reasoning; blindly resending is ineffective for this context shape. Their
// definitions of empty differ because the SDK checks whether any event was yielded, and a
// reasoning delta is itself an event. From the user's perspective, however, the setting means
// "try again when the model produces no substantive output", so both layers share one limit.
//
// Read the global policy rather than a profile override: a run can switch profiles during
// failover, while this is an intent-wide limit and must not change with the endpoint. Its
// semantics match the SDK's emptyRetries(): 0 uses defaultEmptyTurnNudges, a negative value
// disables empty-turn continuation, and a positive value is the explicit limit.
func (e *Engine) emptyTurnNudgeLimit() int {
	if e == nil || e.m == nil || e.m.pg == nil {
		return defaultEmptyTurnNudges
	}
	switch n := e.m.pg.LLMRetryPolicy().Empty.Attempts; {
	case n == 0:
		return defaultEmptyTurnNudges
	case n < 0:
		return 0
	default:
		return n
	}
}
