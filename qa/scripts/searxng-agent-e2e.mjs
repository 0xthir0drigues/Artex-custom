import assert from "node:assert/strict";

const base = process.env.ARTEX_BASE_URL ?? "http://artex-agent-test:8787";
const password = process.env.ARTEX_SMOKE_PASSWORD ?? "Container-Smoke-2026!";
const expectedQuery = `"SearXNG" metasearch engine documentation -shopping`;

async function request(path, options = {}) {
  const response = await fetch(`${base}${path}`, options);
  const type = response.headers.get("content-type") ?? "";
  const body = type.includes("application/json") ? await response.json() : await response.text();
  return { response, body };
}

const health = await request("/api/health");
assert.equal(health.response.status, 200, JSON.stringify(health.body));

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

const profiles = await request("/api/llm/profiles", { headers: { cookie } });
assert.equal(profiles.response.status, 200, JSON.stringify(profiles.body));
const existing = profiles.body.profiles.find((item) => item.name === "searxng-agent-e2e");
const profile = await request("/api/llm/profiles", {
  method: "POST",
  headers,
  body: JSON.stringify({
    id: existing ? Number(existing.id) : undefined,
    name: "searxng-agent-e2e",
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

const searchSettings = await request("/api/settings", {
  method: "PUT",
  headers,
  body: JSON.stringify({ web_search_enabled: true, web_search_backend: "searxng" }),
});
assert.equal(searchSettings.response.status, 200, JSON.stringify(searchSettings.body));
assert.equal(searchSettings.body.web_search_enabled, true);
assert.equal(searchSettings.body.web_search_backend, "searxng");

const agentConfig = await request("/api/agents/auto/config", {
  method: "PUT",
  headers,
  body: JSON.stringify({ web_search: true }),
});
assert.equal(agentConfig.response.status, 200, JSON.stringify(agentConfig.body));

const conversation = await request("/api/conversations", {
  method: "POST",
  headers,
  body: JSON.stringify({ agent_key: "auto", title: "SearXNG agent E2E" }),
});
assert.equal(conversation.response.status, 200, JSON.stringify(conversation.body));
assert.ok(Number(conversation.body.id) > 0, JSON.stringify(conversation.body));

const sent = await request(`/api/conversations/${conversation.body.id}/messages`, {
  method: "POST",
  headers,
  body: JSON.stringify({
    message: "ARTEX_SEARXNG_AGENT_E2E. Search the web for the requested material, inspect the returned metadata, and finish.",
  }),
});
assert.equal(sent.response.status, 202, JSON.stringify(sent.body));

let searchResult;
let completed = false;
let lastActivity;
const deadline = Date.now() + 120_000;
while (Date.now() < deadline) {
  const activity = await request(`/api/conversations/${conversation.body.id}/messages?limit=500`, {
    headers: { cookie },
  });
  assert.equal(activity.response.status, 200, JSON.stringify(activity.body));
  lastActivity = activity.body;
  searchResult = (activity.body.items ?? []).find(
    (item) => item.kind === "tool_result" && item.tool?.toLowerCase() === "web_search",
  );
  completed = JSON.stringify(activity.body).includes("ARTEX_SEARXNG_AGENT_E2E_COMPLETE");
  if (searchResult && completed) break;
  await new Promise((resolve) => setTimeout(resolve, 500));
}

assert.ok(searchResult, `agent did not execute web_search: ${JSON.stringify(lastActivity)}`);
assert.equal(searchResult.is_error, false, JSON.stringify(searchResult));
assert.equal(completed, true, `agent did not continue after web_search: ${JSON.stringify(lastActivity)}`);

const detail = await request(`/api/conversations/${conversation.body.id}/messages/${searchResult.seq}`, {
  headers: { cookie },
});
assert.equal(detail.response.status, 200, JSON.stringify(detail.body));
const searchPayload = JSON.parse(detail.body.detail);
assert.equal(searchPayload.backend, "searxng", detail.body.detail);
assert.equal(searchPayload.query, expectedQuery, `query was changed: ${detail.body.detail}`);
assert.ok(Array.isArray(searchPayload.results), detail.body.detail);
assert.ok(searchPayload.results.length > 0, `SearXNG returned no usable result: ${detail.body.detail}`);
assert.ok(searchPayload.results.every((item) => /^https?:\/\//.test(item.url)), detail.body.detail);
assert.ok(searchPayload.results.some((item) => Array.isArray(item.sources) && item.sources.length > 0),
  `SearXNG result provenance is missing: ${detail.body.detail}`);

console.log(JSON.stringify({
  conversation_id: conversation.body.id,
  backend: "searxng",
  query_preserved: true,
  result_returned: true,
  agent_continued: true,
}));
