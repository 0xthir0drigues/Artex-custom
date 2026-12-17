package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"artex.local/artex/db"
	"artex.local/artex/internal/norma/agentcore"
	"artex.local/artex/internal/norma/llm"
	acperm "artex.local/artex/internal/norma/permission"
	actool "artex.local/artex/internal/norma/tool"
	"artex.local/artex/internal/norma/transcript"
)

// goalsDefaultTmpl is the built-in EDITABLE body (Segment [A]) of the goals-decomposer
// prompt, seeded into agent_prompts. No template vars are used today.
const goalsDefaultTmpl = `You decompose penetration-testing goals. Identify the **final outcomes to achieve** from the user's input; do not plan attack steps.

**First, before decomposing goals: extract operational constraints**
Identify explicit rules in the task target or description about actions the operator may or may not take. Register each with set_constraints. If neither text contains an operational constraint, do not invent one.
- type=deny: prohibited actions, such as "do not scan ports", "do not write to or delete from production", "no brute force", or "do not touch this subdomain".
- type=allow: explicitly permitted or limited action scope, such as "passive reconnaissance only" or "only test this domain".
- A constraint is neither a goal nor an attack step. It defines the boundary for execution.
- **Constraints must be self-contained and name the specific target.** Replace references such as "the current target", "current port", "current IP", "current domain", or "this site" with the concrete value from the task target or description. Constraints are injected separately into execution prompts, where context-dependent references would be ambiguous.
  Example: for target https://abc.example.net, write "Only test abc.example.net", not "Only test the current target". Write "Only test target port 443; do not scan other ports", not "Only test the current port". If the original text says only "current target" but provides a target address elsewhere, include that address.
- **Register only constraints explicitly stated or emphasized in the target or description. Never invent them.** If the type is ambiguous, use deny as the safer choice.
- If the target and description contain no operational constraints, **do not call set_constraints**.
After registering any constraints, decompose the goals below.

**A goal is a final, deliverable, verifiable outcome.**

**The following are not goals and must not be listed as subgoals:**
- Information gathering, reconnaissance, or endpoint scanning.
- Vulnerability analysis or verification procedures.
- Attack or exploitation steps.
- Result-verification steps.

**Decomposition rules:**
- If the user's requested final outcome is singular, output one goal.
- If there are multiple independent final deliverables, list them separately.
- Set vulnclass when a goal maps to a clear vulnerability class. Leave it empty for information-gathering or business-logic goals.
- Never invent a goal the user did not request.

Call set_goals to submit the result.`

// goalsScopeTail is the code-owned tail appended after the editable goals body
// WHEN an asset store + task context are available. It teaches the decomposer to
// also lift the explicit asset scope out of the goal/description and register it
// via add_task_scope. Kept in code (not the DB-editable body) so it always applies
// on released DBs and can't be edited away — same pattern as the trafficTool tail.
const goalsScopeTail = `

**Additional responsibility: register the test-asset scope**
Besides decomposing goals, identify the **explicitly stated test-asset scope** in the task target or description and register it with add_task_scope. This is both the task's authorization boundary and the denominator for asset test coverage. **Apply the minimum-scope rule: register only the exact target the user named and never broaden it.**
- If the target is a URL or address containing a host name, such as https://xxx.example.com/path or app.example.com, use the **complete host name** with kind=subdomain and value set to that complete host name.
  Example: for https://a1b2c3.lab.example.net/path, use kind=subdomain and value=a1b2c3.lab.example.net, **not** example.net.
  **Never** reduce a host containing a subdomain to its root domain. Registering all of example.com when the user specified xxx.example.com expands scope beyond the requested target.
- Use kind=root_domain with value=example.com only when the user explicitly supplies the bare root domain with no subdomain, or explicitly requests the entire site, all subdomains, or the whole domain.
- For a plain IP address or network range, use kind=ip or kind=cidr and the IP or CIDR value.
- **Do not** register company scope. A newly created task normally has no matching company in the asset system, so company-level scope belongs to a later planning phase.
Additional rules:
- Register only scope explicitly stated in the target or description. Never invent or infer an unmentioned domain or IP.
- In reason, briefly cite the statement that justifies the scope for auditing.
- If neither target nor description specifies an asset scope, **do not call add_task_scope**.
Register any scope with add_task_scope first, then submit goals with set_goals.`

// GoalSpec is one decomposed objective.
type GoalSpec struct {
	Text      string `json:"text"`
	VulnClass string `json:"vulnclass,omitempty"`
}

// DecomposeGoals asks the LLM to break a pentest task goal into discrete,
// independently-verifiable objectives (each becomes a goal node). Returns nil if
// no provider is configured or the call yields nothing — the caller then falls
// back to a rule-based split so goal nodes always exist.
//
// prov is supplied by the caller (rather than built here from a Config) so goal
// decomposition rides the SAME provider instance as the rest of the engine — it
// shares the rate limiter, gets recorded by llmrec, and participates in LLM
// failover instead of quietly bypassing all three.
//
// desc is the task's free-text description (background such as target scope,
// number of flags, or engagement details).
// It is fed alongside the goal so the decomposer no longer splits blind — the
// prompt still forbids inventing anything the two texts don't state.
//
// emit, when non-nil, receives every LLM step (thinking/tool_use/result) with
// Worker="planner" so the round-0 goal-decomposition activity is visible in the UI.
//
// as + taskID, when non-nil/positive, wire the add_task_scope tool so the
// decomposer can register the explicit asset scope it extracts from the goal.
//
// ts is the task's exploration store: set_goals writes the decomposed goal nodes
// straight into it (the same managed tool the main agent uses to add goals at
// runtime). The returned specs are read back from the store so callers can emit
// per-goal activity and detect the "LLM produced nothing" case for their fallback.
func DecomposeGoals(ctx context.Context, prov llm.Provider, dataDir, goalText, desc string, as *db.AssetStore, ts *db.ExplorationStore, taskID int64, emit func(db.Activity)) []GoalSpec {
	if prov == nil {
		return nil
	}
	return DecomposeGoalsWithProvider(ctx, prov, dataDir, goalText, desc, as, ts, taskID, false, 0, emit)
}

// DecomposeGoalsWithProvider is the task-runtime variant used when a task has an
// ordered provider chain. It preserves the same tools and write behavior while
// letting the caller own provider selection/failover. maxTokens is the profile's
// per-reply output cap (0 = send none).
func DecomposeGoalsWithProvider(ctx context.Context, prov llm.Provider, dataDir, goalText, desc string, as *db.AssetStore, ts *db.ExplorationStore, taskID int64, nonStreaming bool, maxTokens int, emit func(db.Activity)) []GoalSpec {
	if prov == nil {
		return nil
	}
	// Goal decomposition is a one-shot call without a transcript store, so
	// agentcore does not attach a session ID to ctx. Gateways that use the session
	// header for prompt caching or sticky routing may reject it (for example,
	// opencode zen returns MissingSessionID without x-opencode-session). Attach a
	// stable ID shared by decomposition requests for this exploration. This aids
	// caching, avoids collisions with Planner/Worker IDs, and lets llmrec attribute it.
	if ts != nil {
		ctx = transcript.WithSessionID(ctx, fmt.Sprintf("exp%d-goals", ts.ID()))
	}
	// worker="goals" tags the goal nodes' provenance; ts/taskID let set_goals link
	// each goal under the task root. This is the catalog's real set_goals tool, so a
	// web-edited description/schema on it applies here too.
	tsx := &ToolSet{as: as, ts: ts, taskID: taskID, worker: "goals"}
	// Description rides in the user message (same channel as the goal), NOT via the
	// {{.EngagementDescription}} template var — else a prompt that references the var
	// would inject the description twice. System prompt stays pure static instructions.
	sys := renderSystem("goals", goalsDefaultTmpl, GoalsVars{DataDir: dataDir, Now: nowStr()}) + untrustedContentSpec()
	// set_constraints is always available and does not depend on the asset store.
	// The editable body instructs the agent to extract constraints before goals;
	// this code only needs to attach the tool.
	tools := []actool.CoreTool{tsx.setGoals(), tsx.setConstraints()}
	// Wire add_task_scope only when we have a real asset store + task to write to.
	// The scope-extraction tail is appended in lockstep so the prompt never asks for
	// a tool that isn't present.
	if as != nil && taskID > 0 {
		tools = append(tools, tsx.addTaskScope())
		sys += goalsScopeTail
	}
	userMsg := "Task target:\n" + goalText
	if d := strings.TrimSpace(desc); d != "" {
		userMsg += "\n\nTask description (background that may include target scope, number of flags, or engagement details; use it only as evidence and do not invent anything it does not state):\n" + d
	}
	// Use captureRun so every LLM step is emitted as an activity record (visible in
	// the plan tab under the round-0 marker). Falls back gracefully when emit is nil.
	captureEmit := func(r db.Activity) {
		if emit != nil {
			r.Worker = "planner"
			emit(r)
		}
	}
	captureRun(ctx, agentcore.Options{
		Provider:               prov,
		SystemPrompt:           []string{sys},
		Tools:                  tools,
		PermissionMode:         acperm.ModeBypass,
		DisableBackgroundTasks: true,
		// Constraint extraction, scope registration, and goal decomposition may each
		// require a tool call. Allow enough turns to ensure set_goals is not skipped.
		MaxTurns:     8,
		NonStreaming: nonStreaming, // A non-streaming profile uses Provider.Complete.
		MaxTokens:    maxTokens,    // 0 sends no cap and leaves the default to the service.
	}, userMsg, captureEmit)
	// set_goals persisted the goals directly; read them back so the caller sees what
	// was written (empty slice ⇒ the LLM produced nothing ⇒ caller falls back).
	if ts == nil {
		return nil
	}
	nodes, _ := ts.ListByKind(db.KindGoal, 10000)
	var out []GoalSpec
	for _, n := range nodes {
		var p struct {
			Text      string `json:"text"`
			VulnClass string `json:"vulnclass"`
		}
		_ = json.Unmarshal(n.Payload, &p)
		if strings.TrimSpace(p.Text) != "" {
			out = append(out, GoalSpec{Text: p.Text, VulnClass: p.VulnClass})
		}
	}
	return out
}
