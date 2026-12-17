import fs from "node:fs/promises";

const base = process.env.LITELLM_URL ?? "http://llm-gateway:4000";
const master = process.env.LITELLM_MASTER_KEY ?? "";
const keyFile = process.env.LITELLM_CLIENT_KEY_FILE ?? "/var/lib/artex-gateway/client.key";
const modelsFile = process.env.LITELLM_CLIENT_MODELS_FILE ?? "/var/lib/artex-gateway/models";

if (!master.startsWith("sk-")) throw new Error("LITELLM_MASTER_KEY must start with sk-");
const sameModels = (configured) => {
  if (!Array.isArray(configured)) return false;
  const actual = [...new Set(configured.map(String))].sort();
  const expected = [...new Set(models)].sort();
  return actual.length === expected.length && actual.every((model, index) => model === expected[index]);
};

const modelsFrom = (payload) => payload?.info?.models ?? payload?.models ?? payload?.key?.models ?? [];

async function request(path, options = {}) {
  return fetch(`${base}${path}`, {
    ...options,
    headers: { authorization: `Bearer ${master}`, "content-type": "application/json", ...options.headers },
  });
}

const modelResponse = await request("/v1/models");
if (!modelResponse.ok) {
  throw new Error(`LiteLLM model discovery failed (${modelResponse.status}): ${await modelResponse.text()}`);
}
const modelPayload = await modelResponse.json();
const routePriority = ["artex-deepseek", "artex-codex", "artex-local"];
const discovered = new Set(
  (Array.isArray(modelPayload?.data) ? modelPayload.data : [])
    .map((entry) => String(entry?.id ?? ""))
    .filter((model) => routePriority.includes(model)),
);
const models = routePriority.filter((model) => discovered.has(model));
if (models.length === 0) throw new Error("LiteLLM exposed no enabled Artex model routes");

const modelsTemporary = `${modelsFile}.tmp`;
await fs.writeFile(modelsTemporary, `${models.join("\n")}\n`, { mode: 0o444 });
await fs.rename(modelsTemporary, modelsFile);
await fs.chmod(modelsFile, 0o444);
console.log(`discovered LiteLLM routes: ${models.join(", ")}`);

let current = "";
try {
  current = (await fs.readFile(keyFile, "utf8")).trim();
} catch (error) {
  if (error.code !== "ENOENT") throw error;
}

if (current) {
  const check = await request(`/key/info?key=${encodeURIComponent(current)}`);
  if (check.ok) {
    const payload = await check.json();
    if (sameModels(modelsFrom(payload))) {
      console.log("existing Artex LiteLLM virtual key is valid");
      process.exit(0);
    }
    const updated = await request("/key/update", {
      method: "POST",
      body: JSON.stringify({
        key: current,
        models,
        allowed_routes: ["llm_api_routes"],
        metadata: { application: "artex", credential_scope: "inference-only" },
      }),
    });
    if (!updated.ok) throw new Error(`LiteLLM key update failed (${updated.status}): ${await updated.text()}`);
    const verify = await request(`/key/info?key=${encodeURIComponent(current)}`);
    if (!verify.ok || !sameModels(modelsFrom(await verify.json()))) {
      throw new Error("LiteLLM key update did not apply the exact Artex model allowlist");
    }
    console.log("updated restricted Artex LiteLLM virtual key");
    process.exit(0);
  }
}

const number = (name, fallback) => {
  const parsed = Number(process.env[name] ?? fallback);
  if (!Number.isFinite(parsed) || parsed <= 0) throw new Error(`${name} must be positive`);
  return parsed;
};
const generated = await request("/key/generate", {
  method: "POST",
  body: JSON.stringify({
    key_alias: "artex-runtime",
    key_type: "llm_api",
    models,
    allowed_routes: ["llm_api_routes"],
    max_budget: number("LITELLM_CLIENT_MAX_BUDGET", 100),
    budget_duration: process.env.LITELLM_CLIENT_BUDGET_DURATION ?? "30d",
    rpm_limit: number("LITELLM_CLIENT_RPM_LIMIT", 120),
    tpm_limit: number("LITELLM_CLIENT_TPM_LIMIT", 1000000),
    metadata: { application: "artex", credential_scope: "inference-only" },
  }),
});
if (!generated.ok) throw new Error(`LiteLLM key generation failed (${generated.status}): ${await generated.text()}`);
const payload = await generated.json();
if (typeof payload.key !== "string" || !payload.key.startsWith("sk-")) throw new Error("LiteLLM returned no virtual key");
await fs.writeFile(`${keyFile}.tmp`, `${payload.key}\n`, { mode: 0o444 });
await fs.rename(`${keyFile}.tmp`, keyFile);
await fs.chmod(keyFile, 0o444);
if (current && current !== payload.key) {
  const removed = await request("/key/delete", { method: "POST", body: JSON.stringify({ keys: [current] }) });
  if (!removed.ok) console.warn("warning: previous Artex LiteLLM key could not be revoked");
}
console.log("created restricted Artex LiteLLM virtual key");
