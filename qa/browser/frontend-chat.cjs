const { chromium } = require("playwright");

const baseURL = process.env.ARTEX_BASE_URL || "http://artex:8787";
const password = process.env.ARTEX_QA_PASSWORD || "Artex-QA-Frontend-2026!";

(async () => {
  const browser = await chromium.launch({ headless: true });
  const page = await browser.newPage({ viewport: { width: 1440, height: 1000 } });
  const errors = [];
  let phase = "login";
  page.on("pageerror", (error) => errors.push(`pageerror: ${error.message}`));
  page.on("console", (message) => {
    if (message.type() === "error" && phase !== "login") errors.push(`console: ${message.text()}`);
  });
  page.on("response", (response) => {
    const url = new URL(response.url());
    if (url.pathname.startsWith("/api/") && response.status() >= 400 && !(phase === "login" && response.status() === 401)) {
      errors.push(`http ${response.status()}: ${url.pathname}`);
    }
  });

  await page.goto(`${baseURL}/login`, { waitUntil: "domcontentloaded" });
  await page.locator("#password").fill(password);
  await page.locator("#agree-terms").click();
  await page.getByRole("button", { name: "Log in", exact: true }).click();
  await page.waitForURL("**/function/tasks**", { timeout: 15000 });
  phase = "chat";
  await page.goto(`${baseURL}/chat`, { waitUntil: "domcontentloaded" });
  const composer = page.getByPlaceholder("Enter a message, @ to quote a record, press Enter to send");
  await composer.fill("Reply briefly to confirm the isolated frontend QA chat path.");
  const sent = page.waitForResponse(
    (response) => /\/api\/conversations\/\d+\/messages$/.test(new URL(response.url()).pathname) && response.request().method() === "POST",
  );
  await page.getByRole("button", { name: "Send message" }).click();
  const sendResponse = await sent;
  await page.getByText("Reply briefly to confirm the isolated frontend QA chat path.", { exact: true }).waitFor({ timeout: 10000 });
  await page.waitForTimeout(5000);
  const body = await page.locator("body").innerText();
  console.log(JSON.stringify({ sendStatus: sendResponse.status(), conversationVisible: body.includes("Reply briefly"), errors: [...new Set(errors)] }, null, 2));
  await browser.close();
  if (!sendResponse.ok() || errors.length) process.exitCode = 1;
})().catch((error) => {
  console.error(error);
  process.exit(1);
});
