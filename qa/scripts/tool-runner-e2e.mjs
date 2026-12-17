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

const health = await request("/api/health");
assert.equal(health.response.status, 200);

const unauthorized = await request("/api/stats");
assert.equal(unauthorized.response.status, 401);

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
assert.match(cookie, /^artex_token=/);

const headers = { "content-type": "application/json", cookie };
const captureEnabled = await request("/api/settings", {
  method: "PUT",
  headers,
  body: JSON.stringify({ traffic_capture: true }),
});
assert.equal(captureEnabled.response.status, 200, JSON.stringify(captureEnabled.body));
assert.equal(captureEnabled.body.traffic_capture_available, true);
assert.equal(captureEnabled.body.traffic_capture, true);
// Keep the E2E deterministic when it is run after the broader frontend suite:
// background demo tasks otherwise continue to occupy the task concurrency cap.
const priorTasks = await request("/api/tasks", { headers: { cookie } });
assert.equal(priorTasks.response.status, 200);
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
assert.equal(profiles.response.status, 200);
const existing = profiles.body.profiles.find((profile) => profile.name === "tool-runner-e2e");
const profile = await request("/api/llm/profiles", {
  method: "POST",
  headers,
  body: JSON.stringify({
    id: existing ? Number(existing.id) : undefined,
    name: "tool-runner-e2e",
    streaming: false,
  }),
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
    description: "ASSESSMENT_TOOL_RUNNER_E2E isolated tool execution for qa-private.target.example",
    goal: "Use PentestRunner exactly as requested and verify its returned marker.",
    seed_first_intent: true,
    timeout_seconds: 120,
  }),
});
assert.equal(created.response.status, 201, JSON.stringify(created.body));
const taskID = created.body.id;

let toolResult;
let sharedScriptWriteResult;
let activityBody;
const deadline = Date.now() + 120_000;
while (Date.now() < deadline) {
  const activity = await request(`/api/exploration/activity?task=${taskID}&limit=500`, {
    headers: { cookie },
  });
  assert.equal(activity.response.status, 200, JSON.stringify(activity.body));
  activityBody = activity.body;
  toolResult = (activity.body.items ?? []).find(
    (item) => item.kind === "tool_result" && item.tool?.toLowerCase() === "pentestrunner",
  );
  sharedScriptWriteResult = (activity.body.items ?? []).find(
    (item) => item.kind === "tool_result" && item.tool?.toLowerCase() === "write"
      && JSON.stringify(item).includes("tool-runner-e2e.py"),
  );
  if (toolResult) break;
  await new Promise((resolve) => setTimeout(resolve, 500));
}
assert.ok(toolResult, `PentestRunner result was not persisted: ${JSON.stringify(activityBody)}`);
assert.ok(sharedScriptWriteResult, `shared runner script was not created: ${JSON.stringify(activityBody)}`);
assert.equal(sharedScriptWriteResult.is_error, false, JSON.stringify(sharedScriptWriteResult));
assert.equal(toolResult.is_error, false, JSON.stringify(toolResult));

const detail = await request(`/api/exploration/activity/${toolResult.seq}?task=${taskID}`, {
  headers: { cookie },
});
assert.equal(detail.response.status, 200, JSON.stringify(detail.body));
assert.match(JSON.stringify(detail.body), /ASSESSMENT_TOOL_RUNNER_E2E_OK/);
assert.match(JSON.stringify(detail.body), /SCOPE=qa-private\.target\.example/,
  "Worker assignment target was not restored before Kali execution");
assert.doesNotMatch(JSON.stringify(detail.body), /SCOPE=ref_[a-z0-9]+/,
  "Worker assignment target reached Kali as a pseudonym placeholder");

let completed = false;
let synchronizedArtifactResult;
let nodeRunnerResult;
let nodeArtifactResult;
let jdbcRunnerResult;
while (Date.now() < deadline) {
  const activity = await request(`/api/exploration/activity?task=${taskID}&limit=500`, {
    headers: { cookie },
  });
  completed = JSON.stringify(activity.body).includes("ASSESSMENT_TOOL_RUNNER_E2E_COMPLETE");
  synchronizedArtifactResult = (activity.body.items ?? []).find(
    (item) => item.kind === "tool_result" && item.tool?.toLowerCase() === "read"
      && item.tool_use_id === "call_synced_artifact_read_e2e",
  );
  nodeRunnerResult = (activity.body.items ?? []).find(
    (item) => item.kind === "tool_result" && item.tool?.toLowerCase() === "pentestrunner"
      && item.tool_use_id === "call_node_runner_e2e",
  );
  nodeArtifactResult = (activity.body.items ?? []).find(
    (item) => item.kind === "tool_result" && item.tool?.toLowerCase() === "read"
      && item.tool_use_id === "call_node_artifact_read_e2e",
  );
  jdbcRunnerResult = (activity.body.items ?? []).find(
    (item) => item.kind === "tool_result" && item.tool?.toLowerCase() === "pentestrunner"
      && item.tool_use_id === "call_jdbc_runner_e2e",
  );
  if (completed) break;
  await new Promise((resolve) => setTimeout(resolve, 500));
}
assert.equal(completed, true, "agent did not continue after the tool result");
assert.ok(synchronizedArtifactResult, "Kali-generated artifact was not synchronized back to the task workspace");
assert.equal(synchronizedArtifactResult.is_error, false, JSON.stringify(synchronizedArtifactResult));
assert.ok(nodeRunnerResult, "Node.js was not executed through PentestRunner");
assert.equal(nodeRunnerResult.is_error, false, JSON.stringify(nodeRunnerResult));
assert.ok(nodeArtifactResult, "Node.js relative output was not synchronized back to the task workspace");
assert.equal(nodeArtifactResult.is_error, false, JSON.stringify(nodeArtifactResult));
assert.match(JSON.stringify(nodeArtifactResult), /ASSESSMENT_NODE_E2E_OK/);
assert.ok(jdbcRunnerResult, "jdbc-query was not executed through PentestRunner");
assert.equal(jdbcRunnerResult.is_error, false, JSON.stringify(jdbcRunnerResult));
const jdbcDetail = await request(`/api/exploration/activity/${jdbcRunnerResult.seq}?task=${taskID}`, {
  headers: { cookie },
});
assert.equal(jdbcDetail.response.status, 200, JSON.stringify(jdbcDetail.body));
assert.match(JSON.stringify(jdbcDetail.body), /org\.postgresql\.Driver/);
assert.match(JSON.stringify(jdbcDetail.body), /org\.mariadb\.jdbc\.Driver/);
assert.match(JSON.stringify(jdbcDetail.body), /org\.sqlite\.JDBC/);
assert.match(JSON.stringify(jdbcDetail.body), /org\.h2\.Driver/);

let capturedTraffic;
const trafficDeadline = Date.now() + 15_000;
while (Date.now() < trafficDeadline) {
  const traffic = await request("/api/traffic?page=0&size=100", {
    headers: { cookie },
  });
  assert.equal(traffic.response.status, 200, JSON.stringify(traffic.body));
  capturedTraffic = traffic.body;
  if ((traffic.body.exchanges ?? []).some((exchange) => exchange.url?.includes("/health"))) break;
  await new Promise((resolve) => setTimeout(resolve, 250));
}
const healthExchange = (capturedTraffic?.exchanges ?? []).find(
  (exchange) => exchange.url?.includes("/health"),
);
assert.ok(healthExchange, `Kali HTTP traffic was not captured: ${JSON.stringify(capturedTraffic)}`);
assert.equal(healthExchange.status, 200);
const capturedDetail = await request(`/api/traffic/exchange?id=${encodeURIComponent(healthExchange.id)}`, {
  headers: { cookie },
});
assert.equal(capturedDetail.response.status, 200, JSON.stringify(capturedDetail.body));
assert.match(capturedDetail.body.req, /GET \/health HTTP\/1\.1/);
assert.match(capturedDetail.body.resp, /HTTP 200/);
assert.match(capturedDetail.body.resp, /\{"ok":true\}/);

const capturedResponse = await fetch(`${mock}/debug/tool-runner-request`);
assert.equal(capturedResponse.status, 200);
const captured = await capturedResponse.json();
assert.ok(captured.tools.some((tool) => tool?.function?.name?.toLowerCase() === "pentestrunner"));
assert.ok(captured.tools.some((tool) => tool?.function?.name?.toLowerCase() === "webfetch"),
  "WebFetch must remain available for legitimate external retrieval");
const bashSchema = captured.tools.find((tool) => tool?.function?.name?.toLowerCase() === "bash");
assert.match(bashSchema?.function?.description ?? "", /must use PentestRunner|use PentestRunner/i);
assert.ok(captured.messages.some(
  (message) => message.role === "tool" && message.tool_call_id === "call_pentest_runner_e2e",
));
const modelContext = JSON.stringify({ messages: captured.messages, tools: captured.tools });
assert.doesNotMatch(modelContext, /(^|[^a-z0-9])(artex|norma)(?=$|[^a-z0-9])/i,
  "code-owned model context disclosed the platform or internal agent runtime identity");

const stats = await request(`/api/stats?task=${taskID}`, { headers: { cookie } });
assert.equal(stats.response.status, 200);
assert.equal(stats.body.llm_configured, true);
const tasks = await request("/api/tasks", { headers: { cookie } });
assert.equal(tasks.response.status, 200);
assert.ok(JSON.stringify(tasks.body).includes(taskID));
const legacy = await request("/api/llm", { headers: { cookie } });
assert.equal(legacy.response.status, 404);

// Defense in depth: even if a gateway/provider regression leaves a reserved
// pseudonym in a tool call, the global Artex wrapper must reject it before the
// Kali runner (or any other tool) sees it.
const blockedCreated = await request("/api/tasks", {
  method: "POST",
  headers,
  body: JSON.stringify({
    description: "ASSESSMENT_UNRESOLVED_REF_E2E fail-closed tool execution",
    goal: "Attempt the requested PentestRunner call and process its error.",
    seed_first_intent: true,
    timeout_seconds: 120,
  }),
});
assert.equal(blockedCreated.response.status, 201, JSON.stringify(blockedCreated.body));
const blockedTaskID = blockedCreated.body.id;
let blockedResult;
let blockedWebFetchResult;
let blockedActivityBody;
const blockedDeadline = Date.now() + 120_000;
while (Date.now() < blockedDeadline) {
  const activity = await request(`/api/exploration/activity?task=${blockedTaskID}&limit=500`, {
    headers: { cookie },
  });
  assert.equal(activity.response.status, 200, JSON.stringify(activity.body));
  blockedActivityBody = activity.body;
  blockedResult = (activity.body.items ?? []).find(
    (item) => item.kind === "tool_result" && item.tool?.toLowerCase() === "pentestrunner",
  );
  blockedWebFetchResult = (activity.body.items ?? []).find(
    (item) => item.kind === "tool_result" && item.tool?.toLowerCase() === "webfetch",
  );
  if (blockedResult && blockedWebFetchResult) break;
  await new Promise((resolve) => setTimeout(resolve, 500));
}
assert.ok(blockedResult, `blocked PentestRunner result was not persisted: ${JSON.stringify(blockedActivityBody)}`);
assert.ok(blockedWebFetchResult, `blocked WebFetch result was not persisted: ${JSON.stringify(blockedActivityBody)}`);
assert.equal(blockedResult.is_error, true, JSON.stringify(blockedResult));
assert.equal(blockedWebFetchResult.is_error, true, JSON.stringify(blockedWebFetchResult));
const blockedDetail = await request(`/api/exploration/activity/${blockedResult.seq}?task=${blockedTaskID}`, {
  headers: { cookie },
});
assert.equal(blockedDetail.response.status, 200, JSON.stringify(blockedDetail.body));
assert.match(JSON.stringify(blockedDetail.body), /unresolved LLM pseudonymization placeholder/);
assert.doesNotMatch(JSON.stringify(blockedDetail.body), /job_[a-z0-9]+/,
  "blocked placeholder unexpectedly reached the Kali job API");
const blockedWebFetchDetail = await request(`/api/exploration/activity/${blockedWebFetchResult.seq}?task=${blockedTaskID}`, {
  headers: { cookie },
});
assert.equal(blockedWebFetchDetail.response.status, 200, JSON.stringify(blockedWebFetchDetail.body));
assert.match(JSON.stringify(blockedWebFetchDetail.body), /unresolved LLM pseudonymization placeholder/);
assert.doesNotMatch(JSON.stringify(blockedWebFetchDetail.body), /dial tcp|lookup ref_/,
  "blocked placeholder unexpectedly reached WebFetch networking");

let blockedCompleted = false;
while (Date.now() < blockedDeadline) {
  const activity = await request(`/api/exploration/activity?task=${blockedTaskID}&limit=500`, {
    headers: { cookie },
  });
  blockedCompleted = JSON.stringify(activity.body).includes("ASSESSMENT_UNRESOLVED_REF_BLOCKED");
  if (blockedCompleted) break;
  await new Promise((resolve) => setTimeout(resolve, 500));
}
assert.equal(blockedCompleted, true, "agent did not continue after the fail-closed tool result");

const captureDisabled = await request("/api/settings", {
  method: "PUT",
  headers,
  body: JSON.stringify({ traffic_capture: false }),
});
assert.equal(captureDisabled.response.status, 200, JSON.stringify(captureDisabled.body));
assert.equal(captureDisabled.body.traffic_capture, false);
assert.equal(captureDisabled.body.traffic_capture_available, true);

console.log(JSON.stringify({
  task_id: taskID,
  tool: toolResult.tool,
  tool_result_marker: "ASSESSMENT_TOOL_RUNNER_E2E_OK",
  agent_completion_marker: "ASSESSMENT_TOOL_RUNNER_E2E_COMPLETE",
  jdbc_through_agent: "passed",
  llm_tool_schema_seen: true,
  llm_tool_result_seen: true,
  adjacent_api_checks: "passed",
  unresolved_placeholder_task_id: blockedTaskID,
  unresolved_placeholder_blocked_before_runner: true,
  kali_http_capture: "passed",
  capture_toggle_off: "passed",
}));
