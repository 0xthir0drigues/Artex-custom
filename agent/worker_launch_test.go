package agent

import (
	"strings"
	"testing"
)

func TestWorkerLaunchInputMirrorsIntentAndTargetInUserTurn(t *testing.T) {
	assignment := "Intent #77: inspect https://private.target.example/\n\nTarget assets: 10.23.45.67"
	got := workerLaunchInput("Global exploration overview: stable facts", assignment)
	for _, want := range []string{
		"Global exploration overview",
		"Intent #77",
		"private.target.example",
		"10.23.45.67",
		workerLaunchInstruction,
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("launch input omitted %q: %s", want, got)
		}
	}
}

func TestWorkerLaunchInputIsNonEmptyWithoutOverview(t *testing.T) {
	got := workerLaunchInput("", "Intent #8: inspect target.example")
	if !strings.Contains(got, "Intent #8") || !strings.Contains(got, workerLaunchInstruction) {
		t.Fatalf("launch fallback lost assignment or instruction: %s", got)
	}
}
