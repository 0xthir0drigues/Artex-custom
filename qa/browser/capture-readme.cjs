const { chromium } = require("playwright");
const path = require("node:path");

const baseURL = process.env.ARTEX_BASE_URL || "https://edge:8443";
const password = process.env.ARTEX_QA_PASSWORD || "Artex-QA-Frontend-2026!";
const output = process.env.ARTEX_SCREENSHOT_DIR || "/screenshots";
const shots = [
  ["dashboard", "/dashboard"],
  ["tasks", "/function/tasks"],
  ["findings", "/function/findings"],
  ["assets", "/function/assets"],
  ["llm", "/system/llm"],
];

(async () => {
  const browser = await chromium.launch({ headless: true });
  const context = await browser.newContext({
    viewport: { width: 1600, height: 1000 },
    ignoreHTTPSErrors: true,
    locale: "en-US",
  });
  const page = await context.newPage();
  const status = await context.request.get(`${baseURL}/api/auth/status`);
  const authState = await status.json();
  if (!authState.initialized) {
    const init = await context.request.post(`${baseURL}/api/auth/init`, { data: { password } });
    if (!init.ok()) throw new Error(`auth init failed: ${init.status()} ${await init.text()}`);
  } else {
    const login = await context.request.post(`${baseURL}/api/auth/login`, { data: { username: "ARTEX", password } });
    if (!login.ok()) throw new Error(`login failed: ${login.status()} ${await login.text()}`);
  }
  await page.goto(`${baseURL}/function/tasks`, { waitUntil: "domcontentloaded" });
  await page.evaluate(() => localStorage.setItem("artex_locale", "en"));

  for (const [name, route] of shots) {
    await page.goto(`${baseURL}${route}`, { waitUntil: "domcontentloaded" });
    await page.waitForTimeout(1200);
    await page.screenshot({ path: path.join(output, `${name}.png`), fullPage: true });
  }
  console.log(JSON.stringify({ screenshots: shots.map(([name]) => `${name}.png`) }));
  await browser.close();
})().catch((error) => {
  console.error(error);
  process.exit(1);
});
