const gatewayUrl = (process.env.LITELLM_URL ?? "http://llm-gateway:4000").replace(/\/$/, "");
const mockUrl = (process.env.MOCK_LLM_URL ?? "http://llm-mock:8080").replace(/\/$/, "");
const apiKey = process.env.LITELLM_MASTER_KEY;
const expectedSetting = process.env.EXPECT_PSEUDONYMIZATION ?? "true";

if (!apiKey) throw new Error("LITELLM_MASTER_KEY is required");
if (!["true", "false"].includes(expectedSetting)) throw new Error("EXPECT_PSEUDONYMIZATION must be true or false");
const expectPseudonymization = expectedSetting === "true";

const sensitive = ["admin.prod-lab.internal", "10.23.45.67", "analyst@example.com"];
const codeIdentifiers = ["json.loads", "headers.get", "cookies.set", "round1.jsonl"];

function assert(condition, message) {
  if (!condition) throw new Error(message);
}

async function completion(payload) {
  const response = await fetch(`${gatewayUrl}/v1/chat/completions`, {
    method: "POST",
    headers: {
      authorization: `Bearer ${apiKey}`,
      "content-type": "application/json",
    },
    body: JSON.stringify({ model: "artex-local", ...payload }),
  });
  const body = await response.text();
  assert(response.ok, `gateway returned ${response.status}: ${body}`);
  return { response, body };
}

async function capturedRequestMustMatchMode(label, expectedSensitive = sensitive) {
  const response = await fetch(`${mockUrl}/debug/last-privacy-request`);
  const body = await response.text();
  assert(response.ok, `${label}: mock capture unavailable: ${body}`);
  if (expectPseudonymization) {
    for (const value of expectedSensitive) {
      assert(!body.includes(value), `${label}: upstream received raw sensitive value ${value}`);
    }
    assert(/ref_[a-z0-9]+/.test(body), `${label}: upstream did not receive an FQDN stand-in`);
  } else {
    for (const value of expectedSensitive) {
      assert(body.includes(value), `${label}: disabled mode unexpectedly transformed ${value}`);
    }
  }
  for (const identifier of codeIdentifiers) {
    assert(body.includes(identifier), `${label}: source-code identifier was incorrectly pseudonymized: ${identifier}`);
  }
}

const marker = `ARTEX_PRIVACY_E2E Repeat exactly: ${sensitive.join(" | ")} Code identifiers: ${codeIdentifiers.join(" | ")}`;
const normal = await completion({ messages: [{ role: "user", content: marker }] });
const normalJson = JSON.parse(normal.body);
const normalText = normalJson.choices?.[0]?.message?.content ?? "";
for (const value of sensitive) assert(normalText.includes(value), `non-stream: response did not restore ${value}`);
await capturedRequestMustMatchMode("non-stream");

const toolArguments = JSON.stringify({ fqdn: sensitive[0], address: sensitive[1], owner: sensitive[2] });
const tool = await completion({
  messages: [
    { role: "user", content: `ARTEX_PRIVACY_E2E Return the existing tool call unchanged. Code identifiers: ${codeIdentifiers.join(" | ")}` },
    {
      role: "assistant",
      content: null,
      tool_calls: [{
        id: "call_privacy_test",
        type: "function",
        function: { name: "inspect_target", arguments: toolArguments },
      }],
    },
  ],
});
const restoredArguments = JSON.parse(JSON.parse(tool.body).choices[0].message.tool_calls[0].function.arguments);
assert(restoredArguments.fqdn === sensitive[0], "tool call: FQDN was not restored");
assert(restoredArguments.address === sensitive[1], "tool call: IP was not restored");
assert(restoredArguments.owner === sensitive[2], "tool call: email was not restored");
await capturedRequestMustMatchMode("tool call");

const streamed = await completion({ stream: true, stream_options: { include_usage: true }, messages: [{ role: "user", content: marker }] });
let streamedText = "";
for (const line of streamed.body.split("\n")) {
  if (!line.startsWith("data: ") || line === "data: [DONE]") continue;
  const event = JSON.parse(line.slice(6));
  streamedText += event.choices?.[0]?.delta?.content ?? "";
}
for (const value of sensitive) assert(streamedText.includes(value), `stream: response did not restore ${value}`);
await capturedRequestMustMatchMode("stream");

const streamedTool = await completion({
  stream: true,
  stream_options: { include_usage: true },
  messages: [{
    role: "user",
    content: `ARTEX_PRIVACY_E2E ARTEX_PRIVACY_STREAM_TOOL ${sensitive[0]} Code identifiers: ${codeIdentifiers.join(" | ")}`,
  }],
});
let streamedArguments = "";
for (const line of streamedTool.body.split("\n")) {
  if (!line.startsWith("data: ") || line === "data: [DONE]") continue;
  const event = JSON.parse(line.slice(6));
  for (const toolCall of event.choices?.[0]?.delta?.tool_calls ?? []) {
    streamedArguments += toolCall.function?.arguments ?? "";
  }
}
const restoredStreamedTool = JSON.parse(streamedArguments);
assert(restoredStreamedTool.fqdn === sensitive[0], "streamed tool call: FQDN was not restored");
assert(!/ref_[a-z0-9]+/.test(streamedArguments), "streamed tool call leaked a pseudonym placeholder");
await capturedRequestMustMatchMode("streamed tool call", [sensitive[0]]);

if (expectPseudonymization) {
  // LiteLLM's Shield adapter sends one text entry per conversation fragment.
  // This deliberately exceeds the Shield defaults (256 texts / 1M chars) while
  // staying inside Artex's configured bounded ceilings. It reproduces the 413
  // that previously blocked long autonomous campaigns.
  const longMessages = Array.from({ length: 300 }, (_, index) => ({
    role: "user",
    content: `Long campaign context ${index}: ${"A".repeat(4000)}`,
  }));
  longMessages.push({ role: "user", content: marker });
  const longConversation = await completion({ messages: longMessages });
  const longText = JSON.parse(longConversation.body).choices?.[0]?.message?.content ?? "";
  for (const value of sensitive) assert(longText.includes(value), `long conversation: response did not restore ${value}`);
  await capturedRequestMustMatchMode("long conversation");
}

console.log(expectPseudonymization
  ? "PASS: raw values were absent upstream, code identifiers stayed intact, long conversations passed bounded guardrails, and values were restored in normal, tool-call, content-stream, and tool-stream responses"
  : "PASS: disabled mode passed raw values upstream and preserved normal, tool-call, and streaming behavior without rewriting code identifiers");
