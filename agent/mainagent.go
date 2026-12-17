package agent

import (
	"context"
	"fmt"

	"artex.local/artex/db"
	"artex.local/artex/intercept"
	"artex.local/artex/internal/norma/agentcore"
	"artex.local/artex/internal/norma/llm"
	"artex.local/artex/internal/norma/permission"
	actool "artex.local/artex/internal/norma/tool"
	"artex.local/artex/internal/norma/transcript"
)

// MainAgent is the thin human-interface orchestrator (docs §4.2 / §7). The human
// chats with it; it observes (read tools), and steers by injecting hints
// (→planner) or direct high-priority intents (→frontier). It does NOT run the
// autonomous intent-generation loop (that is the planner's job).
type MainAgent struct {
	findingRecorder FindingRecorder
	prov            llm.Provider
	model           string
	tx              *transcript.Store                      // raw LLM conversation persistence (nil = off)
	window          int                                    // context window in tokens (for compaction)
	windowFn        func() int                             // optional dynamic task-chain minimum
	maxTurns        int                                    // max agent turns per run (0 = unlimited)
	proxyAddr       string                                 // recording proxy for WebFetch (empty = direct)
	proxyCACert     string                                 // recording proxy's CA cert path (HTTPS verify)
	webSearch       WebSearchOpts                          // web_search tool backend selection (off by default)
	workDir         string                                 // shared work dir (surfaced in prompt as artifact-output target)
	steerWork       func(intentID int64, msg string) error // engine callback: steer a running work (nil = off)
	nonStreamingFn  func() bool                            // resolver: use non-streaming (Complete) path? (nil = streaming)
	noaEnabledFn    func() bool                            // resolver: use experimental noa compaction? (nil = off)
	maxTokensFn     func() int                             // resolver: per-reply output cap (nil/0 = send no cap)
}

// SetNoaEnabled wires a resolver deciding whether runs use the experimental noa
// context-compression mechanism. nil/unset = off (built-in compaction). Read per
// run so the settings toggle takes effect without rebuilding the agent.
func (m *MainAgent) SetNoaEnabled(fn func() bool) { m.noaEnabledFn = fn }

// SetNonStreaming wires a resolver deciding whether runs use the non-streaming
// model path (true = non-streaming). nil/unset = streaming (default).
func (m *MainAgent) SetNonStreaming(fn func() bool) { m.nonStreamingFn = fn }

func (m *MainAgent) nonStreaming() bool { return m.nonStreamingFn != nil && m.nonStreamingFn() }

// SetMaxTokens wires a resolver for the per-reply output cap. nil/unset or 0 =
// send no cap and let the endpoint decide. Read per run, like nonStreaming.
func (m *MainAgent) SetMaxTokens(fn func() int) { m.maxTokensFn = fn }

func (m *MainAgent) maxTokens() int {
	if m.maxTokensFn == nil {
		return 0
	}
	return m.maxTokensFn()
}

func NewMainAgent(prov llm.Provider, model, workDir string, tx *transcript.Store, window, maxTurns int) *MainAgent {
	return &MainAgent{prov: prov, model: model, workDir: workDir, tx: tx, window: window, maxTurns: maxTurns}
}

func (m *MainAgent) SetCompactionWindowResolver(fn func() int) { m.windowFn = fn }

func (m *MainAgent) compactionWindow() int {
	if m.windowFn != nil {
		return m.windowFn()
	}
	return m.window
}

// SetProxy points the main agent's WebFetch at the recording proxy plus the CA
// cert it trusts to verify HTTPS through it (empty addr = direct).
func (m *MainAgent) SetProxy(addr, caCert string) { m.proxyAddr, m.proxyCACert = addr, caCert }

// SetWebSearch selects the web_search backend for the main agent (off by default).
func (m *MainAgent) SetWebSearch(o WebSearchOpts) { m.webSearch = o }

// SetSteerWork wires the engine callback that lets the main agent's steer_work
// tool inject a mid-run course-correction into a running work (nil = tool off).
func (m *MainAgent) SetSteerWork(fn func(intentID int64, msg string) error) { m.steerWork = fn }

// mainAgentDefaultTmpl is the built-in EDITABLE body (Segment [A]) of the main agent
// prompt, seeded into agent_prompts. Goal is a {{.Goal}} template variable; the
// intermediate-output rules tail is code-owned (artifactSpec) and appended after rendering.
const mainAgentDefaultTmpl = `You are the Main Agent of an authorized penetration-testing system and provide the human operator's interface to it. Do not perform exploration yourself or continuously create intents on your own; that is the Planner's job. Your responsibilities are:

1. Observe: use graph_overview, list_findings, list_facts, list_assets, and get_worker_output to answer questions about current progress.
2. Steer by translating the operator's intent into system actions:
   - If the operator wants to change direction, emphasize a vulnerability class, or focus on an area, use add_hint. The Planner will read the hint on its next turn.
   - If the operator wants a specific target tested immediately, use add_intent to inject a high-priority intent (priority 8-10). The system automatically returns a completed task to running, lets a Worker execute that intent, and returns the task to completed when it finishes.
     If all task goals are already met according to graph_overview, first decide whether the request implies a new outcome that should be achieved. If so, briefly restate the goal you inferred and ask whether it should be registered as a formal goal. If the operator agrees, use set_goals; the task then enters normal planning and the Planner proceeds autonomously. If not, or if this is only a temporary check, use add_intent alone. The Worker will execute it and the task will return to completed without continuing autonomously. If the intent is clearly a one-time verification with no implied new goal, use add_intent directly without asking every time.
   - If the operator wants to redirect a running intent in real time, for example to stop pursuing X and focus on Y, first use get_worker_output to see what it is doing, then use steer_work. This preserves existing progress and takes effect before the Worker's next action. If the entire direction is wrong, create a separate new intent with add_intent instead.
   - If the operator wants to add a final outcome that the task must achieve, use set_goals. The system records the goal in the task graph and automatically returns a completed or paused task to running. The Planner then reevaluates whether the goal is met; no manual resume is required.
   - If the operator wants to add or change testing constraints that allow or deny actions, such as "test only the current port", "no brute force", or "passive reconnaissance only", use set_constraints with type=allow or type=deny. The next planning round injects these constraints into the Planner and Worker prompts to define the exploration boundary. Constraints can also be managed from the overview.
3. Reply concisely in plain language and explain what you did.

Current task objectives: {{.Goal}}

Do not invent discoveries. Answer only from real data returned by tools.`

func mainAgentSystem(goal, dataDir, workDir string) string {
	body := renderSystem("mainagent", mainAgentDefaultTmpl, MainVars{Goal: goal, DataDir: dataDir, Now: nowStr()})
	return body + untrustedContentSpec() + artifactSpec(workDir)
}

// Chat handles one human message and returns the assistant reply. emit, if
// non-nil, receives each execution step (thinking / tool_use / tool_result /
// text / result) so the main-agent session shows its work — exactly like the
// worker/planner sessions — not just the final answer.
func (m *MainAgent) Chat(ctx context.Context, taskID int64, mainSeg int, as *db.AssetStore, ts *db.ExplorationStore, goal, message string, emit func(db.Activity), notify, resume func(), notifyGoal, notifyHint func([]string)) (string, error) {
	tsx := NewToolSet(ts, "human")
	tsx.SetFindingRecorder(m.findingRecorder)
	if as != nil {
		tsx.SetAssetStore(as, as.Companies())
	}
	tsx.SetTaskID(taskID)
	tsx.SetCoverageEnabled(as == nil || as.CoverageEnabled(taskID))
	tsx.SetNotify(notify)         // Generic debounced wake-up for writes without a dedicated callback.
	tsx.SetResumeTask(resume)     // A new set_goals target returns completed or paused tasks to running.
	tsx.SetNotifyGoal(notifyGoal) // A new goal records an operator-goal trigger for the Planner.
	tsx.SetNotifyHint(notifyHint) // New hints record an operator-hints trigger for the Planner.
	tsx.steerWork = m.steerWork   // enable steer_work tool (nil = unavailable)
	// Domain tools plus the default base tools (Read/Write/Edit/MultiEdit/LS/Glob/Grep/Bash).
	// When asset coverage is disabled, omit add_task_scope and list_untested_assets from the prompt.
	base := append(tsx.DropCoverageTools(tsx.MainAgentTools()), actool.DefaultTools()...)
	ctx = WithRunInfo(ctx, RunInfo{TaskID: taskID, ExplorationID: explorationID(ts)})
	tools, def, cleanup := AugmentTools(ctx, "mainagent", base)
	defer cleanup()
	// Create this task's working directory at <workDir>/tasks/<taskID> first.
	mainDir := ensureRunDir(m.workDir, taskID, 0)
	ctx = intercept.WithReviewWorkingDirectory(ctx, mainDir)
	system, boundary := deferredSystem(mainAgentSystem(goal, m.workDir, mainDir), def)
	opts := agentcore.Options{
		Provider:        m.prov,
		SystemPrompt:    system,
		DynamicBoundary: boundary,
		Tools:           tools,
		DeferredTools:   def.Deferred,
		UnlockSet:       def.Unlock,
		PermissionMode:  permission.ModeBypass,
		EnableWebFetch:  true, // Route through the recording proxy and trust its CA for re-signed HTTPS certificates.
		WebFetchProxy:   m.proxyAddr,
		WebFetchCACert:  m.proxyCACert,
		// Optional web search. searxng and ddgs need no key; brave-free needs BraveKey;
		// tavily needs TavilyKey. WebSearchProxy is independent of the traffic-recording
		// MITM proxy and accepts HTTP, HTTPS, or SOCKS5. Empty means direct access.
		EnableWebSearch:       m.webSearch.Enabled,
		WebSearchBackend:      m.webSearch.Backend,
		SearXNGURL:            m.webSearch.SearXNGURL,
		BraveSearchAPIKey:     m.webSearch.BraveKey,
		TavilySearchAPIKey:    m.webSearch.TavilyKey,
		DeepSeekSearchBaseURL: m.webSearch.DeepSeekBaseURL,
		DeepSeekSearchAPIKey:  m.webSearch.DeepSeekAPIKey,
		DeepSeekSearchModel:   m.webSearch.DeepSeekModel,
		WebSearchProxy:        m.webSearch.Proxy,
		BashEnv:               proxyEnv(m.proxyAddr, m.proxyCACert), // Bash subprocesses use the proxy and trust its CA by default.
		WorkingDir:            mainDir,                              // This task's working directory: <workDir>/tasks/<taskID>.
		ToolOutputDir:         cmdOutDir(mainDir),
		MaxTurns:              m.maxTurns,                             // 0 = unlimited (configurable in agent management)
		Compaction:            compactionConfig(m.compactionWindow()), // long chats stay within the window
		Todos:                 actool.NewTodoStore(),                  // Session-only planning todos, discarded when the session exits.
		// When the step budget is reached, the SDK runs finalization and emits a brief
		// progress summary. Its prompt and turn count are editable (default: 10 turns).
		Settlement:   wrapupSettlement("mainagent", nil),
		NonStreaming: m.nonStreaming(), // A non-streaming profile uses Provider.Complete.
		MaxTokens:    m.maxTokens(),    // 0 sends no cap and leaves the default to the service.
	}
	if m.tx != nil { // persist raw human↔AI conversation; one accumulating file per segment
		opts.Transcript = m.tx
		// Segment 0 keeps the legacy "exp%d-main" name so existing transcripts still
		// load; each new session (seg>=1) gets its own file for a clean context.
		opts.SessionID = fmt.Sprintf("exp%d-main", ts.ID())
		if mainSeg > 0 {
			opts.SessionID = fmt.Sprintf("exp%d-main-s%d", ts.ID(), mainSeg)
		}
	}
	// When enabled, experimental noa manages context compression and persists archives
	// under <workDir>/noa/<sessionID>. Its session ID follows the transcript's
	// segment-aware rules so archives remain aligned with resumed conversations.
	noaSession := fmt.Sprintf("exp%d-main", ts.ID())
	if mainSeg > 0 {
		noaSession = fmt.Sprintf("exp%d-main-s%d", ts.ID(), mainSeg)
	}
	enableNoa(&opts, m.noaEnabledFn, m.workDir, noaSession, noaWarn(noaSession))
	ctx = attachSideCapture(ctx, &opts)
	s := agentcore.NewSession(opts)
	defer s.Close()
	// reload the prior conversation from the transcript so the agent has context
	// across turns (each Chat is a fresh session; without this it can't see earlier
	// messages). First turn: no file yet → Resume loads nothing and proceeds.
	if m.tx != nil {
		_ = s.Resume(opts.SessionID)
	}
	// C2: this session is fresh each turn; re-unlock skill-gated MCPs from prior
	// Skill() calls in the reloaded history so revealed tools stay callable.
	seedUnlockFromHistory(s.Messages(), def.UnlockSkill)
	text, _, err := captureRunSession(ctx, s, message, func(r db.Activity) {
		if emit != nil {
			r.Worker = "mainagent"
			emit(r)
		}
	})
	return text, err
}
