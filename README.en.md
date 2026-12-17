# Artex

Artex is an AI-assisted penetration-testing orchestration platform. It combines
task planning, agents, tool execution, traffic evidence, asset graphs, findings,
approvals and reports in a Go backend with a Next.js interface. Agents can use a
private SearXNG metasearch service for unrestricted, multi-engine web research.

Use it only against systems you own or are explicitly authorized to test.

## Architecture

![Artex deployment architecture](screenshots/artex-architecture.svg)

The editable source is available in
[Excalidraw format](screenshots/artex-architecture.excalidraw).

Active commands run in the isolated Kali tool runner. JavaScript-capable UI
work runs in a separate sandboxed Chromium service controlled through a Unix
socket; browser binaries and target content never execute inside the Artex
process. Model traffic remains routed through LiteLLM and LLM Shield, while web
research uses the private SearXNG service.

The Kali runner includes native database clients plus generic ODBC/JDBC
support. Licensed JDBC drivers, such as IBM solidDB's `SolidDriver2.0.jar`, may
be placed in `deploy/tool-runner/drivers` (or the directory configured by
`ARTEX_TOOL_RUNNER_DRIVERS_DIR`) and are mounted read-only only in that runner.

## Interface

| Dashboard | Tasks |
|:--:|:--:|
| ![Dashboard](screenshots/dashboard.png) | ![Tasks](screenshots/tasks.png) |

| Findings | Assets |
|:--:|:--:|
| ![Findings](screenshots/findings.png) | ![Assets](screenshots/assets.png) |

| Chat |
|:--:|
| ![Chat](screenshots/chat.png) |

The web interface supports English and Brazilian Portuguese from the language
selector in the header.

## Start

Docker Engine with Compose v2 is required. All supported build, test and runtime
workflows are containerized.

```bash
cp .env.example .env
# Fill every required secret and at least one LiteLLM route in .env.
./deploy.sh
```

On Windows with Docker Desktop configured for Linux containers, run the
equivalent PowerShell 5.1+ wizard:

```powershell
Copy-Item .env.example .env
# Fill every required secret and at least one LiteLLM route in .env.
.\deploy.ps1
```

The wizard manages either environment:

- **production** uses `.env` and the configured upstream model provider;
- **demo** uses an isolated Compose project, a deterministic local model and a
  realistic pre-populated assessment suitable for product demonstrations.

It supports start, stop, restart, status, logs and project-scoped deletion. The
same operations can be scripted, for example `./deploy.sh production up` or
`ARTEX_CONFIRM_DELETE=yes ./deploy.sh demo delete`. On PowerShell, use for
example `.\deploy.ps1 production up` or set `$env:ARTEX_CONFIRM_DELETE = "yes"`
before `.\deploy.ps1 demo delete`.

![Deploy](screenshots/deploy.png)

Once healthy, the wizard prints the host interfaces using the bind addresses
configured in `.env`. Their defaults are:

- Artex: <https://127.0.0.1:8787>
- LiteLLM Admin UI: <https://127.0.0.1:4000/ui/>
- SearXNG: <https://127.0.0.1:8080>
