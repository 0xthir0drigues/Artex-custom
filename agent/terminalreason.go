package agent

import (
	"context"
	"fmt"
	"strings"
	"time"

	"artex.local/artex/internal/norma/harness"
)

// runTrace retains the latest tool call so an interrupted run can identify the
// operation that was still in flight.
type runTrace struct {
	startedAt time.Time
	id        string
	name      string
	input     string
	at        time.Time
	pending   bool
}

func (t *runTrace) start(id, name, input string) {
	t.id, t.name, t.input, t.at, t.pending = id, name, input, time.Now(), true
}

func (t *runTrace) done(id string) {
	if id == t.id {
		t.pending = false
	}
}

var reasonHint = map[harness.TerminalReason]string{
	harness.ReasonCompleted:         "The model ended this turn normally without a textual summary. Treat the facts and assets recorded by tool calls during this turn as authoritative.",
	harness.ReasonMaxTurns:          "The run reached MaxTurns. The SDK performed finalization and wrote back facts and assets. The intent is marked exhausted rather than failed so the Planner can continue in another direction.",
	harness.ReasonTimeout:           "The run reached its MaxDuration wall-clock budget. Any running tool was interrupted, finalization wrote back recognized facts and assets, and the intent is marked exhausted.",
	harness.ReasonModelError:        "A model or API call failed, for example because of networking, authentication, rate limiting, or a provider 5xx response. After retries were exhausted, the intent was marked blocked. Because a transport failure may have prevented meaningful exploration, inspect get_worker_trace before retrying or choosing another approach.",
	harness.ReasonBlockingLimit:     "The context reached its hard limit and the request was blocked before being sent. Narrow the intent or reduce tool output.",
	harness.ReasonPromptTooLong:     "The prompt was too long and context-compression retries were exhausted, so execution could not continue.",
	harness.ReasonImageError:        "The current model does not support the multimodal content in this turn. Select a vision-capable model or avoid returning images from tools.",
	harness.ReasonStopHookPrevented: "A stop hook prevented the turn from ending, and execution could not continue afterward. Check whether task guard rules are too strict.",
	harness.ReasonHookStopped:       "A tool or hook stopped further execution, for example because of an out-of-scope target or prohibited command. Inspect the blocking explanation in the last tool_result.",
	harness.ReasonAbortedStreaming:  "The run was cancelled while the model was streaming output.",
	harness.ReasonAbortedTools:      "The run was cancelled during tool execution.",
}

// terminalText renders a terminal event with no final text into a compact summary
// and a Markdown detail block.
func terminalText(ctx context.Context, term *harness.Terminal, tr *runTrace) (string, string) {
	reason := term.Reason
	aborted := reason == harness.ReasonAbortedStreaming || reason == harness.ReasonAbortedTools
	// Prompt may return ctx.Err directly without a terminal event. Preserve the
	// cancellation cause instead of falling back to an empty/unknown terminal reason.
	if reason == "" && ctx.Err() != nil {
		aborted = true
	}

	var sum string
	if aborted {
		_, short, _, ok := AbortReason(ctx)
		if !ok {
			short = "the cancellation reason was unavailable"
		}
		stage := "during execution"
		switch reason {
		case harness.ReasonAbortedStreaming:
			stage = "while the model was producing output"
		case harness.ReasonAbortedTools:
			stage = "during tool execution"
		}
		sum = "(Run interrupted: " + short + "; stopped " + stage + progressSuffix(term, tr) + " before completion.)"
	} else if reason == harness.ReasonMaxTurns || reason == harness.ReasonTimeout {
		sum = "(Run budget reached: " + string(reason) + ". Finalization wrote back facts" + progressSuffix(term, tr) + "; no textual summary was produced.)"
	} else {
		hint := terminalReasonHint(reason)
		sum = "(No textual summary. Terminal state " + terminalReasonLabel(reason) + ": " + firstLine(hint, 80) + ")"
	}

	var b strings.Builder
	b.WriteString(sum)
	b.WriteString("\n\n")
	displayReason := terminalReasonLabel(reason)
	fmt.Fprintf(&b, "- **Terminal state**: `%s` - %s\n", displayReason, terminalReasonHint(reason))
	if aborted {
		code, _, why, ok := AbortReason(ctx)
		if ok {
			fmt.Fprintf(&b, "- **Interruption reason** (`%s`): %s\n", code, why)
		} else {
			b.WriteString("- **Interruption reason**: unavailable; the caller may not have attached a named cause with context.WithCancelCause\n")
		}
	}
	if term.Err != nil {
		fmt.Fprintf(&b, "- **Underlying error**: `%v`\n", term.Err)
	}
	if aborted && strings.TrimSpace(term.Text) != "" {
		b.WriteString("- **Partial output produced before cancellation**:\n\n")
		b.WriteString(term.Text)
		b.WriteString("\n\n")
	}
	if term.Turns > 0 {
		fmt.Fprintf(&b, "- **Executed**: %d model turns\n", term.Turns)
	}
	if !tr.startedAt.IsZero() {
		fmt.Fprintf(&b, "- **Run duration**: %s\n", roundDur(time.Since(tr.startedAt)))
	}
	if u := term.Usage; u.InputTokens+u.OutputTokens+u.CacheReadTokens+u.CacheWriteTokens > 0 {
		fmt.Fprintf(&b, "- **Total tokens**: Input %d / Output %d / Cache read %d / Cache write %d\n",
			u.InputTokens, u.OutputTokens, u.CacheReadTokens, u.CacheWriteTokens)
	}
	if tr.name == "" {
		b.WriteString("- **Tool call**: the run ended before issuing a tool call\n")
	} else if tr.pending {
		fmt.Fprintf(&b, "- **Tool running when interrupted**: `%s` (running for %s; **no result returned**)\n\n  ```json\n  %s\n  ```\n",
			tr.name, roundDur(time.Since(tr.at)), firstLine(tr.input, 300))
	} else {
		fmt.Fprintf(&b, "- **Last tool before interruption**: `%s` (returned normally)\n", tr.name)
	}
	return sum, b.String()
}

func terminalReasonLabel(reason harness.TerminalReason) string {
	if reason == "" {
		return "context_canceled"
	}
	return string(reason)
}

func terminalReasonHint(reason harness.TerminalReason) string {
	if hint := reasonHint[reason]; hint != "" {
		return hint
	}
	if reason == "" {
		return "The run context was cancelled, but no terminal event was produced."
	}
	return "Unknown terminal state; the harness may define a new TerminalReason that needs a reasonHint entry."
}

func progressSuffix(term *harness.Terminal, tr *runTrace) string {
	var parts []string
	if term.Turns > 0 {
		parts = append(parts, fmt.Sprintf("%d turns", term.Turns))
	}
	if !tr.startedAt.IsZero() {
		parts = append(parts, roundDur(time.Since(tr.startedAt)))
	}
	if len(parts) == 0 {
		return ""
	}
	return "; ran for " + strings.Join(parts, " / ")
}

func roundDur(d time.Duration) string {
	switch {
	case d < time.Minute:
		return d.Round(100 * time.Millisecond).String()
	case d < time.Hour:
		return d.Round(time.Second).String()
	default:
		return d.Round(time.Minute).String()
	}
}
