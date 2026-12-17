package agent

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"

	actool "artex.local/artex/internal/norma/tool"
)

func TestFindingWorkflowSharedAssemblyAndSwitch(t *testing.T) {
	oldPolicy, oldResolve, oldAugment := FindingTrafficBindingEnabled, ToolResolve, ToolAugment
	t.Cleanup(func() { FindingTrafficBindingEnabled, ToolResolve, ToolAugment = oldPolicy, oldResolve, oldAugment })
	ToolAugment = nil
	on := false
	FindingTrafficBindingEnabled = func() bool { return on }
	ts := NewToolSet(nil, "fixture")
	ToolResolve = func(_ context.Context, _ string, base []actool.CoreTool) []actool.CoreTool {
		out := make([]actool.CoreTool, len(base))
		for i, tool := range base {
			out[i] = DecorateTool(tool, "CUSTOM DESCRIPTION", tool.InputSchema())
		}
		return out
	}
	for _, role := range []string{"worker", "planner", "mainagent", "auto", "pentest", "custom-agent"} {
		for _, enabled := range []bool{false, true, false} {
			on = enabled
			out, def, cleanup := AugmentTools(t.Context(), role, []actool.CoreTool{ts.addFinding(), ts.addHint()})
			cleanup()
			system, _ := deferredSystem("USER CUSTOM PROMPT", def)
			if !strings.HasPrefix(system[0], "USER CUSTOM PROMPT") {
				t.Fatal("custom prompt replaced")
			}
			if strings.Contains(system[0], "traffic_refs") != on {
				t.Fatalf("%s: guidance ignored switch: %v", role, on)
			}
			if on && (!strings.Contains(system[0], "TCP") || !strings.Contains(system[0], "evidence_hint_id")) {
				t.Fatal("missing optional/handoff contract")
			}
			for _, tool := range out {
				if !strings.HasPrefix(tool.Description(), "CUSTOM DESCRIPTION") {
					t.Fatal("custom description replaced")
				}
				raw, _ := json.Marshal(tool.InputSchema())
				var schema map[string]any
				json.Unmarshal(raw, &schema)
				props := schema["properties"].(map[string]any)
				if (props["traffic_refs"] != nil) != on {
					t.Fatalf("%s: binding schema ignored switch", role)
				}
				if tool.Name() == "add_hint" {
					nested := props["hints"].(map[string]any)["items"].(map[string]any)["properties"].(map[string]any)
					if (nested["traffic_refs"] != nil) != on {
						t.Fatal("nested hint schema ignored switch")
					}
				}
			}
		}
	}
	on = true
	ToolResolve = func(context.Context, string, []actool.CoreTool) []actool.CoreTool { return nil }
	out, def, cleanup := AugmentTools(t.Context(), "planner", []actool.CoreTool{ts.addFinding()})
	defer cleanup()
	if len(out) != 0 || def.FindingGuidance != "" {
		t.Fatal("reintroduced disabled tool or its guidance")
	}
}

func TestInformationalSeverityContract(t *testing.T) {
	raw, err := json.Marshal(NewToolSet(nil, "fixture").addFinding().InputSchema())
	if err != nil {
		t.Fatal(err)
	}
	var schema map[string]any
	if err := json.Unmarshal(raw, &schema); err != nil {
		t.Fatal(err)
	}
	properties, ok := schema["properties"].(map[string]any)
	if !ok {
		t.Fatalf("report_finding properties missing: %#v", schema)
	}
	severity, ok := properties["severity"].(map[string]any)
	if !ok {
		t.Fatalf("report_finding severity schema missing: %#v", properties)
	}
	levels, ok := severity["enum"].([]any)
	if !ok || len(levels) != 5 {
		t.Fatalf("severity enum=%#v, want five levels", severity["enum"])
	}
	want := []string{"critical", "high", "medium", "low", "informational"}
	for index, level := range levels {
		if level != want[index] {
			t.Fatalf("severity enum[%d]=%#v, want %q", index, level, want[index])
		}
	}
	severity["enum"] = []string{"critical", "high", "medium", "low"}
	legacy := DecorateTool(NewToolSet(nil, "fixture").addFinding(), "legacy four-level schema", schema)
	oldPolicy := FindingTrafficBindingEnabled
	FindingTrafficBindingEnabled = func() bool { return false }
	t.Cleanup(func() { FindingTrafficBindingEnabled = oldPolicy })
	upgraded, guidance := findingWorkflowTools("worker", []actool.CoreTool{legacy})
	if len(upgraded) != 1 || !strings.Contains(guidance, "informational") {
		t.Fatalf("runtime severity contract missing: tools=%d guidance=%q", len(upgraded), guidance)
	}
	upgradedRaw, _ := json.Marshal(upgraded[0].InputSchema())
	if !strings.Contains(string(upgradedRaw), `"informational"`) {
		t.Fatalf("legacy report_finding schema was not upgraded: %s", upgradedRaw)
	}
	FindingTrafficBindingEnabled = func() bool { return true }
	_, guidance = findingWorkflowTools("worker", []actool.CoreTool{legacy})
	if !strings.Contains(guidance, "Finding severity contract") || !strings.Contains(guidance, "Traffic-evidence handoff") {
		t.Fatalf("enabled traffic workflow lost severity or traffic guidance: %q", guidance)
	}
	for name, prompt := range map[string]string{
		"worker":   workerDefaultTmpl,
		"pentest":  pentestDefaultTmpl,
		"reporter": ReporterDefaultPrompt,
	} {
		if !strings.Contains(prompt, "informational") || !strings.Contains(prompt, "verified") {
			t.Fatalf("%s prompt does not explain verified informational findings", name)
		}
	}
	skill, err := os.ReadFile("../skills/scopesentry/SKILL.md")
	if err != nil {
		t.Fatal(err)
	}
	if text := string(skill); !strings.Contains(text, "map `info` to severity") || !strings.Contains(text, "`informational`") {
		t.Fatal("ScopeSentry skill does not document the info-to-informational mapping")
	}
}
