import assert from "node:assert/strict";

const base = process.env.ARTEX_BASE_URL ?? "http://artex-agent-test:8787";
const password = process.env.ARTEX_SMOKE_PASSWORD ?? "Container-Smoke-2026!";
const mock = (process.env.ARTEX_MOCK_LLM_URL ?? "http://llm-mock:8080").replace(/\/$/, "");

async function request(path, options = {}) {
  const response = await fetch(`${base}${path}`, options);
  const type = response.headers.get("content-type") ?? "";
  const body = type.includes("application/json") ? await response.json() : await response.text();
  return { response, body };
}

const authStatus = await request("/api/auth/status");
const auth = await request(authStatus.body.initialized ? "/api/auth/login" : "/api/auth/init", {
  method: "POST",
  headers: { "content-type": "application/json" },
  body: JSON.stringify(authStatus.body.initialized
    ? { username: "ARTEX", password }
    : { password }),
});
assert.equal(auth.response.status, 200, JSON.stringify(auth.body));
const cookie = (auth.response.headers.get("set-cookie") ?? "").split(";", 1)[0];
const headers = { "content-type": "application/json", cookie };

// Avoid contention with another QA scenario if the suite is run as a group.
const priorTasks = await request("/api/tasks", { headers: { cookie } });
assert.equal(priorTasks.response.status, 200, JSON.stringify(priorTasks.body));
for (const task of priorTasks.body.tasks ?? []) {
  if (task.paused || task.status === "done" || task.status === "failed") continue;
  const paused = await request(`/api/tasks/${task.id}/control`, {
    method: "POST",
    headers,
    body: JSON.stringify({ action: "pause" }),
  });
  assert.ok([200, 409].includes(paused.response.status), JSON.stringify(paused.body));
}

const profiles = await request("/api/llm/profiles", { headers: { cookie } });
assert.equal(profiles.response.status, 200, JSON.stringify(profiles.body));
const existing = profiles.body.profiles.find((item) => item.name === "browser-agent-e2e");
const profile = await request("/api/llm/profiles", {
  method: "POST",
  headers,
  body: JSON.stringify({ id: existing ? Number(existing.id) : undefined, name: "browser-agent-e2e", streaming: false }),
});
assert.equal(profile.response.status, 200, JSON.stringify(profile.body));
const active = await request("/api/llm/profiles/active", {
  method: "POST",
  headers,
  body: JSON.stringify({ id: profile.body.id }),
});
assert.equal(active.response.status, 200, JSON.stringify(active.body));

const created = await request("/api/tasks", {
  method: "POST",
  headers,
  body: JSON.stringify({
    description: "ARTEX_BROWSER_AGENT_E2E exercise the authorized browser fixture",
    goal: "Use BrowserRunner to interact with the page, preserve a screenshot, and close the session.",
    seed_first_intent: true,
    timeout_seconds: 180,
  }),
});
assert.equal(created.response.status, 201, JSON.stringify(created.body));
const taskID = created.body.id;

const expectedCalls = [
  "call_browser_open_e2e",
  "call_browser_fill_e2e",
  "call_browser_click_e2e",
  "call_browser_screenshot_e2e",
  "call_browser_close_e2e",
];
let items = [];
let completed = false;
const deadline = Date.now() + 180_000;
while (Date.now() < deadline) {
  const activity = await request(`/api/exploration/activity?task=${taskID}&limit=500`, { headers: { cookie } });
  assert.equal(activity.response.status, 200, JSON.stringify(activity.body));
  items = activity.body.items ?? [];
  completed = JSON.stringify(activity.body).includes("ARTEX_BROWSER_AGENT_E2E_COMPLETE");
  if (completed) break;
  await new Promise((resolve) => setTimeout(resolve, 500));
}
assert.equal(completed, true, `browser-driven agent flow did not complete: ${JSON.stringify(items)}`);

const results = new Map(items
  .filter((item) => item.kind === "tool_result" && item.tool?.toLowerCase() === "browserrunner")
  .map((item) => [item.tool_use_id, item]));
for (const callID of expectedCalls) {
  const result = results.get(callID);
  assert.ok(result, `missing BrowserRunner result ${callID}: ${JSON.stringify(items)}`);
  assert.equal(result.is_error, false, JSON.stringify(result));
}

const click = results.get("call_browser_click_e2e");
const clickDetail = await request(`/api/exploration/activity/${click.seq}?task=${taskID}`, { headers: { cookie } });
assert.equal(clickDetail.response.status, 200, JSON.stringify(clickDetail.body));
assert.match(JSON.stringify(clickDetail.body), /Hello Agent/);

const screenshot = results.get("call_browser_screenshot_e2e");
const screenshotDetail = await request(`/api/exploration/activity/${screenshot.seq}?task=${taskID}`, { headers: { cookie } });
assert.equal(screenshotDetail.response.status, 200, JSON.stringify(screenshotDetail.body));
assert.match(JSON.stringify(screenshotDetail.body), /evidence\/browser-e2e\.png/);

const capturedResponse = await fetch(`${mock}/debug/last-request`);
assert.equal(capturedResponse.status, 200);
const captured = await capturedResponse.json();
const browserSchema = captured.tools.find((tool) => tool?.function?.name?.toLowerCase() === "browserrunner");
assert.ok(browserSchema, "BrowserRunner was not exposed to the model");
const browserActions = browserSchema.function.parameters.properties.action.enum;
for (const action of ["cookie_set", "cookie_delete", "storage_get", "storage_set", "set_headers", "evaluate", "response_body"]) {
  assert.ok(browserActions.includes(action), `BrowserRunner schema is missing ${action}`);
}

console.log(JSON.stringify({
  task_id: taskID,
  browser_tool_schema_seen: true,
  browser_actions_completed: expectedCalls.length,
  dom_interaction: "passed",
  screenshot_workspace_path: "evidence/browser-e2e.png",
  session_closed: true,
}));
