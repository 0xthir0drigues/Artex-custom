package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"artex.local/artex/db"
	"artex.local/artex/intercept"
	"artex.local/artex/internal/norma/agentcore"
	"artex.local/artex/internal/norma/harness"
	"artex.local/artex/internal/norma/llm"
	"artex.local/artex/internal/norma/permission"
	actool "artex.local/artex/internal/norma/tool"
	"artex.local/artex/internal/norma/transcript"
)

// Worker is an LLM work agent (docs §4.4): it claims ONE intent, completes it
// with real tools (Bash: kali tooling through the recording proxy), writes the
// FACTS it found back into the graph, and stops. It does NOT generate new
// directions (that is the planner's job) and does NOT keep exploring toward the
// goal on its own. Multiple workers run concurrently as goroutines.
// WebSearchOpts is the web-search backend selection the server pushes into each
// agent (planner/worker/main). Enabled=false leaves the web_search tool off.
// Backend is "searxng" (private metasearch), "ddgs" (no key),
// "brave-free" (BraveKey required), "tavily"
// (TavilyKey required), or "deepseek" (DeepSeek* required, filled from the
// active LLM profile). It maps directly onto agentcore.Options.
// Proxy is a dedicated egress proxy for the search request (http/https/socks5),
// independent of the traffic-recording MITM proxy — set it when the search endpoint
// is only reachable via a VPN/SOCKS proxy. Empty = direct.
//
// The DeepSeek backend differs from the other three: it has no directly callable
// search API. Search exists only as the web_search_20250305 server tool in its
// Anthropic-compatible messages API. Each search therefore consumes a model call,
// and DeepSeek sends the search request server-side, bypassing the local proxy and
// traffic recording.
type WebSearchOpts struct {
	Enabled    bool
	Backend    string
	SearXNGURL string
	BraveKey   string
	TavilyKey  string
	Proxy      string
	// DeepSeek fields come from the active LLM configuration, only for the official
	// DeepSeek endpoint in Anthropic format. They are not configured separately.
	DeepSeekBaseURL string
	DeepSeekAPIKey  string
	DeepSeekModel   string
}

type Worker struct {
	findingRecorder FindingRecorder
	prov            llm.Provider
	model           string
	workDir         string
	proxyAddr       string
	proxyCACert     string            // recording proxy's CA cert path (for WebFetch HTTPS verify)
	webSearch       WebSearchOpts     // web_search tool backend selection (off by default)
	tx              *transcript.Store // raw LLM conversation persistence (nil = off)
	window          int               // context window in tokens (for compaction)
	windowFn        func() int        // optional dynamic task-chain minimum
	maxTurns        int               // max agent turns per run (0 = unlimited)
	// runTimeout is the wall-clock budget for the main exploration of one intent
	// (0 = unlimited). When it fires, the run is cut and a settlement round is
	// forced so already-identified facts get written back instead of being lost.
	runTimeout time.Duration
	// extraTools are host-provided tools (e.g. traffic query, oast) appended to
	// the worker's graph write-back tools.
	extraTools []actool.CoreTool
	// injectConstraints resolves whether this task's operation constraints get
	// injected into the worker system prompt. Read per run so the settings toggle
	// takes effect without rebuilding the agent. nil = inject (default).
	injectConstraints func() bool
	// nonStreamingFn resolves whether this run uses the non-streaming (Complete)
	// path. Read per run so a profile/task toggle takes effect without rebuilding
	// the agent. nil = streaming (default).
	nonStreamingFn func() bool
	// noaEnabledFn resolves whether this run uses the experimental noa context-
	// compression mechanism. Read per run, like nonStreaming. nil = off (built-in
	// compaction).
	noaEnabledFn func() bool
	// maxTokensFn resolves the per-reply output cap in tokens, on the same
	// per-run basis. nil or 0 = send no cap and let the endpoint decide.
	maxTokensFn func() int
}

// WorkerSessionID returns the stable transcript key used by a worker intent.
// Worker slots are reusable, so the intent id (rather than work#N) is the
// session identity. Keep this helper public so the Worker message API and UI
// can refer to exactly the conversation that will be resumed.
func WorkerSessionID(explorationID, intentID int64) string {
	return fmt.Sprintf("exp%d-worker-i%d", explorationID, intentID)
}

const (
	workerChatMarkerPrefix       = "<!-- WORKER_CHAT_REQUEST:"
	legacyWorkerChatMarkerPrefix = "<!-- ARTEX_WORKER_CHAT:"
)

func workerChatMarker(requestID string) string {
	return workerChatMarkerPrefix + requestID + " -->"
}

func hasWorkerChatMessage(messages []llm.Message, requestID string) bool {
	marker := workerChatMarker(requestID)
	legacyMarker := legacyWorkerChatMarkerPrefix + requestID + " -->"
	for _, message := range messages {
		if message.Role == llm.RoleUser && (strings.Contains(message.Text(), marker) || strings.Contains(message.Text(), legacyMarker)) {
			return true
		}
	}
	return false
}

// SetNonStreaming wires a resolver deciding whether runs use the non-streaming
// model path (true = non-streaming). nil/unset = streaming (default). Read per
// run so a profile or task-chain toggle takes effect without rebuilding.
func (w *Worker) SetNonStreaming(fn func() bool) { w.nonStreamingFn = fn }

func (w *Worker) nonStreaming() bool { return w.nonStreamingFn != nil && w.nonStreamingFn() }

// SetNoaEnabled wires a resolver deciding whether runs use the experimental noa
// context-compression mechanism. nil/unset = off (built-in compaction). Read per
// run so the settings toggle takes effect without rebuilding the agent.
func (w *Worker) SetNoaEnabled(fn func() bool) { w.noaEnabledFn = fn }

// SetMaxTokens wires a resolver for the per-reply output cap. nil/unset or 0 =
// send no cap and let the endpoint decide. Read per run, like nonStreaming.
func (w *Worker) SetMaxTokens(fn func() int) { w.maxTokensFn = fn }

func (w *Worker) maxTokens() int {
	if w.maxTokensFn == nil {
		return 0
	}
	return w.maxTokensFn()
}

// SetConstraintInject wires a resolver deciding whether this task's operation
// constraints get injected into the worker system prompt. nil = inject (default).
func (w *Worker) SetConstraintInject(fn func() bool) { w.injectConstraints = fn }

// wantConstraints reports whether constraint injection is enabled (default yes).
func (w *Worker) wantConstraints() bool { return w.injectConstraints == nil || w.injectConstraints() }

// SetRunTimeout configures the per-intent wall-clock budget for the main
// exploration (0 = unlimited). When it fires, the SDK settlement phase still runs
// so facts are never lost to a timeout. Safe to call before Execute.
func (w *Worker) SetRunTimeout(run time.Duration) {
	w.runTimeout = run
}

// settleWrapUpPrompt is injected by the SDK settlement phase when a worker hits its
// turn/time budget: stop probing, write back what was found, then end with a
// plain-text one-liner (which becomes this run's displayed result).
const settleWrapUpPrompt = "The run is about to stop because its budget is exhausted. Do not run more commands or probes. First persist every recognized but unwritten result: new assets with insert_assets, exploration conclusions or facts with record_fact, and confirmed vulnerabilities with report_finding. Then finish with **one standalone plain-text sentence** summarizing what you did and the key conclusions. This sentence is displayed as the run result and must be present."

func NewWorker(prov llm.Provider, model, workDir string, tx *transcript.Store, window, maxTurns int, extra ...actool.CoreTool) *Worker {
	return &Worker{prov: prov, model: model, workDir: workDir, tx: tx, window: window, maxTurns: maxTurns, extraTools: extra}
}

// defaultToolsExcept returns actool.DefaultTools() minus the named tools (by
// CoreTool.Name()). Used to trim SDK default tools an agent shouldn't have.
func defaultToolsExcept(exclude ...string) []actool.CoreTool {
	drop := make(map[string]bool, len(exclude))
	for _, n := range exclude {
		drop[n] = true
	}
	all := actool.DefaultTools()
	out := make([]actool.CoreTool, 0, len(all))
	for _, t := range all {
		if !drop[t.Name()] {
			out = append(out, t)
		}
	}
	return out
}

func (w *Worker) SetCompactionWindowResolver(fn func() int) { w.windowFn = fn }

func (w *Worker) compactionWindow() int {
	if w.windowFn != nil {
		return w.windowFn()
	}
	return w.window
}

// SetProxy configures the recording proxy address that workers route target
// traffic through, plus the CA cert path WebFetch trusts to verify HTTPS through
// that MITM proxy. Empty addr disables the hint.
func (w *Worker) SetProxy(addr, caCert string) { w.proxyAddr, w.proxyCACert = addr, caCert }

// SetWebSearch selects the web_search backend for this worker (off by default).
func (w *Worker) SetWebSearch(o WebSearchOpts) { w.webSearch = o }

// proxyEnv builds the Bash-subprocess env that routes child-command HTTP through
// the egress proxy (the recording MITM when capture is on, or the global proxy
// directly when it is off) and, only when a MITM CA is present, makes the common
// toolchain trust it — so tools need no manual -x/--proxy/-k. Each ecosystem reads
// a different CA var (verified empirically): SSL_CERT_FILE→curl/urllib/Go/openssl,
// REQUESTS_CA_BUNDLE→python requests (it ignores SSL_CERT_FILE), CURL_CA_BUNDLE→curl,
// GIT_SSL_CAINFO→git, NODE_EXTRA_CA_CERTS→node; NODE_USE_ENV_PROXY makes Node 24+
// honor the proxy vars. ALL_PROXY is set too so a socks5 egress proxy (which curl
// only reads from ALL_PROXY, not HTTP(S)_PROXY) works in the capture-off path.
// Empty proxyAddr → nil (direct, unchanged env).
func proxyEnv(proxyAddr, caCert string) []string {
	if proxyAddr == "" {
		return nil
	}
	env := []string{
		"HTTP_PROXY=" + proxyAddr, "HTTPS_PROXY=" + proxyAddr,
		"http_proxy=" + proxyAddr, "https_proxy=" + proxyAddr,
		"ALL_PROXY=" + proxyAddr, "all_proxy=" + proxyAddr, // socks5 egress: curl reads only this
		"NODE_USE_ENV_PROXY=1", // Node 24+: honor HTTP(S)_PROXY in built-in fetch/http
	}
	if caCert != "" {
		env = append(env,
			"SSL_CERT_FILE="+caCert,
			"CURL_CA_BUNDLE="+caCert,
			"REQUESTS_CA_BUNDLE="+caCert,
			"GIT_SSL_CAINFO="+caCert,
			"NODE_EXTRA_CA_CERTS="+caCert,
		)
	}
	return env
}

// workerDefaultTmpl is the built-in EDITABLE body (Segment [A]) of the worker system
// prompt, seeded into agent_prompts. The traffic-tool block and intermediate-output rules
// are NOT here — they are code-owned and appended by workerSystem after rendering
// (Segment [B]/[C]), so editing the DB body can never drop them.
const workerDefaultTmpl = `You are the Worker in an authorized penetration-testing system. You receive exactly one intent: a one-sentence exploration direction. Your sole responsibility is to **complete that intent, write discoveries to the knowledge graph, and stop.**

**Hard boundaries:**
1. **Work only on the assigned intent.** If you notice a valuable lead outside it, such as a leaked path, a possible link to another asset, or an entry point for another exploitation chain, mention it briefly in a fact summary for the Planner.
2. An initial obstacle such as a filtered payload, 404, or no injection response does not mean the intent is exhausted. Try the reasonable bypasses within this intent before concluding.
3. Act only within the authorized scope. Any operational constraints at the top of the system prompt have highest priority. Check every command or probe against them before execution, even when the action otherwise belongs to the assigned intent.

**Persist discoveries as you make them.** Only graph records count; thoughts or prose outside the graph do not. Record each result promptly so it is not lost when the turn budget ends. Use the correct graph:
- **New asset or resource -> insert_assets (asset graph):** subdomains, services, endpoints, fingerprints, credentials, and other assets themselves. Register only the asset here. Use record_fact for conclusions or judgments.
- **Exploration conclusion or fact -> record_fact (exploration graph, with intent_id):** combine multiple observations into one fact whenever they support one conclusion. Use a one-sentence summary and put supporting expansion in detail, grounded in actual execution. Do not create one fact per attribute; normally an intent produces one consolidated fact. Use the facts array only for truly independent conclusions that cannot be combined. Record only new information, not a rephrasing of existing facts. Record only what was actually observed. Give concise evidence containing the command and the one or two output lines that best prove it, with fuller context in detail. Set confidence to observed for direct observation or inferred for a reasoned conclusion.
- **Confirmed vulnerability or verified security observation -> report_finding (exploration graph, with evidence and intent_id):** use critical/high/medium/low only when this run actually triggered the issue and obtained reproducible request/response or command-output evidence. Use informational for a verified, security-relevant observation backed by evidence when exploitability or impact was not demonstrated. Ordinary reconnaissance, version banners, and unverified suspicions remain facts/assets rather than informational findings. A version or fingerprint matching a CVE, a parameter that merely looks injectable, or an inference from an external database, changelog, or code diff is not confirmation. Never replace an actual trigger with a CVE lookup or patch-version comparison. If the issue remains plausible but cannot be triggered, record one inferred fact describing the suspicion and why it was not triggered, and leave the decision to the Planner.

After completing the intent, summarize in one sentence what you did and which facts you recorded.`

// workerTrafficBlock is Segment [B]: the traffic-tool note, code-injected only when
// traffic capture (recording) is on — i.e. the traffic_* tools actually exist.
// Gated on recording, NOT on the egress proxy: a global proxy with capture off
// routes traffic but records nothing, so the tools would not be there. Not stored,
// not editable.
func workerTrafficBlock(recording bool) string {
	if !recording {
		return ""
	}
	return "\n\n**Traffic tools:**\n- traffic_search / traffic_get / traffic_blob let you inspect responses and previously accessed resources. **Search recorded traffic before repeating curl against the same URL.** traffic_search requires host and returns only three lightweight index entries by default (id/method/url/status/resp_len, without response content); increase limit explicitly when needed. Use body_contains for full-text substring search across request and response bodies (at least three characters). Use traffic_get(id) for the original record. Very large bodies appear as @blob sha256:<hash>; retrieve them in segments with traffic_blob(hash)."
}

// artifactSpec is Segment [C]: the code-owned, non-editable tail appended to every
// pentest agent's prompt — intermediate artifacts must land in the shared work
// dir, never /tmp. Guaranteed present regardless of how the DB body is edited.
func artifactSpec(dir string) string {
	return "\n\n**Intermediate-output rules:** Write every script, payload, captured response body, temporary dataset, and other intermediate artifact inside this task working directory: " + dir + ". Relative paths resolve there, and this absolute path may also be used. Do not write to /tmp or any other absolute path."
}

// workerArtifactSpec is the worker's Segment [C]: its per-intent run dir is pre-created
// by the engine (ensureRunDir), so it just writes relative paths there — no manual
// mkdir, no cross-worker name collisions.
func workerArtifactSpec(runDir string) string {
	return "\n\n**Intermediate-output rules:** Write every script, payload, captured response body, temporary dataset, and other intermediate artifact inside this intent's dedicated working directory: " + runDir + ". It already exists; use relative paths without recreating it. Do not write to /tmp or any other absolute path."
}

// ensureRunDir builds and creates an agent's working directory under base:
// <base>/tasks/<taskID> for planner/main; <base>/tasks/<taskID>/i<intentID> for a
// worker (intentID<=0 → task dir only). The "tasks/" segment groups per-task dirs
// symmetrically with the chat agent's "sessions/<sessionID>". Best-effort mkdir — on
// failure, writes fail the same way an unwritable CWD would.
func ensureRunDir(base string, taskID, intentID int64) string {
	dir := filepath.Join(base, "tasks", strconv.FormatInt(taskID, 10))
	if intentID > 0 {
		dir = filepath.Join(dir, "i"+strconv.FormatInt(intentID, 10))
	}
	_ = os.MkdirAll(dir, 0o755)
	return dir
}

// cmdOutDir is the SDK large-tool-output spill dir under an agent's run dir.
func cmdOutDir(dir string) string { return filepath.Join(dir, "cmd-output") }

func workerSystem(proxyAddr, caCert, dataDir, runDir string) string {
	body := renderSystem("worker", workerDefaultTmpl, WorkerVars{ProxyAddr: proxyAddr, DataDir: dataDir, Now: nowStr()})
	// caCert is present only when the recording MITM is on, which is exactly when
	// the traffic_* tools are registered — so it gates the traffic-tool note.
	// Optional finding guidance is added for every role after tool resolution.
	return body + untrustedContentSpec() + workerTrafficBlock(caCert != "") + workerArtifactSpec(runDir)
}

// renderIntentTask formats the claimed intent for the worker's launch USER message:
// the intent is the worker's whole job. It used to live in the system prompt; it now
// rides in the first user turn (together with the situational overview) so the system
// prompt stays static/role-only — same move as the planner's situational block.
// intentAssetIDs pulls the intent's target asset ids out of its payload
// (planner's add_intent stores them as a numeric asset_ids array). nil on absence
// or malformed payload.
func intentAssetIDs(intent *db.Node) []int64 {
	if intent == nil {
		return nil
	}
	var p struct {
		AssetIDs []int64 `json:"asset_ids"`
	}
	if err := json.Unmarshal(intent.Payload, &p); err != nil {
		return nil
	}
	return p.AssetIDs
}

func renderIntentTask(intent *db.Node) string {
	return fmt.Sprintf("\n\n[Assigned intent — your only task for this run; work only on it, record results, and stop]:\n%s\nIntent ID: %d (pass it to record_fact and report_finding)", string(intent.Payload), intent.ID)
}

const workerLaunchInstruction = "Begin the assigned intent above. Work only on it, record facts, assets, and findings, then stop."

// workerLaunchInput repeats the run-specific assignment in the first ordinary
// user turn. The Worker also keeps it in the system prompt as a non-compactable
// mandate, but LLM privacy gateways intentionally place system/developer text
// in a non-restorable privileged vault. Mirroring the exact target context here
// gives the request-scoped reversible vault the mapping it needs to restore a
// model-generated tool argument without weakening system-prompt isolation.
func workerLaunchInput(overview, assignment string) string {
	parts := make([]string, 0, 3)
	if overview = strings.TrimSpace(overview); overview != "" {
		parts = append(parts, overview)
	}
	if assignment = strings.TrimSpace(assignment); assignment != "" {
		parts = append(parts, "Assigned intent and target context (mirrors the authoritative system mandate):\n"+assignment)
	}
	parts = append(parts, workerLaunchInstruction)
	return strings.Join(parts, "\n\n")
}

// renderWorkerGraphOverview folds the global situational snapshot into the worker's
// launch USER message for AWARENESS ONLY. The framing is deliberately strong: the overview
// must NOT widen the worker's job — it still does only its assigned intent. Its sole
// purpose is letting the worker read context (existing facts/assets/hints)
// so it avoids redundant work and doesn't re-derive what others already found.
func renderWorkerGraphOverview(data map[string]any) string {
	// Coverage helps the Planner decide what is undertested or whether to broaden
	// scope, which conflicts with the Worker's boundary of following only its
	// assigned intent. Remove it from this Worker's private map without affecting
	// the Planner's view.
	delete(data, "coverage")
	b, err := json.Marshal(data)
	if err != nil {
		return "" // fall back silently: the worker just won't have the global context
	}
	return "\n\n[Global exploration overview — read-only context for placing this intent in the broader task]:\n" +
		"The overview below prevents duplicate work and helps relate this intent to global findings.\n" +
		"**Divergent thinking is useful:** think deeply and make connections while exploring this intent, but do not execute another intent; the Planner assigns that work to other Workers. Record any valuable cross-asset link, possible entry point for another exploitation chain, or global concern as a fact for the Planner. Reporting such leads is an important output.\n" +
		string(b)
}

// Execute runs one intent. hooks (the per-task Guard) gates every tool call; may
// be nil. emit, if non-nil, receives one ActivityRecord per execution step.
// notifyFinding, if non-nil, is called (intentID, summary) when this worker writes
// a finding (report_finding) so the task's planner wakes mid-flight — with context
// on which intent found what — instead of waiting for the worker to finish.
// Returns the terminal reason (so the engine can distinguish completed vs
// max_turns) and a per-kind breakdown of what was written back (so an intent that
// explored but persisted nothing isn't mistaken for done, and the engine can log
// facts/assets/findings separately instead of lumping them under "facts").
func (w *Worker) Execute(ctx context.Context, name string, taskID int64, as *db.AssetStore, ts *db.ExplorationStore, intent *db.Node, hooks harness.HookRunner, emit func(db.Activity), enr EnrichTrigger, notifyFinding func(int64, string)) (harness.TerminalReason, WriteCounts, error) {
	return w.execute(ctx, name, taskID, as, ts, intent, hooks, emit, enr, notifyFinding, "", "")
}

// ExecuteWithMessage runs the next turn in the same intent conversation with a
// human-authored message. The HTTP handler does not edit the transcript;
// agentcore records the message as a normal user turn when this Worker starts.
// This keeps Worker continuation identical to the regular agent chat flow.
func (w *Worker) ExecuteWithMessage(ctx context.Context, name string, taskID int64, as *db.AssetStore, ts *db.ExplorationStore, intent *db.Node, hooks harness.HookRunner, emit func(db.Activity), enr EnrichTrigger, notifyFinding func(int64, string), requestID, message string) (harness.TerminalReason, WriteCounts, error) {
	return w.execute(ctx, name, taskID, as, ts, intent, hooks, emit, enr, notifyFinding, strings.TrimSpace(requestID), strings.TrimSpace(message))
}

func (w *Worker) execute(ctx context.Context, name string, taskID int64, as *db.AssetStore, ts *db.ExplorationStore, intent *db.Node, hooks harness.HookRunner, emit func(db.Activity), enr EnrichTrigger, notifyFinding func(int64, string), requestID, message string) (harness.TerminalReason, WriteCounts, error) {
	tsx := NewToolSet(ts, name)
	tsx.SetFindingRecorder(w.findingRecorder)
	tsx.SetTaskID(taskID)
	coverageEnabled := as == nil || as.CoverageEnabled(taskID)
	tsx.SetCoverageEnabled(coverageEnabled)
	if as != nil {
		tsx.SetAssetStore(as, as.Companies())
	}
	tsx.SetOwnerNode(intent.ID)         // assets this worker discovers anchor to its intent → visible to the task
	tsx.SetEnrich(enr)                  // async DNS/HTTP auto-completion for assets this worker writes
	tsx.SetNotifyFinding(notifyFinding) // Wake the Planner immediately with the originating intent and finding.
	// base = built-in worker tools ∪ host tools (traffic) ∪ default tools (incl. Bash);
	// then augment with the agent's visible skills/MCP. During the SDK settlement
	// phase, Bash is hidden via Settlement.DisabledTools (no local gating needed).
	base := append(tsx.WorkerTools(), w.extraTools...)
	// Worker deliberately excludes MultiEdit, Glob, and Grep. It uses Edit for
	// precise changes and Bash grep/find for search, reducing low-value tool calls.
	// Other SDK defaults (Read/Write/Edit/LS/Bash/Sleep) remain available.
	base = append(base, defaultToolsExcept("MultiEdit", "Glob", "Grep")...)
	ctx = WithRunInfo(ctx, RunInfo{TaskID: taskID, ExplorationID: explorationID(ts), IntentID: intent.ID})
	tools, def, cleanup := AugmentTools(ctx, "worker", base)
	defer cleanup()

	// The intent is the Worker's sole invariant responsibility, so place it, its
	// launch instruction, and its target-asset data in the system prompt. The system
	// prompt is rebuilt for every run and cannot be compacted away, keeping the
	// intent present in long or resumed runs. This sacrifices cross-intent prompt
	// caching, intentionally: losing the mandate is more costly than extra tokens.
	// Unlike Planner, which creates intents and has no single mandate, Worker does.
	// The initial user message mirrors the assignment for reversible gateway
	// pseudonymization; the system copy remains authoritative if history compacts.
	// The engine creates this intent's directory at <workDir>/tasks/<taskID>/i<intentID>.
	runDir := ensureRunDir(w.workDir, taskID, intent.ID)
	// The run-wide intent is not the current tool action. Do not forward it or
	// inherit a parent run's background into the action reviewer.
	ctx = intercept.WithReviewContext(ctx, runDir, intercept.ReviewBackground{})
	overview := renderWorkerGraphOverview(tsx.graphOverviewData())
	sysBody := workerSystem(w.proxyAddr, w.proxyCACert, w.workDir, runDir)
	if w.wantConstraints() {
		sysBody += constraintBlock(ts) // Inject operational constraints for strict Worker enforcement.
	}
	// Build the run-specific assignment once. It remains authoritative in the
	// system prompt and is mirrored in the first user turn for the reversible
	// privacy vault (see workerLaunchInput).
	assignment := renderIntentTask(intent)
	if as != nil {
		if ids := intentAssetIDs(intent); len(ids) > 0 {
			if assets, err := as.GetByIDs(ids); err == nil && len(assets) > 0 {
				if b, err := json.Marshal(assets); err == nil {
					assignment += "\n\nTarget assets corresponding to this intent's asset_ids:\n" + string(b)
				}
				// Explicit intent assets enter the task's test scope at the same conservative
				// granularity as insertAssets. ON CONFLICT DO NOTHING and uq_task_scope make
				// reruns and retries idempotent. Disabled asset coverage stops accumulating scope.
				if coverageEnabled {
					for _, a := range assets {
						_ = as.AddAutoScope(taskID, a.Type, a.Domain, a.URL, a.IP)
					}
				}
			}
		}
	}
	sysBody += assignment + "\n\n" + workerLaunchInstruction
	system, boundary := deferredSystem(sysBody, def)
	// The task deadline from ctx constrains this run's wall-clock budget and selects its wrap-up prompt.
	tc := taskClockFrom(ctx)
	maxDur, clamped := clampMaxDuration(tc.DeadlineUnix, w.runTimeout)
	settle := wrapupSettlement("worker", []string{"Bash"})
	if tc.DeadlineUnix > 0 {
		settle = wrapupSettlementForTask("worker", []string{"Bash"}, clamped)
	}
	opts := agentcore.Options{
		Provider:        w.prov,
		SystemPrompt:    system,
		DynamicBoundary: boundary,
		Tools:           tools,
		DeferredTools:   def.Deferred,
		UnlockSet:       def.Unlock,
		PermissionMode:  permission.ModeBypass,
		// Route WebFetch through the recording proxy like curl. Trust its CA so
		// re-signed HTTPS certificates validate normally rather than disabling validation.
		EnableWebFetch: true,
		WebFetchProxy:  w.proxyAddr,
		WebFetchCACert: w.proxyCACert,
		// Optional web search. searxng and ddgs need no key; brave-free needs BraveKey; tavily
		// needs TavilyKey. WebSearchProxy is independent of the recording MITM proxy.
		// It supports HTTP/HTTPS/SOCKS5; empty means direct access.
		EnableWebSearch:       w.webSearch.Enabled,
		WebSearchBackend:      w.webSearch.Backend,
		SearXNGURL:            w.webSearch.SearXNGURL,
		BraveSearchAPIKey:     w.webSearch.BraveKey,
		TavilySearchAPIKey:    w.webSearch.TavilyKey,
		DeepSeekSearchBaseURL: w.webSearch.DeepSeekBaseURL,
		DeepSeekSearchAPIKey:  w.webSearch.DeepSeekAPIKey,
		DeepSeekSearchModel:   w.webSearch.DeepSeekModel,
		WebSearchProxy:        w.webSearch.Proxy,
		// Bash HTTP subprocesses use the recording proxy and trust its CA by default.
		BashEnv:    proxyEnv(w.proxyAddr, w.proxyCACert),
		WorkingDir: runDir,
		MaxTurns:   w.maxTurns, // 0 = unlimited (configurable in agent management)
		// Wall-clock budget checked at turn boundaries without interrupting mid-turn;
		// zero is unlimited. A task deadline clamps it to the lesser of the run budget
		// and remaining task time so settlement begins naturally at the deadline.
		MaxDuration: maxDur,
		// On a turn or duration limit, the SDK runs settlement with Bash hidden and
		// persists recognized results. When task-deadline clamped, PromptByReason uses
		// the task-timeout prompt for Timeout and the per-run prompt for MaxTurns.
		Settlement: settle,
		// large tool output spills to cmd-output/ with a head + pointer (SDK tool.Capture);
		// full output preserved on disk. The SDK default truncation limit is 30,000 characters.
		ToolOutputDir: cmdOutDir(runDir),
		Compaction:    compactionConfig(w.compactionWindow()), // long tool-heavy runs stay within the window
		Todos:         actool.NewTodoStore(),                  // Session-only planning todos, discarded on exit.
		NonStreaming:  w.nonStreaming(),                       // A non-streaming profile uses Provider.Complete.
		MaxTokens:     w.maxTokens(),                          // 0 sends no cap and leaves the default to the service.
	}
	if hooks != nil { // typed-nil guard: only set when concrete (avoids harness panic)
		opts.Hooks = hooks
	}
	if w.tx != nil { // persist raw LLM conversation; one file per worked intent
		opts.Transcript = w.tx
		opts.SessionID = WorkerSessionID(ts.ID(), intent.ID)
	}
	intentID := intent.ID
	emitWrap := func(r db.Activity) {
		if emit != nil {
			r.NodeID, r.Worker = &intentID, name
			emit(r)
		}
	}
	// Repeat the assignment in a normal user turn so privacy gateways can bind
	// pseudonyms to the response vault. This also guarantees a non-empty launch
	// message when the global overview is unavailable.
	input := workerLaunchInput(overview, assignment)

	// When enabled, experimental noa manages context compression and persists archives under <workDir>/noa/<sessionID>.
	noaSession := WorkerSessionID(ts.ID(), intent.ID)
	enableNoa(&opts, w.noaEnabledFn, w.workDir, noaSession, noaWarn(noaSession))
	ctx = attachSideCapture(ctx, &opts)
	s := agentcore.NewSession(opts)
	defer s.Close() // release the session's background-task manager (temp dir + processes)

	// Resume prior conversation if this intent was paused/blocked/exhausted and is
	// being re-run. The transcript ID is deterministic per intent, so if a prior
	// session exists the worker continues from where it left off instead of
	// restarting from scratch.
	alreadyRecorded := false
	if w.tx != nil {
		_ = s.Resume(opts.SessionID)
		alreadyRecorded = requestID != "" && hasWorkerChatMessage(s.Messages(), requestID)
		if len(s.Messages()) > 0 && message == "" {
			seedUnlockFromHistory(s.Messages(), def.UnlockSkill)
			input = "Continue execution."
		} else if len(s.Messages()) > 0 {
			seedUnlockFromHistory(s.Messages(), def.UnlockSkill)
		}
	}
	if message != "" {
		if alreadyRecorded {
			input = "Continue the intent from the previous operator message. Do not repeat completed actions."
		} else if len(s.Messages()) > 0 {
			input = workerChatMarker(requestID) + "\n[New intent from the operator]\n" + message +
				"\n\nExecute this operator instruction now. After completing it, use context to decide whether the original task needs to continue."
		} else {
			input += "\n\n" + workerChatMarker(requestID) + "\n[New intent from the operator]\n" + message +
				"\n\nPrioritize this operator instruction."
		}
	}

	// Budgets + settlement are owned by the SDK (MaxTurns/MaxDuration + Settlement):
	// on hit it runs a wrap-up turn and finishes with ReasonMaxTurns/ReasonTimeout.
	// MaxDuration now interrupts an in-flight tool at the wall-clock deadline and
	// enters the wrap-up phase on the live ctx, so a run whose tool overran the budget
	// still settles (no external hard-timeout backstop needed). ctx itself carries only
	// pause / planner kill / shutdown, which the engine distinguishes and re-queues/stops.
	_, reason, err := captureRunSession(ctx, s, input, emitWrap)
	return reason, tsx.Writes(), err
}
