import assert from "node:assert/strict";

const base = process.env.LITELLM_URL ?? "http://llm-gateway:4000";
const master = process.env.LITELLM_MASTER_KEY ?? "";
const marker = process.env.ARTEX_AUDIT_MARKER ?? "Reply with exactly OK.";

const completion = await fetch(`${base}/v1/chat/completions`, {
  method: "POST",
  headers: { authorization: `Bearer ${master}`, "content-type": "application/json" },
  body: JSON.stringify({ model: "artex-local", messages: [{ role: "user", content: marker }] }),
});
assert.equal(completion.status, 200, await completion.text());

let found;
for (let attempt = 0; attempt < 20; attempt += 1) {
  const response = await fetch(`${base}/spend/logs?start_date=2020-01-01&summarize=false`, {
    headers: { authorization: `Bearer ${master}` },
  });
  const raw = await response.text();
  assert.equal(response.status, 200, raw);
  const payload = JSON.parse(raw);
  const rows = Array.isArray(payload) ? payload : payload.data ?? [];
  found = rows.find((row) => JSON.stringify(row).includes(marker) && JSON.stringify(row).includes("Analysis completed successfully."));
  if (found) break;
  await new Promise((resolve) => setTimeout(resolve, 1000));
}
assert.ok(found, "LiteLLM spend logs did not retain the audited prompt/response");
console.log(JSON.stringify({ gateway_audit: "passed", prompt_and_response_retained: true }));
