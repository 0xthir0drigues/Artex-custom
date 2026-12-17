const assert = require("node:assert/strict");
const { chromium } = require("playwright");

const baseURL = process.env.ARTEX_BASE_URL || "http://artex:8787";
const password = process.env.ARTEX_QA_PASSWORD || "Artex-QA-Frontend-2026!";
const matchingAssetCount = 505;

async function authenticate(context) {
  const statusResponse = await context.request.get(`${baseURL}/api/auth/status`);
  assert.equal(statusResponse.ok(), true, `auth status failed: ${statusResponse.status()}`);
  const status = await statusResponse.json();
  const response = status.initialized
    ? await context.request.post(`${baseURL}/api/auth/login`, { data: { username: "ARTEX", password } })
    : await context.request.post(`${baseURL}/api/auth/init`, { data: { password } });
  assert.equal(response.ok(), true, `authentication failed: ${response.status()} ${await response.text()}`);
}

(async () => {
  const browser = await chromium.launch({ headless: true });
  const context = await browser.newContext({ viewport: { width: 1440, height: 1000 }, locale: "en-US" });
  const marker = `bulk-assets-qa-${Date.now()}`;
  const auxiliaryMarker = `bulk-tabs-qa-${Date.now()}`;
  const createdIds = [];
  const page = await context.newPage();

  try {
    await authenticate(context);
    const assets = Array.from({ length: matchingAssetCount }, (_, index) => ({
      type: "root_domain",
      domain: `${marker}-${String(index).padStart(3, "0")}.example`,
    }));
    assets.push(
      { type: "ip", ip: "198.51.100.254" },
      {
        type: "subdomain",
        domain: `sub.${auxiliaryMarker}.example`,
        record_type: "A",
        record_value: ["198.51.100.254"],
      },
      {
        type: "app",
        app_name: `${auxiliaryMarker} application`,
        bundle_id: `com.artex.${auxiliaryMarker}`,
        category: "security",
      },
      {
        type: "service",
        domain: `service.${auxiliaryMarker}.example`,
        ip: "198.51.100.254",
        port: 9443,
        service_name: "https",
      },
      { type: "endpoint", url: `https://api.${auxiliaryMarker}.example/v1/health`, method: "GET" },
    );

    const seedResponse = await context.request.post(`${baseURL}/api/assets`, { data: { assets } });
    assert.equal(seedResponse.ok(), true, `asset seed failed: ${seedResponse.status()} ${await seedResponse.text()}`);
    const seed = await seedResponse.json();
    assert.deepEqual(seed.errors ?? [], [], `asset seed returned errors: ${JSON.stringify(seed.errors)}`);
    createdIds.push(...seed.results.map((item) => item.id));

    await page.goto(`${baseURL}/function/assets`, { waitUntil: "domcontentloaded" });
    await page.getByRole("tab", { name: /Root domain/ }).click();
    const search = page.getByPlaceholder("DSL Search: domain=example AND status_code>=400");
    const filtered = page.waitForResponse((response) => {
      const url = new URL(response.url());
      return url.pathname === "/api/assets" && url.searchParams.get("dsl") === `domain=${marker}`;
    });
    await search.fill(`domain=${marker}`);
    const filteredResponse = await filtered;
    assert.equal(filteredResponse.ok(), true, `filtered asset request failed: ${filteredResponse.status()}`);

    const selectAll = page.getByRole("button", {
      name: `Select all ${matchingAssetCount} assets matching the current filter`,
      exact: true,
    });
    await selectAll.click();
    await page.getByRole("button", { name: "Clear selection", exact: true }).waitFor();
    await page.getByRole("button", { name: `Delete selected (${matchingAssetCount})`, exact: true }).waitFor();

    const tableCheckboxes = page.getByRole("table").getByRole("checkbox");
    await tableCheckboxes.nth(1).waitFor();
    await tableCheckboxes.nth(1).click();
    await page.getByRole("button", { name: `Delete selected (${matchingAssetCount - 1})`, exact: true }).click();
    await page.getByText(`This will permanently delete ${matchingAssetCount - 1} selected asset records.`, {
      exact: false,
    }).waitFor();
    await page.getByRole("button", { name: "Confirm deletion", exact: true }).click();
    await page.getByText(`Deleted ${matchingAssetCount - 1} assets`, { exact: true }).waitFor({ timeout: 30000 });

    const remainingResponse = await context.request.get(
      `${baseURL}/api/assets?dsl=${encodeURIComponent(`domain=${marker}`)}&type=root_domain&limit=200&offset=0`,
    );
    assert.equal(remainingResponse.ok(), true, `remaining asset query failed: ${remainingResponse.status()}`);
    const remaining = await remainingResponse.json();
    assert.equal(remaining.total, 1, "bulk deletion must preserve the one explicitly deselected asset");

    const tabNames = ["Root domain", "IP", "Subdomain", "Application", "Service", "API"];
    for (const tabName of tabNames) {
      await page.getByRole("tab", { name: new RegExp(tabName) }).click();
      const selectFiltered = page.getByRole("button", { name: /^Select all \d+ assets matching the current filter$/ });
      await selectFiltered.waitFor({ timeout: 15000 });
      await selectFiltered.click();
      await page.getByRole("button", { name: "Clear selection", exact: true }).waitFor({ timeout: 15000 });
      await page.getByRole("button", { name: /^Delete selected \(\d+\)$/ }).waitFor();
      await page.getByRole("button", { name: "Clear selection", exact: true }).click();
    }

    await page.evaluate(() => localStorage.setItem("artex_locale", "pt-BR"));
    await page.reload({ waitUntil: "domcontentloaded" });
    await page.getByRole("tab", { name: /Domínio raiz/ }).click();
    await page.getByRole("button", { name: /^Selecionar todos os \d+ ativos correspondentes ao filtro atual$/ }).waitFor();

    console.log(
      JSON.stringify({
        matchingAssetCount,
        deleted: matchingAssetCount - 1,
        preservedDeselected: remaining.total,
        tabsChecked: tabNames,
        portugueseLabelChecked: true,
      }),
    );
  } finally {
    if (createdIds.length > 0) {
      await context.request.delete(`${baseURL}/api/assets`, { data: { ids: createdIds } }).catch(() => {});
    }
    await context.close();
    await browser.close();
  }
})().catch((error) => {
  console.error(error);
  process.exit(1);
});
