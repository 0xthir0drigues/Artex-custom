package agent

import (
	"context"

	"artex.local/artex/db"
)

// FindingRecorder is injected by the host; agents never synthesize or copy
// evidence bodies themselves. Its implementation owns the atomic write.
type FindingRecorder interface {
	Record(context.Context, db.RecordFindingInput, []db.TrafficRef) (*db.RecordedFinding, error)
}

// Tool-use guidance is appended without replacing the user's editable prompt.
// It does not require capture or claim that unavailable traffic tools exist.
const findingTrafficGuidance = "\n\n**Vulnerability traffic evidence (optional):** When reporting a vulnerability with report_finding, use traffic_refs to bind HTTP requests and responses that you have inspected and confirmed support the finding, in reproduction order. Domain and time are only candidate filters; they do not establish a link. Omit traffic_refs or pass [] for TCP or other non-HTTP vulnerabilities, when traffic was not captured, or when there is no exact match. Preserve command output, logs, and other verifiable evidence in evidence, and explain why traffic was not bound. Never guess an ID or repeat probing solely to obtain a capture."

func (t *ToolSet) SetFindingRecorder(r FindingRecorder)   { t.findingRecorder = r }
func (w *Worker) SetFindingRecorder(r FindingRecorder)    { w.findingRecorder = r }
func (p *Planner) SetFindingRecorder(r FindingRecorder)   { p.findingRecorder = r }
func (m *MainAgent) SetFindingRecorder(r FindingRecorder) { m.findingRecorder = r }
