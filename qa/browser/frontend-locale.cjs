const { chromium } = require("playwright");

const baseURL = process.env.ARTEX_BASE_URL || "http://artex:8787";
const password = process.env.ARTEX_QA_PASSWORD || "Artex-QA-Frontend-2026!";
const localizedRoutes = [
  ["/dashboard", "Status do sistema"],
  ["/chat", "Criar conversa"],
  ["/function/tasks", "Criar nova tarefa"],
  ["/function/findings", "Todos os achados"],
  ["/function/traffic", "Filtro avançado"],
  ["/function/commands", "Execução de ferramentas"],
  ["/function/llm-records", "Registros de LLM"],
  ["/function/assets", "Adicionar empresa"],
  ["/function/sync", "Sincronização de ativos"],
  ["/function/workspace", "Nova pasta"],
  ["/system/llm", "Configuração de modelos"],
  ["/system/agents", "Inventário de agentes"],
  ["/system/mcp", "Adicionar MCP"],
  ["/system/skills", "Visão geral da biblioteca de habilidades"],
  ["/system/tools", "Ferramenta personalizada"],
  ["/system/notify", "Notificações"],
  ["/system/intercept", "Interceptação de comandos"],
  ["/system/intercept/assets", "Interceptação de ativos"],
  ["/system/intercept/approvals", "Registros de aprovação"],
  ["/system/logs", "Log do sistema"],
  ["/system/settings", "Configurações do sistema"],
  ["/function/tasks/detail?id=1", "Sessão"],
];

async function selectLanguage(page, language) {
  await page.getByRole("button", { name: /Language|Idioma/ }).click();
  const label = language === "pt-BR" ? /Portuguese \(Brazil\)|Português \(Brasil\)/ : /English|Inglês/;
  await page.getByRole("menuitem", { name: label }).click();
}

(async () => {
  const browser = await chromium.launch({ headless: true });
  const context = await browser.newContext({ viewport: { width: 1440, height: 1000 }, locale: "en-US" });
  const page = await context.newPage();
  const errors = [];

  page.on("pageerror", (error) => errors.push(`pageerror: ${error.message}`));
  page.on("console", (message) => {
    const text = message.text();
    // The unauthenticated session probe intentionally returns 401 before the
    // login form is shown. Chromium reports that expected response as a
    // console error, so keep every other error and ignore only this one.
    if (message.type() === "error" && !text.includes("status of 401")) errors.push(`console: ${text}`);
  });

  await page.goto(`${baseURL}/login`, { waitUntil: "domcontentloaded" });
  await page.locator("#password").fill(password);
  await page.locator("#agree-terms").click();
  await page.getByRole("button", { name: "Log in", exact: true }).click();
  await page.waitForURL("**/function/tasks**", { timeout: 15000 });

  await selectLanguage(page, "pt-BR");
  await page.getByText("Criar nova tarefa", { exact: true }).waitFor();
  await page.getByText("Tarefa", { exact: true }).first().waitFor();
  assertState(await page.evaluate(() => ({
    lang: document.documentElement.lang,
    locale: document.documentElement.dataset.locale,
    stored: localStorage.getItem("artex_locale"),
  })), "pt-BR");

  await page.reload({ waitUntil: "domcontentloaded" });
  await page.getByText("Criar nova tarefa", { exact: true }).waitFor();
  assertState(await page.evaluate(() => ({
    lang: document.documentElement.lang,
    locale: document.documentElement.dataset.locale,
    stored: localStorage.getItem("artex_locale"),
  })), "pt-BR");

  const body = await page.locator("body").innerText();
  for (const untranslated of ["Create new task", "Change Password", "Log out", "System settings"]) {
    if (body.includes(untranslated)) errors.push(`untranslated visible text: ${untranslated}`);
  }

  const localized = [];
  for (const [route, expected] of localizedRoutes) {
    const response = await page.goto(`${baseURL}${route}`, { waitUntil: "domcontentloaded", timeout: 20000 });
    if (response?.status() !== 200) errors.push(`${route}: expected HTTP 200, got ${response?.status()}`);
    try {
      await page.getByText(expected, { exact: true }).first().waitFor({ timeout: 10000 });
    } catch {
      errors.push(`${route}: translated text not found: ${expected}`);
    }
    if ((await page.locator("html").getAttribute("lang")) !== "pt-BR") errors.push(`${route}: locale was lost`);
    localized.push(route);
  }

  await page.goto(`${baseURL}/function/findings`, { waitUntil: "domcontentloaded" });
  for (const label of ["Crítico", "Alto", "Médio", "Baixo", "Informativo"]) {
    await page.getByText(label, { exact: true }).first().waitFor({ timeout: 10000 });
  }
  await page.getByText("Total de achados", { exact: true }).waitFor();
  await page.getByLabel("Selecionar todos nesta página").waitFor();
  await page.getByLabel("Filtrar por nível Informativo").waitFor();
  await rejectVisibleText(
    page,
    ["Severe", "High Risk", "Medium Risk", "Low Risk", "Informational"],
    errors,
    "finding severity labels",
  );
  await rejectVisibleText(page, ["Total findings", "Select all on current page"], errors, "finding UI copy");

  await page.goto(`${baseURL}/dashboard`, { waitUntil: "domcontentloaded" });
  await page.getByText("Visão geral", { exact: true }).waitFor();
  const dashboardBody = await page.locator("body").innerText();
  const dashboardFolded = dashboardBody.toLocaleLowerCase("pt-BR");
  for (const label of ["Interações de tráfego", "Uso de tokens", "Consumo de tokens de LLM", "Legado", "Em andamento", "Atividade recente"]) {
    if (!dashboardFolded.includes(label.toLocaleLowerCase("pt-BR"))) errors.push(`dashboard copy: translated text not found: ${label}`);
  }
  for (const phrase of ["Traffic Interaction", "Token Usage", "LLM Token Consumption", "In Transit", "Recent Activity"]) {
    if (dashboardFolded.includes(phrase.toLocaleLowerCase("en"))) errors.push(`dashboard copy: untranslated visible text: ${phrase}`);
  }

  await page.goto(`${baseURL}/chat`, { waitUntil: "domcontentloaded" });
  await page.getByText("Iniciar uma conversa com “Auto”", { exact: true }).waitFor();
  await page.getByText(/Assistente da plataforma que gerencia tarefas e ativos/).waitFor();
  await rejectVisibleText(page, ["Start a conversation with “Auto”", "Platform assistant that manages tasks"], errors, "built-in Auto agent");

  // Exercise content mounted only after user interaction. These regressions
  // previously escaped the route-level smoke checks because closed dialogs do
  // not exist in the DOM.
  await page.goto(`${baseURL}/function/tasks`, { waitUntil: "domcontentloaded" });
  await page.getByRole("button", { name: "Criar nova tarefa", exact: true }).click();
  await page.getByText("Modelo de tarefa", { exact: true }).waitFor();
  await page.getByText("Salvar como modelo", { exact: true }).waitFor();
  await expectPlaceholder(
    page.locator("#name"),
    "Dê um nome identificável à tarefa, por exemplo, “Pentest do site Acme”",
    errors,
    "create-task name",
  );
  await expectPlaceholder(
    page.locator("#description"),
    "Informe o objeto e o contexto do teste, por exemplo, o site example.com",
    errors,
    "create-task description",
  );
  await expectPlaceholder(
    page.locator("#goal"),
    "Meta, por exemplo, obter acesso administrativo ou privilégios no servidor",
    errors,
    "create-task target",
  );
  await page.getByText("Configurações avançadas", { exact: false }).first().click();
  await page.getByText("Executar diretamente a primeira intenção (descrição e objetivo)", { exact: true }).waitFor();
  await page.getByText(/No horário programado, inicia um encerramento controlado/).waitFor();
  await page.getByText(/Se todo o intervalo transcorrer desde o fim do planejamento anterior/).waitFor();
  await rejectVisibleText(
    page,
    ["At the scheduled time", "If the full interval passes", "Directly dispatch the first intent", "Enabled by default: calculates"],
    errors,
    "advanced task settings",
  );
  await rejectVisibleText(page, ["Task template", "Save As Template"], errors, "create-task dialog");
  await page.getByRole("button", { name: "Gerenciar modelos", exact: true }).click();
  await page.getByRole("heading", { name: "Gerenciar modelos de tarefa", exact: true }).waitFor();
  await page.getByText("Ainda não há modelos", { exact: true }).waitFor();
  await rejectVisibleText(page, ["Task template management", "No templates yet"], errors, "task-template manager");
  await page.keyboard.press("Escape");
  await page.getByRole("heading", { name: "Gerenciar modelos de tarefa", exact: true }).waitFor({ state: "hidden" });
  await page.keyboard.press("Escape");
  await page.getByRole("heading", { name: "Criar nova tarefa", exact: true }).waitFor({ state: "hidden" });

  await page.getByRole("button", { name: "Gerenciar categorias", exact: true }).click();
  await page.getByText("Nova categoria", { exact: true }).waitFor();
  await page.getByText("Tarefas sem categoria", { exact: true }).waitFor();
  await page.getByText(/Atualmente há \d+ tarefa\(s\) sem categoria\./).waitFor();
  await rejectVisibleText(page, ["New category", "Uncategorized tasks", "tasks not yet categorized"], errors, "task categories");
  await page.keyboard.press("Escape");

  await page.getByRole("button", { name: "Configurações de concorrência de tarefas", exact: true }).click();
  await page.getByText(/Limita a quantidade de tarefas que podem ser executadas simultaneamente/).waitFor();
  await page.getByText("Desabilitado por padrão", { exact: true }).waitFor();
  await rejectVisibleText(page, ["Limits the number of tasks", "Disabled by Default"], errors, "task concurrency");
  await page.keyboard.press("Escape");

  await page.getByRole("button", { name: "Preferências", exact: true }).click();
  await page.getByText("Paleta do tema", { exact: true }).waitFor();
  await page.getByText("Restaurar padrões", { exact: true }).waitFor();
  await rejectVisibleText(page, ["Theme Preset", "Restore Defaults"], errors, "layout preferences");
  await page.keyboard.press("Escape");

  await page.goto(`${baseURL}/system/agents`, { waitUntil: "domcontentloaded" });
  await page.getByRole("button", { name: "Criar novo agente", exact: true }).click();
  await page.getByRole("heading", { name: "Criar agente personalizado", exact: true }).waitFor();
  await page.getByText(/Crie um assistente conversacional/).waitFor();
  await expectPlaceholder(page.locator("#agent-name"), "Ex.: Assistente de pesquisa", errors, "agent name");
  await expectPlaceholder(
    page.locator("#agent-desc"),
    "Descrição em uma frase do que este agente faz",
    errors,
    "agent description",
  );
  await rejectVisibleText(page, ["Create Custom Agent", "Create a conversational assistant."], errors, "agent dialog");
  await page.keyboard.press("Escape");

  await page.getByText("Decomposição de objetivos", { exact: true }).waitFor();
  await rejectVisibleText(page, ["Objective decomposition"], errors, "built-in Agent metadata");

  await page.goto(`${baseURL}/system/llm`, { waitUntil: "domcontentloaded" });
  await page.getByRole("tab", { name: "Tentativas e espera progressiva", exact: true }).click();
  await page.getByText(/Uma falha na chamada ao modelo passa sequencialmente por cinco camadas/).waitFor();
  for (const text of [
    "Nova tentativa de conexão",
    "Nova tentativa após resposta vazia",
    "Nova tentativa na janela de segurança do mesmo provedor",
    "Circuit breaker da alternância",
    "Repetição da intenção",
    "Restaurar todos os padrões",
  ]) {
    await page.getByText(text, { exact: true }).waitFor();
  }
  await rejectVisibleText(
    page,
    ["Connection retry", "Retry on empty response", "Polling circuit-break", "Intent rerun", "Restore all defaults"],
    errors,
    "LLM retry policy",
  );
  await page.getByRole("tab", { name: "Configuração de modelos", exact: true }).click();
  await page.getByRole("button", { name: "Criar nova", exact: true }).click();
  await page.getByRole("heading", { name: "Criar política de execução", exact: true }).waitFor();
  await page.getByText("Rota gerenciada pelo LiteLLM", { exact: true }).waitFor();
  await page.getByText("Nome da política", { exact: true }).waitFor();
  await rejectVisibleText(page, ["Create execution policy", "LiteLLM managed route", "Policy name"], errors, "LLM policy editor");
  await page.keyboard.press("Escape");
  await page.getByRole("button", { name: /Configuração de alternância/ }).click();
  await page.getByRole("heading", { name: "Alternância de LLM · Failover", exact: true }).waitFor();
  await page.getByText("Habilitar alternância", { exact: true }).waitFor();
  await rejectVisibleText(page, ["Enable polling", "Polling order", "No configurations"], errors, "LLM polling settings");
  await page.keyboard.press("Escape");

  await page.goto(`${baseURL}/system/tools`, { waitUntil: "domcontentloaded" });
  await page.getByRole("tab", { name: "Ferramenta personalizada", exact: true }).click();
  await page.getByRole("button", { name: "Criar ferramenta personalizada", exact: true }).click();
  await page.getByRole("heading", { name: "Criar ferramenta personalizada", exact: true }).waitFor();
  await page.getByText("Descrição (enviada ao modelo)", { exact: true }).waitFor();
  await page.getByText(/Adequado para ferramentas conhecidas, como nmap, sqlmap e ffuf/).waitFor();
  await rejectVisibleText(
    page,
    ["Create custom tool", "Description (sent to model)", "Suitable for well-known tools"],
    errors,
    "custom-tool editor",
  );
  await page.keyboard.press("Escape");

  await page.goto(`${baseURL}/system/mcp`, { waitUntil: "domcontentloaded" });
  await page.getByRole("button", { name: /Adicionar MCP/, exact: true }).click();
  await page.getByRole("heading", { name: "Adicionar servidor MCP", exact: true }).waitFor();
  await page.getByText("Variáveis de ambiente (um KEY=VALUE por linha)", { exact: true }).waitFor();
  await rejectVisibleText(
    page,
    ["Add MCP Server", "Parameters (space-separated)", "Environment variables (one per line KEY=VALUE)"],
    errors,
    "MCP dialog",
  );
  await page.keyboard.press("Escape");

  await page.goto(`${baseURL}/function/tasks`, { waitUntil: "domcontentloaded" });
  await page.getByRole("tab", { name: "Arquivadas", exact: true }).click();
  await page.getByText("Nenhuma tarefa arquivada", { exact: true }).waitFor();
  await page.getByText("Todos os status", { exact: true }).click();
  for (const state of [
    "Aguardando arquivamento",
    "Arquivando",
    "Falha ao arquivar",
    "Restaurável",
    "Aguardando restauração",
    "Restaurando",
    "Falha ao restaurar",
    "Aguardando exclusão",
    "Excluindo…",
    "Falha ao excluir",
  ]) {
    await page.getByRole("option", { name: state, exact: true }).waitFor();
  }
  await page.keyboard.press("Escape");
  await rejectVisibleText(
    page,
    ["Waiting to Archive", "Archiving", "Restorable", "Waiting to Restore", "Pending Deletion", "Delete failed"],
    errors,
    "task archive states",
  );

  await page.goto(`${baseURL}/system/notify`, { waitUntil: "domcontentloaded" });
  await page.getByText("Entregues hoje", { exact: true }).waitFor();
  await page.getByText("Maior tempo em espera", { exact: true }).waitFor();
  await page.getByText("Válido somente para canais no modo de agregação.", { exact: true }).waitFor();
  await rejectVisibleText(page, ["Delivered today", "Longest backlog", "Effective only for channels"], errors, "notification overview");
  await page.getByRole("tab", { name: "Registros de entrega", exact: true }).click();
  await page.getByText("Tentativa", { exact: true }).waitFor();
  await rejectVisibleText(page, ["Attempt", "No delivery records"], errors, "notification deliveries");
  await page.getByRole("tab", { name: "Canal", exact: true }).click();
  await page.getByRole("button", { name: "Adicionar canal", exact: true }).click();
  await page.getByRole("heading", { name: "Adicionar canal de notificação", exact: true }).waitFor();
  for (const text of [
    "Enviar somente estes tipos de vulnerabilidade",
    "Excluir estes tipos de vulnerabilidade",
    "Restringir aos IDs de tarefas",
    "Restringir aos IDs de ativos",
    "Habilitar este canal",
  ]) {
    await page.getByText(text, { exact: true }).waitFor();
  }
  await page.getByText(/Para enviar vulnerabilidades de alto risco em tempo real/).waitFor();
  await page.getByText(/Deixe vazio para usar o padrão do canal/).waitFor();
  await page.getByRole("combobox").first().click();
  await page.getByRole("option", { name: "Telegram", exact: true }).click();
  await page.getByText("Endereço da API", { exact: true }).waitFor();
  await page.getByText(/Deixe vazio para usar o endereço oficial/).waitFor();
  await page.getByText(/Limite padrão de 20 itens por minuto/).waitFor();
  await rejectVisibleText(
    page,
    ["Add notification channel", "Channel type", "Enable this channel", "Restrict to tasks ID", "Only push these vulnerability types", "API Address", "Default rate limit"],
    errors,
    "notification dialog",
  );
  await page.keyboard.press("Escape");

  await page.goto(`${baseURL}/system/settings`, { waitUntil: "domcontentloaded" });
  for (const heading of [
    "Captura de tráfego",
    "Vinculação automática de tráfego",
    "Proxy global",
    "Injeção de restrições operacionais",
    "Recursos experimentais",
    "Pesquisa na web",
    "Scripts personalizados · Interpretador Python",
    "Concorrência de execução · Quantidade de workers",
    "Atalho para envio de mensagens",
  ]) {
    await page.getByText(heading, { exact: true }).waitFor();
  }
  await expectPlaceholder(
    page.locator("#global-proxy"),
    "socks5://usuario:senha@host:1080 ou http://host:porta (vazio para conexão direta)",
    errors,
    "global proxy",
  );
  await rejectVisibleText(
    page,
    ["When enabled", "Disabled by default", "Operation constraint injection", "Experimental Feature", "Work concurrency", "Sending method"],
    errors,
    "system settings cards",
  );

  await page.goto(`${baseURL}/function/tasks/detail?id=1`, { waitUntil: "domcontentloaded" });
  await page.getByText("Lista de sessões", { exact: true }).waitFor();
  await page.getByLabel("Ver ou alterar as configurações de LLM da tarefa").waitFor();
  await expectPlaceholder(
    page.getByPlaceholder(/Envie uma mensagem ao agente principal/),
    "Envie uma mensagem ao agente principal; use @ para referenciar vulnerabilidades, ativos e outros registros…",
    errors,
    "main-agent message",
  );
  await rejectVisibleText(page, ["Session List", "View or Switch Task LLM Settings", "No dialogue yet."], errors, "task session tab");

  await page.getByRole("tab", { name: "Quadro de comunicação", exact: true }).click();
  await page.getByLabel("Pesquisar no quadro de comunicação").waitFor();
  await rejectVisibleText(page, ["Search broadcast", "Pause auto-refresh"], errors, "task broadcast tab");

  await page.goto(`${baseURL}/function/tasks`, { waitUntil: "domcontentloaded" });

  await selectLanguage(page, "en");
  await page.getByText("Create new task", { exact: true }).waitFor();
  assertState(await page.evaluate(() => ({
    lang: document.documentElement.lang,
    locale: document.documentElement.dataset.locale,
    stored: localStorage.getItem("artex_locale"),
  })), "en");

  await page.goto(`${baseURL}/function/findings`, { waitUntil: "domcontentloaded" });
  for (const label of ["Critical", "High", "Medium", "Low", "Informational"]) {
    await page.getByText(label, { exact: true }).first().waitFor({ timeout: 10000 });
  }
  await page.getByLabel("ByInformationalLevel Filter").waitFor();

  const authContext = await browser.newContext({ viewport: { width: 1280, height: 900 }, locale: "pt-BR" });
  const authPage = await authContext.newPage();
  await authPage.goto(`${baseURL}/login`, { waitUntil: "domcontentloaded" });
  await authPage.getByRole("heading", { name: "Entrar" }).waitFor({ timeout: 10000 });
  const authState = await authPage.evaluate(() => ({
    lang: document.documentElement.lang,
    locale: document.documentElement.dataset.locale,
    stored: localStorage.getItem("artex_locale"),
  }));
  if (authState.lang !== "pt-BR" || authState.locale !== "pt-BR") {
    errors.push(`browser locale was not detected on login: ${JSON.stringify(authState)}`);
  }
  await authContext.close();

  console.log(
    JSON.stringify(
      { localeSwitch: "pt-BR -> persisted reload -> en", localizedRoutes: localized, authDetection: authState, errors },
      null,
      2,
    ),
  );
  await browser.close();
  if (errors.length) process.exitCode = 1;

  function assertState(state, expected) {
    for (const [key, value] of Object.entries(state)) {
      if (value !== expected) errors.push(`${key}: expected ${expected}, got ${value}`);
    }
  }

  async function rejectVisibleText(targetPage, phrases, targetErrors, scope) {
    const visible = await targetPage.locator("body").innerText();
    for (const phrase of phrases) {
      if (visible.includes(phrase)) targetErrors.push(`${scope}: untranslated visible text: ${phrase}`);
    }
  }

  async function expectPlaceholder(locator, expected, targetErrors, scope) {
    const actual = await locator.getAttribute("placeholder");
    if (actual !== expected) targetErrors.push(`${scope}: expected placeholder ${JSON.stringify(expected)}, got ${JSON.stringify(actual)}`);
  }
})().catch((error) => {
  console.error(error);
  process.exit(1);
});
