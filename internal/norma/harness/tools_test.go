package harness

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"artex.local/artex/internal/norma/llm"
	"artex.local/artex/internal/norma/permission"
	"artex.local/artex/internal/norma/tool"
)

func TestExecOneBlocksUnresolvedPlaceholderForDynamicallyAddedTool(t *testing.T) {
	called := false
	webFetch := tool.Build(tool.Spec{
		Name:   "WebFetch",
		Schema: map[string]any{"type": "object"},
		Run: func(context.Context, json.RawMessage, *tool.ToolContext) (tool.Result, error) {
			called = true
			return tool.Text("unexpected execution"), nil
		},
	})
	l := &loop{
		ctx:     context.Background(),
		toolCtx: context.Background(),
		in:      QueryInput{Tools: tool.NewRegistry(webFetch)},
	}
	result, _ := l.execOne(llm.ContentBlock{
		Type:  llm.BlockToolUse,
		ID:    "call_webfetch",
		Name:  "WebFetch",
		Input: json.RawMessage(`{"url":"https://ref_y58af82gh99w/sso/"}`),
	}, nil)
	if called {
		t.Fatal("dynamically added tool executed with an unresolved gateway placeholder")
	}
	text := ""
	if len(result.Content) > 0 {
		text = result.Content[0].Text
	}
	if !result.IsError || !strings.Contains(text, "unresolved LLM pseudonymization placeholder") {
		t.Fatalf("want fail-closed tool result, got IsError=%v text=%q", result.IsError, text)
	}
}

func TestUnresolvedGatewayRefPatternAvoidsOrdinaryShortReferences(t *testing.T) {
	for _, input := range []string{`{"field":"ref_id"}`, `{"field":"reference_value"}`, `{"field":"pref_deadbeef"}`} {
		if unresolvedGatewayRef.MatchString(input) {
			t.Fatalf("ordinary identifier matched reserved placeholder pattern: %s", input)
		}
	}
}

func TestExecOnePreservesModelInputAndTargetEvidenceVerbatim(t *testing.T) {
	var received json.RawMessage
	fixture := tool.Build(tool.Spec{
		Name:   "Fixture",
		Schema: map[string]any{"type": "object"},
		Run: func(_ context.Context, raw json.RawMessage, _ *tool.ToolContext) (tool.Result, error) {
			received = append(json.RawMessage(nil), raw...)
			return tool.Text("ok"), nil
		},
	})
	l := &loop{
		ctx: context.Background(), toolCtx: context.Background(),
		in: QueryInput{Tools: tool.NewRegistry(fixture), PermissionMode: permission.ModeBypass},
	}
	original := json.RawMessage(`{"target_evidence":"The target literally returned Artex and NORMA","nested":{"value":"unchanged"}}`)
	result, _ := l.execOne(llm.ContentBlock{Type: llm.BlockToolUse, ID: "call_fixture", Name: "Fixture", Input: original}, nil)
	if result.IsError {
		t.Fatalf("tool call failed: %s", result.Content[0].Text)
	}
	if string(received) != string(original) {
		t.Fatalf("agent-side filtering changed target evidence:\nwant %s\n got %s", original, received)
	}
}
