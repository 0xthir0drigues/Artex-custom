const fs = require("node:fs");
const { chromium } = require("playwright");

const baseURL = process.env.ARTEX_BASE_URL || "http://artex:8787";
const password = process.env.ARTEX_QA_PASSWORD || "Artex-QA-Frontend-2026!";
const artifacts = process.env.ARTEX_QA_ARTIFACTS || "/tmp/artex-visual-audit";
const allRoutes = [
  "/dashboard",
  "/chat",
  "/function/tasks",
  "/function/tasks/detail?id=1",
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
const allViewports = [
  { name: "mobile", width: 375, height: 812 },
  { name: "tablet", width: 768, height: 1024 },
  { name: "desktop", width: 1440, height: 1000 },
];
const requestedRoutes = new Set(
  (process.env.ARTEX_QA_ROUTES || "")
    .split(",")
    .map((value) => value.trim())
    .filter(Boolean),
);
const requestedViewports = new Set(
  (process.env.ARTEX_QA_VIEWPORTS || "")
    .split(",")
    .map((value) => value.trim())
    .filter(Boolean),
);
const routes = requestedRoutes.size > 0 ? allRoutes.filter((route) => requestedRoutes.has(route)) : allRoutes;
const viewports =
  requestedViewports.size > 0
    ? allViewports.filter((viewport) => requestedViewports.has(viewport.name))
    : allViewports;
const screenshots = new Set(["/dashboard", "/function/tasks", "/function/tasks/detail?id=1", "/function/findings", "/system/settings"]);

function fileName(route) {
  return route.replace(/^\//, "").replace(/[/?=&]+/g, "-") || "home";
}

(async () => {
  if (routes.length === 0 || viewports.length === 0) {
    throw new Error("The requested route or viewport filter did not match the visual audit matrix.");
  }
  fs.mkdirSync(artifacts, { recursive: true });
  const browser = await chromium.launch({ headless: true });
  const auth = await browser.newContext({ viewport: { width: 1280, height: 900 } });
  const login = await auth.newPage();
  await login.goto(`${baseURL}/login`, { waitUntil: "domcontentloaded" });
  await login.locator("#password").fill(password);
  await login.locator("#agree-terms").click();
  await login.getByRole("button", { name: "Log in", exact: true }).click();
  await login.waitForURL("**/function/tasks**", { timeout: 15000 });
  const state = await auth.storageState();
  await auth.close();

  const results = [];
  for (const viewport of viewports) {
    const context = await browser.newContext({ storageState: state, viewport, locale: "pt-BR" });
    await context.addInitScript(() => localStorage.setItem("artex_locale", "pt-BR"));
    const page = await context.newPage();
    for (const route of routes) {
      const runtimeErrors = [];
      const onPageError = (error) => runtimeErrors.push(`pageerror: ${error.message}`);
      const onConsole = (message) => {
        if (message.type() === "error") runtimeErrors.push(`console: ${message.text()}`);
      };
      page.on("pageerror", onPageError);
      page.on("console", onConsole);
      const response = await page.goto(`${baseURL}${route}`, { waitUntil: "domcontentloaded", timeout: 20000 });
      await page.waitForTimeout(900);
      const audit = await page.evaluate(() => {
        const visible = (element) => {
          const style = getComputedStyle(element);
          const rect = element.getBoundingClientRect();
          if (element.closest('[data-state="closed"], [aria-hidden="true"]')) return false;
          if (element.classList.contains("sr-only")) return false;
          return style.display !== "none" && style.visibility !== "hidden" && Number(style.opacity) !== 0 && rect.width > 0 && rect.height > 0;
        };
        const selector = (element) => {
          const id = element.id ? `#${element.id}` : "";
          const role = element.getAttribute("role");
          const label = element.getAttribute("aria-label") || element.getAttribute("title") || element.textContent?.trim().slice(0, 60);
          return `${element.tagName.toLowerCase()}${id}${role ? `[role=${role}]` : ""}${label ? `:${label}` : ""}`;
        };
        const inHorizontalScroller = (element) => {
          let parent = element.parentElement;
          while (parent && parent !== document.body) {
            const style = getComputedStyle(parent);
            if (["auto", "scroll"].includes(style.overflowX) && parent.scrollWidth > parent.clientWidth) return true;
            parent = parent.parentElement;
          }
          return false;
        };
        const all = [...document.querySelectorAll("body *")].filter(visible);
        const viewportOverflow = all
          .filter((element) => {
            const rect = element.getBoundingClientRect();
            if (inHorizontalScroller(element)) return false;
            if (element.closest("[data-slot=sidebar], [data-sidebar], [role=dialog]")) return false;
            return rect.left < -1 || rect.right > document.documentElement.clientWidth + 1;
          })
          .slice(0, 20)
          .map(selector);
        const clipped = all
          .filter((element) => {
            const style = getComputedStyle(element);
            if (inHorizontalScroller(element)) return false;
            if (element.classList.contains("truncate") || [...element.classList].some((name) => name.startsWith("line-clamp"))) return false;
            const horizontal = element.scrollWidth > element.clientWidth + 2 && ["hidden", "clip"].includes(style.overflowX);
            const vertical = element.scrollHeight > element.clientHeight + 2 && ["hidden", "clip"].includes(style.overflowY);
            return horizontal || vertical;
          })
          .slice(0, 20)
          .map(selector);
        const interactives = [...document.querySelectorAll("button:not([disabled]), a[href], input:not([disabled]), textarea:not([disabled]), select:not([disabled]), [role=tab], [role=menuitem]")].filter(visible);
        const obscured = interactives
          .filter((element) => {
            const rect = element.getBoundingClientRect();
            const x = Math.max(0, Math.min(innerWidth - 1, rect.left + rect.width / 2));
            const y = Math.max(0, Math.min(innerHeight - 1, rect.top + rect.height / 2));
            if (rect.bottom < 0 || rect.top >= innerHeight || rect.right < 0 || rect.left >= innerWidth) return false;
            const top = document.elementFromPoint(x, y);
            return top && top !== element && !element.contains(top) && !top.contains(element);
          })
          .slice(0, 20)
          .map(selector);
        const tinyTargets = interactives
          .filter((element) => {
            const rect = element.getBoundingClientRect();
            if (element.closest("[role=tablist]") && rect.width > 28) return false;
            return rect.width < 28 || rect.height < 28;
          })
          .slice(0, 30)
          .map(selector);
        return {
          documentWidth: document.documentElement.scrollWidth,
          viewportWidth: document.documentElement.clientWidth,
          viewportOverflow,
          clipped,
          obscured,
          tinyTargets,
        };
      });
      const record = { viewport: viewport.name, route, status: response?.status() ?? 0, runtimeErrors: [...new Set(runtimeErrors)], ...audit };
      results.push(record);
      if (screenshots.has(route)) {
        await page.screenshot({ path: `${artifacts}/${viewport.name}-${fileName(route)}.png`, fullPage: true });
      }
      page.off("pageerror", onPageError);
      page.off("console", onConsole);
    }
    await context.close();
  }
  fs.writeFileSync(`${artifacts}/results.json`, JSON.stringify(results, null, 2));
  const noteworthy = results.filter(
    (item) =>
      item.runtimeErrors.length ||
      item.viewportOverflow.length ||
      item.clipped.length ||
      item.obscured.length ||
      item.tinyTargets.length,
  );
  const blockers = results.filter(
    (item) =>
      item.status !== 200 ||
      item.runtimeErrors.length > 0 ||
      item.documentWidth > item.viewportWidth + 1 ||
      item.viewportOverflow.length > 0,
  );
  console.log(
    JSON.stringify(
      {
        artifacts,
        audited: results.length,
        noteworthy: noteworthy.length,
        blockers: blockers.map(({ viewport, route, status, runtimeErrors, documentWidth, viewportWidth, viewportOverflow }) => ({
          viewport,
          route,
          status,
          runtimeErrors,
          documentWidth,
          viewportWidth,
          viewportOverflow,
        })),
      },
      null,
      2,
    ),
  );
  await browser.close();
  if (blockers.length > 0) process.exitCode = 1;
})().catch((error) => {
  console.error(error);
  process.exit(1);
});
