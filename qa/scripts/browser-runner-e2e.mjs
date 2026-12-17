import assert from "node:assert/strict";
import http from "node:http";

const socketPath = process.env.ARTEX_BROWSER_RUNNER_SOCKET || "/run/browser-runner/runner.sock";
const target = process.env.ARTEX_BROWSER_FIXTURE_URL || "http://browser-fixture:8090/";

function request(method, path, body) {
  return new Promise((resolve, reject) => {
    const encoded = body === undefined ? null : Buffer.from(JSON.stringify(body));
    const req = http.request({
      socketPath,
      method,
      path,
      headers: encoded ? { "content-type": "application/json", "content-length": encoded.length } : {},
    }, (response) => {
      const chunks = [];
      response.on("data", (chunk) => chunks.push(chunk));
      response.on("end", () => {
        const parsed = JSON.parse(Buffer.concat(chunks).toString("utf8"));
        if (response.statusCode < 200 || response.statusCode >= 300) reject(new Error(JSON.stringify(parsed)));
        else resolve(parsed);
      });
    });
    req.on("error", reject);
    if (encoded) req.write(encoded);
    req.end();
  });
}

const health = await request("GET", "/healthz");
assert.equal(health.status, "ok");

let result = await request("POST", "/v1/action", { action: "open", session: "qa", url: target });
assert.equal(result.title, "Browser Runner Fixture");
assert.equal(result.status, 200);
const observedIdentity = await fetch(new URL("/debug/user-agent", target)).then((response) => response.json());
assert.match(observedIdentity.user_agent, /^Mozilla\/5\.0 .* Chrome\/[0-9]+\.0\.0\.0 Safari\/537\.36$/);
assert.doesNotMatch(observedIdentity.user_agent, /artex|norma|headless|playwright/i);
if (observedIdentity.sec_ch_ua) assert.match(observedIdentity.sec_ch_ua, /Google Chrome/);
if (observedIdentity.sec_ch_ua_platform) assert.match(observedIdentity.sec_ch_ua_platform, /Linux/);
assert.doesNotMatch(JSON.stringify(observedIdentity), /artex|norma|headless|playwright/i);
const input = result.elements.find((element) => element.tag === "input" && element.name === "name");
const button = result.elements.find((element) => element.tag === "button" && element.text === "Send");
const link = result.elements.find((element) => element.tag === "a" && element.text === "Next page");
assert.ok(input?.ref && button?.ref && link?.ref, JSON.stringify(result.elements));

result = await request("POST", "/v1/action", { action: "fill", session: "qa", ref: input.ref, text: "Agent" });
const refreshedButton = result.elements.find((element) => element.tag === "button" && element.text === "Send");
assert.ok(refreshedButton?.ref);
result = await request("POST", "/v1/action", { action: "click", session: "qa", ref: refreshedButton.ref, wait_ms: 500 });
assert.match(result.body_text, /Hello Agent/);

const network = await request("POST", "/v1/action", { action: "network", session: "qa", limit: 100 });
assert.ok(network.entries.some((entry) => entry.url.endsWith("/api/ping") && entry.event === "response" && entry.status === 200));
assert.ok(network.entries.some((entry) => entry.url.includes("/api/action?name=Agent") && entry.method === "POST"));

const cookies = await request("POST", "/v1/action", { action: "cookies", session: "qa" });
const cookie = cookies.cookies.find((entry) => entry.name === "fixture_session");
assert.equal(cookie.httpOnly, true);
assert.equal(cookie.value, "secret-value");

await request("POST", "/v1/action", {
  action: "cookie_set",
  session: "qa",
  url: target,
  name: "qa_session",
  value: "qa-cookie-secret",
  http_only: true,
  same_site: "Lax",
});
let mutableCookies = await request("POST", "/v1/action", { action: "cookies", session: "qa" });
assert.equal(mutableCookies.cookies.find((entry) => entry.name === "qa_session")?.value, "qa-cookie-secret");
await request("POST", "/v1/action", { action: "cookie_delete", session: "qa", name: "qa_session" });
mutableCookies = await request("POST", "/v1/action", { action: "cookies", session: "qa" });
assert.equal(mutableCookies.cookies.some((entry) => entry.name === "qa_session"), false);

const storage = await request("POST", "/v1/action", { action: "storage", session: "qa" });
assert.equal(storage.local_storage.fixture_key, "fixture_value");
await request("POST", "/v1/action", {
  action: "storage_set",
  session: "qa",
  storage_area: "local",
  key: "access_token",
  value: "qa-token-secret",
});
const storedToken = await request("POST", "/v1/action", {
  action: "storage_get",
  session: "qa",
  storage_area: "local",
  key: "access_token",
});
assert.equal(storedToken.value, "qa-token-secret");
const allStoredTokens = await request("POST", "/v1/action", {
  action: "storage_get",
  session: "qa",
  storage_area: "local",
});
assert.equal(allStoredTokens.entries.access_token, "qa-token-secret");

const evaluated = await request("POST", "/v1/action", {
  action: "evaluate",
  session: "qa",
  expression: "({title: document.title, token: localStorage.getItem('access_token')})",
});
assert.equal(evaluated.value.title, "Browser Runner Fixture");
assert.equal(evaluated.value.token, "qa-token-secret");

await request("POST", "/v1/action", {
  action: "set_headers",
  session: "qa",
  headers: { "X-QA-Session": "qa-header-secret" },
});
const echoed = await request("POST", "/v1/action", {
  action: "evaluate",
  session: "qa",
  expression: "fetch('/api/echo', {method: 'POST', headers: {'content-type': 'application/json'}, body: JSON.stringify({probe: 'browser'})}).then(r => r.json())",
});
assert.equal(echoed.value.x_qa_session, "qa-header-secret");
assert.equal(echoed.value.body, '{"probe":"browser"}');

const expandedNetwork = await request("POST", "/v1/action", { action: "network", session: "qa", limit: 100 });
const echoRequest = expandedNetwork.entries.find((entry) => entry.event === "request" && entry.url.endsWith("/api/echo"));
const echoResponse = expandedNetwork.entries.find((entry) => entry.event === "response" && entry.url.endsWith("/api/echo"));
assert.equal(echoRequest.headers["x-qa-session"], "qa-header-secret");
assert.equal(echoRequest.post_data, '{"probe":"browser"}');
assert.match(echoResponse.response_ref, /^r[1-9][0-9]*$/);
// Move Chromium away from the resource before reading it. BrowserRunner must
// retain a bounded copy rather than relying on a later CDP getResponseBody call.
await request("POST", "/v1/action", { action: "goto", session: "qa", url: new URL("/next", target).href });
const echoBody = await request("POST", "/v1/action", {
  action: "response_body",
  session: "qa",
  response_ref: echoResponse.response_ref,
});
assert.match(echoBody.body, /qa-header-secret/);
await request("POST", "/v1/action", {
  action: "storage_remove",
  session: "qa",
  storage_area: "local",
  key: "access_token",
});

const screenshot = await request("POST", "/v1/action", { action: "screenshot", session: "qa" });
const png = Buffer.from(screenshot.screenshot_base64, "base64");
assert.equal(png.subarray(0, 8).toString("hex"), "89504e470d0a1a0a");

result = await request("POST", "/v1/action", { action: "goto", session: "qa", url: new URL("/next", target).href });
assert.equal(result.title, "Next Fixture Page");
assert.match(result.body_text, /Next page reached/);

const closed = await request("POST", "/v1/action", { action: "close", session: "qa" });
assert.equal(closed.closed, true);
console.log(JSON.stringify({ browser: true, browser_user_agent: observedIdentity.user_agent, browser_identity_sanitized: true, dom: true, interaction: true, network: true, cookie_manipulation: true, storage_token_manipulation: true, custom_headers: true, page_javascript: true, durable_response_body: true, screenshot: true }));
