package agent

import (
	"context"
	"encoding/json"

	actool "artex.local/artex/internal/norma/tool"
)

// This file turns built-in tools from code-only definitions into an enumerable
// catalog whose presentation can be overridden by the database:
//   - BuiltinToolSeeds expands the built-in tool sets for the execution agents
//     into seed records containing a key, description, parameter schema, and
//     default agent bindings. The service idempotently seeds these into tools at startup.
//   - ToolResolve filters assembled tools by agent, overrides their descriptions
//     and schemas, and injects parameter defaults from the tools table at runtime.
// Keys and handlers remain code-owned; the DB changes only prose and defaults.
// A handler's behavior always comes from code. The DB can alter only the
// description and default inputs shown to the model.

// ToolSeed is a seedable snapshot of a built-in tool. Key is CoreTool.Name and is
// permanently tied to its handler, so it is read-only in the UI. Desc and Schema
// come from the code definition; Agents contains the default code-owned bindings.
type ToolSeed struct {
	Key    string         // CoreTool.Name; immutable primary key.
	Desc   string         // Top-level description, overridable in the UI.
	Schema map[string]any // Parameter JSON Schema; structure is read-only, but descriptions/defaults are editable.
	Agents []string       // Default bound agent keys (worker/planner/mainagent).
}

// builtinToolsByAgent uses an inert ToolSet with nil stores to construct each
// execution agent's domain-tool set. Tool constructors only put closures into
// specs and do not dereference stores during construction, so nil is safe. These
// instances are used only for Name, Description, and InputSchema; they are never called.
//
// SDK generic tools from actool.DefaultTools (Read/Write/Edit/MultiEdit/LS/Glob/
// Grep/Bash) are deliberately excluded. Every agent always has them, so there is
// no binding choice, and most of their descriptions live in Prompt while this
// table overrides only Description. Seeding them would create misleading partial
// overrides. With no DB row, ToolResolve passes them through unchanged. Only
// Artex domain tools are managed by this catalog.
func builtinToolsByAgent() map[string][]actool.CoreTool {
	ts := NewToolSet(nil, "")
	return map[string][]actool.CoreTool{
		"mainagent": ts.MainAgentTools(),
		"planner":   ts.PlannerTools(),
		"worker":    ts.WorkerTools(),
		// Goals (the goal decomposer) binds set_goals and set_constraints by default
		// so it can persist decomposed goals and extracted operational constraints.
		// Main Agent uses the same managed tools; the UI can edit their presentation
		// and select agent bindings.
		"goals": {ts.setGoals(), ts.setConstraints()},
		// Auto binds vulnerability reporting and asset-management tools by default.
		// Other domain tools can be selected in the UI. New databases receive these
		// seeds; seedAutoDefaultBindings migrates older databases.
		"auto": {ts.addFinding(), ts.insertAssets(), ts.addCompanyScope(), ts.listAssets(), ts.listCompanies()},
		// Pentest (the standalone penetration-testing agent) binds tools for listing
		// and inserting assets, reporting and listing vulnerabilities, and listing
		// companies. New databases receive these seeds; seedPentestDefaultBindings
		// migrates older databases.
		"pentest": {ts.listAssets(), ts.insertAssets(), ts.addFinding(), ts.listFindings(), ts.listCompanies()},
	}
}

// defaultUnbound lists system tools that remain visible in the catalog and can be
// assigned manually in the UI, but are bound to no agent by default. ToolResolve
// drops an empty-bound tool for every agent, requiring explicit opt-in. Such tools
// remain in an agent's base set (for example goal_met in PlannerTools) so seeding
// can read their description/schema and ToolResolve can retain them after a user
// assigns them.
//
// goal_met bypasses per-goal prove_goal calls and declares the entire task done.
// This high-impact shortcut risks false positives and duplicates automatic task
// completion after prove_goal marks the final goal, so no agent receives it by
// default. It can be assigned manually when needed.
var defaultUnbound = map[string]bool{"goal_met": true}

// BuiltinToolSeeds deduplicates and merges every agent's built-in tool set into a
// seed list. Tools shared by multiple agents, such as list_assets, become one
// entry whose Agents is their union. Tools in defaultUnbound receive no bindings.
func BuiltinToolSeeds() []ToolSeed {
	byAgent := builtinToolsByAgent()
	order := []string{"mainagent", "goals", "planner", "worker", "auto", "pentest"}

	type acc struct {
		tool   actool.CoreTool
		agents []string
	}
	m := map[string]*acc{}
	var keys []string
	for _, ak := range order {
		for _, t := range byAgent[ak] {
			a, ok := m[t.Name()]
			if !ok {
				a = &acc{tool: t}
				m[t.Name()] = a
				keys = append(keys, t.Name())
			}
			a.agents = append(a.agents, ak)
		}
	}

	out := make([]ToolSeed, 0, len(keys))
	for _, k := range keys {
		a := m[k]
		agents := a.agents
		if defaultUnbound[k] {
			agents = []string{} // Cataloged and manually assignable, but unbound by default; use [] rather than null.
		}
		out = append(out, ToolSeed{
			Key:    k,
			Desc:   a.tool.Description(),
			Schema: a.tool.InputSchema(),
			Agents: agents,
		})
	}
	return out
}

// ToolResolve, if set, post-processes an agent's fully-assembled tool list against
// the DB tools table: it drops tools not bound to this agent (or globally disabled)
// and wraps the rest so the model sees the DB-overridden description/schema and
// default inputs are injected. Tools with no matching DB row (MCP/skill/host tools like
// traffic) pass through untouched. nil = tools unchanged. Wired in server/assembly.go.
var ToolResolve func(ctx context.Context, agentKey string, tools []actool.CoreTool) []actool.CoreTool

// DecorateTool wraps t so Description()/InputSchema() report the DB overrides and
// Call() injects scalar parameter defaults (from schema's "default" props) whenever
// the model omitted them. Name/Prompt/permission/scheduler flags delegate to t, so
// the tool's identity and handler are unchanged. Empty desc/schema fall back to t's.
func DecorateTool(t actool.CoreTool, desc string, schema map[string]any) actool.CoreTool {
	if desc == "" {
		desc = t.Description()
	}
	if len(schema) == 0 {
		schema = t.InputSchema()
	}
	return &overriddenTool{CoreTool: t, desc: desc, schema: schema}
}

// overriddenTool is a CoreTool decorator: it embeds the original (so all behavioral
// methods — Prompt/IsReadOnly/IsConcurrencySafe/CheckPermissions/Name — delegate)
// and overrides only the model-facing description/schema plus default injection.
type overriddenTool struct {
	actool.CoreTool
	desc   string
	schema map[string]any
}

func (o *overriddenTool) Description() string         { return o.desc }
func (o *overriddenTool) InputSchema() map[string]any { return o.schema }

func (o *overriddenTool) Call(ctx context.Context, in json.RawMessage, tc *actool.ToolContext) (actool.Result, error) {
	return o.CoreTool.Call(ctx, injectDefaults(in, o.schema), tc)
}

// injectDefaults fills scalar parameter defaults declared in the (possibly edited)
// schema into the input JSON whenever the model omitted the field or left it empty/
// null. Structure (names/types/required) is untouched; only default values are merged in.
func injectDefaults(in json.RawMessage, schema map[string]any) json.RawMessage {
	defs := scalarDefaults(schema)
	if len(defs) == 0 {
		return in
	}
	m := map[string]json.RawMessage{}
	if len(in) > 0 {
		if err := json.Unmarshal(in, &m); err != nil {
			return in // non-object input: don't touch it
		}
	}
	changed := false
	for k, dv := range defs {
		if cur, ok := m[k]; !ok || isEmptyJSON(cur) {
			m[k] = dv
			changed = true
		}
	}
	if !changed {
		return in
	}
	b, err := json.Marshal(m)
	if err != nil {
		return in
	}
	return b
}

// scalarDefaults extracts properties[k]["default"] for scalar params (string/
// integer/number/boolean). Array/object defaults are skipped: merging them is
// ambiguous and not worth the surprise.
func scalarDefaults(schema map[string]any) map[string]json.RawMessage {
	props, _ := schema["properties"].(map[string]any)
	if len(props) == 0 {
		return nil
	}
	out := map[string]json.RawMessage{}
	for name, raw := range props {
		p, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		dv, ok := p["default"]
		if !ok || dv == nil {
			continue
		}
		switch p["type"] {
		case "string", "integer", "number", "boolean":
			if b, err := json.Marshal(dv); err == nil {
				out[name] = b
			}
		}
	}
	return out
}

func isEmptyJSON(raw json.RawMessage) bool {
	s := string(raw)
	return s == "null" || s == `""`
}
