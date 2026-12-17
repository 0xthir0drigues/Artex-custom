# api-recon — Manual de referência

Receitas de grep, modelo de `config.json` e solução de problemas. Todos os greps
são executados em `js/`. Para bundles em uma linha, use `js-beautify` ou
`sed 's/}/}\n/g'`; normalmente um grep bruto com contexto é suficiente.

## Descrição dos scripts

Os arquivos em `scripts/` são **modelos de referência** e precisam ser adaptados
ao site-alvo antes do uso.

| Script | Ajustes normalmente necessários |
|---|---|
| `harvest_static.py` | regex de endpoints, parsing de manifest webpack/Vite, `publicPath` de microfrontends, repetição e concorrência |
| `runtime_harvest.js` | campos e valor de sucesso de `neutralize`, regras/corpo dos stubs, routes, WS, `waitUntil`, `routeTimeout` e `proxy` |
| `preload.js` | `loginPathRe`, stubs L1, `neutralize.fields`, `apiPattern`, L3, `recordDetail`, `observe.*` e `neutralizeVueRouter` |
| `spider_mpa.py` | links destrutivos em `--exclude`, cookie, depth/max e filtro de mesma origem |
| `extract_route_map.py` | regex de `routeMap`/`routeLink` e padrão de nomes KEY |
| `build_perm_tree.py` | parsing de `userRouteAuth`, heurística `ROOTS`/`PREFIX_PARENT` e campos externos dos stubs |
| `config.json` | ponto único para os parâmetros específicos do site |

Coloque os arquivos adaptados no diretório da tarefa, como `recon/`, e registre
no relatório as alterações em relação aos modelos.

---

## A. Engenharia reversa dos três bloqueios

### A1. Bloqueio de renderização — “Como o frontend decide que há login?”

```bash
grep -rhoaE '.{0,40}(isLogin|isAuthenticated|loggedIn|hasLogin|requireAuth)\b.{0,80}' js | head
grep -rhoaE 'function (getUser|getToken|getAuth)[0-9]?\([^)]*\)\{.{0,200}' js | head
grep -rhoaE '(localStorage|sessionStorage)\.getItem\("[^"]+"\)' js | sort -u
grep -rhoaE '(Cookies?|cookie)\.(get|load)\("[^"]+"\)' js | sort -u
grep -rhoaE '\batob\(|JSON\.parse\(|jwt|decode' js | head
```

Siga `isLogin = f(getUser())` → `getUser = decode(storage.read(KEY))` e
identifique a **chave**, o **contêiner** (Cookie ou localStorage) e a
**codificação**.

| Codificação | Simulação no config |
|---|---|
| texto simples, `"1"` ou token | `"value": "anything-truthy"` |
| `JSON.parse(x)` | `"value": "json:{\"id\":1,\"username\":\"admin\"}"` |
| `JSON.parse(atob(x))` | `"value": "b64json:{\"id\":1,\"username\":\"admin\"}"` |
| JWT | JWT sem assinatura/`alg:none`, ou assinatura com chave encontrada no bundle |
| SM2/AES/RSA | procure chave embutida; simule apenas se o bloqueio exigir um blob decodificável; senão use a análise estática |

Grave em `cookies` ou `localStorage`.

### A2. Bloqueio do interceptor — “O que provoca redirecionamento para /login?”

```bash
grep -rhoaE '.{0,60}(interceptors\.response|axios|request\.use).{0,120}' js | head
grep -rhoaE '.{0,40}(response_code|errcode|errno|\bcode\b|\bret\b|\bstatus\b)\s*[=!]==?\s*[\-0-9]{1,4}.{0,60}' js | head -20
# Os escapes correspondem a mensagens chinesas comuns de login/autorização.
grep -rhoaP '.{0,40}(\x{672a}\x{767b}\x{5f55}|\x{8bf7}\x{91cd}\x{65b0}\x{767b}\x{5f55}|\x{767b}\x{5f55}\x{5df2}\x{8fc7}\x{671f}|unauthorized|\x{767b}\x{5f55}\x{5931}\x{6548}|\x{6388}\x{6743}|token.{0,10}invalid).{0,40}' js | head
grep -rhoaE '.{0,30}(location\.href|router\.(push|replace)|navigate)\([^)]*login[^)]*\)' js | head
```

Determine o **campo**, o **valor de sucesso** (geralmente `0` ou `200`) e os
valores de falha. Valide uma sessão fictícia somente dentro do escopo autorizado:

```bash
curl -sk -X POST -H 'Cookie: <fakekey>=junk' https://target/api/<protected> -d '{}' -H 'Content-Type: application/json'
```

Grave em `neutralize.fields` e `neutralize.success`.

### A3. Bloqueio de conteúdo — “De onde vêm menus e permissões?”

```bash
grep -rhoaE '"/api[^"]*(permission|perm|role|menu|acl|resource|nav)[^"]*"' js | sort -u
grep -rhoaE '.{0,30}(menus|permissions|menuList|routeList|authList|role_permissions)\b.{0,120}' js | head
grep -rhoaE 'userRouteAuth|getResultTree|routeMap|routeLink|hasPermission|checkAuth' js | head
grep -rhoaE '([A-Z_][A-Z0-9_]*):\{name:"[^"]*",link:"/[^"]+"\}' js | head
```

| API/origem | Payload típico | Consumidor |
|---|---|---|
| `.../role_permissions` | `{ permissions: string[], role_type }` | guardas de rota e ACL de botões |
| `.../permissions/all` | `tree[{ code, position, children }]` | menu lateral |
| `userRouteAuth` no bundle | `{ CODE: { url, name? } }` | code → path do frontend |
| `routeMap` no bundle | `{ KEY: { name, link } }` | aliases como `o.DASHBOARD` |

Confirme no consumidor como `getResultTree` filtra e qual campo
`v-if`/`hasAuth` verifica. Em sites pequenos, monte um payload permissivo em
`stubs`; em sites grandes ainda vazios, use a seção I.

---

## B. Modelo de config.json

```json
{
  "baseUrl": "https://target/",
  "runtimeMode": "both",
  "chromium": "/usr/bin/chromium",
  "cookies": [
    { "name": "auth", "value": "b64json:{\"id\":1,\"username\":\"admin\",\"role\":\"admin\",\"permissions\":[\"*\"]}" }
  ],
  "localStorage": { "token": "faketoken", "isLogin": "1" },
  "neutralize": {
    "fields": ["response_code", "code", "errno", "ret", "status"],
    "success": 0,
    "flags": { "success": true, "message": "ok" }
  },
  "forward": true,
  "loginUrlPattern": "/login",
  "apiPattern": "/api/|/rest/|/graphql",
  "mockTier": "L1+L2",
  "recordDetail": true,
  "observe": { "storageReads": false, "cookieReads": false, "xhrHeaders": true },
  "neutralizeVueRouter": true,
  "stubs": [
    {
      "match": "permissions/all|/menu|role_permissions",
      "body": {
        "response_code": 0,
        "code": 0,
        "data": {
          "permissions": ["*"],
          "menus": [
            { "name": "dashboard", "path": "/dashboard", "show": true, "children": [] },
            { "name": "alert", "path": "/alert", "show": true, "children": [] }
          ]
        }
      }
    }
  ],
  "explore": {
    "clickTabs": true,
    "clickTables": true,
    "pushStateFallback": true,
    "maxMenuItems": 50
  },
  "routes": ["/dashboard", "/alert", "/asset", "/device", "/report", "/config", "/system"],
  "waitMs": 1500,
  "perRouteMs": 900,
  "headless": true,
  "waitUntil": "domcontentloaded",
  "routeTimeout": 12000,
  "proxy": "",
  "insecureTLS": false,
  "captureResponses": true,
  "recordWs": true,
  "respMax": 600
}
```

- `runtimeMode`: `depth`, `coverage` ou `both`.
- `b64json:` representa base64(JSON), `json:` representa JSON original e sem
  prefixo o valor é literal.
- `forward: true` encaminha a requisição real e reescreve o código; `false`
  usa stub offline.
- `mockTier` escolhe camadas como `L1+L2` ou `L1+L2+L3`.
- `routes` vem de `routes.txt`; o harness acrescenta links do menu simulado.
- `captureResponses`/`recordWs` funcionam somente em `depth`.
- Em SPAs grandes use `domcontentloaded`, não `networkidle2`.
- `routeTimeout` está em milissegundos.
- `proxy` configura `--proxy-server`; variáveis `HTTP_PROXY`/`HTTPS_PROXY`
  também são aceitas.
- `insecureTLS` deve permanecer `false`; ative apenas para um alvo autorizado
  com certificado próprio, dentro do ambiente isolado.

### B1. Dois stubs: role_permissions + permissions/all

```json
"stubs": [
  {
    "match": "role_permissions",
    "body": {
      "response_code": 0,
      "data": {
        "permissions": ["MONITOR", "MONITOR_ALERT", "THREAT", "ASSETS_RISK"],
        "role_type": "SUPER_ADMIN"
      }
    }
  },
  {
    "match": "permissions/all",
    "body": {
      "response_code": 0,
      "data": [
        {
          "code": "MONITOR",
          "position": 1,
          "children": [
            { "code": "MONITOR_ALERT", "position": 1, "children": [] }
          ]
        }
      ]
    }
  }
]
```

Os campos externos devem coincidir com A2, e `permissions` deve abranger todos
os códigos folha da árvore.

---

## C. Configuração do preload no modo coverage

Edite `CONFIG` no início de `scripts/preload.js` ou substitua-o antes da
injeção via CDP:

```javascript
const CONFIG = {
  loginPathRe: /\/(login|signin)(\/|$|\?)/i,
  mockTier: 'L1+L2',
  forward: true,
  recordDetail: true,
  extractUrlsFromResponse: true,
  neutralizeVueRouter: true,
  observe: { storageReads: false, cookieReads: false, xhrHeaders: true },
  neutralize: { fields: ['response_code', 'code'], success: 0 },
  stubs: [ /* os mesmos stubs de config.json */ ],
  apiPattern: /\/(api|apis|v\d+|dev|internal|graphql)\//i,
};
```

Valide `window.__API_RECON_PRELOAD__ === true` e pathname estável. Exporte:

```javascript
JSON.stringify({
  apis: [...window.__API_RECON_LOG__],
  detail: window.__API_RECON_DETAIL__,
  routes: [...(window.__API_RECON_ROUTES__ || [])],
  observe: window.__API_RECON_OBSERVE__,
}, null, 2)
```

---

## D. Recursos dos hooks de preload/runtime

| Recurso | Valor | Cobertura |
|---|---|---|
| fetch/XHR.open | URL e método | ✅ `recordDetail` + `__API_RECON_LOG__` |
| XHR.setRequestHeader | headers como Authorization | ✅ `observe.xhrHeaders` |
| leitura de storage/cookie | nomes de chaves de sessão | ⚠️ opcional |
| rotas do Vue | completa frontendRoutes | ✅ rotas já carregadas |
| guardas/redirecionamento Vue | monta módulos e dispara APIs | ✅ `neutralizeVueRouter` |
| rotas do React | complementa rotas | ⚠️ estático + cliques |
| bloqueio de login | mantém página para análise | ⚠️ só o path de login |
| CryptoJS/SM | corpo antes da criptografia | ❌ hook manual |
| anti-debug | permite registro dinâmico | ❌ tratamento manual |

---

## E. Regex de endpoints quando há poucos resultados estáticos

```bash
grep -rhoaE '"/[a-z][A-Za-z0-9_/\-]{3,}"' js | sort -u
grep -rhoaE '/api/[a-zA-Z0-9_./-]+' js | sort -u
```

---

## F. Solução de problemas

| Sintoma | Causa → tratamento |
|---|---|
| poucas APIs estáticas | amplie a regex da seção E |
| poucos chunks | chunk só de CSS ou não implantado; 404 já repetido |
| runtime mostra login | reveja chave, contêiner, codificação e domínio em A1 |
| shell abre, módulo vazio | simule o menu em A3 e confira `routes` |
| só bootstrap/locale | restaure a árvore na seção I e verifique os dois stubs |
| menu sem subpágina | faltam nós intermediários ou code diverge de `userRouteAuth` |
| toda API volta ao login | confirme `neutralize`; campos aninhados exigem walk |
| zero frames WS | requer interação; aumente `perRouteMs` |
| corpo vazio | resposta real só com `forward: true` |
| Chromium ausente | use `BrowserRunner`; não instale ou baixe navegador durante a campanha |
| muitos mocks, mas login volta | injete o preload em document-start |
| listas vazias | esperado no L3; percorra tabs/configurações/detalhes |
| Redux action virou rota | filtre paths internos get/set/change/clear/toggle/upload |
| Vue ainda redireciona | document-start ou limpeza manual do guarda |
| URL da resposta não entra no log | ative `extractUrlsFromResponse` ou use `__API_RECON_DETAIL__` |
| header desconhecido | ative `observe.xhrHeaders` ou veja DevTools |
| runtime lento | use `domcontentloaded`, reduza `routeTimeout`, evite `networkidle2` |
| proxy falha | confira proxy/ambiente e a porta usada |

---

## G. Alvos endurecidos

Se o servidor exigir sessão não simulável, como cookie assinado ou menu
server-side, o runtime para no shell. A análise estática ainda enumera paths. Se
a autorização permitir, use sessão real no mesmo harness com `forward: true`,
sem neutralização, e nunca use credenciais fora do escopo.

## H. Checklist da tarefa

1. Confirme o escopo autorizado.
2. Leia e adapte `harvest_static.py`; revise `api_static.txt` e `routes.txt`.
3. Expanda âncoras/bindings e produza `param_candidates.json`.
4. Inverta A1/A2/A3 e escreva o `config.json` do site.
5. Adapte `runtime_harvest.js`/`preload.js` antes do uso.
6. Use somente dependências provisionadas a partir do lock exato revisado; a
   skill não instala pacotes.
7. Em coverage/both, injete em document-start e execute a matriz de parâmetros.
8. Se o módulo não renderizar, use a seção I, ajuste stubs e repita.
9. Compare várias amostras e propague erros para `params_merged.json`.
10. Gere `site_map.json`/`api_merged.txt` e declare cobertura e lacunas.

---

## I. Restauração da árvore de permissões

Use quando um menu simples não funciona e os submódulos continuam sem montar.

### I1. Localizar o módulo de autenticação

```bash
grep -l 'userRouteAuth' js/*.js
grep -l 'routeMap\|routeLink' js/*.js
grep -rhoaE 'getResultTree|role_permissions|permissions/all' js | head
```

Registre o path da API, os campos da resposta e o chunk consumidor.

### I2. Extrair routeMap

```bash
python3 scripts/extract_route_map.py recon/js recon/
# produz recon/route_map.json
```

Se o padrão não for encontrado, amplie a regex ou use:

```bash
grep -rhoaE '([A-Z_][A-Z0-9_]*):\{name:"[^"]*",link:"/[^"]+"\}' js | head -20
```

### I3. Construir árvore e stubs

```bash
python3 scripts/build_perm_tree.py recon/js recon/ --config recon/config.json
```

O script analisa `userRouteAuth`, resolve aliases via `route_map.json`, infere o
pai pelo prefixo, produz os arquivos de permissões e, com `--config`, grava
stubs e amplia routes. Ajuste `DEFAULT_ROOTS`, `DEFAULT_PREFIX_PARENT` e
`DEFAULT_EXTRA_PARENT` conforme o alvo.

### I4. Validar consistência

```bash
# A quantidade de permissions deve se aproximar das entradas de userRouteAuth.
wc -l recon/perm_codes_all.txt
# routes deve cobrir todos os links de route_map.
python3 -c "import json; m=json.load(open('recon/route_map.json')); r=set(json.load(open('recon/config.json'))['routes']); print('missing', [v['link'] for v in m.values() if v['link'] not in r])"
```

### I5. Repetir e comparar

```bash
node recon/runtime_harvest.js recon/config.json
# Compare runtime_api.json antes/depois e procure APIs específicas dos módulos.
```

| Antes | Depois, quando funciona |
|---|---|
| mesmas 3–5 APIs bootstrap em toda rota | rotas diferentes acionam APIs diferentes |
| apenas `/api/locale/language` | aparecem endpoints `/api/web/...` |
| poucas rotas | 80–110+ rotas vindas de route_map |

### I6. Se ainda falhar

- Clique no menu e tabs; o gating pode solicitar dados só após interação.
- Compare o nesting do stub com uma API real autorizada.
- Procure `hasPermission`, `checkRole` e `func.` e amplie permissions.
- Use o estático como fallback; runtime complementa método/corpo.

---

## J. Engenharia reversa de parâmetros

Use regex para paths e, para parâmetros, expansão da âncora, binding da UI,
diff de amostras e propagação de erros.

### J1. Expandir a janela do path

```bash
grep -n '"/api/user/list"' js/*.js
grep -rhoaE '.{0,120}("/api[^"]+").{0,200}' js | head
grep -rhoaE '(params|data|body|payload)\s*:\s*\{' js | head
grep -rhoaE '(get|post|put|delete|patch)\([^,]+,\s*\{' js | head
```

### J2. Wrapper e transporte

```bash
grep -rhoaE '(axios|request)\.(get|post|put|delete|patch)\(' js | head
grep -rhoaE 'interceptors\.(request|response)' js | head
grep -rhoaE '(query|mutation)\s+\w+|gql`|graphql\(' js | head
grep -rhoaE '\$[a-zA-Z_]+\s*:\s*(Int|String|Boolean|\[)' js | head
grep -rhoaE 'FormData|\.append\(' js | head
grep -rhoaE 'path:\s*"/[^"]*:[^"]+"' js | head
grep -rhoaE 'useParams|route\.params|\$route\.params' js | head
```

### J3. Obrigatoriedade, formato e enum

```bash
grep -rhoaE '(required|message|pattern|enum|validator)\s*:' js | head
grep -rhoaE 'yup\.|zod\.|async-validator|Form\.Item|a-form-item|el-form-item' js | head
grep -rhoaE 'rules\s*:\s*\[|name:\s*["\'][a-zA-Z_]+["\']' js | head
grep -rhoaE 'label.*value|options\s*:\s*\[' js | head
```

### J4. Binding de formulário para API

```bash
grep -rhoaE 'onFinish|handleSubmit|getFieldsValue|validateFields' js | head
grep -rhoaE '(pick|omit|transform|dayjs|moment)\(' js | head
```

No runtime, siga a call stack de `fetch`/`send` até a função do payload.

### J5. Parâmetros criptografados

```bash
grep -rhoaE 'encrypt|decrypt|sign|CryptoJS|sm2|sm3|sm4|RSA|AES' js | head
```

Não adivinhe campos no cifrado. Faça hook nos argumentos e registre o payload
antes da criptografia; documente em config/candidatos.

### J6. Matriz de disparo

| Operação | Observe |
|---|---|
| primeira página | paginação padrão |
| busca | keyword e filters |
| filtro avançado | campos opcionais |
| criar/editar | entidade completa |
| lote/exportação | `ids[]` e `exportType` |
| ordenação/paginação | `sortField` e `order` |

Produza `param_samples.json` com path, method, action, body, query e headers.

### J7. Confiança

| Nível | Condição |
|---|---|
| alta | callsite estático + duas amostras iguais no runtime |
| média | somente estático ou uma amostra |
| baixa | inferido de resposta/erro sem segunda validação |
| aguardando disparo | campo estático que a UI/permissão não alcançou |

### J8. Ordem por cenário

| Cenário | Ordem |
|---|---|
| lista REST | J1 payload → J6 diffs → J3 regras |
| criar/editar | J3 nome → J4 submit → runtime e 400 por campo vazio |
| GraphQL | variables em J2 → amostra por operation |
| body criptografado | hook de entrada em J5 |

### J9. Mapeamento de fases

| Fase | Recon de parâmetros |
|---|---|
| Phase 1 | expansão J1 |
| Phase 2 A2 | campos globais como tenantId/sign |
| Phase 3 | matriz J6 + amostras |
| Phase 4 | permissões revelam outros formulários |
| Phase 5 | merge + confiança; nunca conclua obrigatório com uma amostra |

### J10. Solução de problemas

| Sintoma | Tratamento |
|---|---|
| campo estático nunca aparece | marque aguardando disparo e percorra filtros/opções |
| mesmo path, bodies diferentes | registre por action; não force um schema |
| stub fictício | observe body/headers de saída, não o stub |
| 400 cita campo aninhado | confira `data`, `bizData` e `variables` |
| GraphQL mostra só operation | expanda variables e procure `$var: Type` |

---
