const { chromium } = require("playwright");

const baseURL = process.env.ARTEX_BASE_URL || "http://artex:8787";
const password = process.env.ARTEX_QA_PASSWORD || "Artex-QA-Frontend-2026!";
const routes = [
  "/function/tasks",
  "/function/tasks/detail?id=1",
  "/function/findings",
  "/function/sync",
  "/system/llm",
  "/system/settings",
];

(async () => {
  const browser = await chromium.launch({ headless: true });
  const page = await browser.newPage({ viewport: { width: 1440, height: 1000 } });
  const errors = [];
  let current = "login";
  page.on("pageerror", (error) => errors.push({ current, type: "pageerror", detail: error.message }));
  page.on("console", (message) => {
    if (message.type() === "error" && current !== "login") {
      errors.push({ current, type: "console", detail: message.text() });
    }
  });
  page.on("response", (response) => {
    const url = new URL(response.url());
    if (
      url.pathname.startsWith("/api/") &&
      response.status() >= 400 &&
      !(current === "login" && response.status() === 401)
    ) {
      errors.push({ current, type: "http", detail: `${response.status()} ${url.pathname}${url.search}` });
    }
  });

  await page.goto(`${baseURL}/login`, { waitUntil: "domcontentloaded" });
  await page.locator("#password").fill(password);
  await page.locator("#agree-terms").click();
  await page.getByRole("button", { name: "Log in", exact: true }).click();
  await page.waitForURL("**/function/tasks**", { timeout: 15000 });

  const exercised = [];
  for (const route of routes) {
    current = route;
    await page.goto(`${baseURL}${route}`, { waitUntil: "domcontentloaded" });
    await page.waitForTimeout(800);
    const tabs = page.getByRole("tab");
    const count = await tabs.count();
    const names = [];
    for (let index = 0; index < count; index += 1) {
      const tab = tabs.nth(index);
      const name = (await tab.innerText()).trim();
      names.push(name);
      await tab.click();
      await page.waitForTimeout(500);
      const selected = await tab.getAttribute("aria-selected");
      if (selected !== "true") errors.push({ current, type: "tab", detail: `${name} did not become selected` });
    }
    exercised.push({ route, tabs: names });
  }
  console.log(JSON.stringify({ exercised, errors: [...new Map(errors.map((x) => [JSON.stringify(x), x])).values()] }, null, 2));
  await browser.close();
  if (errors.length) process.exitCode = 1;
})().catch((error) => {
  console.error(error);
  process.exit(1);
});
