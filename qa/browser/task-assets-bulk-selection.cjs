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
  const marker = `task-bulk-assets-qa-${Date.now()}`;
  const auxiliaryMarker = `task-tabs-qa-${Date.now()}`;
  const createdIDs = [];
  const page = await context.newPage();

  try {
    await authenticate(context);
    const taskResponse = await context.request.post(`${baseURL}/api/tasks`, {
      data: {
        name: "Task asset bulk selection QA",
        description: "Isolated frontend QA task without an external target.",
        goal: "Validate filtered task asset selection and removal.",
        coverage_enabled: false,
      },
    });
    assert.equal(taskResponse.ok(), true, `task creation failed: ${taskResponse.status()} ${await taskResponse.text()}`);
    const task = await taskResponse.json();

    const assets = Array.from({ length: matchingAssetCount }, (_, index) => ({
      type: "root_domain",
      domain: `${marker}-${String(index).padStart(3, "0")}.example`,
    }));
    assets.push(
      { type: "ip", ip: "198.51.100.253" },
      {
        type: "subdomain",
        domain: `sub.${auxiliaryMarker}.example`,
        record_type: "A",
        record_value: ["198.51.100.253"],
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
        ip: "198.51.100.253",
        port: 9444,
        service_name: "https",
      },
      { type: "endpoint", url: `https://api.${auxiliaryMarker}.example/v1/health`, method: "GET" },
    );
    const seedResponse = await context.request.post(`${baseURL}/api/assets`, {
      data: { task_id: Number(task.id), assets },
    });
    assert.equal(seedResponse.ok(), true, `asset seed failed: ${seedResponse.status()} ${await seedResponse.text()}`);
    const seed = await seedResponse.json();
    assert.deepEqual(seed.errors ?? [], [], `asset seed returned errors: ${JSON.stringify(seed.errors)}`);
    createdIDs.push(...seed.results.map((item) => item.id));

    await page.goto(`${baseURL}/function/tasks/detail?id=${encodeURIComponent(task.id)}`, {
      waitUntil: "domcontentloaded",
    });
    await page.getByRole("tab", { name: "Test assets", exact: true }).click();
    await page.getByRole("tab", { name: /Root domain/ }).click();
    const search = page.getByPlaceholder("DSL Search: domain=example AND status_code>=400");
    const filtered = page.waitForResponse((response) => {
      const url = new URL(response.url());
      return (
        url.pathname === "/api/assets" &&
        url.searchParams.get("task_id") === String(task.id) &&
        url.searchParams.get("dsl") === `domain=${marker}`
      );
    });
    await search.fill(`domain=${marker}`);
    assert.equal((await filtered).ok(), true, "filtered task asset request failed");

    const selectAllButton = page.getByRole("button", { name: /^Select all \d+ assets matching the current filter$/ });
    try {
      await selectAllButton.waitFor();
    } catch (error) {
      console.error(
        JSON.stringify({ buttons: await page.getByRole("button").allInnerTexts(), body: await page.locator("body").innerText() }),
      );
      throw error;
    }
    assert.equal(
      (await selectAllButton.innerText()).trim(),
      `Select all ${matchingAssetCount} assets matching the current filter`,
      "filtered selection count must match the task-scoped result",
    );
    await selectAllButton.click();
    await page.getByRole("button", { name: "Clear selection", exact: true }).waitFor();
    await page.getByRole("button", { name: `Remove selected (${matchingAssetCount})`, exact: true }).waitFor();

    const checkboxes = page.getByRole("table").getByRole("checkbox");
    assert.equal(await checkboxes.count(), 51, "the header and every visible row must have a checkbox");
    await checkboxes.nth(1).click();
    await page.getByRole("button", { name: `Remove selected (${matchingAssetCount - 1})`, exact: true }).click();
    await page.getByText(`This will remove ${matchingAssetCount - 1} selected assets`, { exact: false }).waitFor();
    await page.getByRole("button", { name: "Confirm removal", exact: true }).click();
    await page
      .getByText(`Removed ${matchingAssetCount - 1} assets from the current task`, { exact: true })
      .waitFor({ timeout: 30000 });

    const taskRemainingResponse = await context.request.get(
      `${baseURL}/api/assets?task_id=${encodeURIComponent(task.id)}&dsl=${encodeURIComponent(`domain=${marker}`)}&type=root_domain&limit=200&offset=0`,
    );
    assert.equal(taskRemainingResponse.ok(), true, "remaining task asset query failed");
    const taskRemaining = await taskRemainingResponse.json();
    assert.equal(taskRemaining.total, 1, "the explicitly deselected task asset must remain associated");

    const globalResponse = await context.request.get(
      `${baseURL}/api/assets?dsl=${encodeURIComponent(`domain=${marker}`)}&type=root_domain&limit=1&offset=0`,
    );
    assert.equal(globalResponse.ok(), true, "global asset query failed");
    const globalAssets = await globalResponse.json();
    assert.equal(globalAssets.total, matchingAssetCount, "bulk removal must preserve every global asset");

    const tabNames = ["Root domain", "IP", "Subdomain", "Application", "Service", "API"];
    for (const tabName of tabNames) {
      await page.getByRole("tab", { name: new RegExp(tabName) }).click();
      const table = page.getByRole("table");
      await table.getByRole("checkbox").nth(1).waitFor({ timeout: 15000 });
      assert.ok((await table.getByRole("checkbox").count()) >= 2, `${tabName} must render row checkboxes`);
      await table.getByRole("checkbox").first().click();
      await page.getByRole("button", { name: /^Clear selection$/ }).waitFor();
      await page.getByRole("button", { name: /^Remove selected \(\d+\)$/ }).waitFor();
      await page.getByRole("button", { name: /^Clear selection$/ }).click();
    }

    await page.evaluate(() => localStorage.setItem("artex_locale", "pt-BR"));
    await page.reload({ waitUntil: "domcontentloaded" });
    await page.getByRole("tab", { name: "Ativos de teste", exact: true }).click();
    await page.getByRole("tab", { name: /Domínio raiz/ }).click();
    await page.getByRole("checkbox", { name: /^Selecionar todos os \d+ ativos correspondentes ao filtro atual$/ }).waitFor();

    console.log(
      JSON.stringify({
        matchingAssetCount,
        detached: matchingAssetCount - 1,
        preservedTaskAssociation: taskRemaining.total,
        preservedGlobalAssets: globalAssets.total,
        visibleCheckboxes: 51,
        tabsChecked: tabNames,
        portugueseLabelChecked: true,
      }),
    );
  } finally {
    if (createdIDs.length > 0) {
      await context.request.delete(`${baseURL}/api/assets`, { data: { ids: createdIDs } }).catch(() => {});
    }
    await context.close();
    await browser.close();
  }
})().catch((error) => {
  console.error(error);
  process.exit(1);
});
