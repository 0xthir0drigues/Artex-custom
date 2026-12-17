const { chromium } = require("playwright");

const baseURL = process.env.ARTEX_BASE_URL || "http://artex:8787";
const password = process.env.ARTEX_QA_PASSWORD || "Artex-QA-Frontend-2026!";

(async () => {
  const browser = await chromium.launch({ headless: true });
  const page = await browser.newPage({ viewport: { width: 1440, height: 1000 } });
  const errors = [];
  let phase = "login";
  page.on("pageerror", (error) => errors.push({ phase, type: "pageerror", detail: error.message }));
  page.on("console", (message) => {
    if (message.type() === "error" && phase !== "login") errors.push({ phase, type: "console", detail: message.text() });
  });
  page.on("response", (response) => {
    const url = new URL(response.url());
    if (url.pathname.startsWith("/api/") && response.status() >= 400 && !(phase === "login" && response.status() === 401)) {
      errors.push({ phase, type: "http", detail: `${response.status()} ${url.pathname}${url.search}` });
    }
  });

  await page.goto(`${baseURL}/login`, { waitUntil: "domcontentloaded" });
  await page.locator("#password").fill(password);
  await page.locator("#agree-terms").click();
  await page.getByRole("button", { name: "Log in", exact: true }).click();
  await page.waitForURL("**/function/tasks**", { timeout: 15000 });

  phase = "task-rename-pin-pause";
  await page.getByRole("button", { name: "Rename Task #1" }).click();
  const taskName = page.getByRole("textbox", { name: "Task #1 Name" });
  await taskName.fill("Frontend QA task renamed");
  await taskName.press("Enter");
  await page.getByText("Frontend QA task renamed", { exact: true }).waitFor();
  await page.getByRole("button", { name: "Pin Task #1" }).click();
  await page.getByRole("button", { name: "Unpin Task #1" }).waitFor();
  await page.getByRole("button", { name: "Pause Task #1" }).click();
  await page.getByRole("button", { name: "Resume Task #1" }).waitFor();
  await page.getByRole("button", { name: "Resume Task #1" }).click();
  await page.getByRole("button", { name: "Pause Task #1" }).waitFor();

  phase = "task-concurrency";
  await page.getByRole("button", { name: "Task Concurrency Settings" }).click();
  const concurrencySwitch = page.locator("#task-concurrency-enabled");
  if ((await concurrencySwitch.getAttribute("data-state")) !== "checked") await concurrencySwitch.click();
  await page.locator("#task-concurrency-limit").fill("2");
  const concurrencyResponse = page.waitForResponse(
    (response) => new URL(response.url()).pathname === "/api/settings" && response.request().method() === "PUT",
  );
  await page.getByRole("button", { name: "Save", exact: true }).click();
  await concurrencyResponse;

  phase = "agent-create-delete";
  await page.goto(`${baseURL}/system/agents`, { waitUntil: "domcontentloaded" });
  await page.getByRole("button", { name: "Create New Agent" }).click();
  await page.locator("#agent-key").fill("frontend_qa_agent");
  await page.locator("#agent-name").fill("Frontend QA Agent");
  await page.locator("#agent-desc").fill("Temporary agent used to validate frontend CRUD.");
  await page.getByRole("button", { name: "Create", exact: true }).click();
  await page.getByRole("heading", { name: /Frontend QA Agent/ }).waitFor();
  await page.keyboard.press("Escape");
  const agentCard = page.locator("div.group", { hasText: "frontend_qa_agent" });
  await agentCard.getByRole("button").last().click();
  await page.getByRole("button", { name: "Delete", exact: true }).click();
  await page.getByText("frontend_qa_agent", { exact: true }).waitFor({ state: "detached" });

  phase = "workspace-crud";
  await page.goto(`${baseURL}/function/workspace`, { waitUntil: "domcontentloaded" });
  await page.getByRole("button", { name: "New folder" }).click();
  await page.getByPlaceholder("Folder name").fill("frontend-qa");
  await page.getByRole("button", { name: "Create", exact: true }).click();
  await page.getByText("frontend-qa", { exact: true }).waitFor();
  await page.getByText("frontend-qa", { exact: true }).click();
  const fileInput = page.locator('input[type="file"]');
  await fileInput.setInputFiles({ name: "qa.txt", mimeType: "text/plain", buffer: Buffer.from("frontend QA original\n") });
  await page.getByText("qa.txt", { exact: true }).waitFor();
  await page.getByText("qa.txt", { exact: true }).click();
  const editor = page.locator("textarea").last();
  await editor.fill("frontend QA edited\n");
  await page.getByRole("button", { name: /Save/ }).last().click();
  await page.getByText("Saved", { exact: true }).waitFor();
  await page.keyboard.press("Escape");
  page.once("dialog", (dialog) => dialog.accept());
  const fileRow = page.getByRole("row", { name: /qa\.txt/ });
  await fileRow.getByTitle("Delete").click();
  await page.getByText("qa.txt", { exact: true }).waitFor({ state: "detached" });

  console.log(JSON.stringify({ phases: ["task-rename-pin-pause", "task-concurrency", "agent-create-delete", "workspace-crud"], errors }, null, 2));
  await browser.close();
  if (errors.length) process.exitCode = 1;
})().catch((error) => {
  console.error(error);
  process.exit(1);
});
