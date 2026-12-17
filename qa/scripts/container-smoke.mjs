import assert from "node:assert/strict";

const base = process.env.ARTEX_BASE_URL ?? "http://artex:8787";
const password = process.env.ARTEX_SMOKE_PASSWORD ?? "Container-Smoke-2026!";
const mockLLM = process.env.ARTEX_MOCK_LLM_URL ?? "";
const expectAgentGateway = process.env.ARTEX_EXPECT_AGENT_GATEWAY === "true";

async function request(path, options = {}) {
  const response = await fetch(`${base}${path}`, options);
  const type = response.headers.get("content-type") ?? "";
  const body = type.includes("application/json") ? await response.json() : await response.text();
  return { response, body };
}

const health = await request("/api/health");
assert.equal(health.response.status, 200);
assert.equal(health.body.ok, true);
assert.equal(health.body.service, "artex");

const root = await request("/");
assert.equal(root.response.status, 200);
assert.match(root.body, /<!DOCTYPE html/i);
assert.equal(root.response.headers.get("x-frame-options"), "DENY");

const deepRoute = await request("/system/settings");
assert.equal(deepRoute.response.status, 200);
assert.match(deepRoute.body, /<!DOCTYPE html/i);

const unauthorized = await request("/api/stats");
assert.equal(unauthorized.response.status, 401);

const authStatus = await request("/api/auth/status");
let auth;
if (authStatus.body.initialized) {
  auth = await request("/api/auth/login", {
    method: "POST",
    headers: { "content-type": "application/json" },
    body: JSON.stringify({ username: "ARTEX", password }),
  });
} else {
  auth = await request("/api/auth/init", {
    method: "POST",
    headers: { "content-type": "application/json" },
    body: JSON.stringify({ password }),
  });
}
assert.equal(auth.response.status, 200);
const cookie = (auth.response.headers.get("set-cookie") ?? "").split(";", 1)[0];
assert.match(cookie, /^artex_token=/);

const authenticated = { headers: { cookie } };
// The former direct-provider configuration surface must not exist.
for (const path of ["/api/llm", "/api/llm/models"]) {
  const legacy = await request(path, authenticated);
  assert.equal(legacy.response.status, 404, `${path} unexpectedly preserved a legacy LLM route`);
}
const stats = await request("/api/stats", authenticated);
assert.equal(stats.response.status, 200);
assert.equal(typeof stats.body.llm_configured, "boolean");

if (expectAgentGateway) {
  const recording = await request("/api/settings", {
    method: "PUT",
    headers: { "content-type": "application/json", cookie },
    body: JSON.stringify({ llm_record: true }),
  });
  assert.equal(recording.response.status, 200);
  assert.equal(recording.body.llm_record, true);
}

const created = await request("/api/tasks", {
  method: "POST",
  headers: { "content-type": "application/json", cookie },
  body: JSON.stringify({ description: "container smoke", goal: "validate local isolated workflow" }),
});
assert.equal(created.response.status, 201);
assert.match(created.body.id, /^\d+$/);
assert.ok(created.body.exploration_id > 0);

const tasks = await request("/api/tasks", authenticated);
assert.equal(tasks.response.status, 200);
assert.ok(JSON.stringify(tasks.body).includes(created.body.id));

let llmTestStatus = "skipped";
let agentGatewayCalls = 0;
if (mockLLM) {
  const profiles = await request("/api/llm/profiles", authenticated);
  assert.equal(profiles.response.status, 200);
  const existing = profiles.body.profiles.find((profile) => profile.name === "container-smoke-policy");
  const saved = await request("/api/llm/profiles", {
    method: "POST",
    headers: { "content-type": "application/json", cookie },
    body: JSON.stringify({
      id: existing ? Number(existing.id) : undefined,
      name: "container-smoke-policy",
      streaming: false,
    }),
  });
  assert.equal(saved.response.status, 200);
  const rejectedLegacy = await request("/api/llm/profiles", {
    method: "POST",
    headers: { "content-type": "application/json", cookie },
    body: JSON.stringify({ name: "legacy-direct-route", format: "openai", base_url: mockLLM, api_key: "must-not-be-accepted" }),
  });
  assert.equal(rejectedLegacy.response.status, 400);
  const sanitizedProfiles = await request("/api/llm/profiles", authenticated);
  const sanitized = sanitizedProfiles.body.profiles.find((profile) => profile.id === String(saved.body.id));
  assert.equal(sanitized.model, "artex-local");
  for (const forbidden of ["format", "base_url", "proxy", "api_key", "api_key_hint"]) {
    assert.equal(Object.hasOwn(sanitized, forbidden), false, `profile leaked legacy field ${forbidden}`);
  }
  const activated = await request("/api/llm/profiles/active", {
    method: "POST",
    headers: { "content-type": "application/json", cookie },
    body: JSON.stringify({ id: saved.body.id }),
  });
  assert.equal(activated.response.status, 200);
  const llmTest = await request("/api/llm/test", {
    method: "POST",
    headers: { "content-type": "application/json", cookie },
    body: JSON.stringify({
      streaming: false,
    }),
  });
  assert.equal(llmTest.response.status, 200);
  assert.equal(llmTest.body.ok, true);
  assert.match(llmTest.body.reply, /Analysis completed successfully\./);
  const readyStats = await request("/api/stats", authenticated);
  assert.equal(readyStats.body.llm_configured, true);
  llmTestStatus = "passed";

  if (expectAgentGateway) {
    const deadline = Date.now() + 45_000;
    while (Date.now() < deadline) {
      const records = await request("/api/llm/records/tasks", authenticated);
      assert.equal(records.response.status, 200);
      const taskRecord = (records.body.tasks ?? []).find((item) => item.task_id === created.body.id);
      agentGatewayCalls = taskRecord?.count ?? 0;
      if (agentGatewayCalls > 0) break;
      await new Promise((resolve) => setTimeout(resolve, 500));
    }
    assert.ok(agentGatewayCalls > 0, "Artex agent did not record an LLM gateway call for the created task");
  }
}

console.log(
  JSON.stringify({
    health: health.response.status,
    ui: root.response.status,
    deep_route: deepRoute.response.status,
    unauthorized: unauthorized.response.status,
    auth: auth.response.status,
    stats: stats.response.status,
    task_create: created.response.status,
    task_id: created.body.id,
    llm_test: llmTestStatus,
    agent_gateway_calls: agentGatewayCalls,
    gateway_enforced: llmTestStatus === "passed",
  }),
);
