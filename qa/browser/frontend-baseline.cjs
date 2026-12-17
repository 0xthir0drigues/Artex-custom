const { chromium } = require("playwright");

const baseURL = process.env.ARTEX_BASE_URL || "http://artex:8787";
const password = process.env.ARTEX_QA_PASSWORD || "Artex-QA-Frontend-2026!";

const routes = [
  "/dashboard",
  "/chat",
  "/function/tasks",
  "/function/findings",
  "/function/traffic",
  "/function/commands",
  "/function/llm-records",
  "/function/assets",
  "/function/sync",
  "/function/workspace",
  "/system/llm",
  "/system/agents",
  "/system/mcp",
  "/system/skills",
  "/system/tools",
  "/system/notify",
  "/system/intercept",
  "/system/intercept/assets",
  "/system/intercept/approvals",
  "/system/logs",
  "/system/settings",
];

(async () => {
  const browser = await chromium.launch({ headless: true });
  const context = await browser.newContext({ viewport: { width: 1440, height: 1000 } });
  const page = await context.newPage();
  const globalErrors = [];
  let routeErrors = [];
  page.on("pageerror", (error) => routeErrors.push(`pageerror: ${error.message}`));
  page.on("console", (message) => {
    if (message.type() === "error") routeErrors.push(`console: ${message.text()}`);
  });
  page.on("response", (response) => {
    const url = new URL(response.url());
    if (url.pathname.startsWith("/api/") && response.status() >= 400) {
      routeErrors.push(`http ${response.status()}: ${url.pathname}${url.search}`);
    }
  });
  page.on("requestfailed", (request) => {
    const failure = request.failure();
    if (failure?.errorText !== "net::ERR_ABORTED") routeErrors.push(`requestfailed: ${request.url()} ${failure?.errorText}`);
  });

  await page.goto(`${baseURL}/login`, { waitUntil: "domcontentloaded" });
  await page.waitForURL("**/setup/", { timeout: 10000 });
  await page.locator("#password").fill(password);
  await page.locator("#confirm").fill(password);
  await page.getByRole("button", { name: "Set password and log in" }).click();
  await page.waitForURL("**/function/tasks**", { timeout: 15000 });
  await page.getByText("Task", { exact: true }).first().waitFor({ timeout: 10000 });

  routeErrors = [];
  await page.getByRole("button", { name: /Create new task/i }).click();
  await page.locator("#name").fill("Frontend QA task");
  await page.locator("#description").fill("Validate the Artex frontend against an isolated local laboratory target.");
  await page.locator("#goal").fill("Exercise task creation and task-detail rendering without starting a pentest.");
  const createResponse = page.waitForResponse(
    (response) => new URL(response.url()).pathname === "/api/tasks" && response.request().method() === "POST",
  );
  await page.getByRole("button", { name: "Create", exact: true }).click();
  const response = await createResponse;
  const task = await response.json();
  if (!response.ok()) throw new Error(`Task creation failed: ${response.status()} ${JSON.stringify(task)}`);
  await page.getByText("Frontend QA task", { exact: true }).waitFor({ timeout: 10000 });
  if (routeErrors.length) globalErrors.push({ route: "task-create", errors: [...new Set(routeErrors)] });

  const results = [];
  for (const route of [...routes, `/function/tasks/detail?id=${encodeURIComponent(task.id)}`]) {
    routeErrors = [];
    const response = await page.goto(`${baseURL}${route}`, { waitUntil: "domcontentloaded", timeout: 20000 });
    await page.waitForTimeout(1200);
    const bodyText = (await page.locator("body").innerText()).trim();
    const errors = [...new Set(routeErrors)];
    const result = {
      route,
      status: response?.status() ?? 0,
      finalPath: new URL(page.url()).pathname + new URL(page.url()).search,
      bodyChars: bodyText.length,
      errors,
    };
    if (result.status !== 200 || result.finalPath.startsWith("/login") || bodyText.length < 20 || errors.length) {
      globalErrors.push(result);
    }
    results.push(result);
  }

  phase = "compact-tabs-overflow";
  routeErrors = [];
  await page.setViewportSize({ width: 375, height: 812 });
  await page.goto(`${baseURL}/function/tasks/detail?id=${encodeURIComponent(task.id)}`, {
    waitUntil: "domcontentloaded",
    timeout: 20000,
  });
  await page.locator('[data-slot="tabs-list"][data-orientation="horizontal"]').waitFor();
  const tabListLayout = await page.locator('[data-slot="tabs-list"][data-orientation="horizontal"]').first().evaluate((element) => {
    const style = getComputedStyle(element);
    const scrollContainer = element.parentElement;
    const scrollContainerStyle = scrollContainer ? getComputedStyle(scrollContainer) : null;
    const horizontalScrollbar = Math.max(
      0,
      element.offsetHeight - element.clientHeight - Number.parseFloat(style.borderTopWidth) - Number.parseFloat(style.borderBottomWidth),
    );
    return {
      clientHeight: element.clientHeight,
      scrollHeight: element.scrollHeight,
      clientWidth: element.clientWidth,
      scrollWidth: element.scrollWidth,
      overflowX: style.overflowX,
      overflowY: style.overflowY,
      horizontalScrollbar,
      scrollContainer: scrollContainer
        ? {
            clientWidth: scrollContainer.clientWidth,
            scrollWidth: scrollContainer.scrollWidth,
            overflowX: scrollContainerStyle?.overflowX,
          }
        : null,
    };
  });
  const compactTabsFailure =
    tabListLayout.overflowY !== "hidden" ||
    tabListLayout.horizontalScrollbar > 1 ||
    !tabListLayout.scrollContainer ||
    tabListLayout.scrollContainer.scrollWidth <= tabListLayout.scrollContainer.clientWidth ||
    !["auto", "scroll"].includes(tabListLayout.scrollContainer.overflowX ?? "");
  if (compactTabsFailure || routeErrors.length) {
    globalErrors.push({
      route: "task-detail-compact-tabs",
      layout: tabListLayout,
      errors: [...new Set(routeErrors)],
    });
  }
  results.push({ route: "task-detail-compact-tabs", layout: tabListLayout, errors: [...new Set(routeErrors)] });

  console.log(JSON.stringify({ taskId: task.id, results, failures: globalErrors }, null, 2));
  await browser.close();
  if (globalErrors.length) process.exitCode = 1;
})().catch((error) => {
  console.error(error);
  process.exit(1);
});
