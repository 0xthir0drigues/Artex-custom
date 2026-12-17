import assert from "node:assert/strict";

const base = process.env.ARTEX_BASE_URL ?? "http://artex:8787";
const password = process.env.ARTEX_SMOKE_PASSWORD ?? "Real-LLM-E2E-2026!";
const expectedModel = process.env.ARTEX_EXPECTED_MODEL ?? "artex-deepseek";

async function request(path, options = {}) {
  const response = await fetch(`${base}${path}`, options);
  const type = response.headers.get("content-type") ?? "";
  const body = type.includes("application/json") ? await response.json() : await response.text();
  return { response, body };
}

function failureView(activity) {
  return (activity?.items ?? []).map((item) => ({
    seq: item.seq,
    kind: item.kind,
    tool: item.tool,
    is_error: item.is_error,
    summary: String(item.summary ?? "").slice(0, 240),
  }));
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
assert.deepEqual(profiles.body.gateway_models, [expectedModel],
  `the isolated gateway must expose only the real route: ${JSON.stringify(profiles.body.gateway_models)}`);
const existing = profiles.body.profiles.find((item) => item.name === "searxng-real-llm-e2e");
const saved = await request("/api/llm/profiles", {
  method: "POST",
  headers,
  body: JSON.stringify({
    id: existing ? Number(existing.id) : undefined,
    name: "searxng-real-llm-e2e",
    model: expectedModel,
    streaming: false,
  }),
});
assert.equal(saved.response.status, 200, JSON.stringify(saved.body));
const profileID = Number(saved.body.id);
assert.ok(profileID > 0, JSON.stringify(saved.body));

const savedProfiles = await request("/api/llm/profiles", { headers: { cookie } });
const profile = savedProfiles.body.profiles.find((item) => Number(item.id) === profileID);
assert.equal(profile?.model, expectedModel, JSON.stringify(profile));

const searchSettings = await request("/api/settings", {
  method: "PUT",
  headers,
  body: JSON.stringify({ web_search_enabled: true, web_search_backend: "searxng" }),
});
assert.equal(searchSettings.response.status, 200, JSON.stringify(searchSettings.body));
assert.equal(searchSettings.body.web_search_enabled, true);
assert.equal(searchSettings.body.web_search_backend, "searxng");

const agentConfig = await request("/api/agents/pentest/config", {
  method: "PUT",
  headers,
  body: JSON.stringify({ web_search: true }),
});
assert.equal(agentConfig.response.status, 200, JSON.stringify(agentConfig.body));

const conversation = await request("/api/conversations", {
  method: "POST",
  headers,
  body: JSON.stringify({
    agent_key: "pentest",
    title: "Real LLM SearXNG E2E",
    llm_profile_id: profileID,
  }),
});
assert.equal(conversation.response.status, 200, JSON.stringify(conversation.body));
assert.ok(Number(conversation.body.id) > 0, JSON.stringify(conversation.body));

const sent = await request(`/api/conversations/${conversation.body.id}/messages`, {
  method: "POST",
  headers,
  body: JSON.stringify({
    message: [
      "Use the web_search tool now to research the official SearXNG documentation.",
      "Do not answer from memory and do not use WebFetch or Bash for the search.",
      "After reading the web_search result, give a concise answer that names the official documentation URL",
      "and mentions at least one source engine present in the search result metadata.",
    ].join(" "),
  }),
});
assert.equal(sent.response.status, 202, JSON.stringify(sent.body));

let activity;
let searchUse;
let searchResult;
const deadline = Date.now() + 240_000;
while (Date.now() < deadline) {
  const polled = await request(`/api/conversations/${conversation.body.id}/messages?limit=500`, {
    headers: { cookie },
  });
  assert.equal(polled.response.status, 200, JSON.stringify(polled.body));
  activity = polled.body;
  searchUse = (activity.items ?? []).find(
    (item) => item.kind === "tool_use" && item.tool?.toLowerCase() === "web_search",
  );
  searchResult = (activity.items ?? []).find(
    (item) => item.kind === "tool_result" && item.tool?.toLowerCase() === "web_search",
  );
  if (!activity.running && searchUse && searchResult) break;
  await new Promise((resolve) => setTimeout(resolve, 1_000));
}

assert.ok(searchUse, `the real model did not call web_search: ${JSON.stringify(failureView(activity))}`);
assert.ok(searchResult, `web_search did not return: ${JSON.stringify(failureView(activity))}`);
assert.equal(searchResult.is_error, false, JSON.stringify(failureView(activity)));
assert.equal(activity.running, false, `the agent did not finish: ${JSON.stringify(failureView(activity))}`);

const detail = await request(`/api/conversations/${conversation.body.id}/messages/${searchResult.seq}`, {
  headers: { cookie },
});
assert.equal(detail.response.status, 200, JSON.stringify(detail.body));
const searchPayload = JSON.parse(detail.body.detail);
assert.equal(searchPayload.backend, "searxng", detail.body.detail);
assert.ok(typeof searchPayload.query === "string" && searchPayload.query.trim().length > 0, detail.body.detail);
assert.ok(Array.isArray(searchPayload.results) && searchPayload.results.length > 0,
  `SearXNG returned no usable result: ${detail.body.detail}`);
assert.ok(searchPayload.results.every((item) => /^https?:\/\//.test(item.url)), detail.body.detail);
const sources = [...new Set(searchPayload.results.flatMap((item) => item.sources ?? []))].sort();
assert.ok(sources.length > 0, `SearXNG result provenance is missing: ${detail.body.detail}`);

const laterAnswer = (activity.items ?? []).find((item) =>
  item.seq > searchResult.seq
  && (item.kind === "text" || item.kind === "result")
  && String(item.summary ?? "").trim().length > 0);
assert.ok(laterAnswer,
  `the model did not produce a final answer after web_search: ${JSON.stringify(failureView(activity))}`);

const resultRecord = (activity.items ?? []).find((item) => item.kind === "result");
assert.ok(resultRecord, `the real model run has no terminal token record: ${JSON.stringify(failureView(activity))}`);
assert.ok((resultRecord.input_tokens ?? 0) > 0, JSON.stringify(resultRecord));
assert.ok((resultRecord.output_tokens ?? 0) > 0, JSON.stringify(resultRecord));

console.log(JSON.stringify({
  conversation_id: Number(conversation.body.id),
  model_route: profile.model,
  web_search_called: true,
  backend: searchPayload.backend,
  query: searchPayload.query,
  result_count: searchPayload.results.length,
  sources,
  final_answer_after_tool: true,
  input_tokens: resultRecord.input_tokens,
  output_tokens: resultRecord.output_tokens,
}));
