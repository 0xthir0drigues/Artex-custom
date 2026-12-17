const assert = require("node:assert/strict");
const { chromium } = require("playwright");
const baseURL = process.env.ARTEX_BASE_URL || "http://artex:8787";

(async () => {
  const browser = await chromium.launch({ headless: true });
  const page = await browser.newPage();
  const events = [];
  page.on("request", (request) => {
    const url = new URL(request.url());
    if (request.isNavigationRequest() || url.pathname.startsWith("/api/auth/")) {
      events.push({ type: "request", method: request.method(), path: url.pathname });
    }
  });
  page.on("response", (response) => {
    const url = new URL(response.url());
    if (response.request().isNavigationRequest() || url.pathname.startsWith("/api/auth/")) {
      events.push({ type: "response", status: response.status(), path: url.pathname });
    }
  });
  page.on("framenavigated", (frame) => {
    if (frame === page.mainFrame()) events.push({ type: "navigated", url: frame.url() });
  });

  await page.goto(`${baseURL}/login`, { waitUntil: "domcontentloaded" });
  await page.waitForTimeout(2500);
  const sessionRequests = events.filter((event) => event.type === "request" && event.path === "/api/auth/session");
  assert.equal(page.url(), `${baseURL}/setup/`, "anonymous login must settle on the first-run setup page");
  assert.equal(sessionRequests.length, 1, "login session probe must execute exactly once");
  assert.ok(events.length < 20, `login produced ${events.length} navigation events, indicating a reload loop`);
  console.log(JSON.stringify({ finalUrl: page.url(), events: events.slice(0, 80), eventCount: events.length }, null, 2));
  await browser.close();
})().catch((error) => {
  console.error(error);
  process.exit(1);
});
