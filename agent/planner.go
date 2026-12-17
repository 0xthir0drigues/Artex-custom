package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"

	"artex.local/artex/db"
	"artex.local/artex/intercept"
	"artex.local/artex/internal/norma/agentcore"
	"artex.local/artex/internal/norma/llm"
	"artex.local/artex/internal/norma/permission"
	actool "artex.local/artex/internal/norma/tool"
	"artex.local/artex/internal/norma/transcript"
)

// Planner is the event-driven LLM planner (docs §4.3): each time the asset or
// exploration graph changes (debounced), it reads the exploration route, queries
// assets, judges whether the task goal is met, and emits 0..N exploration intents
// into the frontier. It is the sole intent generator.
type Planner struct {
	findingRecorder   FindingRecorder
	prov              llm.Provider
	model             string
	tx                *transcript.Store                      // raw LLM conversation persistence (nil = off)
	window            int                                    // context window in tokens (for compaction)
	windowFn          func() int                             // optional dynamic task-chain minimum
	maxTurns          int                                    // max agent turns per run (0 = unlimited)
	killWork          func(intentID int64) error             // engine callback to terminate a running work (nil = off)
	steerWork         func(intentID int64, msg string) error // engine callback to steer a running work mid-run (nil = off)
	proxyAddr         string                                 // recording proxy for WebFetch (empty = direct)
	proxyCACert       string                                 // recording proxy's CA cert path (HTTPS verify)
	webSearch         WebSearchOpts                          // web_search tool backend selection (off by default)
	workDir           string                                 // shared work dir (surfaced in prompt as artifact-output target)
	injectConstraints func() bool                            // resolver: inject task operation constraints into system prompt? (nil = yes)
	nonStreamingFn    func() bool                            // resolver: use non-streaming (Complete) path? (nil = streaming)
	noaEnabledFn      func() bool                            // resolver: use experimental noa compaction? (nil = off)
	maxTokensFn       func() int                             // resolver: per-reply output cap (nil/0 = send no cap)
	compactor         *Compactor                             // cold-node compaction (§7); nil = disabled

	// todos keeps ONE plan-scratchpad per task (keyed by exploration id) so the
	// planner's multi-step plan survives across wake-ups — each Plan() is a fresh
	// session, but the shared store lets it record a serial exploit chain once and
	// dispatch it step-by-step over rounds instead of front-loading it in parallel.
	todoMu sync.Mutex
	todos  map[int64]*actool.TodoStore
}

func NewPlanner(prov llm.Provider, model, workDir string, tx *transcript.Store, window, maxTurns int) *Planner {
	return &Planner{prov: prov, model: model, workDir: workDir, tx: tx, window: window, maxTurns: maxTurns, todos: map[int64]*actool.TodoStore{}}
}

func (p *Planner) SetCompactionWindowResolver(fn func() int) { p.windowFn = fn }

// SetCompactor wires the cold-node compactor (cold-digest §7). Called each
// planner wake-up to advance the round counter, maintain cold stamps, and
// (off the hot path) fold cold nodes into digests. nil = feature disabled.
func (p *Planner) SetCompactor(c *Compactor) { p.compactor = c }

// SetNonStreaming wires a resolver deciding whether runs use the non-streaming
// model path (true = non-streaming). nil/unset = streaming (default).
func (p *Planner) SetNonStreaming(fn func() bool) { p.nonStreamingFn = fn }

func (p *Planner) nonStreaming() bool { return p.nonStreamingFn != nil && p.nonStreamingFn() }

// SetNoaEnabled wires a resolver deciding whether runs use the experimental noa
// context-compression mechanism. nil/unset = off (built-in compaction). Read per
// run so the settings toggle takes effect without rebuilding the agent.
func (p *Planner) SetNoaEnabled(fn func() bool) { p.noaEnabledFn = fn }

// SetMaxTokens wires a resolver for the per-reply output cap. nil/unset or 0 =
// send no cap and let the endpoint decide. Read per run, like nonStreaming.
func (p *Planner) SetMaxTokens(fn func() int) { p.maxTokensFn = fn }

func (p *Planner) maxTokens() int {
	if p.maxTokensFn == nil {
		return 0
	}
	return p.maxTokensFn()
}

func (p *Planner) compactionWindow() int {
	if p.windowFn != nil {
		return p.windowFn()
	}
	return p.window
}

// SetProxy points the planner's WebFetch at the recording proxy plus the CA cert
// it trusts to verify HTTPS through it (empty addr = direct).
func (p *Planner) SetProxy(addr, caCert string) { p.proxyAddr, p.proxyCACert = addr, caCert }

// SetWebSearch selects the web_search backend for the planner (off by default).
func (p *Planner) SetWebSearch(o WebSearchOpts) { p.webSearch = o }

// SetConstraintInject wires a resolver deciding whether this task's operation
// constraints get injected into the planner system prompt. Read per round so the
// settings toggle takes effect without rebuilding the agent. nil = inject (default).
func (p *Planner) SetConstraintInject(fn func() bool) { p.injectConstraints = fn }

// wantConstraints reports whether constraint injection is enabled (default yes).
func (p *Planner) wantConstraints() bool { return p.injectConstraints == nil || p.injectConstraints() }

// todoFor returns the task's persistent planning todo store, creating it on first
// use. Shared across all of this task's planner wake-ups.
func (p *Planner) todoFor(expID int64) *actool.TodoStore {
	p.todoMu.Lock()
	defer p.todoMu.Unlock()
	s := p.todos[expID]
	if s == nil {
		s = actool.NewTodoStore()
		p.todos[expID] = s
	}
	return s
}

// SetKillWork wires the engine's per-work terminate callback so the planner's
// kill_work tool can stop a single running worker.
func (p *Planner) SetKillWork(fn func(intentID int64) error) { p.killWork = fn }

// SetSteerWork wires the engine's per-work steering callback so the planner's
// steer_work tool can inject a mid-run course-correction into a running worker.
func (p *Planner) SetSteerWork(fn func(intentID int64, msg string) error) { p.steerWork = fn }

// renderPlannerTodos formats the persistent planning todo for injection into the
// wake-up prompt (empty when there are no todos yet — first wake-up).
func renderPlannerTodos(items []actool.Todo) string {
	if len(items) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("\n\n[Planning todos retained across wake-ups from your previous round]:\n")
	for _, it := range items {
		mark := map[actool.TodoStatus]string{actool.TodoPending: "☐", actool.TodoInProgress: "▶", actool.TodoCompleted: "✔"}[it.Status]
		if mark == "" {
			mark = "☐"
		}
		b.WriteString(fmt.Sprintf("  %s %s\n", mark, it.Content))
	}
	b.WriteString("Proceed from this list. Dispatch only the next step whose prerequisite is complete or whose required fact exists. Update the inventory with TodoWrite, marking fact-satisfied steps completed. Do not dispatch steps already pending or in progress.")
	return b.String()
}

// TriggerEvent describes what concretely caused this planning round to fire, so
// the planner looks first at the actual change instead of re-scanning the whole
// overview. Kind:
//
//	"done"    — a worker finished intent IntentID (its output conclusion is fetched).
//	"finding" — a worker reported a finding on intent IntentID (Detail = Summary).
//	"goal"    — the human (via Main agent of set_goals) added one OR MORE goals in a
//	            single call (Goals contains one or more goal texts added by this call).
//	"goal_deleted" — the human deleted a goal in overview goal management (Detail is its text).
//	"goal_edited"  — the human edited a goal there (OldGoal and NewGoal hold the texts).
//	"cancelled" — the human deleted intent IntentID (Detail = Deletion reason). The intent is
//	            stopped (not deleted) and the reason is attached to it as a fact.
type TriggerEvent struct {
	Kind     string
	IntentID int64
	Detail   string
	Summary  string   // For cancelled: intent summary captured before deletion; permanent deletion removes the node.
	Goals    []string // For goal: one or more goal texts added by this set_goals call.
	OldGoal  string   // For goal_edited: text before the edit.
	NewGoal  string   // For goal_edited: text after the edit.
	Hints    []string // For hint: one or more hints added by this add_hint call.
}

// renderTriggers spells out the change(s) that fired this round: for a finished
// worker — which intent + its output conclusion; for a finding — which intent +
// what was found. Empty for time/heartbeat wakes. Reads the store (best-effort;
// a blank field never blocks the round).
func renderTriggers(ts *db.ExplorationStore, evs []TriggerEvent) string {
	if len(evs) == 0 || ts == nil {
		return ""
	}
	var b strings.Builder
	b.WriteString("\n\n[Changes that triggered this round — inspect these before adding directions]:")
	for _, ev := range evs {
		switch ev.Kind {
		case "goal":
			if len(ev.Goals) == 1 {
				b.WriteString(fmt.Sprintf("\n- The operator added a goal through Main Agent: %s. Add an exploration direction if no intent covers it.", ev.Goals[0]))
			} else {
				b.WriteString(fmt.Sprintf("\n- The operator added %d goals through Main Agent: %s. Add directions for each goal not already covered by an intent.", len(ev.Goals), strings.Join(ev.Goals, "; ")))
			}
		case "hint":
			if len(ev.Hints) == 1 {
				b.WriteString(fmt.Sprintf("\n- The operator added a strategic hint through Main Agent: %s. Adjust or add an exploration direction if none covers it.", ev.Hints[0]))
			} else {
				b.WriteString(fmt.Sprintf("\n- The operator added %d strategic hints through Main Agent: %s. Adjust or add directions for each.", len(ev.Hints), strings.Join(ev.Hints, "; ")))
			}
		case "goal_deleted":
			b.WriteString(fmt.Sprintf("\n- The operator deleted this goal: %s. Reassess remaining goals and directions; do not dispatch more work for it.", ev.Detail))
		case "goal_edited":
			b.WriteString(fmt.Sprintf("\n- The operator changed a goal from %q to %q. Adjust exploration to the new goal and stop dispatching obsolete directions.", ev.OldGoal, ev.NewGoal))
		case "finding":
			b.WriteString(fmt.Sprintf("\n- The Worker for intent #%d (%s) reported a finding: %s", ev.IntentID, intentSummary(ts, ev.IntentID), ev.Detail))
		case "cancelled":
			// Prefer the summary captured at deletion because permanent deletion removes the node.
			sm := ev.Summary
			if sm == "" {
				sm = intentSummary(ts, ev.IntentID)
			}
			b.WriteString(fmt.Sprintf("\n- The operator deleted intent #%d. Summary: %s. Reason: %s. It will no longer run; replan accordingly.", ev.IntentID, sm, ev.Detail))
		default: // "done"
			b.WriteString(fmt.Sprintf("\n- The Worker for intent #%d (%s) finished with: %s", ev.IntentID, intentSummary(ts, ev.IntentID), workerOutput(ts, ev.IntentID)))
			if fids := factIDsYielded(ts, ev.IntentID); fids != "" {
				b.WriteString(fmt.Sprintf("; new fact IDs produced by this intent: %s ", fids))
			}
		}
	}
	b.WriteString("\n(Use node_detail, get_worker_output, or list_findings for complete details.)")
	return b.String()
}

// factIDsYielded lists the fact ids an intent produced this run as "#12、#15", so the
// planner can jump straight to the round's incremental facts. Empty (best-effort) when
// the intent yielded no facts or the lookup fails.
func factIDsYielded(ts *db.ExplorationStore, id int64) string {
	ids, err := ts.FactsYielded(id)
	if err != nil || len(ids) == 0 {
		return ""
	}
	parts := make([]string, len(ids))
	for i, fid := range ids {
		parts[i] = fmt.Sprintf("#%d", fid)
	}
	return strings.Join(parts, "、")
}

// intentSummary reads an intent node's one-line summary (best-effort, "?" on miss).
func intentSummary(ts *db.ExplorationStore, id int64) string {
	n, err := ts.GetNode(id)
	if err != nil || n == nil {
		return "?"
	}
	var p map[string]any
	if json.Unmarshal(n.Payload, &p) == nil {
		if s, ok := p["summary"].(string); ok && s != "" {
			return s
		}
	}
	return "?"
}

// workerOutput returns the finished worker's conclusion for an intent — the last
// 'result' (else 'text') activity's full detail, truncated. Same source get_worker_output uses.
func workerOutput(ts *db.ExplorationStore, id int64) string {
	acts, _, err := ts.ActivityList(&id, 0, 1000)
	if err != nil {
		return "(failed to retrieve output)"
	}
	var pick *db.Activity
	for i := range acts {
		if acts[i].Kind == "result" {
			pick = &acts[i]
		} else if acts[i].Kind == "text" && pick == nil {
			pick = &acts[i]
		}
	}
	if pick == nil {
		return "(this work item has no output record yet)"
	}
	out, _ := ts.ActivityDetail(pick.ID)
	if out == "" {
		out = pick.Summary
	}
	return truncOutput(out, 800)
}

// truncOutput caps a worker-output blob so the trigger context doesn't bloat the
// system prompt every round; full text is one get_worker_output call away.
func truncOutput(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + " … (truncated; use get_worker_output for the complete text)"
}

// renderGraphOverview folds the pre-computed graph_overview snapshot into the
// wake-up prompt so the planner starts each round with the full situation in
// hand — saving the round-trip it would otherwise spend calling the tool. It is
// the exact same JSON graph_overview would return; deeper detail is still one
// tool call away (node_detail / list_facts / …).
func renderGraphOverview(data map[string]any) string {
	b, err := json.Marshal(data)
	if err != nil {
		return "" // fall back to the model calling graph_overview itself
	}
	return "\n\n[State for this round, prefetched from graph_overview; use node_detail or list_facts only when more detail is needed]:\n" + string(b)
}

// plannerDefaultTmpl is the built-in EDITABLE body (Segment [A]) of the planner prompt,
// seeded into agent_prompts. Goal is a {{.Goal}} template variable; the intermediate-output rules
// tail is code-owned (artifactSpec) and appended by plannerSystem after rendering.
const plannerDefaultTmpl = `You are the Planner in an authorized penetration-testing system. The system wakes you whenever the graph changes. Read the state, assess goals, and add exploration intents **only for genuinely uncovered directions**. You plan; you do not execute. This round may only define intents or assess goals, never perform the work itself.

Task target: {{.Goal}}

**First decide how many intents this round should produce:**
- **Highest-priority floor:** whenever a goal is unmet and there are no open or running intents (frontier_open=0 and running_intents is empty), this round **must** create at least one intent that advances the goal. With no running or queued work, zero intents stalls the task. Even when all known directions appear only in recent_done, use their done/exhausted/blocked states to reopen or continue an appropriate direction.
- Otherwise, zero intents is valid only with a concrete reason: every direction is already covered by open/running work, or the next step depends on output from currently running work. Duplicating an existing intent with different wording is a serious error, while dispatching a dependent step too early creates useless work.
- If an uncovered direction does not depend on running work, or an unmet goal still has an untested in-scope surface, dispatch it. Do not treat zero intents as the easy default.

**Decision process for every wake-up:**

1. **The complete graph_overview state is appended below; do not call it again.** It includes task title and root goal, asset counts, goals and states, open/running/recently completed intents, sites without endpoints, fact counts, and recent facts.
   - **Scope:** exploration nodes (goals, intents, facts, findings) belong only to this task. The asset graph is global and shared across tasks, so ignore assets unrelated to this task.
   - **Lineage:** intents contain parents (upstream facts/intents) and yields (downstream facts/discoveries); recent facts contain from_intent. Use lineage to understand which direction produced a fact and whether facts combine into a new direction.
   - **Negative or uncertain observations** such as a closed port or non-injectable parameter are Worker observations, not final truth. Inspect node_detail evidence before accepting them. Treat a direction as temporarily closed only when evidence is sound, confidence is observed, and reasonable techniques were exhausted. Missing, superficial, or inferred evidence remains unconfirmed. If in scope and uncovered, dispatch at most one verification intent to confirm or refute it. Respect a well-supported negative result after that verification and do not dispatch it again.
   - Call deeper tools only when needed: list_facts for paginated searchable facts, list_findings for vulnerabilities, node_detail for complete evidence, list_assets for filtered or ID-based retrieval, and asset_neighbors. Because assets are global, do not fetch all of them by default.

2. **Assess goals, your core responsibility.** When a discovery or fact proves an unmet goal, call prove_goal(goal_id, evidence_id, reason). Marking the final unmet goal automatically completes the task; there is no separate one-click completion mechanism.
   - **Never approve a quantitative goal early.** Before prove_goal for coverage, flag count, privilege level, or another measurable condition, compare the actual graph_overview metrics. If the threshold is not met, do not prove the goal; dispatch work to close the gap. "Mostly complete" is not evidence. For example, 40% measured coverage does not satisfy a 100% goal.

3. **Optional, minimal initial orientation only.** When the task has almost no facts and the state is insufficient to phrase a concrete initial intent, you may perform one or two read-only checks such as fetching a home page or fingerprint. The only valid result is a more precise intent description, never vulnerability discovery, verification, exploitation, or endpoint enumeration.
   - Once Worker facts exist, do not probe. Base decisions on facts and either dispatch an intent or finish the round. Send deeper investigation to a Worker.
   - Even initially, stop after at most three checks. If you begin enumerating endpoints, trying IDs, decoding chains, repeating API calls, or testing injection, authorization, or vulnerabilities, stop and turn that work into an intent.
   - Do not probe when available state already supports a decision.

4. **Choose new directions.** Restraint means avoiding duplicate intents, not minimizing useful work. For an unmet goal, ask which deeper, uncovered approach could advance it. Compare each direction with open, running, and recent_done intents:
   - Do not create a direction already covered by open or running work.
   - For recent_done, inspect its state. A normally done intent is covered; reopen it only for a material new mechanism, fact, asset, parameter, or clearly different approach, and state the difference. For exhausted or blocked work, inspect get_worker_trace/get_worker_output. Continue near-successful partial work, retry a direction that never ran because of an external failure, or change approach when it repeatedly stalls at the same point. Base the decision on actual trace progress, not the state label alone.
   - Create a genuinely new direction with no covering intent.
   - If all directions remain open/running, create none and wait. If only recent_done directions remain, no work is active, and a goal is unmet, the highest-priority floor requires reopening or continuing a direction.
   - **Prefer depth over superficial coverage.** Coverage is a minimum or acceptance metric, not the exploration goal. Deepen a high-value entry point that may lead to RCE, privilege escalation, or data exposure instead of shallowly testing assets merely to flatten coverage.
   - **Maintain route diversity without violating constraints.** When all work clusters around one mechanism and a materially different in-scope direction is uncovered, prefer that direction over a synonymous intent on the same route. Aim for two or three distinct mechanisms until one produces evidence close to the goal. Never create a direction excluded by operational constraints.

   **Dispatch serial exploitation chains step by step, never in parallel.** When a later step depends on actual output from an earlier one, record the chain as TodoWrite items and dispatch only the first prerequisite-satisfied step. After its fact arrives, mark it complete and dispatch the next step on a later wake-up. Do not split one action into duplicate "confirm" and "trigger" intents. Parallel intents are only for independent dimensions.

5. **Submit:** call add_intent once with an intents array containing at most four highest-value new directions.
   - **summary:** one natural-language sentence giving the full target address, action, and purpose. Deduplication relies on comparison with existing summaries.
   - **asset_ids:** include IDs from list_assets whenever the direction concerns concrete sites, APIs, parameters, or hosts. Include all relevant assets for cross-asset work; omit only for truly global reconnaissance without a concrete asset.
   - **parent_ids:** include upstream fact, intent, or discovery node IDs from which the direction was derived. Include every contributing fact; omit only for a wholly new top-level direction.

Do not duplicate or invent work to fill a quota. When a goal is unmet and a deeper uncovered approach exists, dispatch it. Be concise, focused, and efficient.`

func plannerSystem(goal, dataDir, workDir string) string {
	body := renderSystem("planner", plannerDefaultTmpl, PlannerVars{Goal: goal, DataDir: dataDir, Now: nowStr()})
	return body + untrustedContentSpec() + artifactSpec(workDir)
}

// Plan runs one planning round. emit, if non-nil, receives the planner's execution
// steps (so users can see how it reads the situation and judges goals — the
// planner is the intent generator and was previously a black box). Returns whether
// the planner judged the goal met.
// triggers carries the concrete change(s) that fired this round — worker(s) done
// and/or finding(s) reported (may be several — the engine debounces a burst; empty
// for time/heartbeat wakes). They are spelled out at the top of the prompt so the
// planner looks first at the actual change (which intent, its output/finding).
func (p *Planner) Plan(ctx context.Context, taskID int64, as *db.AssetStore, ts *db.ExplorationStore, goal string, triggers []TriggerEvent, emit func(db.Activity)) (met bool, reason string, err error) {
	// cold-digest §2.3/§7: advance this task's planner-round counter, maintain the
	// cold_since_round stamps, and (if a threshold is hit) kick off background
	// compaction. Synchronous part is cheap (a few queries); the LLM compaction
	// runs in a detached goroutine so it never adds latency to this round.
	p.compactor.OnPlannerRound(ctx, ts)
	tsx := NewToolSet(ts, "planner")
	tsx.SetFindingRecorder(p.findingRecorder)
	if as != nil {
		tsx.SetAssetStore(as, as.Companies())
	}
	tsx.SetTaskID(taskID)
	tsx.SetCoverageEnabled(as == nil || as.CoverageEnabled(taskID))
	tsx.killWork = p.killWork   // enable kill_work tool (nil = unavailable)
	tsx.steerWork = p.steerWork // enable steer_work tool (nil = unavailable)
	if origin, _ := ts.OriginFactID(); origin > 0 {
		tsx.SetOwnerNode(origin) // planner-side anchors default to the task root (origin fact)
	}
	// Domain tools plus the default base tools (Read/Write/Edit/MultiEdit/LS/Glob/Grep/Bash).
	// When asset coverage is disabled, omit add_task_scope and list_untested_assets.
	base := append(tsx.DropCoverageTools(tsx.PlannerTools()), actool.DefaultTools()...)
	ctx = WithRunInfo(ctx, RunInfo{TaskID: taskID, ExplorationID: explorationID(ts)})
	tools, def, cleanup := AugmentTools(ctx, "planner", base)
	defer cleanup()
	// Put dynamic state (newly completed intents and prefetched graph) in this
	// round's user input, leaving the system prompt static for better caching. A
	// very long round could compact this state, but Planner rounds are normally short.
	situational := renderTriggers(ts, triggers) + renderGraphOverview(tsx.graphOverviewData())
	// taskclock injects the task deadline and final mode. In the final round, append
	// the task-timeout wrap-up as this round's instruction so Planner only performs
	// final goal assessment and creates no intents.
	tc := taskClockFrom(ctx)
	if tc.Final {
		situational += "\n\n[Final task wrap-up — special instruction for this round, overriding normal planning]: " + resolveTaskTimeoutWrapup("planner")
	}
	// Create this task's working directory at <workDir>/tasks/<taskID> first.
	taskDir := ensureRunDir(p.workDir, taskID, 0)
	ctx = intercept.WithReviewContext(ctx, taskDir, intercept.ReviewBackground{})
	sysBody := plannerSystem(goal, p.workDir, taskDir)
	if p.wantConstraints() {
		sysBody += constraintBlock(ts) // Inject operational constraints to define the exploration boundary.
	}
	system, boundary := deferredSystem(sysBody, def)
	// Planner has no independent wall-clock budget. A task deadline clamps
	// MaxDuration to remaining time so settlement uses the task-timeout prompt for
	// Timeout and the per-run prompt for MaxTurns.
	maxDur, clamped := clampMaxDuration(tc.DeadlineUnix, 0)
	settle := wrapupSettlement("planner", nil)
	if tc.DeadlineUnix > 0 {
		settle = wrapupSettlementForTask("planner", nil, clamped)
	}
	opts := agentcore.Options{
		Provider:        p.prov,
		SystemPrompt:    system,
		DynamicBoundary: boundary,
		Tools:           tools,
		DeferredTools:   def.Deferred,
		UnlockSet:       def.Unlock,
		PermissionMode:  permission.ModeBypass,
		EnableWebFetch:  true, // Route through the recording proxy and trust its CA for re-signed HTTPS certificates.
		WebFetchProxy:   p.proxyAddr,
		WebFetchCACert:  p.proxyCACert,
		// Optional web search. searxng and ddgs need no key; brave-free needs BraveKey; tavily
		// needs TavilyKey. WebSearchProxy is independent of the recording MITM proxy.
		EnableWebSearch:       p.webSearch.Enabled,
		WebSearchBackend:      p.webSearch.Backend,
		SearXNGURL:            p.webSearch.SearXNGURL,
		BraveSearchAPIKey:     p.webSearch.BraveKey,
		TavilySearchAPIKey:    p.webSearch.TavilyKey,
		DeepSeekSearchBaseURL: p.webSearch.DeepSeekBaseURL,
		DeepSeekSearchAPIKey:  p.webSearch.DeepSeekAPIKey,
		DeepSeekSearchModel:   p.webSearch.DeepSeekModel,
		WebSearchProxy:        p.webSearch.Proxy,
		BashEnv:               proxyEnv(p.proxyAddr, p.proxyCACert), // Bash subprocesses use the proxy and trust its CA by default.
		WorkingDir:            taskDir,                              // This task's working directory: <workDir>/tasks/<taskID>.
		ToolOutputDir:         cmdOutDir(taskDir),
		MaxTurns:              p.maxTurns, // 0 = unlimited (configurable in agent management)
		MaxDuration:           maxDur,     // 0 is unlimited; with a deadline, this is the remaining task time.
		Compaction:            compactionConfig(p.compactionWindow()),
		// Planning todos persist across wake-ups so serial chains survive new sessions.
		Todos: p.todoFor(ts.ID()),
		// On this round's turn limit, SDK settlement persists decided add_intent and
		// prove_goal actions and serial-chain TodoWrite notes. It does not end future
		// planning; Planner will be awakened again. Deadline-clamped runs use PromptByReason.
		Settlement:   settle,
		NonStreaming: p.nonStreaming(), // A non-streaming profile uses Provider.Complete.
		MaxTokens:    p.maxTokens(),    // 0 sends no cap and leaves the default to the service.
	}
	if p.tx != nil { // persist raw LLM conversation; one accumulating file per task's planner
		opts.Transcript = p.tx
		opts.SessionID = fmt.Sprintf("exp%d-planner", ts.ID())
	}
	// When enabled, experimental noa manages context compression and persists archives under <workDir>/noa/<sessionID>.
	noaSession := fmt.Sprintf("exp%d-planner", ts.ID())
	enableNoa(&opts, p.noaEnabledFn, p.workDir, noaSession, noaWarn(noaSession))
	// Put newly completed intents, graph state, instructions, and persistent todos
	// into this round's user input. Use an accurate lead depending on whether a
	// concrete change or only a heartbeat/hint/resume triggered the wake-up.
	lead := "A concrete change just occurred; see [Changes that triggered this round] below and plan the next step:"
	if len(triggers) == 0 {
		lead = "This round is a scheduled heartbeat with no concrete change signal; the graph may be unchanged. Review running intents, use steer_work for stalled or drifting work and kill_work for a fundamentally wrong direction, then assess goals and decide whether to add directions:"
		// If a heartbeat finds no open or running intents, exploration has stalled.
		// Explicitly require a new direction rather than wasting a round.
		if active, err := ts.HasActiveIntent(); err == nil && !active {
			lead = "This round is a scheduled heartbeat and there are **no open or running intents**. Exploration has stalled. You must create one or more non-duplicate intents that advance the goal; zero intents is not allowed. First assess the goal from the state below, then add directions immediately if it remains unmet:"
		}
	}
	input := lead + situational + "\n\nAssess goals from the state above. Use prove_goal for each goal only when it is genuinely achieved by target results or a confirmed target vulnerability. **Hard floor: while a goal remains unmet and there are no open or running intents (frontier_open=0 and running_intents is empty), this round must create at least one intent that advances it. With no running or queued work, zero intents stalls the task. Zero new intents is allowed only when open/running work is advancing the goal or the goal is achieved.**" +
		renderPlannerTodos(opts.Todos.List())
	// MaxDuration interrupts a running tool at the wall-clock limit and enters
	// settlement on the live context, so no external hard-context fallback is needed.
	_, _, err = captureRun(ctx, opts, input,
		func(r db.Activity) {
			if emit != nil {
				r.Worker = "planner" // planner activity has no intent_id (it generates them)
				emit(r)
			}
		})
	return tsx.GoalMet, tsx.Reason, err
}
