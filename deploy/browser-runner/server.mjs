import crypto from "node:crypto";
import fs from "node:fs/promises";
import http from "node:http";
import path from "node:path";
import { chromium } from "playwright";

const socketPath = process.env.ARTEX_BROWSER_RUNNER_SOCKET || "/run/browser-runner/runner.sock";
const maxSessions = positiveInt(process.env.ARTEX_BROWSER_RUNNER_MAX_SESSIONS, 4);
const idleMs = positiveInt(process.env.ARTEX_BROWSER_RUNNER_IDLE_SECONDS, 900) * 1000;
const maxResponseCacheBytes = positiveInt(process.env.ARTEX_BROWSER_RUNNER_RESPONSE_CACHE_BYTES, 67_108_864);
const sessions = new Map();
const observedPages = new WeakSet();
const pageIdentities = new WeakMap();
const maxResponseBody = 8_388_608;

function positiveInt(value, fallback) {
  const parsed = Number.parseInt(value || "", 10);
  return Number.isSafeInteger(parsed) && parsed > 0 ? parsed : fallback;
}

function writeJSON(response, status, value) {
  const body = JSON.stringify(value);
  response.writeHead(status, {
    "content-type": "application/json; charset=utf-8",
    "content-length": Buffer.byteLength(body),
    "cache-control": "no-store",
  });
  response.end(body);
}

async function readJSON(request) {
  const chunks = [];
  let size = 0;
  for await (const chunk of request) {
    size += chunk.length;
    if (size > 1_048_576) throw new Error("request body exceeds 1 MiB");
    chunks.push(chunk);
  }
  return JSON.parse(Buffer.concat(chunks).toString("utf8") || "{}");
}

function cleanSession(value) {
  const session = String(value || "default");
  if (!/^[A-Za-z0-9][A-Za-z0-9_-]{0,95}$/.test(session)) throw new Error("invalid session name");
  return session;
}

function cleanURL(value) {
  const parsed = new URL(String(value || ""));
  if (parsed.protocol !== "http:" && parsed.protocol !== "https:") throw new Error("only http and https URLs are allowed");
  if (parsed.username || parsed.password) throw new Error("credentials in URLs are not allowed");
  if (parsed.href.length > 4096) throw new Error("URL is too long");
  return parsed.href;
}

function spkiHash(pem) {
  if (!pem) return "";
  if (Buffer.byteLength(pem) > 65_536) throw new Error("proxy CA exceeds 64 KiB");
  const certificate = new crypto.X509Certificate(pem);
  const spki = certificate.publicKey.export({ type: "spki", format: "der" });
  return crypto.createHash("sha256").update(spki).digest("base64");
}

function pageOf(session) {
  const pages = session.context.pages().filter((page) => !page.isClosed());
  if (pages.length === 0) throw new Error("browser session has no open page");
  if (!session.page || session.page.isClosed()) session.page = pages.at(-1);
  return session.page;
}

function recordNetwork(session, entry) {
  session.network.push(entry);
  if (session.network.length > 500) session.network.splice(0, session.network.length - 500);
}

function boundedHeaders(headers) {
  const entries = Object.entries(headers || {}).slice(0, 128);
  return Object.fromEntries(entries.map(([name, value]) => [String(name).slice(0, 256), String(value).slice(0, 16_384)]));
}

function deleteResponseRecord(session, responseRef) {
  const record = session.responses.get(responseRef);
  if (!record) return;
  session.responseCacheBytes = Math.max(0, session.responseCacheBytes - (record.cachedBytes || 0));
  session.responses.delete(responseRef);
}

function pruneResponseCache(session) {
  while (session.responses.size > 500 || session.responseCacheBytes > maxResponseCacheBytes) {
    const oldest = session.responses.keys().next().value;
    if (!oldest) break;
    deleteResponseRecord(session, oldest);
  }
}

function browserIdentity(version) {
  const major = String(version).match(/^([0-9]{2,4})\./)?.[1];
  if (!major) throw new Error("cannot determine Chromium version for browser identity");
  return {
    userAgent: `Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/${major}.0.0.0 Safari/537.36`,
    metadata: {
      brands: [
        { brand: "Not_A Brand", version: "99" },
        { brand: "Chromium", version: major },
        { brand: "Google Chrome", version: major },
      ],
      fullVersionList: [
        { brand: "Not_A Brand", version: "99.0.0.0" },
        { brand: "Chromium", version },
        { brand: "Google Chrome", version },
      ],
      fullVersion: version,
      platform: "Linux",
      platformVersion: "6.1.0",
      architecture: "x86",
      model: "",
      mobile: false,
      bitness: "64",
      wow64: false,
    },
  };
}

function configurePageIdentity(session, page) {
  let ready = pageIdentities.get(page);
  if (ready) return ready;
  ready = (async () => {
    const cdp = await session.context.newCDPSession(page);
    await cdp.send("Network.setUserAgentOverride", {
      userAgent: session.identity.userAgent,
      acceptLanguage: session.locale,
      platform: "Linux x86_64",
      userAgentMetadata: session.identity.metadata,
    });
  })();
  pageIdentities.set(page, ready);
  return ready;
}

function observePage(session, page) {
  if (observedPages.has(page)) return configurePageIdentity(session, page);
  observedPages.add(page);
  const identityReady = configurePageIdentity(session, page);
  page.setDefaultTimeout(15_000);
  page.setDefaultNavigationTimeout(45_000);
  page.on("request", (request) => recordNetwork(session, {
    event: "request",
    method: request.method(),
    url: request.url(),
    type: request.resourceType(),
    headers: boundedHeaders(request.headers()),
    post_data: request.postData()?.slice(0, 262_144) ?? null,
  }));
  page.on("response", (response) => {
    const responseRef = `r${++session.responseSequence}`;
    // Capture immediately while Chromium still owns the resource. Calling
    // response.body() much later can fail after navigation with
    // Network.getResponseBody "No resource with given identifier".
    const record = { response, bodyPromise: null, cachedBytes: 0 };
    record.bodyPromise = response.body().then((body) => {
      const captured = body.length > maxResponseBody ? body.subarray(0, maxResponseBody) : body;
      if (session.responses.get(responseRef) === record) {
        record.cachedBytes = captured.length;
        session.responseCacheBytes += captured.length;
        pruneResponseCache(session);
      }
      return {
        body: captured,
        bodyBytes: body.length,
        limited: body.length > maxResponseBody,
        error: "",
      };
    }).catch((error) => ({
      body: null,
      bodyBytes: 0,
      limited: false,
      error: error instanceof Error ? error.message : String(error),
    }));
    session.responses.set(responseRef, record);
    pruneResponseCache(session);
    recordNetwork(session, {
      event: "response",
      response_ref: responseRef,
      method: response.request().method(),
      url: response.url(),
      status: response.status(),
      type: response.request().resourceType(),
      headers: boundedHeaders(response.headers()),
    });
  });
  page.on("dialog", async (dialog) => {
    recordNetwork(session, { event: "dialog", type: dialog.type(), message: dialog.message().slice(0, 1000) });
    await dialog.dismiss().catch(() => {});
  });
  page.on("download", (download) => download.cancel().catch(() => {}));
  return identityReady;
}

async function openSession(name, input) {
  if (sessions.has(name)) await closeSession(name);
  if (sessions.size >= maxSessions) throw new Error(`browser session limit reached (${maxSessions})`);

  // Do not pass --disable-dev-shm-usage. That flag makes Chromium ignore the
  // /dev/shm sized by ARTEX_BROWSER_RUNNER_SHM_SIZE and fall back to /tmp.
  const args = [];
  const proxy = String(input.proxy_url || "").trim();
  if (proxy) {
    const parsed = new URL(proxy);
    if (!["http:", "https:", "socks5:"].includes(parsed.protocol) || !parsed.host) throw new Error("invalid trusted proxy URL");
  }
  const allowedSPKI = spkiHash(String(input.proxy_ca_pem || ""));
  if (allowedSPKI) args.push(`--ignore-certificate-errors-spki-list=${allowedSPKI}`);

  const browser = await chromium.launch({
    headless: true,
    chromiumSandbox: true,
    args,
    ...(proxy ? { proxy: { server: proxy } } : {}),
  });
  // Playwright's headless default advertises "HeadlessChrome". Build a normal
  // desktop Chrome UA from the pinned browser binary's actual major version;
  // never expose project/tool names to targets and never let model input
  // override this operator-controlled identity.
  let identity;
  try {
    identity = browserIdentity(browser.version());
  } catch (error) {
    await browser.close().catch(() => {});
    throw error;
  }
  const locale = String(input.locale || "en-US").slice(0, 32);
  const context = await browser.newContext({
    acceptDownloads: false,
    userAgent: identity.userAgent,
    locale,
    timezoneId: String(input.timezone || "UTC").slice(0, 64),
    viewport: { width: 1365, height: 768 },
  });
  const session = {
    browser,
    context,
    page: null,
    network: [],
    responses: new Map(),
    responseSequence: 0,
    responseCacheBytes: 0,
    touchedAt: Date.now(),
    lastStatus: null,
    identity,
    locale,
  };
  context.on("page", (page) => {
    session.page = page;
    void observePage(session, page).catch((error) => {
      recordNetwork(session, { event: "browser_identity_error", error: error instanceof Error ? error.message : String(error) });
    });
  });
  session.page = await context.newPage();
  await observePage(session, session.page);
  sessions.set(name, session);
  return session;
}

async function closeSession(name) {
  const session = sessions.get(name);
  if (!session) return false;
  sessions.delete(name);
  await session.browser.close().catch(() => {});
  return true;
}

function locatorFor(page, input) {
  const ref = String(input.ref || "");
  const selector = String(input.selector || "");
  if (ref) {
    if (!/^e[1-9][0-9]{0,3}$/.test(ref)) throw new Error("invalid element reference");
    return page.locator(`[data-artex-ref="${ref}"]`).first();
  }
  if (!selector || selector.length > 500) throw new Error("ref or selector is required");
  return page.locator(selector).first();
}

function storageArea(input) {
  const area = String(input.storage_area || "local");
  if (area !== "local" && area !== "session") throw new Error("storage_area must be local or session");
  return area;
}

function cleanHeaders(input) {
  if (!input.headers || typeof input.headers !== "object" || Array.isArray(input.headers)) {
    throw new Error("headers must be an object");
  }
  const entries = Object.entries(input.headers);
  if (entries.length > 64) throw new Error("too many headers");
  const headers = {};
  for (const [name, value] of entries) {
    if (!/^[!#$%&'*+.^_`|~0-9A-Za-z-]{1,256}$/.test(name)) throw new Error("invalid header name");
    if (typeof value !== "string" || value.length > 16_384 || /[\r\n]/.test(value)) throw new Error(`invalid value for header ${name}`);
    headers[name] = value;
  }
  return headers;
}

function serializableEvaluationResult(value) {
  if (value === undefined) return null;
  const encoded = JSON.stringify(value);
  if (encoded === undefined) return null;
  if (Buffer.byteLength(encoded) > 4_194_304) throw new Error("evaluation result exceeds 4 MiB");
  return JSON.parse(encoded);
}

async function snapshot(session) {
  const page = pageOf(session);
  const result = await page.evaluate(() => {
    const selectors = [
      "a[href]", "button", "input", "textarea", "select", "summary",
      "[role=button]", "[role=link]", "[role=checkbox]", "[role=radio]",
      "[role=tab]", "[contenteditable=true]", "[tabindex]:not([tabindex='-1'])",
    ].join(",");
    const visible = (element) => {
      const style = getComputedStyle(element);
      const rect = element.getBoundingClientRect();
      return style.visibility !== "hidden" && style.display !== "none" && rect.width > 0 && rect.height > 0;
    };
    const elements = [...document.querySelectorAll(selectors)].filter(visible).slice(0, 250);
    document.querySelectorAll("[data-artex-ref]").forEach((element) => element.removeAttribute("data-artex-ref"));
    return {
      body_text: (document.body?.innerText || "").slice(0, 16_000),
      elements: elements.map((element, index) => {
        const ref = `e${index + 1}`;
        element.setAttribute("data-artex-ref", ref);
        return {
          ref,
          tag: element.tagName.toLowerCase(),
          role: element.getAttribute("role") || "",
          type: element.getAttribute("type") || "",
          name: element.getAttribute("name") || "",
          text: (element.innerText || element.getAttribute("aria-label") || element.getAttribute("placeholder") || "").trim().slice(0, 300),
          href: element instanceof HTMLAnchorElement ? element.href.slice(0, 2048) : "",
          disabled: Boolean(element.disabled || element.getAttribute("aria-disabled") === "true"),
        };
      }),
    };
  });
  return {
    url: page.url(),
    title: await page.title(),
    status: session.lastStatus,
    ...result,
  };
}

async function runAction(input) {
  const action = String(input.action || "");
  const name = cleanSession(input.session);
  if (action === "open") {
    const session = await openSession(name, input);
    if (input.url) {
      const response = await session.page.goto(cleanURL(input.url), { waitUntil: "domcontentloaded" });
      session.lastStatus = response?.status() ?? null;
    }
    return { session: name, opened: true, ...(await snapshot(session)) };
  }
  if (action === "close") return { session: name, closed: await closeSession(name) };

  const session = sessions.get(name);
  if (!session) throw new Error(`browser session ${name} is not open`);
  session.touchedAt = Date.now();
  let page = pageOf(session);
  await configurePageIdentity(session, page);

  switch (action) {
    case "goto": {
      const response = await page.goto(cleanURL(input.url), { waitUntil: "domcontentloaded" });
      session.lastStatus = response?.status() ?? null;
      break;
    }
    case "snapshot":
      return { session: name, ...(await snapshot(session)) };
    case "click":
      await locatorFor(page, input).click();
      await page.waitForTimeout(Math.min(3000, positiveInt(input.wait_ms, 350)));
      page = session.context.pages().filter((candidate) => !candidate.isClosed()).at(-1) || page;
      session.page = page;
      await observePage(session, page);
      break;
    case "fill":
      await locatorFor(page, input).fill(String(input.text ?? "").slice(0, 16_384));
      break;
    case "type":
      await locatorFor(page, input).pressSequentially(String(input.text ?? "").slice(0, 16_384), { delay: 20 });
      break;
    case "press":
      await locatorFor(page, input).press(String(input.key || "").slice(0, 64));
      break;
    case "select": {
      const values = Array.isArray(input.values) ? input.values.map(String).slice(0, 32) : [String(input.value || "")];
      await locatorFor(page, input).selectOption(values);
      break;
    }
    case "check":
      await locatorFor(page, input).check();
      break;
    case "uncheck":
      await locatorFor(page, input).uncheck();
      break;
    case "hover":
      await locatorFor(page, input).hover();
      break;
    case "back":
      await page.goBack({ waitUntil: "domcontentloaded" });
      break;
    case "forward":
      await page.goForward({ waitUntil: "domcontentloaded" });
      break;
    case "reload":
      await page.reload({ waitUntil: "domcontentloaded" });
      break;
    case "network":
      return { session: name, entries: session.network.slice(-Math.min(500, positiveInt(input.limit, 100))) };
    case "cookies":
      return {
        session: name,
        cookies: await session.context.cookies(input.url ? [cleanURL(input.url)] : undefined),
      };
    case "cookie_set": {
      const cookieName = String(input.name || "");
      const cookieValue = String(input.value ?? "");
      if (!cookieName || cookieName.length > 1024 || /[\r\n;]/.test(cookieName)) throw new Error("invalid cookie name");
      if (cookieValue.length > 262_144 || /[\r\n]/.test(cookieValue)) throw new Error("invalid cookie value");
      const cookie = { name: cookieName, value: cookieValue };
      if (input.domain) {
        cookie.domain = String(input.domain).slice(0, 1024);
        cookie.path = String(input.path || "/").slice(0, 2048);
      } else {
        cookie.url = cleanURL(input.url || page.url());
      }
      if (Number(input.expires) > 0) cookie.expires = Number(input.expires);
      if (input.http_only === true) cookie.httpOnly = true;
      if (input.secure === true) cookie.secure = true;
      if (input.same_site) {
        if (!["Strict", "Lax", "None"].includes(input.same_site)) throw new Error("invalid same_site value");
        cookie.sameSite = input.same_site;
      }
      await session.context.addCookies([cookie]);
      return { session: name, action, cookie: cookieName, updated: true };
    }
    case "cookie_delete": {
      const options = {};
      if (input.name) options.name = String(input.name);
      if (input.domain) options.domain = String(input.domain);
      if (input.path) options.path = String(input.path);
      if (Object.keys(options).length === 0) throw new Error("name, domain, or path is required");
      await session.context.clearCookies(options);
      return { session: name, action, deleted: true };
    }
    case "cookie_clear":
      await session.context.clearCookies();
      return { session: name, action, cleared: true };
    case "storage":
      return {
        session: name,
        url: page.url(),
        ...(await page.evaluate(() => ({
          local_storage: Object.fromEntries(Object.entries(localStorage)),
          session_storage: Object.fromEntries(Object.entries(sessionStorage)),
        }))),
      };
    case "storage_get": {
      const area = storageArea(input);
      const key = String(input.key || "");
      const value = await page.evaluate(({ areaName, storageKey }) => {
        const store = areaName === "local" ? localStorage : sessionStorage;
        return storageKey ? store.getItem(storageKey) : Object.fromEntries(Object.entries(store));
      }, { areaName: area, storageKey: key });
      return key
        ? { session: name, action, storage_area: area, key, value }
        : { session: name, action, storage_area: area, entries: value };
    }
    case "storage_set": {
      const area = storageArea(input);
      const key = String(input.key || "");
      if (!key) throw new Error("key is required");
      const value = String(input.value ?? "");
      await page.evaluate(({ areaName, storageKey, storageValue }) => {
        const store = areaName === "local" ? localStorage : sessionStorage;
        store.setItem(storageKey, storageValue);
      }, { areaName: area, storageKey: key, storageValue: value });
      return { session: name, action, storage_area: area, key, updated: true };
    }
    case "storage_remove": {
      const area = storageArea(input);
      const key = String(input.key || "");
      if (!key) throw new Error("key is required");
      await page.evaluate(({ areaName, storageKey }) => {
        const store = areaName === "local" ? localStorage : sessionStorage;
        store.removeItem(storageKey);
      }, { areaName: area, storageKey: key });
      return { session: name, action, storage_area: area, key, removed: true };
    }
    case "storage_clear": {
      const area = storageArea(input);
      await page.evaluate((areaName) => {
        const store = areaName === "local" ? localStorage : sessionStorage;
        store.clear();
      }, area);
      return { session: name, action, storage_area: area, cleared: true };
    }
    case "set_headers":
      await session.context.setExtraHTTPHeaders(cleanHeaders(input));
      return { session: name, action, headers: Object.keys(input.headers) };
    case "evaluate": {
      const expression = String(input.expression || "");
      if (!expression || expression.length > 65_536) throw new Error("expression is required and must not exceed 65536 characters");
      const value = serializableEvaluationResult(await page.evaluate(expression));
      return { session: name, action, value };
    }
    case "response_body": {
      const responseRef = String(input.response_ref || "");
      if (!/^r[1-9][0-9]{0,5}$/.test(responseRef)) throw new Error("valid response_ref is required");
      const record = session.responses.get(responseRef);
      if (!record) throw new Error(`response ${responseRef} is no longer available`);
      const captured = await record.bodyPromise;
      if (!captured.body) throw new Error(`response ${responseRef} body is unavailable: ${captured.error || "capture failed"}`);
      const response = record.response;
      const selected = captured.body;
      const contentType = response.headers()["content-type"] || "";
      const textual = /(?:^text\/|json|xml|javascript|x-www-form-urlencoded)/i.test(contentType);
      return {
        session: name,
        response_ref: responseRef,
        url: response.url(),
        status: response.status(),
        content_type: contentType,
        body_bytes: captured.bodyBytes,
        body_limited: captured.limited,
        ...(textual ? { body: selected.toString("utf8") } : { body_base64: selected.toString("base64") }),
      };
    }
    case "tabs":
      return {
        session: name,
        tabs: await Promise.all(session.context.pages().filter((candidate) => !candidate.isClosed()).map(async (candidate, index) => ({
          index, url: candidate.url(), title: await candidate.title(), active: candidate === page,
        }))),
      };
    case "tab_select": {
      const pages = session.context.pages().filter((candidate) => !candidate.isClosed());
      const index = Number.parseInt(input.index, 10);
      if (!Number.isInteger(index) || index < 0 || index >= pages.length) throw new Error("invalid tab index");
      session.page = pages[index];
      await session.page.bringToFront();
      break;
    }
    case "screenshot": {
      const data = await page.screenshot({ type: "png", fullPage: input.full_page === true });
      return { session: name, url: page.url(), screenshot_base64: data.toString("base64") };
    }
    default:
      throw new Error("unsupported browser action");
  }
  return { session: name, action, ...(await snapshot(session)) };
}

const server = http.createServer(async (request, response) => {
  try {
    if (request.method === "GET" && request.url === "/healthz") {
      writeJSON(response, 200, { status: "ok", sessions: sessions.size, max_sessions: maxSessions });
      return;
    }
    if (request.method === "POST" && request.url === "/v1/action") {
      writeJSON(response, 200, await runAction(await readJSON(request)));
      return;
    }
    writeJSON(response, 404, { error: "not found" });
  } catch (error) {
    writeJSON(response, 400, { error: error instanceof Error ? error.message : String(error) });
  }
});

await fs.mkdir(path.dirname(socketPath), { recursive: true, mode: 0o770 });
await fs.unlink(socketPath).catch((error) => {
  if (error.code !== "ENOENT") throw error;
});
server.listen(socketPath, async () => {
  await fs.chmod(socketPath, 0o660);
  console.log(`Artex browser runner listening on ${socketPath} (max_sessions=${maxSessions})`);
});

const janitor = setInterval(() => {
  const cutoff = Date.now() - idleMs;
  for (const [name, session] of sessions) {
    if (session.touchedAt < cutoff) void closeSession(name);
  }
}, Math.min(60_000, Math.max(5000, Math.floor(idleMs / 3))));
janitor.unref();

async function shutdown() {
  clearInterval(janitor);
  await Promise.all([...sessions.keys()].map(closeSession));
  server.close(() => process.exit(0));
  setTimeout(() => process.exit(1), 5000).unref();
}
process.on("SIGTERM", shutdown);
process.on("SIGINT", shutdown);
