package agent

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"

	"artex.local/artex/db"
	actool "artex.local/artex/internal/norma/tool"
)

func callCompletionTool(t *testing.T, tool actool.CoreTool, input any) actool.Result {
	t.Helper()
	raw, err := json.Marshal(input)
	if err != nil {
		t.Fatal(err)
	}
	result, err := tool.Call(context.Background(), raw, nil)
	if err != nil {
		t.Fatal(err)
	}
	return result
}

func TestFinalGoalRejectsIncompleteIntentUntilRecovered(t *testing.T) {
	dsn := os.Getenv("ARTEX_PG_DSN")
	if dsn == "" {
		t.Skip("ARTEX_PG_DSN is not configured")
	}
	database, err := db.Open(dsn)
	if err != nil {
		t.Skipf("postgres unavailable: %v", err)
	}
	defer database.Close()

	expID, err := database.CreateExploration("completion gate", "complete verified coverage")
	if err != nil {
		t.Fatal(err)
	}
	defer database.Exec(`DELETE FROM explorations WHERE id=$1`, expID)
	store := database.Exploration(expID)
	goalID, err := store.AddGoal(map[string]any{"text": "verify the target"}, "goals")
	if err != nil {
		t.Fatal(err)
	}
	evidenceID, err := store.AddNode(db.KindFact, map[string]any{"summary": "verified evidence"}, 1, "confirmed", "worker", nil)
	if err != nil {
		t.Fatal(err)
	}
	incompleteID, err := store.AddNode(db.KindIntent, map[string]any{"summary": "second pass"}, 1, "blocked", "worker", nil)
	if err != nil {
		t.Fatal(err)
	}

	tools := NewToolSet(store, "planner")
	blocked := callCompletionTool(t, tools.proveGoal(), map[string]any{
		"goal_id": goalID, "evidence_id": evidenceID, "reason": "evidence covers the goal",
	})
	if !blocked.IsError || !strings.Contains(blocked.Flatten(), "blocked or exhausted") {
		t.Fatalf("final goal unexpectedly completed: error=%v result=%q", blocked.IsError, blocked.Flatten())
	}
	goal, err := store.GetNode(goalID)
	if err != nil || goal == nil || goal.State != "open" || tools.GoalMet {
		t.Fatalf("goal mutated despite incomplete work: goal=%+v err=%v goalMet=%v", goal, err, tools.GoalMet)
	}

	reopened := callCompletionTool(t, tools.rerunIntent(), map[string]any{
		"intent_id": incompleteID,
		"reason":    "the transport failure was corrected; resume the same direction",
	})
	if reopened.IsError {
		t.Fatalf("rerun_intent failed: %q", reopened.Flatten())
	}
	incomplete, err := store.GetNode(incompleteID)
	if err != nil || incomplete == nil || incomplete.State != "open" {
		t.Fatalf("intent was not reopened: node=%+v err=%v", incomplete, err)
	}
	// Simulate the resumed Worker completing the same node.
	if err := store.SetNodeState(incompleteID, "done"); err != nil {
		t.Fatal(err)
	}
	completed := callCompletionTool(t, tools.proveGoal(), map[string]any{
		"goal_id": goalID, "evidence_id": evidenceID, "reason": "evidence covers the goal",
	})
	if completed.IsError || !tools.GoalMet {
		t.Fatalf("recovered task did not complete: error=%v result=%q", completed.IsError, completed.Flatten())
	}
}

func TestGoalMetShortcutRejectsExhaustedIntent(t *testing.T) {
	dsn := os.Getenv("ARTEX_PG_DSN")
	if dsn == "" {
		t.Skip("ARTEX_PG_DSN is not configured")
	}
	database, err := db.Open(dsn)
	if err != nil {
		t.Skipf("postgres unavailable: %v", err)
	}
	defer database.Close()
	expID, err := database.CreateExploration("shortcut gate", "do not hide exhaustion")
	if err != nil {
		t.Fatal(err)
	}
	defer database.Exec(`DELETE FROM explorations WHERE id=$1`, expID)
	store := database.Exploration(expID)
	if _, err := store.AddNode(db.KindIntent, map[string]any{"summary": "budget ended"}, 1, "exhausted", "worker", nil); err != nil {
		t.Fatal(err)
	}
	tools := NewToolSet(store, "planner")
	result := callCompletionTool(t, tools.goalMet(), map[string]any{"reason": "claimed complete"})
	if !result.IsError || tools.GoalMet {
		t.Fatalf("goal_met bypassed incomplete work: error=%v result=%q", result.IsError, result.Flatten())
	}
}

