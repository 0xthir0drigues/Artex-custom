import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import test from "node:test";
import { createJiti } from "jiti";

const load = createJiti(import.meta.url);

const { normalizeLocale, translateMessage } = load("./catalog.ts");
const { enMessages, ptBRMessages, translateKey } = load("./messages.ts");
const { statusMeta, toneClasses } = load("../status.ts");

test("normalizes supported browser locale variants", () => {
  assert.equal(normalizeLocale("pt-BR"), "pt-BR");
  assert.equal(normalizeLocale("pt-PT"), "pt-BR");
  assert.equal(normalizeLocale("en-US"), "en");
  assert.equal(normalizeLocale("es-BR"), null);
});

test("translates exact and dynamic UI messages", () => {
  assert.equal(translateMessage("Create new task", "pt-BR"), "Criar nova tarefa");
  assert.equal(translateMessage("Page 2 of 7", "pt-BR"), "Página 2 de 7");
  assert.equal(translateMessage("Task #42", "pt-BR"), "Tarefa #42");
});

test("English and unknown UI messages are preserved", () => {
  assert.equal(translateMessage("Create new task", "en"), "Create new task");
  assert.equal(translateMessage("User supplied finding", "pt-BR"), "User supplied finding");
});

test("typed locale catalogues have identical keys", () => {
  assert.deepEqual(Object.keys(ptBRMessages).sort(), Object.keys(enMessages).sort());
});

test("system settings uses typed catalogue keys instead of inline language pairs", () => {
  const source = readFileSync(new URL("../../app/(main)/system/settings/page.tsx", import.meta.url), "utf8");
  assert.doesNotMatch(source, /\blocalized\s*\(/);
  assert.doesNotMatch(source, /\(english:\s*string,\s*portuguese:\s*string\)/);
  assert.match(source, /t\("settings\.title"\)/);
  assert.ok(Object.keys(enMessages).filter((key) => key.startsWith("settings.")).length >= 80);
});

test("typed messages translate values and preserve missing interpolation values", () => {
  assert.equal(translateKey("common.totalItems", "pt-BR", { count: 12 }), "Total de 12 itens");
  assert.equal(translateKey("theme.current", "en", { theme: "dark" }), "Current theme: dark. Click to cycle themes");
  assert.equal(translateKey("common.items", "pt-BR"), "{count} itens");
});

test("dashboard token and activity labels use typed translations", () => {
  assert.equal(translateKey("dashboard.events", "pt-BR", { count: 12 }), "12 eventos");
  assert.equal(translateKey("dashboard.range.threeMonths", "pt-BR"), "3 meses");
  assert.equal(translateKey("dashboard.tokens.inputMiss", "pt-BR"), "Entrada (sem cache)");
  assert.equal(translateKey("dashboard.tokens.cacheHit", "pt-BR"), "Cache reutilizado");
  assert.equal(
    translateKey("dashboard.tokens.summary", "pt-BR", { input: "671.9M", cache: "546.5M", output: "7.2M" }),
    "Entrada 671.9M (inclui cache 546.5M) · Saída 7.2M",
  );
});

test("lazy dialog and accessibility copy is translated", () => {
  assert.equal(translateMessage("Task template", "pt-BR"), "Modelo de tarefa");
  assert.equal(translateMessage("Add MCP Server", "pt-BR"), "Adicionar servidor MCP");
  assert.equal(translateMessage("Filter conversations by Agent", "pt-BR"), "Filtrar conversas por agente");
  assert.equal(translateMessage("No Approval Records Yet", "pt-BR"), "Ainda não há registros de aprovação");
});

test("new frontend resources use typed Portuguese messages", () => {
  assert.equal(translateKey("sideQuestion.emptyTitle", "pt-BR"), "Faça uma pergunta a qualquer momento");
  assert.equal(translateKey("trafficEvidence.item", "pt-BR", { id: 17 }), "Evidência nº 17");
  assert.equal(translateKey("retest.dialogTitle", "pt-BR", { id: 9 }), "Retestar vulnerabilidade nº 9");
  assert.equal(translateKey("taskTemplates.noMatch", "pt-BR"), "Nenhum modelo correspondente");
  assert.equal(translateKey("preferences.restore", "pt-BR"), "Restaurar padrões");
});

test("archive, custom-tool, MCP, workspace, and system-agent copy uses typed translations", () => {
  const cases = [
    ["taskArchive.title", "Arquivar tarefa"],
    ["taskArchive.confirm", "Confirmar arquivamento"],
    ["taskArchive.state.archiveQueued", "Aguardando arquivamento"],
    ["taskArchive.state.ready", "Restaurável"],
    ["taskArchive.state.deleteFailed", "Falha ao excluir"],
    ["tools.createCustom", "Criar ferramenta personalizada"],
    ["tools.descriptionSent", "Descrição (enviada ao modelo)"],
    ["tools.shellHelp", "Adequado para ferramentas conhecidas, como nmap, sqlmap e ffuf: o modelo já sabe utilizá-las, portanto declare apenas que podem ser chamadas no Bash. O nome e a descrição serão adicionados à descrição da ferramenta Bash."],
    ["mcp.environment", "Variáveis de ambiente (um KEY=VALUE por linha)"],
    ["workspace.binaryUnsupported", "Arquivo binário; a visualização e a edição online não são compatíveis."],
    ["sync.mcpAddress", "Endereço MCP"],
    ["agents.objectiveDecomposition", "Decomposição de objetivos"],
  ];
  for (const [key, expected] of cases) assert.equal(translateKey(key, "pt-BR"), expected, key);

  assert.equal(translateMessage("Objective decomposition", "pt-BR"), "Decomposição de objetivos");
  assert.equal(translateMessage("Agent-generated objective decomposition details", "pt-BR"), "Agent-generated objective decomposition details");

  const auditedSources = [
    "../../app/(main)/function/tasks/page.tsx",
    "../../app/(main)/function/tasks/detail/page.tsx",
    "../../app/(main)/system/tools/page.tsx",
    "../../app/(main)/system/mcp/page.tsx",
    "../../app/(main)/function/workspace/page.tsx",
    "../../app/(main)/function/sync/page.tsx",
  ].map((path) => readFileSync(new URL(path, import.meta.url), "utf8"));
  const combined = auditedSources.join("\n");
  for (const hardcoded of [
    "Task graph, linked records, exclusive assets & traffic",
    "Confirm Archive",
    "Create custom tool",
    "Description (sent to model))",
    "Environment variables (one per line KEY=VALUE)",
    "Binary file, online preview/edit not supported.",
    "<Label>MCP Address</Label>",
    'archive_queued: "Waiting to Archive"',
    '<SelectItem value="ready">Restorable</SelectItem>',
  ]) {
    assert.doesNotMatch(combined, new RegExp(hardcoded.replace(/[.*+?^${}()|[\]\\]/g, "\\$&")), hardcoded);
  }
});

test("LLM configuration and retry policy use typed Portuguese messages", () => {
  const cases = [
    ["llm.description", "Políticas de execução para a rota LiteLLM gerenciada pelo operador. As credenciais dos provedores e o roteamento são configurados no LiteLLM."],
    ["llm.retry.overviewLead", "Uma falha na chamada ao modelo passa sequencialmente por cinco camadas de tentativa, da mais interna para a mais externa:"],
    ["llm.retry.connect.title", "Nova tentativa de conexão"],
    ["llm.retry.empty.title", "Nova tentativa após resposta vazia"],
    ["llm.retry.stream.title", "Nova tentativa na janela de segurança do mesmo provedor"],
    ["llm.retry.breaker.title", "Circuit breaker da alternância"],
    ["llm.retry.intent.title", "Repetição da intenção"],
    ["llm.retry.restoreDefaults", "Restaurar todos os padrões"],
    ["llm.profile.createTitle", "Criar política de execução"],
    ["llm.pool.title", "Alternância de LLM · Failover"],
  ];
  for (const [key, expected] of cases) assert.equal(translateKey(key, "pt-BR"), expected, key);

  const sources = [
    "../../app/(main)/system/llm/page.tsx",
    "../../app/(main)/system/llm/_components/retry.tsx",
  ].map((path) => readFileSync(new URL(path, import.meta.url), "utf8")).join("\n");
  for (const hardcoded of [
    ">Connection retry<",
    ">Retry on empty response<",
    ">Polling circuit-break<",
    ">Intent rerun<",
    ">Restore all defaults<",
    ">Create execution policy<",
  ]) {
    assert.doesNotMatch(sources, new RegExp(hardcoded), hardcoded);
  }
});

test("large conditional editors retain compatibility catalogue coverage", () => {
  assert.equal(translateMessage("Configuration and Prompt", "pt-BR"), "Configuração e prompt");
  assert.equal(translateMessage("Model Review Context", "pt-BR"), "Contexto da revisão do modelo");
  assert.equal(translateMessage("No associated traffic", "pt-BR"), "Nenhum tráfego associado");
  assert.equal(
    translateMessage("Task LLM Configuration Chain", "pt-BR"),
    "Cadeia de configurações de LLM da tarefa",
  );
  assert.equal(
    translateMessage(
      "After reordering or changing the current configuration, it takes effect from the next LLM call.",
      "pt-BR",
    ),
    "Após reordenar ou alterar a configuração atual, a mudança entrará em vigor na próxima chamada ao LLM.",
  );
});

test("translates natural-language placeholders and preserves technical examples", () => {
  assert.equal(
    translateMessage("Search dashboards, users, and more…", "pt-BR"),
    "Pesquisar painéis, usuários e outros recursos…",
  );
  assert.equal(
    translateMessage('Example parameter JSON, e.g. {"target":"example.com"}', "pt-BR"),
    'Exemplo de parâmetros JSON, como {"target":"example.com"}',
  );
  assert.equal(translateMessage("Maximum associations 8 tasks", "pt-BR"), "Máximo de 8 tarefas associadas");
  assert.equal(
    translateMessage(
      "socks5://user:pass@host:1080 or http://host:port (leave empty = direct connect)",
      "pt-BR",
    ),
    "socks5://user:pass@host:1080 ou http://host:port (deixe vazio para conexão direta)",
  );
  assert.equal(translateMessage("https://mcp.example.com/mcp", "pt-BR"), "https://mcp.example.com/mcp");
});

test("uses consistent localized finding severity labels", () => {
  assert.equal(translateMessage("Critical", "pt-BR"), "Crítico");
  assert.equal(translateMessage("High", "pt-BR"), "Alto");
  assert.equal(translateMessage("Medium", "pt-BR"), "Médio");
  assert.equal(translateMessage("Low", "pt-BR"), "Baixo");
  assert.equal(translateMessage("Informational", "pt-BR"), "Informativo");
  assert.equal(translateMessage("Critical", "en"), "Critical");
  assert.equal(translateMessage("Critical 3", "pt-BR"), "Crítico 3");
  assert.equal(translateMessage("Informational 2", "pt-BR"), "Informativo 2");
  assert.equal(translateMessage("Informational or higher", "pt-BR"), "Informativo ou superior");
});

test("translates paused status labels", () => {
  assert.equal(translateMessage("Paused", "pt-BR"), "Pausado");
  assert.equal(translateMessage("Paused", "en"), "Paused");
});

test("uses the configured finding severity color scale", () => {
  assert.equal(statusMeta("severity", "critical").tone, "violet");
  assert.equal(statusMeta("severity", "high").tone, "red");
  assert.equal(statusMeta("severity", "medium").tone, "orange");
  assert.equal(statusMeta("severity", "low").tone, "sky");
  assert.equal(statusMeta("severity", "informational").tone, "green");
  assert.match(toneClasses.violet, /violet/);
  assert.match(toneClasses.orange, /orange/);
  assert.match(toneClasses.sky, /sky/);
});

test("translates audited frontend copy but preserves generated content", () => {
  assert.equal(translateMessage("Total findings", "pt-BR"), "Total de achados");
  assert.equal(translateMessage("View finding details", "pt-BR"), "Ver detalhes do achado");
  assert.equal(translateMessage("Selected 3 Traffic entries", "pt-BR"), "3 registro(s) de tráfego selecionado(s)");
  assert.equal(translateMessage("Main Agent · Session #4", "pt-BR"), "Agente principal · Sessão nº 4");
  assert.equal(
    translateMessage("Current configuration: LiteLLM Gateway", "pt-BR"),
    "Configuração atual: LiteLLM Gateway",
  );
  assert.equal(
    translateMessage("Agent-generated finding narrative", "pt-BR"),
    "Agent-generated finding narrative",
  );
});

test("translates audited dashboard, notification, asset, task and status copy", () => {
  const cases = new Map([
    ["Delivered today", "Entregues hoje"],
    ["Longest backlog", "Maior tempo em espera"],
    ["Attempt", "Tentativa"],
    ["Root domain", "Domínio raiz"],
    ["Application", "Aplicativo"],
    ["False positive", "Falso positivo"],
    ["Risk accepted", "Risco aceito"],
    ["Traffic Interaction", "Interações de tráfego"],
    ["LLM Token Consumption", "Consumo de tokens de LLM"],
    ["Recent Activity", "Atividade recente"],
    ["Replace", "Substituir"],
    ["Currently there are 1 tasks not yet categorized.", "Atualmente há 1 tarefa(s) sem categoria."],
    ["Explore 3", "Em exploração 3"],
  ]);
  for (const [source, expected] of cases) assert.equal(translateMessage(source, "pt-BR"), expected, source);

  assert.equal(
    translateMessage(
      "Platform assistant that manages tasks and assets and can create or update skills, custom tools, and MCP servers.",
      "pt-BR",
    ),
    "Assistente da plataforma que gerencia tarefas e ativos e pode criar ou atualizar habilidades, ferramentas personalizadas e servidores MCP.",
  );
  assert.equal(
    translateMessage("A model-generated sentence remains verbatim.", "pt-BR"),
    "A model-generated sentence remains verbatim.",
  );
});

test("covers every reported static frontend phrase", () => {
  const reported = [
    "Effective only for channels in “aggregation” mode.",
    "Delivered today",
    "Longest backlog",
    "Attempt",
    "Unused",
    "Root domain",
    "Subdomain",
    "Application",
    "Service",
    "Asset item",
    "Page",
    "Closed",
    "Version",
    "Statistics",
    "items",
    "Processing",
    "Confirmed",
    "Processed",
    "False positive",
    "Ignore",
    "Duplicate",
    "Risk accepted",
    "Explore",
    "Traffic Interaction",
    "Token Usage",
    "LLM Token Consumption",
    "Legacy",
    "activity",
    "In Transit",
    "Recent Activity",
    "tasks",
    "At the scheduled time, trigger graceful termination (agents write back + planner final decision), task enters timeout final state.",
    "If the full interval passes since the previous planning end/task start without any trigger, automatically start a new planning round (fallback deadlock + wake up to supervise running tasks worker). Minimum 10 minutes.",
    "Directly dispatch the first intent (description + goal)",
    "Create intent immediately after enabling, worker runs without waiting for initial planning planner Take over judgment/completion. Recommended for scenarios like CTF where a single work solves it directly; disabling follows the standard plan-then-execute flow.",
    "Enabled by default: calculates and displays test coverage, situational map shows progress, automatically accumulates test scope. Disabled: no coverage calculation/display., Situational map shows only assets, not progress; agents also lose scope-related tools. Disabling does not affect “linked corporate asset scope”.",
    "Limits the number of tasks that can run simultaneously. When the limit is reached, new tasks queue by creation order and start automatically when a slot opens.",
    "Disabled by Default",
    "Categories are used for task filtering and archiving; changes do not affect task execution, and deleted categories move tasks to Uncategorized.",
    "New category",
    "Uncategorized tasks",
    "Currently there are 1 tasks not yet categorized.",
    "Start a conversation with “Auto”",
    "Platform assistant that manages tasks and assets and can create or update skills, custom tools, and MCP servers.",
    "Default",
    "Replace",
  ];
  for (const source of reported) assert.notEqual(translateMessage(source, "pt-BR"), source, source);
});

test("covers task exploration and campaign overview labels", () => {
  const reported = [
    "In progress",
    "Version",
    "Start point",
    "Intent",
    "Fact",
    "Tip",
    "Compress",
    "Exploring",
    "Derive",
    "Intent chain",
    "Proof",
    "Goal management",
    "Achieved",
    "Operation constraint",
    "Task-level asset block / allow",
    "Domain (fuzzy)",
    "Domain (exact)",
    "IP (exact match)",
    "URL (exact match)",
    "IP (fuzzy)",
    "URL (fuzzy)",
    "CIDR Network Segment",
    "Asset test coverage",
    "(Rough estimate, for reference only)",
    "endpoint",
    "service",
    "subdomain",
    "Cache read",
    "Invocation",
    "Test scope",
    "Engine State",
    "Ongoing Intent",
    "No ongoing intents",
    "Needs attention",
    "Confirm vulnerability",
    "Blocked intent",
    "frontier Pending claim",
    "Recently discovered",
    "Unclaimed Intent",
    "frontier Open",
    "Total Intents",
    "Records appear here after a rule or model makes an approval decision.",
    "Page",
    "Vulnerability details",
  ];

  for (const source of reported) {
    assert.notEqual(translateMessage(source, "pt-BR"), source, source);
    assert.equal(translateMessage(source, "en"), source, source);
  }

  const dynamic = [
    "(Total verifiable goals, 4 items; adding/editing notifies planner and revives task)",
    "(Define planner/worker exploration boundaries, total 0 items; changes take effect in next planning cycle)",
    "(Task-only, not global; block first then allow, total 1 items)",
    "Measured 58 / In scope 59",
    "(Statistics by model, Total 915 Calls)",
    "(Coverage denominator + authorized boundary, total 7 entries 7 items)",
  ];
  for (const source of dynamic) assert.notEqual(translateMessage(source, "pt-BR"), source, source);
});

test("covers the expanded task-detail frontend audit", () => {
  const staticInterfaceCopy = [
    "Task description & objectives",
    "No goals yet; after adding, planner will assign exploration intents and assess completion.",
    "No LLM usage yet (task has no calls or records are still being written).",
    "No test scope yet; add to use as denominator for asset coverage.",
    "Completion Time",
    "Blocked/Error Intent",
    "Rerun All",
    "No task-level rules. “Block” hits forbid testing; “Allow” is whitelist: after configuration, this task only permits assets matching allow rules (if unset, whitelist disabled).).",
    "Root task",
    "Related assets ·",
    "Deletion reason",
    "Upstream · Derived from",
    "Downstream · Generated from",
    "No matching broadcasts.",
    "No exploration nodes generated for this task yet.",
    "Pending Adoption",
    "Adopted",
    "Effective",
    "Source Task #",
    "· Read-only",
    "Compressed nodes (",
    "Member nodes not loaded with current graph",
    "Below is the snapshot of input actually sent to the review model. Background is for context only; judgment is based on review policy.",
    "Current Pending Review Call",
    "Working Directory",
    "Execution Result:",
    "View Context and Execution Result",
    "Execution Output",
    "Failed to Load Pending Approvals:",
    "No approval records match the filter criteria",
    "Select vulnerability",
    "No vulnerabilities available for retest",
    "Previous page vulnerabilities",
    "Next page vulnerabilities",
  ];

  for (const source of staticInterfaceCopy) {
    assert.notEqual(translateMessage(source, "pt-BR"), source, source);
    assert.equal(translateMessage(source, "en"), source, source);
  }

  assert.equal(
    translateMessage("Agent-generated payload that must remain verbatim.", "pt-BR"),
    "Agent-generated payload that must remain verbatim.",
  );
});

test("translates notification channel fields and conditional help", () => {
  const reported = [
    "Enable this channel",
    "Task/asset, leave empty = any; if filled, must intersect with vulnerabilities.",
    "Restrict to tasks ID",
    "Restrict to assets ID",
    "Exclude these vulnerability types",
    "Only push these vulnerability types",
    "Leave empty to use channel default; 0 means no rate limit. Exceeding limit won’t drop messages, only delays sending.",
    "To have “high-risk real-time, others summarized”, create two channels: one real-time with high-risk threshold, one summary with no level limit.",
    "Leave empty for official address; fill when using self-hosted Bot API proxy.",
    "API Address",
    "Default rate limit 20 items/minute",
  ];
  for (const source of reported) assert.notEqual(translateMessage(source, "pt-BR"), source, source);
  assert.equal(translateMessage("Default rate limit 20 items/minute", "pt-BR"), "Limite padrão de 20 itens por minuto");
});
