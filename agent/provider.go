// Package agent wires real LLM-driven planner and work agents (on top of the
// agent-core SDK) to the dual SQLite graph. See the Artex architecture design.
// §4.3 (planner) and §4.4 (work agent).
//
// Provider configuration is resolved exclusively from the operator-managed
// LiteLLM gateway. Artex never accepts or stores upstream provider credentials.
package agent

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"
	"time"

	"artex.local/artex/internal/norma/agentcore"
	"artex.local/artex/internal/norma/compaction"
	"artex.local/artex/internal/norma/llm"
	acperm "artex.local/artex/internal/norma/permission"
	"artex.local/artex/internal/norma/transcript"
	"artex.local/artex/llmrec"
)

// Config describes the LLM backend resolved from the environment.
type Config struct {
	Format  llm.Format
	BaseURL string
	APIKey  string
	Model   string
	// Proxy routes all LLM requests through the given proxy URL (http/https/socks5,
	// optionally with user:pass@ credentials). Empty means direct — it does NOT
	// fall back to the standard *_PROXY environment variables.
	Proxy string
	// RatePerSecond / RatePerMinute cap the shared request rate across ALL agents
	// using the provider (0 = that window unlimited).
	RatePerSecond float64
	RatePerMinute float64
	// ContextWindowK is the model's context window in K tokens (user-configured),
	// used to size compaction thresholds. 0 = default; see CompactionWindow.
	ContextWindowK int
	// ThinkingType independently controls the reasoning toggle field (thinking.type):
	// "" omits it for compatibility with models that do not support the field;
	// "disabled" explicitly disables it; "enabled" enables it. It is independent
	// of ReasoningEffort because some APIs activate reasoning through effort alone.
	ThinkingType string
	// ReasoningEffort independently controls reasoning intensity. "" omits the
	// field; supported values are low, medium, high, xhigh, and max. OpenAI maps it
	// to top-level reasoning_effort; Anthropic maps it to output_config.effort.
	ReasoningEffort string
	// Stream controls whether this profile uses the streaming SSE API. true uses
	// streaming; false sends stream:false, receives one complete JSON response, and
	// uses Provider.Complete. Non-streaming can avoid broken gateway SSE behavior
	// such as empty frames or dropped reasoning fields, at the cost of real-time
	// progress updates and token accounting. Maps to Options.NonStreaming = !Stream.
	Stream bool
	// MaxTokens is the per-reply output limit. 0 omits the field and lets the
	// service choose its default. Unlike ContextWindowK, which is local model
	// capacity used only for compaction thresholds, this value is sent on each request.
	MaxTokens int
	// MaxTokensField selects the request field used for MaxTokens for format=openai.
	// "" uses max_tokens; "max_completion_tokens" uses the newer field. OpenAI
	// reasoning models accept only the latter, while many compatible gateways
	// accept only the former, so the endpoint owner must choose explicitly.
	MaxTokensField string
	// SessionHeaderKey, when non-empty, adds a custom HTTP header to each LLM
	// request. Its name is this value and its value is the current session ID (for
	// example conv-<id> for chat or exp<x>-worker-i<intent> for Worker). Some
	// gateways use it for prompt caching or sticky routing. Empty omits the header.
	// transcript.WithSessionID stores the value in request context for the round
	// tripper, allowing a shared provider to send a different value per session.
	SessionHeaderKey string
	// Retry contains resolved retry settings: profile overrides, then global policy,
	// then built-in defaults, resolved by the server. See RetryConfig; zero values
	// retain all built-in defaults.
	Retry RetryConfig
}

// RetryConfig carries retry settings with an LLM configuration. Attempt counts
// use consistent semantics: 0 uses the built-in count, a negative value disables
// that retry layer, and a positive value sets the count. For intervals, 0 keeps
// the layer's exponential backoff and a positive value uses a fixed interval.
type RetryConfig struct {
	// ConnectAttempts/ConnectInterval configure SDK connection retries for resets,
	// timeouts, 429/5xx responses, and failures before streaming starts. They map
	// to llm.Config.MaxRetries/RetryInterval. Default: 3 attempts, exponential
	// backoff from 0.5 seconds capped at 8 seconds.
	ConnectAttempts int
	ConnectInterval time.Duration
	// EmptyAttempts/EmptyInterval configure SDK retries for a completed response
	// with no content blocks (OpenAI format only). They map to EmptyResponseRetries
	// and EmptyResponseInterval. Default: 2 attempts with the same backoff pattern.
	EmptyAttempts int
	EmptyInterval time.Duration
	// StreamAttempts/StreamInterval configure an Artex retry layer above the SDK.
	// It replays disconnects, overloads, or in-stream 429 responses only before any
	// output reaches the caller. server/task_llm.go consumes it. Default: 2 attempts,
	// exponential backoff from 0.5 seconds capped at 4 seconds.
	StreamAttempts int
	StreamInterval time.Duration
}

// compaction window resolution bounds (in K tokens). Below the floor the
// threshold math (window − summary reserve − buffer) would go non-positive and
// compaction would fire every turn; above the cap it would never fire.
const (
	defaultWindowK = 200  // unset → assume a 200K window (Claude default)
	minWindowK     = 32   // floor so effectiveWindow stays comfortably positive
	maxWindowK     = 1000 // cap at 1M tokens (user request)
)

// CompactionWindow returns the model context window in TOKENS for compaction
// thresholds, resolved from the user-configured size (ContextWindowK). 0/unset →
// a 200K default; otherwise clamped to [32K, 1M] so compaction stays effective.
func (c Config) CompactionWindow() int {
	k := c.ContextWindowK
	if k <= 0 {
		k = defaultWindowK
	}
	if k < minWindowK {
		k = minWindowK
	}
	if k > maxWindowK {
		k = maxWindowK
	}
	return k * 1000
}

// compactionConfig builds the agent-core compaction config for a context window
// in tokens. agentcore.NewSession wires the summarizer (same provider) when this
// is set on Options.Compaction.
func compactionConfig(windowTokens int) *compaction.Config {
	if windowTokens <= 0 {
		windowTokens = defaultWindowK * 1000
	}
	return &compaction.Config{ContextWindow: windowTokens}
}

// FromEnv resolves the mandatory LiteLLM gateway configuration.
func FromEnv() (Config, bool) {
	c, err := ApplyGatewayPolicy(Config{Stream: !isFalsy(os.Getenv("ARTEX_LLM_STREAM"))})
	return c, err == nil
}

// GatewaySettings returns the non-secret gateway endpoint and the first
// enabled logical route. Provider configuration remains owned by LiteLLM.
func GatewaySettings() (baseURL, model string) {
	models := GatewayModels()
	if len(models) > 0 {
		model = models[0]
	}
	return strings.TrimRight(strings.TrimSpace(os.Getenv("ARTEX_LLM_GATEWAY_URL")), "/"), model
}

// GatewayModels reads the exact route manifest produced by gateway-key-init
// after querying LiteLLM. It is both the UI catalogue and the policy allowlist.
func GatewayModels() []string {
	path := strings.TrimSpace(os.Getenv("ARTEX_LLM_GATEWAY_MODELS_FILE"))
	if path == "" {
		path = "/run/artex-gateway/models"
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	seen := make(map[string]bool)
	models := make([]string, 0, 3)
	allowed := map[string]bool{
		"artex-deepseek": true,
		"artex-codex":    true,
		"artex-local":    true,
	}
	for _, raw := range strings.Fields(string(b)) {
		model := strings.TrimSpace(raw)
		if allowed[model] && !seen[model] {
			seen[model] = true
			models = append(models, model)
		}
	}
	return models
}

// GatewayModelAllowed reports whether model is an operator-approved LiteLLM
// alias. Empty means the configured default route.
func GatewayModelAllowed(model string) bool {
	model = strings.TrimSpace(model)
	if model == "" {
		_, model = GatewaySettings()
	}
	for _, candidate := range GatewayModels() {
		if model == candidate {
			return true
		}
	}
	return false
}

// ApplyGatewayPolicy makes a configuration safe for gateway-only operation.
// The virtual key may be injected directly or mounted as a read-only file. The
// file form is preferred by Compose because it keeps the key out of the Artex
// service environment and `docker inspect` output.
func ApplyGatewayPolicy(c Config) (Config, error) {
	baseURL, defaultModel := GatewaySettings()
	if baseURL == "" {
		return Config{}, fmt.Errorf("ARTEX_LLM_GATEWAY_URL is required")
	}
	u, err := url.Parse(baseURL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil || u.Fragment != "" {
		return Config{}, fmt.Errorf("ARTEX_LLM_GATEWAY_URL must be an absolute http(s) URL without credentials or fragment")
	}
	if defaultModel == "" {
		return Config{}, fmt.Errorf("LiteLLM gateway route manifest is empty")
	}
	model := strings.TrimSpace(c.Model)
	if model == "" {
		model = defaultModel
	}
	if !GatewayModelAllowed(model) {
		// Profiles imported from old Artex versions can contain arbitrary provider
		// model names. They are policy-only records now, so normalize them to the
		// default managed alias instead of making startup unavailable.
		model = defaultModel
	}
	key := strings.TrimSpace(os.Getenv("ARTEX_LLM_GATEWAY_API_KEY"))
	if path := strings.TrimSpace(os.Getenv("ARTEX_LLM_GATEWAY_API_KEY_FILE")); path != "" {
		b, readErr := os.ReadFile(path)
		if readErr != nil {
			return Config{}, fmt.Errorf("read gateway API key: %w", readErr)
		}
		key = strings.TrimSpace(string(b))
	}
	if key == "" {
		return Config{}, fmt.Errorf("gateway virtual API key is empty")
	}
	c.Format = llm.FormatOpenAI
	c.BaseURL = baseURL
	c.APIKey = key
	c.Model = model
	c.Proxy = ""
	// LiteLLM's reversible shield has a complete-response restoration path for
	// tool-call arguments. Streaming restoration depends on every provider and
	// gateway preserving fragmented argument deltas exactly; a missed fragment
	// can otherwise reach an executor as an unresolved ref_* hostname. Keep
	// agent calls atomic while pseudonymization is enabled. Operators recover
	// streaming automatically by disabling pseudonymization at the gateway.
	if !isFalsy(os.Getenv("ARTEX_LLM_PSEUDONYMIZATION_ENABLED")) {
		c.Stream = false
	}
	return c, nil
}

// isFalsy reports whether an env-var string explicitly requests "off". Empty or
// unrecognized → false (so an unset var keeps the streaming default).
func isFalsy(s string) bool {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "0", "false", "off", "no":
		return true
	}
	return false
}

// Provider returns the short provider name ("anthropic"/"openai").
func (c Config) Provider() string {
	switch c.Format {
	case llm.FormatOpenAI:
		return "openai"
	case llm.FormatOpenAIResponses:
		return "openai-responses"
	}
	return "anthropic"
}

// NewProvider builds an llm.Provider from the config. When a rate is set, the
// limiter lives on the single provider instance — so planner + all workers +
// main agent (which share this provider) are bounded by one shared rate limit.
func (c Config) NewProvider() (llm.Provider, error) {
	var err error
	c, err = ApplyGatewayPolicy(c)
	if err != nil {
		return nil, err
	}
	client, err := quotaAwareHTTPClient(c.Proxy, c.SessionHeaderKey)
	if err != nil {
		return nil, err
	}
	lc := llm.Config{
		Format:     c.Format,
		BaseURL:    c.BaseURL,
		APIKey:     c.APIKey,
		Model:      c.Model,
		HTTPClient: client,
	}
	// Pass through the reasoning toggle and intensity independently. Empty omits a
	// field, so either, both, or neither may be sent.
	lc.ThinkingType = c.ThinkingType
	lc.ReasoningEffort = c.ReasoningEffort
	// Select the output-limit field name; empty means max_tokens. The value is sent
	// per round through agentcore.Options.MaxTokens; the provider only chooses its key.
	lc.MaxTokensField = c.MaxTokensField
	// Retry settings use SDK semantics and pass through unchanged: count 0 is the
	// default, negative disables, and interval 0 uses exponential backoff.
	lc.MaxRetries = c.Retry.ConnectAttempts
	lc.RetryInterval = c.Retry.ConnectInterval
	lc.EmptyResponseRetries = c.Retry.EmptyAttempts
	lc.EmptyResponseInterval = c.Retry.EmptyInterval
	if c.RatePerSecond > 0 || c.RatePerMinute > 0 {
		lc.RateLimit = &llm.RateLimit{PerSecond: c.RatePerSecond, PerMinute: c.RatePerMinute}
	}
	return llm.NewProvider(lc)
}

// IsQuotaExhaustedMessage deliberately recognizes only explicit balance,
// billing, credit, or quota-exhaustion signals. Generic 429/rate-limit text,
// authentication failures, network errors, and server failures are excluded.
var nonFailoverHTTPStatus = regexp.MustCompile(`(?:status(?:\s+code)?|http(?:\s+status)?)\s*[=:]?\s*(?:401|403|5\d\d)\b`)
var transientQuotaLimit = regexp.MustCompile(`(?i)(?:\b(?:rpm|tpm|rpd|qps)\b|quota[_\s-]*metric|rate[_\s-]*limit|too many requests|(?:requests?|tokens?)\s+(?:per|/)\s*(?:second|minute)|(?:per|/)\s*(?:second|minute)\s+(?:requests?|tokens?)|generate[_\s-]*requests[_\s-]*per[_\s-]*(?:minute|second)|tokens?[_\s-]*per[_\s-]*(?:minute|second))`)

func IsQuotaExhaustedMessage(message string) bool {
	message = strings.ToLower(message)
	// Authentication/authorization and provider-side 5xx failures never rotate,
	// even when a gateway happens to echo a quota-looking phrase in the body.
	if nonFailoverHTTPStatus.MatchString(message) {
		return false
	}
	// Provider APIs frequently describe an ordinary rate limit as "quota
	// exceeded", especially Google-style responses containing a quota metric.
	// These limits recover with time and must stay on the current provider.
	if transientQuotaLimit.MatchString(message) {
		return false
	}
	markers := []string{
		"insufficient_quota", "quota_exceeded", "quota exceeded", "quota exhausted",
		"exceeded your current quota", "billing_hard_limit_reached",
		"billing hard limit", "billing_not_active", "credit balance", "insufficient credit",
		"insufficient balance", "balance is insufficient", "balance is too low", "payment required", "status 402",
		"\u4f59\u989d\u4e0d\u8db3", "\u989d\u5ea6\u4e0d\u8db3", "\u989d\u5ea6\u5df2\u7528\u5c3d", "\u6b20\u8d39",
	}
	for _, marker := range markers {
		if strings.Contains(message, marker) {
			return true
		}
	}
	// gRPC RESOURCE_EXHAUSTED is overloaded for both account quota and ordinary
	// request-rate limiting. Preserve it as an explicit exhaustion signal only
	// when the same error does not identify a transient rate limit.
	return strings.Contains(message, "resource_exhausted") &&
		!strings.Contains(message, "rate limit") &&
		!strings.Contains(message, "too many requests")
}

// quotaAwareTransport preserves Norma's normal retry behavior except for a 429
// whose body explicitly says the account quota/balance is exhausted. Norma's
// retry loop treats every 429 as transient; normalizing only that response to
// 402 lets a task router fail over immediately while retaining the original
// response body for provider-specific classification and audit logs.
type quotaAwareTransport struct {
	base http.RoundTripper
	// sessionHeaderKey, when non-empty, is the HTTP header name each request
	// carries; its value is the session id read from the request context. Empty
	// disables it. See Config.SessionHeaderKey.
	sessionHeaderKey string
}

func (t quotaAwareTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	// Custom session-id header: name is user-configured, value is THIS run's
	// session id (norma stashes it on the context via transcript.WithSessionID).
	// Stable across a session's turns and distinct across sessions — exactly what
	// a session-keyed prompt cache wants. Skipped when no session id is present.
	if t.sessionHeaderKey != "" {
		if sid := transcript.SessionIDFrom(req.Context()); sid != "" {
			req.Header.Set(t.sessionHeaderKey, sid)
		}
	}
	// When LLM recording is on, the Recorder puts a Capture on the context so the
	// raw wire bodies can be persisted. This is the only layer that still sees
	// them: norma builds the request body internally and decodes the SSE response
	// before either reaches the recorder.
	capt := llmrec.CaptureFrom(req.Context())
	capt.SetRequest(requestBodySnapshot(req))

	resp, err := t.base.RoundTrip(req)
	if err != nil || resp == nil {
		return resp, err
	}
	// Tee rather than read: a 200 is an SSE stream that must keep streaming. The
	// 429 branch below reads through this wrapper, so its body lands in the
	// capture before being replaced.
	resp.Body = capt.TeeResponse(resp.StatusCode, resp.Body)

	if resp.StatusCode != http.StatusTooManyRequests {
		return resp, nil
	}
	body, readErr := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	resp.Body = io.NopCloser(bytes.NewReader(body))
	resp.ContentLength = int64(len(body))
	if readErr != nil {
		return resp, nil
	}
	if IsQuotaExhaustedMessage(string(body)) {
		resp.StatusCode = http.StatusPaymentRequired
		resp.Status = "402 Payment Required"
	}
	return resp, nil
}

// requestBodySnapshot copies an outgoing request body without consuming it.
// norma builds every model request from a *bytes.Reader, so net/http populates
// GetBody and the copy has no effect on what gets sent.
func requestBodySnapshot(req *http.Request) string {
	if req.GetBody == nil {
		return ""
	}
	rc, err := req.GetBody()
	if err != nil {
		return ""
	}
	defer rc.Close()
	b, err := io.ReadAll(rc)
	if err != nil {
		return ""
	}
	return string(b)
}

func quotaAwareHTTPClient(proxy, sessionHeaderKey string) (*http.Client, error) {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	proxy = strings.TrimSpace(proxy)
	if proxy == "" {
		transport.Proxy = nil // Empty means direct access; do not fall back to HTTP_PROXY/HTTPS_PROXY.
	} else {
		proxyURL, err := url.Parse(proxy)
		if err != nil {
			return nil, fmt.Errorf("llm: invalid proxy %q: %w", proxy, err)
		}
		switch proxyURL.Scheme {
		case "http", "https", "socks5":
		case "":
			return nil, fmt.Errorf("llm: proxy %q missing scheme (use http://, https:// or socks5://)", proxy)
		default:
			return nil, fmt.Errorf("llm: unsupported proxy scheme %q (use http, https or socks5)", proxyURL.Scheme)
		}
		transport.Proxy = http.ProxyURL(proxyURL)
	}
	return &http.Client{Transport: quotaAwareTransport{base: transport, sessionHeaderKey: strings.TrimSpace(sessionHeaderKey)}}, nil
}

// logTestConnection prints the raw HTTP status code(s) and response body of a
// connection test to the server log, so "Test connection" leaves a diagnosable trail of
// exactly what the gateway returned — 401 bodies, quota text, empty frames — not
// just the collapsed ok/err the UI shows. Bodies are clipped to keep a chatty
// SSE stream from flooding the log.
func logTestConnection(c Config, capt *llmrec.Capture) {
	attempts := capt.Attempts()
	if len(attempts) == 0 {
		log.Printf("[llm-test] %s / %s @ %s — no HTTP request was sent (configuration parsing or connection setup failed)",
			c.Provider(), c.Model, c.BaseURL)
		return
	}
	for i, a := range attempts {
		log.Printf("[llm-test] %s / %s @ %s — attempt %d/%d HTTP %d\nResponse body: %s",
			c.Provider(), c.Model, c.BaseURL, i+1, len(attempts), a.Status, clipBody(a.Body))
	}
}

// clipBody trims a wire body for logging. 4K is plenty to show an error JSON or
// the head of an SSE stream while bounding a runaway response.
func clipBody(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return "(Empty)"
	}
	const max = 4096
	if len(s) > max {
		return s[:max] + fmt.Sprintf("… (truncated; %d bytes total)", len(s))
	}
	return s
}

// TestConnection makes a minimal real completion to verify the provider/model/
// endpoint/key actually work. Returns the round-trip latency and the model's
// reply text.
func TestConnection(ctx context.Context, c Config) (time.Duration, string, error) {
	// NewProvider applies the gateway policy to a copy. Stream, model and the
	// log fields below must see that result, not the pre-policy config.
	c, err := ApplyGatewayPolicy(c)
	if err != nil {
		return 0, "", err
	}
	prov, err := c.NewProvider()
	if err != nil {
		return 0, "", err
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	// Capture the raw wire response because connection diagnostics need the exact
	// gateway status and body, which are lost after norma decodes a StreamEvent.
	// quotaAwareTransport finds this capture in context and records each attempt.
	ctx, capt := llmrec.NewCapture(ctx)
	defer logTestConnection(c, capt)
	// A connection test bypasses the agentcore session loop, so nothing normally
	// attaches a session ID. Endpoints with SessionHeaderKey may require it (for
	// example opencode zen returns 400 MissingSessionID without x-opencode-session),
	// causing chat to work while the test fails. Attach a one-time random session ID
	// so tests and real conversations use the same header logic. Endpoints without
	// SessionHeaderKey ignore it.
	ctx = transcript.WithSessionID(ctx, "conntest-"+transcript.NewSessionID())
	start := time.Now()
	// Allow enough output tokens: reasoning models may emit a long hidden reasoning
	// segment before answering even a simple ping. A tiny limit can stop at length
	// before visible output, making a successful connection look interrupted. This
	// budget lets the model emit OK cleanly. Keep EscalateMaxTokens false to avoid
	// repeated limit increases and wasteful resume loops.
	reply, err := agentcore.Run(ctx, agentcore.Options{
		Provider:       prov,
		SystemPrompt:   []string{"This is a connection test. Reply with exactly OK. Do not explain or include anything else."},
		PermissionMode: acperm.ModeBypass,
		MaxTurns:       1,
		MaxTokens:      8192,
		NonStreaming:   !c.Stream, // Test using this profile's actual transport mode.
	}, "ping")
	lat := time.Since(start)
	if err != nil {
		return lat, "", err
	}
	// err == nil is insufficient: a request may succeed while producing no visible
	// text because reasoning consumed the budget, a safety policy removed the body,
	// or a compatibility layer dropped content. Such a profile is unusable in a
	// session, so a connection test without a visible body must fail.
	reply = strings.TrimSpace(reply)
	if reply == "" {
		return lat, "", fmt.Errorf("model returned no visible text (the request succeeded, but no reply content was received)")
	}
	return lat, reply, nil
}
