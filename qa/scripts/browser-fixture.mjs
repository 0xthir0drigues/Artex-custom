import http from "node:http";

let lastBrowserHeaders = {};

const page = `<!doctype html>
<html lang="en">
  <head><meta charset="utf-8"><title>Browser Runner Fixture</title></head>
  <body>
    <label>Name <input name="name" placeholder="Your name"></label>
    <button id="submit">Send</button>
    <a href="/next">Next page</a>
    <p id="result">Waiting</p>
    <script>
      localStorage.setItem('fixture_key', 'fixture_value');
      fetch('/api/ping').then(r => r.json()).then(v => document.body.dataset.ping = String(v.ok));
      document.querySelector('#submit').addEventListener('click', async () => {
        const name = document.querySelector('input[name=name]').value;
        const response = await fetch('/api/action?name=' + encodeURIComponent(name), {method: 'POST'});
        document.querySelector('#result').textContent = (await response.json()).message;
      });
    </script>
  </body>
</html>`;

const server = http.createServer((request, response) => {
  if (request.url !== "/debug/user-agent") lastBrowserHeaders = { ...request.headers };
  if (request.url === "/debug/user-agent") {
    response.writeHead(200, { "content-type": "application/json" });
    response.end(JSON.stringify({
      user_agent: lastBrowserHeaders["user-agent"] || "",
      sec_ch_ua: lastBrowserHeaders["sec-ch-ua"] || "",
      sec_ch_ua_platform: lastBrowserHeaders["sec-ch-ua-platform"] || "",
    }));
    return;
  }
  if (request.url === "/healthz") {
    response.writeHead(200, { "content-type": "application/json" });
    response.end('{"status":"ok"}');
    return;
  }
  if (request.url === "/api/ping") {
    response.writeHead(200, {
      "content-type": "application/json",
      "set-cookie": "fixture_session=secret-value; HttpOnly; SameSite=Lax",
    });
    response.end('{"ok":true}');
    return;
  }
  if (request.url === "/api/echo") {
    const chunks = [];
    request.on("data", (chunk) => chunks.push(chunk));
    request.on("end", () => {
      response.writeHead(200, { "content-type": "application/json" });
      response.end(JSON.stringify({
        method: request.method,
        x_qa_session: request.headers["x-qa-session"] || "",
        body: Buffer.concat(chunks).toString("utf8"),
      }));
    });
    return;
  }
  if (request.url?.startsWith("/api/action")) {
    const name = new URL(request.url, "http://fixture").searchParams.get("name") || "unknown";
    response.writeHead(200, { "content-type": "application/json" });
    response.end(JSON.stringify({ message: `Hello ${name}` }));
    return;
  }
  if (request.url === "/next") {
    response.writeHead(200, { "content-type": "text/html" });
    response.end("<!doctype html><title>Next Fixture Page</title><main>Next page reached</main>");
    return;
  }
  response.writeHead(200, { "content-type": "text/html" });
  response.end(page);
});

server.listen(8090, "0.0.0.0", () => console.log("browser fixture listening on 8090"));
