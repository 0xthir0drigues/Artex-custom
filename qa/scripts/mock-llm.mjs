import http from "node:http";

let completionSequence = 0;
let lastRequest = null;
let lastPrivacyRequest = null;
let lastToolRunnerRequest = null;

const server = http.createServer((request, response) => {
  if (request.method === "GET" && request.url === "/health") {
    response.writeHead(200, { "content-type": "application/json" });
    response.end('{"ok":true}');
    return;
  }
  if (request.method === "GET" && request.url === "/debug/last-request") {
    response.writeHead(lastRequest ? 200 : 404, { "content-type": "application/json" });
    response.end(lastRequest ? JSON.stringify(lastRequest) : '{"error":"no request captured"}');
    return;
  }
  if (request.method === "GET" && request.url === "/debug/last-privacy-request") {
    response.writeHead(lastPrivacyRequest ? 200 : 404, { "content-type": "application/json" });
    response.end(lastPrivacyRequest ? JSON.stringify(lastPrivacyRequest) : '{"error":"no privacy request captured"}');
    return;
  }
  if (request.method === "GET" && request.url === "/debug/tool-runner-request") {
    response.writeHead(lastToolRunnerRequest ? 200 : 404, { "content-type": "application/json" });
    response.end(lastToolRunnerRequest ? JSON.stringify(lastToolRunnerRequest) : '{"error":"no tool runner request captured"}');
    return;
  }
  if (request.method !== "POST" || request.url !== "/v1/chat/completions") {
    response.writeHead(404, { "content-type": "application/json" });
    response.end('{"error":{"message":"not found"}}');
    return;
  }
  let body = "";
  request.setEncoding("utf8");
  request.on("data", (chunk) => {
    body += chunk;
  });
  request.on("end", () => {
    try {
      const input = JSON.parse(body);
      if (!Array.isArray(input.messages) || input.messages.length === 0) throw new Error("messages are required");
      lastRequest = input;
      completionSequence += 1;
      const id = `chatcmpl-artex-mock-${process.pid}-${completionSequence}`;
      const echoMessage = [...input.messages].reverse().find((message) => typeof message.content === "string");
      const echoText = echoMessage?.content ?? "";
      const echoedToolCall = input.messages
        .flatMap((message) => Array.isArray(message.tool_calls) ? message.tool_calls : [])
        .find((toolCall) => typeof toolCall?.function?.arguments === "string");
      const isPrivacyTest = input.messages.some(
        (message) => typeof message.content === "string" && message.content.includes("ARTEX_PRIVACY_E2E"),
      );
      const isPrivacyStreamToolTest = input.messages.some(
        (message) => typeof message.content === "string" && message.content.includes("ARTEX_PRIVACY_STREAM_TOOL"),
      );
      const isToolRunnerTest = input.messages.some(
        (message) => typeof message.content === "string" && message.content.includes("ASSESSMENT_TOOL_RUNNER_E2E"),
      );
      const isUnresolvedRefTest = input.messages.some(
        (message) => typeof message.content === "string" && message.content.includes("ASSESSMENT_UNRESOLVED_REF_E2E"),
      );
      const isSearXNGAgentTest = input.messages.some(
        (message) => typeof message.content === "string" && message.content.includes("ARTEX_SEARXNG_AGENT_E2E"),
      );
      const isBrowserAgentTest = input.messages.some(
        (message) => typeof message.content === "string" && message.content.includes("ARTEX_BROWSER_AGENT_E2E"),
      );
      if (isPrivacyTest) lastPrivacyRequest = input;
      const runnerTool = Array.isArray(input.tools)
        ? input.tools.find((tool) => tool?.function?.name?.toLowerCase() === "pentestrunner")
        : undefined;
      const writeTool = Array.isArray(input.tools)
        ? input.tools.find((tool) => tool?.function?.name?.toLowerCase() === "write")
        : undefined;
      const readTool = Array.isArray(input.tools)
        ? input.tools.find((tool) => tool?.function?.name?.toLowerCase() === "read")
        : undefined;
      const webFetchTool = Array.isArray(input.tools)
        ? input.tools.find((tool) => tool?.function?.name?.toLowerCase() === "webfetch")
        : undefined;
      const webSearchTool = Array.isArray(input.tools)
        ? input.tools.find((tool) => tool?.function?.name?.toLowerCase() === "web_search")
        : undefined;
      const browserTool = Array.isArray(input.tools)
        ? input.tools.find((tool) => tool?.function?.name?.toLowerCase() === "browserrunner")
        : undefined;
      const runnerResult = input.messages.find(
        (message) => message.role === "tool" && message.tool_call_id === "call_pentest_runner_e2e",
      );
      const sharedScriptWriteResult = input.messages.find(
        (message) => message.role === "tool" && message.tool_call_id === "call_shared_script_write_e2e",
      );
      const synchronizedArtifactResult = input.messages.find(
        (message) => message.role === "tool" && message.tool_call_id === "call_synced_artifact_read_e2e",
      );
      const nodeRunnerResult = input.messages.find(
        (message) => message.role === "tool" && message.tool_call_id === "call_node_runner_e2e",
      );
      const nodeArtifactResult = input.messages.find(
        (message) => message.role === "tool" && message.tool_call_id === "call_node_artifact_read_e2e",
      );
      const jdbcRunnerResult = input.messages.find(
        (message) => message.role === "tool" && message.tool_call_id === "call_jdbc_runner_e2e",
      );
      const blockedRunnerResult = input.messages.find(
        (message) => message.role === "tool" && message.tool_call_id === "call_unresolved_ref_e2e",
      );
      const blockedWebFetchResult = input.messages.find(
        (message) => message.role === "tool" && message.tool_call_id === "call_unresolved_webfetch_e2e",
      );
      const webSearchResult = input.messages.find(
        (message) => message.role === "tool" && message.tool_call_id === "call_web_search_e2e",
      );
      const browserOpenResult = input.messages.find(
        (message) => message.role === "tool" && message.tool_call_id === "call_browser_open_e2e",
      );
      const browserFillResult = input.messages.find(
        (message) => message.role === "tool" && message.tool_call_id === "call_browser_fill_e2e",
      );
      const browserClickResult = input.messages.find(
        (message) => message.role === "tool" && message.tool_call_id === "call_browser_click_e2e",
      );
      const browserScreenshotResult = input.messages.find(
        (message) => message.role === "tool" && message.tool_call_id === "call_browser_screenshot_e2e",
      );
      const browserCloseResult = input.messages.find(
        (message) => message.role === "tool" && message.tool_call_id === "call_browser_close_e2e",
      );
      if (isToolRunnerTest && runnerResult) lastToolRunnerRequest = input;
      const runnerAssignment = input.messages.find(
        (message) => message.role === "user" && typeof message.content === "string"
          && message.content.includes("ASSESSMENT_TOOL_RUNNER_E2E"),
      );
      const runnerScope = runnerAssignment?.content
        .match(/ref_[a-z0-9]+|qa-private\.target\.example/)?.[0] ?? "scope-missing";

      if (input.stream && isPrivacyTest) {
        response.writeHead(200, {
          "content-type": "text/event-stream",
          "cache-control": "no-cache",
          connection: "keep-alive",
        });
        // Deliberately fragment either content or generated tool arguments
        // across SSE events. The privacy guardrail must keep a separate carry
        // window for tool-call arguments and restore both forms.
        const streamedValue = isPrivacyStreamToolTest
          ? JSON.stringify({ fqdn: echoText.match(/ref_[a-z0-9]+|admin\.prod-lab\.internal/)?.[0] ?? echoText })
          : echoText;
        const cut1 = Math.max(1, Math.floor(streamedValue.length / 3));
        const cut2 = Math.max(cut1 + 1, Math.floor((streamedValue.length * 2) / 3));
        let first = true;
        for (const fragment of [streamedValue.slice(0, cut1), streamedValue.slice(cut1, cut2), streamedValue.slice(cut2)]) {
          const delta = isPrivacyStreamToolTest
            ? {
                tool_calls: [{
                  index: 0,
                  ...(first ? { id: "call_privacy_stream", type: "function" } : {}),
                  function: {
                    ...(first ? { name: "inspect_target" } : {}),
                    arguments: fragment,
                  },
                }],
              }
            : { content: fragment };
          first = false;
          response.write(`data: ${JSON.stringify({
            id,
            object: "chat.completion.chunk",
            created: Math.floor(Date.now() / 1000),
            model: input.model ?? "artex-mock",
            choices: [{ index: 0, delta, finish_reason: null }],
          })}\n\n`);
        }
        response.write(`data: ${JSON.stringify({
          id,
          object: "chat.completion.chunk",
          created: Math.floor(Date.now() / 1000),
          model: input.model ?? "artex-mock",
          choices: [{ index: 0, delta: {}, finish_reason: isPrivacyStreamToolTest ? "tool_calls" : "stop" }],
          usage: { prompt_tokens: 8, completion_tokens: 4, total_tokens: 12 },
        })}\n\n`);
        response.end("data: [DONE]\n\n");
        return;
      }

      response.writeHead(200, { "content-type": "application/json" });
      const message = isUnresolvedRefTest && runnerTool && webFetchTool && !blockedRunnerResult && !blockedWebFetchResult
        ? {
            role: "assistant",
            content: null,
            tool_calls: [
              {
                id: "call_unresolved_ref_e2e",
                type: "function",
                function: {
                  name: runnerTool.function.name,
                  arguments: JSON.stringify({
                    action: "start",
                    tool: "dig",
                    args: ["ref_deadbeef", "A"],
                    timeout_seconds: 30,
                    wait_seconds: 15,
                  }),
                },
              },
              {
                id: "call_unresolved_webfetch_e2e",
                type: "function",
                function: {
                  name: webFetchTool.function.name,
                  arguments: JSON.stringify({ url: "https://ref_deadbeef/sso/", extract: true }),
                },
              },
            ],
          }
        : isUnresolvedRefTest && blockedRunnerResult && blockedWebFetchResult
          ? {
              role: "assistant",
              content: "ASSESSMENT_UNRESOLVED_REF_BLOCKED",
            }
        : isToolRunnerTest && writeTool && !sharedScriptWriteResult
        ? {
            role: "assistant",
            content: null,
            tool_calls: [{
              id: "call_shared_script_write_e2e",
              type: "function",
              function: {
                name: writeTool.function.name,
                arguments: JSON.stringify({
                  file_path: "tool-runner-e2e.py",
                  content: [
                    "from pathlib import Path",
                    "import sys",
                    "import requests",
                    "from bs4 import BeautifulSoup",
                    "from lxml import html",
                    "scope = sys.argv[1]",
                    "outdir = Path(sys.argv[2])",
                    "response = requests.get('http://llm-mock:8080/health', timeout=5)",
                    "assert response.status_code == 200",
                    "assert BeautifulSoup('<b>ok</b>', 'html.parser').b.text == 'ok'",
                    "assert html.fromstring('<i>ok</i>').text_content() == 'ok'",
                    "(outdir / 'tool-runner-e2e-artifact.json').write_text('{\"ok\":true}')",
                    "print('ASSESSMENT_TOOL_RUNNER_E2E_OK SCOPE=' + scope)",
                  ].join("\n"),
                }),
              },
            }],
          }
        : isToolRunnerTest && runnerTool && sharedScriptWriteResult && !runnerResult
        ? {
            role: "assistant",
            content: null,
            tool_calls: [{
              id: "call_pentest_runner_e2e",
              type: "function",
              function: {
                name: runnerTool.function.name,
                arguments: JSON.stringify({
                  action: "start",
                  tool: "python3",
                  args: ["tool-runner-e2e.py", runnerScope, "."],
                  timeout_seconds: 30,
                  wait_seconds: 15,
                }),
              },
            }],
          }
        : isToolRunnerTest && runnerResult && readTool && !synchronizedArtifactResult
          ? {
              role: "assistant",
              content: null,
              tool_calls: [{
                id: "call_synced_artifact_read_e2e",
                type: "function",
                function: {
                  name: readTool.function.name,
                  arguments: JSON.stringify({ file_path: "tool-runner-e2e-artifact.json" }),
                },
              }],
            }
        : isToolRunnerTest && runnerResult && synchronizedArtifactResult && runnerTool && !nodeRunnerResult
          ? {
              role: "assistant",
              content: null,
              tool_calls: [{
                id: "call_node_runner_e2e",
                type: "function",
                function: {
                  name: runnerTool.function.name,
                  arguments: JSON.stringify({
                    action: "start",
                    tool: "node",
                    args: ["-e", "require('fs').writeFileSync('node-output-only.txt','ASSESSMENT_NODE_E2E_OK')"],
                    timeout_seconds: 30,
                    wait_seconds: 15,
                  }),
                },
              }],
            }
        : isToolRunnerTest && nodeRunnerResult && readTool && !nodeArtifactResult
          ? {
              role: "assistant",
              content: null,
              tool_calls: [{
                id: "call_node_artifact_read_e2e",
                type: "function",
                function: {
                  name: readTool.function.name,
                  arguments: JSON.stringify({ file_path: "node-output-only.txt" }),
                },
              }],
            }
        : isToolRunnerTest && nodeArtifactResult && runnerTool && !jdbcRunnerResult
          ? {
              role: "assistant",
              content: null,
              tool_calls: [{
                id: "call_jdbc_runner_e2e",
                type: "function",
                function: {
                  name: runnerTool.function.name,
                  arguments: JSON.stringify({
                    action: "start",
                    tool: "jdbc-query",
                    args: ["--list-drivers"],
                    timeout_seconds: 30,
                    wait_seconds: 15,
                  }),
                },
              }],
            }
        : isToolRunnerTest && runnerResult && synchronizedArtifactResult && nodeRunnerResult && nodeArtifactResult && jdbcRunnerResult
          ? {
              role: "assistant",
              content: "ASSESSMENT_TOOL_RUNNER_E2E_COMPLETE",
            }
        : isBrowserAgentTest && browserTool && !browserOpenResult
          ? {
              role: "assistant",
              content: null,
              tool_calls: [{
                id: "call_browser_open_e2e",
                type: "function",
                function: {
                  name: browserTool.function.name,
                  arguments: JSON.stringify({
                    action: "open",
                    session: "agent-e2e",
                    url: "http://browser-fixture:8090/",
                  }),
                },
              }],
            }
        : isBrowserAgentTest && browserOpenResult && !browserFillResult
          ? {
              role: "assistant",
              content: null,
              tool_calls: [{
                id: "call_browser_fill_e2e",
                type: "function",
                function: {
                  name: browserTool.function.name,
                  arguments: JSON.stringify({
                    action: "fill",
                    session: "agent-e2e",
                    selector: "input[name=name]",
                    text: "Agent",
                  }),
                },
              }],
            }
        : isBrowserAgentTest && browserFillResult && !browserClickResult
          ? {
              role: "assistant",
              content: null,
              tool_calls: [{
                id: "call_browser_click_e2e",
                type: "function",
                function: {
                  name: browserTool.function.name,
                  arguments: JSON.stringify({
                    action: "click",
                    session: "agent-e2e",
                    selector: "#submit",
                    wait_ms: 500,
                  }),
                },
              }],
            }
        : isBrowserAgentTest && browserClickResult && !browserScreenshotResult
          ? {
              role: "assistant",
              content: null,
              tool_calls: [{
                id: "call_browser_screenshot_e2e",
                type: "function",
                function: {
                  name: browserTool.function.name,
                  arguments: JSON.stringify({
                    action: "screenshot",
                    session: "agent-e2e",
                    output_path: "evidence/browser-e2e.png",
                    full_page: true,
                  }),
                },
              }],
            }
        : isBrowserAgentTest && browserScreenshotResult && !browserCloseResult
          ? {
              role: "assistant",
              content: null,
              tool_calls: [{
                id: "call_browser_close_e2e",
                type: "function",
                function: {
                  name: browserTool.function.name,
                  arguments: JSON.stringify({ action: "close", session: "agent-e2e" }),
                },
              }],
            }
        : isBrowserAgentTest && browserCloseResult
          ? {
              role: "assistant",
              content: "ARTEX_BROWSER_AGENT_E2E_COMPLETE",
            }
        : isSearXNGAgentTest && webSearchTool && !webSearchResult
          ? {
              role: "assistant",
              content: null,
              tool_calls: [{
                id: "call_web_search_e2e",
                type: "function",
                function: {
                  name: webSearchTool.function.name,
                  arguments: JSON.stringify({
                    query: `"SearXNG" metasearch engine documentation -shopping`,
                    limit: 8,
                  }),
                },
              }],
            }
        : isSearXNGAgentTest && webSearchResult
          ? {
              role: "assistant",
              content: "ARTEX_SEARXNG_AGENT_E2E_COMPLETE",
            }
        : echoedToolCall && isPrivacyTest
        ? {
            role: "assistant",
            content: null,
            tool_calls: [{
              id: echoedToolCall.id ?? "call_privacy_test",
              type: "function",
              function: {
                name: echoedToolCall.function.name ?? "inspect_target",
                arguments: echoedToolCall.function.arguments,
              },
            }],
          }
        : {
            role: "assistant",
            content: isPrivacyTest ? echoText : "Analysis completed successfully.",
          };
      response.end(
        JSON.stringify({
          // LiteLLM uses the provider request id as the spend-log primary key.
          // Reusing a constant id silently collapses later audit records.
          id,
          object: "chat.completion",
          created: Math.floor(Date.now() / 1000),
          model: input.model ?? "artex-mock",
          choices: [{
            index: 0,
            message,
            finish_reason: message.tool_calls ? "tool_calls" : "stop",
          }],
          usage: { prompt_tokens: 8, completion_tokens: 4, total_tokens: 12 },
        }),
      );
    } catch (error) {
      response.writeHead(400, { "content-type": "application/json" });
      response.end(JSON.stringify({ error: { message: error.message } }));
    }
  });
});

server.listen(8080, "0.0.0.0", () => console.log("mock LLM listening on :8080"));
