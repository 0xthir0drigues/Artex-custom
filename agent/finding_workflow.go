package agent

import (
	"encoding/json"
	"fmt"
	"strings"

	"artex.local/artex/db"
	actool "artex.local/artex/internal/norma/tool"
)

const findingIDGuidance = "\n\n**Vulnerability ID conventions:** finding_id identifies the standalone vulnerability record; finding_node_id identifies the exploration node. The id fields returned by list_findings, list_task_findings, node_detail, and get_task_node_detail remain exploration-node IDs. Read finding_id from the same result to obtain the standalone ID. get_finding_traffic and bind_finding_traffic use finding_id. For backward compatibility, the finding_id parameter of update_finding_report still expects finding_node_id. Do not use report_finding page or line numbers with evidence tools, and never guess another number after an ID error."

const findingSeverityGuidance = "\n\n**Finding severity contract:** report_finding accepts exactly critical, high, medium, low, or informational. Use informational only for a verified security-relevant observation backed by evidence when exploitability or impact was not demonstrated. Ordinary reconnaissance, version banners, and unverified suspicions belong in facts/assets, not findings."

const informationalReportGuidance = "\n\n**Informational report semantics:** When a finding is informational, document the verified observation, evidence, and security relevance without claiming demonstrated exploitability or direct impact. Treat the verification steps as the PoC, preserve the informational severity, and do not inflate it into a vulnerability."

// The server supplies the persisted setting. A missing setting/host is off.
// Consulted at assembly and again on writes so an already-running session
// cannot keep binding after the user switches the feature off.
var FindingTrafficBindingEnabled func() bool

func findingTrafficBindingEnabled() bool {
	return FindingTrafficBindingEnabled != nil && FindingTrafficBindingEnabled()
}

// Applied after ToolResolve: user descriptions and prompts remain intact, while
// all actual reporters (including Planner and custom chat agents) see the same
// API contract. Disabled/unbound tools are never reintroduced here.
func findingWorkflowTools(agentKey string, tools []actool.CoreTool) ([]actool.CoreTool, string) {
	if !findingTrafficBindingEnabled() {
		out := make([]actool.CoreTool, 0, len(tools))
		for _, tool := range tools {
			if tool.Name() == "bind_finding_traffic" {
				continue
			}
			if agentKey == "reporter" && (tool.Name() == "traffic_search" || tool.Name() == "traffic_get" || tool.Name() == "traffic_blob") {
				continue
			}
			switch tool.Name() {
			case "report_finding", "add_hint", "add_task_hint":
				// Work on a copy: toggling back on must restore the original schema.
				raw, _ := json.Marshal(tool.InputSchema())
				var schema map[string]any
				if json.Unmarshal(raw, &schema) == nil {
					stripTrafficParameters(schema)
					tool = DecorateTool(tool, tool.Description(), schema)
				}
			}
			tool = enforceFindingSeverityContract(tool)
			out = append(out, tool)
		}
		return out, findingSeverityContractGuidance(out)
	}
	out := append([]actool.CoreTool(nil), tools...)
	has := map[string]bool{}
	for i, tool := range out {
		tool = enforceFindingSeverityContract(tool)
		out[i] = tool
		has[tool.Name()] = true
		note := ""
		switch tool.Name() {
		case "report_finding":
			note = "\nBy default, the Report Agent verifies and binds traffic before writing the report. In evidence, preserve verification commands, critical output, and any known real traffic IDs with their purpose so the Report Agent can validate them against execution records. Do not capture additional traffic solely for binding. For explicit immediate binding, traffic_refs or evidence_hint_id may provide verified references; evidence_hint_id reads structured references from the specified hint in this task. If any supplied reference is invalid, the entire report operation fails. These optional parameters are not required for TCP findings or when no traffic was captured. The result's finding_id identifies the standalone record and finding_node_id identifies the exploration node."
		case "add_hint", "add_task_hint":
			note = "\nWhen handing off a confirmed vulnerability, preserve each verified traffic ID, purpose, note, and order in traffic_refs on the corresponding hint. Put it at the top level for a single hint or on each matching hints item in a batch. In text, explain which specific vulnerability the traffic proves. Do not discard known traffic references and hand off only prose. Unverified candidates must not be passed as evidence."
		case "get_finding_traffic", "bind_finding_traffic", "list_findings", "list_task_findings", "node_detail", "get_task_node_detail", "update_finding_report":
			note = findingIDGuidance
		}
		if note != "" {
			out[i] = DecorateTool(tool, tool.Description()+note, tool.InputSchema())
		}
	}
	guidance := findingSeverityContractGuidance(out)
	if has["report_finding"] || has["add_task_hint"] || has["add_hint"] {
		guidance += "\n\n**Traffic-evidence handoff (optional):** By default, the Report Agent binds traffic after the vulnerability is recorded and before writing its report. Preserve verification commands, critical output, and known real traffic IDs with their purpose in evidence. Within a task, include intent_id so the Report Agent can trace execution. Do not capture traffic solely to create a binding. Auto and Planner reporters must retain references supplied by the executing agent. add_hint and add_task_hint can hand references off through traffic_refs; report_finding still supports explicit immediate binding through traffic_refs or evidence_hint_id. Register TCP findings and findings without captures normally. Never guess an ID or repeat probing solely to obtain a capture."
		if has["add_task_hint"] && !has["add_hint"] {
			guidance += "\nIn a platform conversation without task context, do not call report_finding directly. Use add_task_hint to hand the finding to the appropriate existing task, let the Task Agent register it, and verify the result with list_task_findings."
		}
		if has["prove_goal"] || has["goal_met"] {
			guidance += "\nBefore declaring the target complete, finish reporting or handing off the evidence already collected during this run. Do not end the task or cancel a Worker merely because prose says that a vulnerability was registered while its evidence handoff is still incomplete. Missing traffic does not require waiting or forcing another capture."
		}
	}
	if has["update_finding_report"] && has["bind_finding_traffic"] && has["get_finding_traffic"] {
		guidance += "\n\n**Automatic traffic association before reporting (enabled):** You are responsible for verifying and binding traffic for the vulnerability that triggered this report, then writing the report. First obtain the exact finding_id and finding_node_id from the report_finding result JSON, get_task_node_detail, or list_task_findings. Read the vulnerability details, the corresponding intent's execution record, and the existing evidence inventory. Prefer real IDs handed off by the reporter. For an HTTP verification when traffic tools are available, use traffic_search to find candidates, then inspect each candidate with traffic_get and confirm that its request and response support this vulnerability. Domain and time are only filters; they do not prove ownership. Bind confirmed evidence in reproduction order with bind_finding_traffic(finding_id, traffic_refs). Assign baseline, proof, verification, or supporting as appropriate and explain each reference's purpose. Act only on this vulnerability; do not create it again or probe the target again. After a successful bind, call get_finding_traffic again for the latest version, read all required bodies, and pass the version actually read as evidence_version to update_finding_report. Its finding_id parameter still expects finding_node_id. Do not add existing bindings again. For TCP findings, missing captures, unavailable tools, or no exact match, skip automatic binding and write the report normally from textual and command evidence, explaining why traffic is unbound. Never guess traffic to fill a quota. Do not claim success if binding fails; retain existing evidence and explain the failure in the report."
	}
	if guidance != "" || has["get_finding_traffic"] || has["update_finding_report"] {
		guidance += findingIDGuidance
	}
	return out, guidance
}

func enforceFindingSeverityContract(tool actool.CoreTool) actool.CoreTool {
	if tool.Name() != "report_finding" {
		return tool
	}
	raw, err := json.Marshal(tool.InputSchema())
	if err != nil {
		return tool
	}
	var schema map[string]any
	if json.Unmarshal(raw, &schema) != nil {
		return tool
	}
	properties, _ := schema["properties"].(map[string]any)
	severity, _ := properties["severity"].(map[string]any)
	if severity == nil {
		return tool
	}
	severity["enum"] = []string{"critical", "high", "medium", "low", "informational"}
	description := tool.Description()
	if !strings.Contains(strings.ToLower(description), "informational") {
		description += " Severity accepts critical, high, medium, low, or informational."
	}
	return DecorateTool(tool, description, schema)
}

func findingSeverityContractGuidance(tools []actool.CoreTool) string {
	guidance := ""
	for _, tool := range tools {
		switch tool.Name() {
		case "report_finding":
			if !strings.Contains(guidance, "Finding severity contract") {
				guidance += findingSeverityGuidance
			}
		case "update_finding_report":
			if !strings.Contains(guidance, "Informational report semantics") {
				guidance += informationalReportGuidance
			}
		}
	}
	return guidance
}

func stripTrafficParameters(schema map[string]any) {
	props, _ := schema["properties"].(map[string]any)
	delete(props, "traffic_refs")
	delete(props, "evidence_hint_id")
	if required, ok := schema["required"].([]any); ok {
		kept := required[:0]
		for _, key := range required {
			if key != "traffic_refs" && key != "evidence_hint_id" {
				kept = append(kept, key)
			}
		}
		schema["required"] = kept
	}
	if hints, ok := props["hints"].(map[string]any); ok {
		if items, ok := hints["items"].(map[string]any); ok {
			stripTrafficParameters(items)
		}
	}
}

// HintTrafficSchema is shared by the task-local and cross-task hint tools.
func HintTrafficSchema() map[string]any {
	return map[string]any{"type": "array", "description": "Optional verified traffic references for the specific vulnerability in this hint, in evidence order. After handoff, report_finding can pass evidence_hint_id to use these references.", "items": obj(map[string]any{"traffic_id": str("Real traffic ID"), "role": str("baseline / proof / verification / supporting"), "note": str("The conclusion this traffic supports")}, "traffic_id")}
}

func (t *ToolSet) findingRefsFromHint(hintID int64, explicit []db.TrafficRef) ([]db.TrafficRef, error) {
	if hintID <= 0 {
		return db.NormalizeTrafficRefs(explicit)
	}
	n, err := t.ts.GetNode(hintID) // local store only: inherited hints cannot supply evidence
	if err != nil {
		return nil, err
	}
	if n == nil || n.Kind != db.KindHint {
		return nil, fmt.Errorf("evidence_hint_id=%d must identify a hint node in this task (inherited hints cannot be used directly for binding)", hintID)
	}
	var payload struct {
		Refs []db.TrafficRef `json:"traffic_refs"`
	}
	if err := json.Unmarshal(n.Payload, &payload); err != nil {
		return nil, err
	}
	return db.NormalizeTrafficRefs(append(append([]db.TrafficRef{}, explicit...), payload.Refs...))
}
