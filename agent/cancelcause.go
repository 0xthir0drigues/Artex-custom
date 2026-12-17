package agent

import (
	"context"
	"errors"
	"fmt"
)

// AbortCause names why an agent run's context was cancelled. Every cancellation
// site should attach one so the activity trace can report the real initiator.
type AbortCause struct {
	Code  string
	Short string
	Text  string
}

func (c *AbortCause) Error() string { return c.Text }

func cause(code, short, text string) *AbortCause {
	return &AbortCause{Code: code, Short: short, Text: text}
}

// Causef builds a cause that includes runtime-specific detail.
func Causef(code, short, format string, args ...any) *AbortCause {
	return &AbortCause{Code: code, Short: short, Text: fmt.Sprintf(format, args...)}
}

var (
	// Task-level execution context.
	AbortPausedByUser = cause("paused_by_user", "user paused the task",
		"The user paused the task through the task-control API (POST /api/tasks/{id}/control with action=pause). The current Planner and Worker runs were actively cancelled. In-progress intents return to the open frontier and restart from the beginning after the task resumes.")
	AbortPausedByOrchestrator = cause("paused_by_orchestrator", "orchestration agent paused the task",
		"The orchestration agent called pause_task. The current Planner and Worker runs were actively cancelled. In-progress intents return to the open frontier and restart after the task resumes.")
	AbortTaskDeleted = cause("task_deleted", "task was deleted",
		"The task is being deleted through DELETE /api/tasks/{id}. The deletion barrier cancelled its running Planner, Workers, and Main Agent; results from this run will not be used.")
	AbortPausedOnReload = cause("paused_on_reload", "backend restored the task's paused state",
		"At startup, the backend restored the task's persisted paused state from the database. This run was cancelled; normally no agents are running during restoration.")
	AbortGoalMet = cause("goal_met", "Planner marked the task goals met",
		"The Planner determined that the task goals were met and marked the task done, then cancelled Workers that were still running. Their intents are marked stopped rather than failed.")
	AbortSettleDrainTimeout = cause("settle_drain_timeout", "task settlement drain period expired",
		"After the task timed out, running Workers were given 90 seconds to finish gracefully. That drain period was insufficient, so they were forcibly cancelled. Their intents are marked exhausted, while facts and assets already written during settlement are retained.")

	// Per-work context.
	AbortKilledByPlanner = cause("killed_by_planner", "Planner stopped this intent",
		"The Planner explicitly stopped this intent through kill_work, usually because it had drifted or no longer had value. The intent is marked stopped and will not be claimed again automatically.")
	AbortWorkPausedByUser = cause("work_paused_by_user", "user paused this Worker intent",
		"The user paused the running Worker. This call was cancelled and the intent became paused. Existing intent, fact, finding, and activity records are retained; execution restarts from the beginning after resume.")
	AbortWorkCancelledByUser = cause("work_cancelled_by_user", "user deleted this Worker intent",
		"The user deleted the running Worker, cancelling this call. After the Worker exits its write section, the service applies the selected deletion mode: soft deletion marks the intent deleted and retains its output; permanent deletion cascades through the intent and downstream nodes supported only by it.")
	AbortWorkFinished = cause("work_finished", "Worker finished and released context",
		"The Worker finished normally and the engine is releasing its context in detachWork. This is not an interruption; if it appears in an interruption message, cancellation raced with finalization.")
	AbortPausedRaceGuard = cause("paused_race_guard", "new run rejected while task is paused",
		"The engine refused to create a new run context while the task was paused, preventing a race between claiming work and pausing. A claimed intent returns to the frontier.")

	// Main Agent and standalone conversation contexts.
	AbortChatStoppedByUser = cause("chat_stopped_by_user", "user stopped this conversation turn",
		"The user clicked stop, actively ending this Main Agent or session-agent turn. Existing activity records are retained and the user may send another message.")
	AbortChatPausedWithTask = cause("chat_paused_with_task", "task pause stopped Main Agent",
		"Pausing the task also cancelled the running Main Agent conversation. Existing activity records are retained; resuming the task does not replay this turn automatically.")
	AbortChatTurnFinished = cause("chat_turn_finished", "conversation turn finished",
		"The conversation turn finished normally and the service is releasing its context. This is not an interruption; if it appears in an interruption message, cancellation raced with finalization.")

	// Process-level and per-run hard backstop.
	AbortShutdown = cause("shutdown", "backend process is shutting down",
		"The backend received SIGINT or SIGTERM and is restarting or shutting down. All running agents are cancelled. After restart, leftover running intents are reset to open and run again.")
	AbortRunHardTimeout = cause("run_hard_timeout", "hard per-run timeout was triggered",
		"A run exceeded its soft wall-clock budget and additional grace period, indicating that a model request or tool did not return for a long time and prevented normal turn-boundary settlement. Inspect the last unresolved tool call before the interruption.")
)

// AbortReason resolves the named cause attached to a cancelled run context.
func AbortReason(ctx context.Context) (code, short, text string, ok bool) {
	c := context.Cause(ctx)
	if c == nil {
		return "", "", "", false
	}
	var ac *AbortCause
	if errors.As(c, &ac) {
		return ac.Code, ac.Short, ac.Text, true
	}
	switch {
	case errors.Is(c, context.DeadlineExceeded):
		return "deadline_exceeded", "upstream context reached its deadline",
			"The upstream context reached its deadline without a named cause attached through WithTimeoutCause: " + c.Error(), true
	case errors.Is(c, context.Canceled):
		return "canceled_no_cause", "cancelling caller provided no named cause",
			"The upstream context was cancelled without a named cause attached through context.WithCancelCause. Register a cause in agent/cancelcause.go and attach it at the cancellation site.", true
	default:
		return "other", firstLine(c.Error(), 80), c.Error(), true
	}
}
