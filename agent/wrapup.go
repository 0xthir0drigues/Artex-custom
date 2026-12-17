package agent

import (
	"strings"

	"artex.local/artex/internal/norma/harness"
)

// The closing (wrap-up/settlement) prompt is injected by the SDK when an agent
// stops because it exhausted MaxTurns or reached run_seconds/MaxDuration. It asks
// the agent to persist recognized but unwritten results before emitting a brief
// summary, avoiding an incomplete ending.
//
// Each agent's prompt can be overridden in the administration UI through
// agents.wrapup_prompt; an empty value uses the built-in default below. Only the
// prompt body is editable. Disabled tools and the wrap-up turn budget are enforced
// by code-owned policy.

// WrapupOverride, if set, returns the stored wrap-up prompt for an agent key and
// whether a non-empty one exists. Wired by the server to the agents table (like
// PromptOverride for system prompts). nil / empty → the built-in default is used.
var WrapupOverride func(agentKey string) (string, bool)

// WrapupMaxTurnsOverride, if set, returns the admin-configured turn budget for the
// wrap-up phase of an agent and whether a positive one exists. Wired to the agents
// table. nil / ≤0 → the built-in per-agent default (wrapupTurnDefaults) is used.
var WrapupMaxTurnsOverride func(agentKey string) (int, bool)

// Built-in closing prompts indexed by agent key. Worker reuses the historical
// settleWrapUpPrompt in worker.go; Planner and Main Agent have their own versions.
// Custom or unknown agents use the generic fallback.
var wrapupDefaults = map[string]string{
	"worker":    settleWrapUpPrompt,
	"planner":   plannerWrapUpDefault,
	"mainagent": mainAgentWrapUpDefault,
}

// wrapupTurnDefaults contains each agent's built-in turn budget for the wrap-up
// phase. A positive admin value overrides it. Ten turns gives the agent enough
// room to persist results. Unknown agents use genericWrapupTurns.
var wrapupTurnDefaults = map[string]int{
	"worker":    10,
	"planner":   10,
	"mainagent": 10,
}

const genericWrapupTurns = 10

const plannerWrapUpDefault = "This planning round is about to exhaust its turn budget. Only this round is ending: the system may wake you again as circumstances change, so the task itself is not ending and you do not need to finish the entire plan now. Persist the conclusions already reached so this round is not wasted, but do not invent intents merely to fill the wrap-up; zero intents is a valid result. (1) If you have identified exploration directions that should be dispatched now, submit them together with one add_intent call. (2) If a discovery or fact proves that a goal was achieved, call prove_goal to mark it met. (3) If you identified a multi-step exploitation chain, record it with TodoWrite so you can continue when awakened again. Then end this round without a textual summary."

const mainAgentWrapUpDefault = "Your turn budget is almost exhausted and this interaction is ending. Do not start new exploration or actions. Reply with **one standalone plain-text sentence** summarizing current progress, key conclusions, and the suggested next step."

const genericWrapUpDefault = "You are about to stop because the run budget is exhausted. First persist any completed but unwritten results, then reply with **one standalone plain-text sentence** summarizing what you did and the key conclusions. This sentence will be displayed as the run result."

// WrapupDefault returns the built-in default wrap-up prompt for an agent key —
// used by the admin UI as the "restore default" value and empty-field placeholder.
func WrapupDefault(agentKey string) string {
	if d, ok := wrapupDefaults[agentKey]; ok {
		return d
	}
	return genericWrapUpDefault
}

// WrapupTurnsDefault returns the built-in wrap-up turn budget for an agent key —
// used by the admin UI as the "0 = default N" hint.
func WrapupTurnsDefault(agentKey string) int {
	if n, ok := wrapupTurnDefaults[agentKey]; ok {
		return n
	}
	return genericWrapupTurns
}

// resolveWrapup returns the effective wrap-up prompt: the DB override (if set and
// non-empty) over the built-in default.
func resolveWrapup(agentKey string) string {
	if WrapupOverride != nil {
		if t, ok := WrapupOverride(agentKey); ok && strings.TrimSpace(t) != "" {
			return t
		}
	}
	return WrapupDefault(agentKey)
}

// resolveWrapupTurns returns the effective wrap-up turn budget: a positive DB
// override over the built-in per-agent default.
func resolveWrapupTurns(agentKey string) int {
	if WrapupMaxTurnsOverride != nil {
		if v, ok := WrapupMaxTurnsOverride(agentKey); ok && v > 0 {
			return v
		}
	}
	return WrapupTurnsDefault(agentKey)
}

// wrapupSettlement builds the settlement config for an agent's run. Prompt and the
// turn budget are admin-editable per agent; disabled tools are code-owned policy so
// a user can't edit away the "stop probing" guardrail. Resolved fresh each run
// (reads DB live), so edits apply on the next run without a restart.
func wrapupSettlement(agentKey string, disabledTools []string) *harness.Settlement {
	return &harness.Settlement{
		Prompt:        resolveWrapup(agentKey),
		DisabledTools: disabledTools,
		MaxTurns:      resolveWrapupTurns(agentKey),
	}
}

// ---------- Task-level timeout wrap-up prompt ----------
//
// Task-timeout and per-run prompts are separate. A per-run prompt says that this
// run exhausted its budget; a task-timeout prompt says the entire task is ending.
// Their meanings can be opposite, especially for the Planner: a per-run wrap-up
// preserves work for continued planning, while a task timeout stops planning and
// asks for a final assessment. Only Worker and Planner use task-timeout prompts.

// WrapupTaskTimeoutOverride and WrapupTaskTimeoutTurnsOverride provide DB-backed
// prompt and turn-count overrides through agents.task_timeout_wrapup_prompt and
// _max_turns. They apply only to Worker and Planner.
var (
	WrapupTaskTimeoutOverride      func(agentKey string) (string, bool)
	WrapupTaskTimeoutTurnsOverride func(agentKey string) (int, bool)
)

var taskTimeoutWrapupDefaults = map[string]string{
	"worker":  workerTaskTimeoutDefault,
	"planner": plannerTaskTimeoutDefault,
}

const workerTaskTimeoutDefault = "**The entire task has reached its timeout and is ending.** This is not just the budget for this run; the whole exploration has expired. This is your last opportunity to: (1) persist every recognized but unwritten result—new assets with insert_assets, exploration conclusions or facts with record_fact, and confirmed vulnerabilities with report_finding; (2) start no new commands or probes; and (3) finish with **one standalone plain-text sentence** summarizing the key conclusions from this intent."

const plannerTaskTimeoutDefault = "**The entire task has reached its timeout and is ending.** This is not merely the end of this round. Make a final goal assessment from all current facts and discoveries. For every goal whose achievement is proven by evidence, call prove_goal to mark it met. **Do not create any new intents**, because they will not be executed. End after the assessment without a textual summary."

// TaskTimeoutWrapupDefault returns an agent's built-in task-timeout prompt for
// administration placeholders and restoring defaults.
func TaskTimeoutWrapupDefault(agentKey string) string {
	return taskTimeoutWrapupDefaults[agentKey] // Unconfigured agents such as mainagent/chat return an empty string.
}

// resolveTaskTimeoutWrapup prefers a non-empty DB override over the built-in
// default. An empty string means that the agent has no task-timeout prompt, so the
// caller should fall back to the per-run prompt.
func resolveTaskTimeoutWrapup(agentKey string) string {
	if WrapupTaskTimeoutOverride != nil {
		if t, ok := WrapupTaskTimeoutOverride(agentKey); ok && strings.TrimSpace(t) != "" {
			return t
		}
	}
	return TaskTimeoutWrapupDefault(agentKey)
}

func resolveTaskTimeoutTurns(agentKey string) int {
	if WrapupTaskTimeoutTurnsOverride != nil {
		if v, ok := WrapupTaskTimeoutTurnsOverride(agentKey); ok && v > 0 {
			return v
		}
	}
	return resolveWrapupTurns(agentKey) // By default, reuse the per-run turn count.
}

// wrapupSettlementForTask builds settlement for a worker/planner run that is aware
// of the task deadline. See §5 of the design doc:
//   - clamped=true: the task deadline constrained this run. A timeout means the
//     task deadline was reached and uses the task-timeout prompt. MaxTurns means
//     the turn budget ran out first while time remains, so it uses the per-run prompt.
//   - clamped=false: the task deadline is not near, so both reasons use the
//     per-run prompt, equivalent to wrapupSettlement.
//
// PromptByReason lets the harness choose from the actual terminal reason during
// settlement rather than selecting the wrong prompt while building the config.
func wrapupSettlementForTask(agentKey string, disabledTools []string, clamped bool) *harness.Settlement {
	perRun := resolveWrapup(agentKey)
	st := &harness.Settlement{
		Prompt:        perRun, // Fallback, and the value for both reasons when not clamped.
		DisabledTools: disabledTools,
		MaxTurns:      resolveWrapupTurns(agentKey),
	}
	if clamped {
		if tt := resolveTaskTimeoutWrapup(agentKey); tt != "" {
			st.PromptByReason = map[harness.TerminalReason]string{
				harness.ReasonTimeout:  tt,     // Task deadline reached.
				harness.ReasonMaxTurns: perRun, // Turn budget exhausted while task time remains.
			}
			st.MaxTurns = resolveTaskTimeoutTurns(agentKey)
		}
	}
	return st
}
