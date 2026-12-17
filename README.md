# Artex

O Artex é uma plataforma de orquestração de testes de intrusão assistidos por IA. Ela reúne planejamento de tarefas, agentes, execução de ferramentas, evidências de tráfego, inventário de ativos, achados, aprovações e relatórios. O backend é desenvolvido em Go e a interface utiliza Next.js.

Use a plataforma somente contra ambientes próprios ou para os quais exista autorização expressa.

## Visão geral

O Artex organiza uma avaliação em tarefas e agentes. As ferramentas executam em um ambiente Kali isolado, enquanto a atividade de navegador ocorre em um serviço Chromium isolado. O processo principal do Artex não executa binários de navegador nem conteúdo de destino.

Os modelos são acessados por LiteLLM. O LLM Shield aplica pseudonimização reversível e controles de privacidade antes que dados sejam enviados ao provedor configurado. Pesquisas na web usam uma instância privada do SearXNG, com suporte a múltiplos mecanismos.

```mermaid
flowchart LR
    UI[Interface Next.js] --> API[Backend Artex]
    API --> DB[(PostgreSQL)]
    API --> LLM[LiteLLM]
    LLM --> Shield[LLM Shield]
    Shield --> Provider[Provedor de modelo]
    API --> Kali[Tool runner Kali]
    API --> Browser[Browser runner Chromium]
    API --> Search[SearXNG]
```

## Arquitetura

![Arquitetura de implantação do Artex](screenshots/artex-architecture.svg)

O diagrama-fonte editável está disponível em [formato Excalidraw](screenshots/artex-architecture.excalidraw).

O tool runner Kali inclui clientes nativos de bancos de dados e suporte genérico a ODBC e JDBC. Drivers JDBC licenciados, como `SolidDriver2.0.jar`, podem ser adicionados a `deploy/tool-runner/drivers` ou ao diretório indicado por `ARTEX_TOOL_RUNNER_DRIVERS_DIR`. Esses drivers são montados no runner em modo somente leitura.

## Interface

| Dashboard | Tarefas |
|:--:|:--:|
| ![Dashboard](screenshots/dashboard.png) | ![Tarefas](screenshots/tasks.png) |

| Achados | Ativos |
|:--:|:--:|
| ![Achados](screenshots/findings.png) | ![Ativos](screenshots/assets.png) |

| Chat |
|:--:|
| ![Chat](screenshots/chat.png) |

A interface possui suporte a inglês e português do Brasil pelo seletor de idioma no cabeçalho.

## Pré-requisitos

- Docker Engine com Docker Compose v2
- Linux containers habilitados quando o host for Windows com Docker Desktop
- 8 GB de memória disponíveis para o tool runner, além dos demais serviços
- Acesso às imagens e dependências utilizadas no Dockerfile
- Pelo menos uma rota de modelo configurada no LiteLLM

No Windows, use PowerShell 5.1 ou superior. Confirme a disponibilidade do runtime com:

```powershell
docker info
docker compose version
```

No Linux ou WSL, use:

```bash
docker info
docker compose version
```

## Instalação

### Windows com Docker Desktop

1. Instale o Docker Desktop e conclua a configuração inicial.
2. Nas configurações do Docker Desktop, habilite o uso de Linux containers e a integração com a distribuição WSL utilizada para operar o projeto.
3. Abra um novo PowerShell e confirme que o cliente e o daemon estão disponíveis:

   ```powershell
   docker --version
   docker compose version
   docker info
   ```

4. Clone ou extraia o repositório e entre no diretório raiz:

   ```powershell
   git clone https://github.com/0xthir0drigues/Artex-custom.git
   Set-Location Artex-custom
   ```

5. Copie o modelo de configuração e preencha as credenciais necessárias:

   ```powershell
   Copy-Item .env.example .env
   notepad .env
   ```

6. Inicie o assistente de implantação:

   ```powershell
   .\deploy.ps1 production up
   ```

### Linux ou WSL

1. Instale Docker Engine e o plugin Docker Compose v2 para a distribuição utilizada.
2. Confirme que o usuário possui permissão para acessar o daemon e valide o runtime:

   ```bash
   docker --version
   docker compose version
   docker info
   ```

3. Clone ou extraia o repositório e entre no diretório raiz:

   ```bash
   git clone https://github.com/0xthir0drigues/Artex-custom.git
   cd Artex-custom
   ```

4. Crie o arquivo de ambiente, complete a configuração do provedor de modelo e inicie a aplicação:

   ```bash
   cp .env.example .env
   ${EDITOR:-vi} .env
   ./deploy.sh production up
   ```

### Primeira execução

Na primeira execução, o Docker baixa imagens e compila componentes do Artex, do tool runner, do browser runner e dos serviços de suporte. O processo pode levar mais tempo conforme a rede, o cache local e o desempenho do host.

Quando o assistente informar que os serviços estão saudáveis, abra o endereço configurado em `ARTEX_HTTPS_BIND`. Com a configuração padrão, use <https://127.0.0.1:8787>.

## Configuração inicial

Crie o arquivo de ambiente a partir do modelo:

```bash
cp .env.example .env
```

```powershell
Copy-Item .env.example .env
```

Preencha os valores obrigatórios no `.env`. Os scripts de implantação geram automaticamente os segredos vazios ou com o valor de marcador `sk-` quando aplicável.

As configurações mais importantes são:

| Variável | Finalidade |
|---|---|
| `POSTGRES_PASSWORD` | Senha do PostgreSQL principal do Artex. Use um valor longo e seguro. |
| `LITELLM_POSTGRES_PASSWORD` | Senha do PostgreSQL dedicado ao LiteLLM. |
| `LITELLM_MASTER_KEY` | Chave administrativa do LiteLLM e senha inicial do painel. |
| `LITELLM_SALT_KEY` | Chave persistente de criptografia das credenciais armazenadas pelo LiteLLM. |
| `LLM_SHIELD_ENCRYPTION_KEY` | Chave estável para pseudonimização. Não a altere durante campanhas em andamento. |
| `LITELLM_DEEPSEEK_MODEL` e `LITELLM_DEEPSEEK_API_KEY` | Rota DeepSeek opcional. Os dois valores devem ser preenchidos ou deixados vazios. |
| `LITELLM_LOCAL_MODEL` e `LITELLM_LOCAL_API_BASE` | Rota para um modelo local compatível com OpenAI ou Ollama. Os dois valores devem ser preenchidos ou deixados vazios. |
| `LITELLM_CHATGPT_MODEL` | Rota ChatGPT ou Codex, quando autenticada. |
| `ARTEX_HTTPS_BIND` | Endereço HTTPS publicado pelo Artex. O padrão é `127.0.0.1:8787`. |

O arquivo [`.env.example`](.env.example) contém todas as variáveis disponíveis, comentários sobre limites operacionais e valores padrão para desenvolvimento.

## Provedores de modelo

Configure ao menos uma das opções abaixo antes de iniciar o ambiente de produção:

- DeepSeek, usando `LITELLM_DEEPSEEK_MODEL` e `LITELLM_DEEPSEEK_API_KEY`
- ChatGPT ou Codex, usando o fluxo de autenticação do LiteLLM
- Um endpoint local compatível com OpenAI ou Ollama, usando `LITELLM_LOCAL_MODEL` e `LITELLM_LOCAL_API_BASE`

O deploy interrompe a execução quando nenhum provedor estiver configurado ou quando um par de variáveis de modelo e chave estiver incompleto.

## Implantação

O projeto fornece assistentes de implantação para produção e demonstração.

### Linux e WSL

```bash
./deploy.sh
```

Para execução não interativa, informe o ambiente e a ação:

```bash
./deploy.sh production up
./deploy.sh production status
./deploy.sh production logs
./deploy.sh production restart
./deploy.sh production stop
```

### Windows

```powershell
.\deploy.ps1
```

Também é possível informar ambiente e ação:

```powershell
.\deploy.ps1 production up
.\deploy.ps1 production status
.\deploy.ps1 production logs
.\deploy.ps1 production restart
.\deploy.ps1 production stop
```

Os assistentes verificam a disponibilidade do Docker, do Compose e do daemon antes de iniciar os serviços. Em Windows, o Docker deve estar configurado para Linux containers.

## Ambientes

### Produção

O ambiente `production` usa o arquivo `.env` e a rota de modelo configurada pelo operador.

```bash
./deploy.sh production up
```

```powershell
.\deploy.ps1 production up
```

### Demonstração

O ambiente `demo` usa um projeto Compose separado, um modelo local determinístico e uma avaliação pré-preenchida. Ele é adequado para demonstrar a interface e os fluxos sem utilizar um provedor de produção.

```bash
./deploy.sh demo up
```

```powershell
.\deploy.ps1 demo up
```

## Endereços padrão

Após a saúde dos serviços ser confirmada, os scripts exibem os endereços calculados a partir das variáveis de bind. Os padrões são:

- Artex em <https://127.0.0.1:8787>
- LiteLLM Admin UI em <https://127.0.0.1:4000/ui/>
- SearXNG em <https://127.0.0.1:8080>

Mantenha os binds em `127.0.0.1` quando o acesso for local. Ao utilizar `0.0.0.0`, configure firewall, TLS, rede e controle de acesso adequados antes de expor os serviços.

## Operação e administração

Os assistentes aceitam operações de início, parada, reinicialização, status, logs e exclusão do projeto Compose. A exclusão exige confirmação explícita.

```bash
ARTEX_CONFIRM_DELETE=yes ./deploy.sh demo delete
```

```powershell
$env:ARTEX_CONFIRM_DELETE = "yes"
.\deploy.ps1 demo delete
```

O comando de exclusão remove os recursos do projeto Compose selecionado. Verifique o ambiente informado antes de executá-lo.

## Limites operacionais

Os parâmetros abaixo, definidos no `.env`, controlam a utilização de recursos:

- `ARTEX_TOOL_RUNNER_MAX_CONCURRENCY` limita quantas ferramentas Kali executam simultaneamente
- `ARTEX_TOOL_RUNNER_MAX_JOBS` limita jobs ativos, enfileirados e retidos
- `ARTEX_TOOL_RUNNER_MAX_OUTPUT_BYTES` limita a saída preservada de cada job
- `ARTEX_TOOL_RUNNER_MEMORY_LIMIT` e `ARTEX_TOOL_RUNNER_WORKSPACE_SIZE` controlam memória e espaço temporário do runner
- `ARTEX_BROWSER_RUNNER_MAX_SESSIONS` limita sessões Chromium simultâneas
- `ARTEX_BROWSER_RUNNER_IDLE_SECONDS` encerra sessões ociosas automaticamente
- `ARTEX_BROWSER_RUNNER_RESPONSE_CACHE_BYTES` limita a retenção de corpos HTTP por sessão
- `ARTEX_LLM_MAX_BUDGET`, `ARTEX_LLM_BUDGET_DURATION`, `ARTEX_LLM_RPM_LIMIT` e `ARTEX_LLM_TPM_LIMIT` controlam orçamento e taxa de uso do modelo

## Privacidade de modelos

O LLM Shield pode pseudonimizar valores antes de encaminhá-los ao provedor. Em produção, mantenha `LLM_PSEUDONYMIZATION_ENABLED=true`. Quando ativo, o Artex usa respostas completas em vez de streaming para que argumentos de ferramentas sejam reidratados antes da execução.

`LLM_SHIELD_ENABLE_ENTROPY` habilita a identificação heurística de valores de alta entropia. Ela pode produzir falsos positivos em hashes e artefatos de pentest. O modelo de configuração mantém essa opção desabilitada por padrão.

## Testes e validação

O runner oficial de QA cria um projeto Compose efêmero, um PostgreSQL exclusivo, um modelo mock e serviços isolados de browser e tool runner. Ao final, ele remove os recursos temporários.

```bash
./qa/run.sh
```

O runner valida o build da interface, testes do backend Go, runtime Python, ferramentas de banco, fluxos de interface, execução de ferramentas, navegação isolada, SearXNG, gateway de LLM e verificações de auditoria e privacidade.

Para executar somente o build e os testes da interface no Dockerfile:

```bash
docker build --target web-test -t artex-web-test .
```

O alvo `go-test` requer o PostgreSQL de QA configurado em `qa/compose.yaml`. Para a suíte completa, prefira `./qa/run.sh`.

## Estrutura do repositório

| Caminho | Conteúdo |
|---|---|
| `cmd/` | Pontos de entrada do servidor Artex e do tool runner. |
| `server/` | API HTTP, orquestração, tarefas, evidências, arquivos e integração da interface. |
| `db/` | Persistência e schema PostgreSQL. |
| `agent/` | Lógica de agentes e execução de fluxos de avaliação. |
| `traffic/` e `evidence/` | Captura, armazenamento e exportação de tráfego HTTP. |
| `notify/` | Canais e entregas de notificações. |
| `report/` | Geração de relatórios e exportação de achados. |
| `web/` | Interface Next.js. |
| `deploy/` | Artefatos de implantação, LiteLLM, TLS, dados de demonstração e tool runner. |
| `qa/` | Composição e scripts de validação automatizada. |
| `skills/` | Skills fornecidas aos agentes. |

## Solução de problemas

### Docker não está disponível

Confirme que `docker info` e `docker compose version` funcionam no mesmo terminal usado pelo assistente de implantação. No Windows, reinicie o terminal depois de instalar o Docker CLI ou o Docker Desktop.

### O daemon Docker não responde

Inicie o Docker Desktop ou o serviço Docker do host. O comando abaixo precisa exibir dados do servidor:

```bash
docker info
```

### O deploy não aceita a configuração de modelo

Verifique se uma rota está completamente configurada. Para DeepSeek, modelo e chave são obrigatórios juntos. Para modelo local, identificador e URL base são obrigatórios juntos. Pelo menos uma rota precisa estar ativa.

### Uma porta já está em uso

Altere `ARTEX_HTTPS_BIND`, `LITELLM_HTTPS_BIND` ou `SEARXNG_HTTPS_BIND` no `.env` e inicie novamente o ambiente.

### Drivers JDBC proprietários

Coloque os arquivos licenciados no diretório configurado por `ARTEX_TOOL_RUNNER_DRIVERS_DIR`. Eles não devem ser incluídos no repositório nem na imagem pública.

## Licença

Consulte o arquivo [LICENSE](LICENSE).

