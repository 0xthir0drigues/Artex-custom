#!/usr/bin/env bash
set -Eeuo pipefail

root_dir="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)"
cd "$root_dir"

# Keep redirected/automation output plain, and honor the standard NO_COLOR
# convention. ANSI sequences are used only for an interactive terminal.
reset="" bold="" dim="" cyan="" green="" yellow="" red=""
if [[ -t 1 && -z "${NO_COLOR:-}" && "${TERM:-}" != "dumb" ]]; then
  reset=$'\033[0m'; bold=$'\033[1m'; dim=$'\033[2m'
  cyan=$'\033[36m'; green=$'\033[32m'; yellow=$'\033[33m'; red=$'\033[31m'
fi

banner() {
  [[ -t 1 ]] || return 0
  printf '\n%b┌──────────────────────────────────────────────┐%b\n' "$cyan" "$reset"
  printf '%b│%b  %bARTEX%b · Secure deployment wizard            %b│%b\n' "$cyan" "$reset" "$bold" "$reset" "$cyan" "$reset"
  printf '%b└──────────────────────────────────────────────┘%b\n' "$cyan" "$reset"
}

section() { printf '\n%b── %s%b\n' "$bold" "$1" "$reset"; }
info()    { printf '%b•%b %s\n' "$cyan" "$reset" "$1"; }
success() { printf '%b✓%b %s\n' "$green" "$reset" "$1"; }
warn()    { printf '%b!%b %s\n' "$yellow" "$reset" "$1"; }
fail()    { printf '%b✗%b %s\n' "$red" "$reset" "$1" >&2; }

is_wsl() {
  grep -qiE "microsoft|wsl" /proc/version 2>/dev/null
}

check_container_runtime() {
  if ! command -v docker >/dev/null 2>&1; then
    fail "Docker was not found. Install Docker Engine or Docker Desktop with the Compose v2 plugin, then try again."
    exit 127
  fi

  if ! docker compose version >/dev/null 2>&1; then
    fail "Docker Compose v2 is unavailable. Install the Compose plugin so 'docker compose version' succeeds."
    exit 127
  fi

  if ! docker info >/dev/null 2>&1; then
    fail "Docker is installed, but its daemon is unavailable or this user lacks permission. Start Docker and verify that 'docker info' succeeds."
    exit 1
  fi
}

random_secret() { od -An -N24 -tx1 /dev/urandom | tr -d ' \n'; }

ensure_env_secret() {
  local file="$1" key="$2" value
  value="$(env_value "$file" "$key")"
  if [[ -z "$value" || "$value" == "sk-" ]]; then
    umask 077
    set_env_value "$file" "$key" "sk-$(random_secret)"
    success "Generated $key in $file."
  fi
}

set_env_value() {
  local file="$1" key="$2" value="$3" temporary
  temporary="${file}.tmp.$$"
  awk -v key="$key" -v value="$value" '
    BEGIN { found = 0 }
    { sub(/\r$/, "") }
    index($0, key "=") == 1 {
      if (!found) print key "=" value
      found = 1
      next
    }
    { print }
    END { if (!found) print key "=" value }
  ' "$file" > "$temporary"
  chmod 0600 "$temporary"
  mv "$temporary" "$file"
}

env_value() {
  # Strip CR so a CRLF .env edited on Windows/WSL2 does not fail emptiness checks
  # or compare unequal to the same logical value.
  sed -n "s/^${2}=//p" "$1" | tail -n 1 | tr -d '\r'
}

normalize_env_newlines() {
  local file="$1" temporary
  [[ -f "$file" ]] || return 0
  if ! grep -q $'\r' "$file"; then
    return 0
  fi
  temporary="${file}.tmp.$$"
  tr -d '\r' < "$file" > "$temporary"
  chmod 0600 "$temporary"
  mv "$temporary" "$file"
}

resolve_project_name() {
  local explicit="$1" fallback="$2" file="$3" from_file=""
  if [[ -n "$explicit" ]]; then
    printf '%s' "$explicit"
    return
  fi
  if [[ -n "${COMPOSE_PROJECT_NAME:-}" ]]; then
    printf '%s' "${COMPOSE_PROJECT_NAME//$'\r'/}"
    return
  fi
  if [[ -f "$file" ]]; then
    from_file="$(env_value "$file" COMPOSE_PROJECT_NAME)"
  fi
  if [[ -n "$from_file" ]]; then
    printf '%s' "$from_file"
    return
  fi
  printf '%s' "$fallback"
}

effective_setting() {
  local key="$1" fallback="$2" value=""
  if [[ -n "${!key:-}" ]]; then
    printf '%s' "${!key}"
    return
  fi
  value="$(env_value "$settings_file" "$key")"
  if [[ -z "$value" && "$mode" == "demo" ]]; then
    value="$(env_value .env.example "$key")"
  fi
  printf '%s' "${value:-$fallback}"
}

validate_provider_settings() {
  local file="$1" deepseek_model deepseek_key local_model local_base chatgpt_model
  deepseek_model="$(env_value "$file" LITELLM_DEEPSEEK_MODEL)"
  deepseek_key="$(env_value "$file" LITELLM_DEEPSEEK_API_KEY)"
  local_model="$(env_value "$file" LITELLM_LOCAL_MODEL)"
  local_base="$(env_value "$file" LITELLM_LOCAL_API_BASE)"
  chatgpt_model="$(env_value "$file" LITELLM_CHATGPT_MODEL)"

  if [[ -n "$deepseek_model" && -z "$deepseek_key" ]] || [[ -z "$deepseek_model" && -n "$deepseek_key" ]]; then
    fail "LITELLM_DEEPSEEK_MODEL and LITELLM_DEEPSEEK_API_KEY must both be set or both be empty."
    exit 1
  fi
  if [[ -n "$local_model" && -z "$local_base" ]] || [[ -z "$local_model" && -n "$local_base" ]]; then
    fail "LITELLM_LOCAL_MODEL and LITELLM_LOCAL_API_BASE must both be set or both be empty."
    exit 1
  fi
  if [[ -z "$deepseek_model" && -z "$local_model" && -z "$chatgpt_model" ]]; then
    fail "Configure at least one provider: DeepSeek, ChatGPT/Codex, or a local OpenAI-compatible model."
    exit 1
  fi
}

choose() {
  local prompt="$1"; shift
  local options=("$@") selection index
  section "$prompt"
  for index in "${!options[@]}"; do
    printf '  %b%d)%b %s\n' "$cyan" "$((index + 1))" "$reset" "$(option_label "${options[$index]}")"
  done
  while true; do
    read -r -p "$(printf '%bSelect [1-%d] › %b' "$dim" "${#options[@]}" "$reset")" selection
    if [[ "$selection" =~ ^[0-9]+$ ]] && ((selection >= 1 && selection <= ${#options[@]})); then
      REPLY_VALUE="${options[$((selection - 1))]}"
      return
    fi
    warn "Invalid choice. Enter a number from 1 to ${#options[@]}."
  done
}

option_label() {
  case "$1" in
    production) printf 'Production' ;;
    demo) printf 'Demo / presentation' ;;
    up) printf 'Start or update the environment' ;;
    down) printf 'Stop the environment' ;;
    restart) printf 'Restart the environment' ;;
    status) printf 'Show service status' ;;
    logs) printf 'Follow service logs' ;;
    delete) printf 'Delete this environment' ;;
    *) printf '%s' "$1" ;;
  esac
}

banner
check_container_runtime

mode="${1:-}"
action="${2:-}"
if [[ "$mode" != "production" && "$mode" != "demo" ]]; then
  choose "Environment" "production" "demo"
  mode="$REPLY_VALUE"
fi
if [[ ! "$action" =~ ^(up|down|restart|status|logs|delete)$ ]]; then
  choose "Action" "up" "down" "restart" "status" "logs" "delete"
  action="$REPLY_VALUE"
fi

files=(-f compose.yaml)
env_args=()
settings_file=.env
if [[ "$mode" == "demo" ]]; then
  files+=(-f deploy/compose/demo.yaml)
  if [[ ! -f .env.demo ]]; then
    umask 077
    {
      printf 'POSTGRES_PASSWORD=%s\n' "$(random_secret)"
      printf 'LITELLM_POSTGRES_PASSWORD=%s\n' "$(random_secret)"
      printf 'LITELLM_MASTER_KEY=sk-%s\n' "$(random_secret)"
      printf 'LITELLM_SALT_KEY=sk-%s\n' "$(random_secret)"
      printf 'LLM_SHIELD_API_KEY=sk-%s\n' "$(random_secret)"
      printf 'LLM_SHIELD_ENCRYPTION_KEY=sk-%s\n' "$(random_secret)"
      printf 'SEARXNG_SECRET=sk-%s\n' "$(random_secret)"
      # Em WSL2 o loopback 127.0.0.1 fica isolado dentro do WSL e não é
      # acessível do Windows host. Usar 0.0.0.0 permite acesso via localhost
      # do Windows com mirrored networking ou via IP da instância WSL.
      if is_wsl; then
        printf 'ARTEX_HTTPS_BIND=0.0.0.0:8787\n'
        printf 'LITELLM_HTTPS_BIND=0.0.0.0:4000\n'
        printf 'SEARXNG_HTTPS_BIND=0.0.0.0:8080\n'
      fi
    } > .env.demo
    success "Created isolated demo credentials in .env.demo."
    if is_wsl; then
      info "WSL2 detected: bind addresses set to 0.0.0.0 so services are reachable from Windows."
    fi
  fi
  normalize_env_newlines .env.demo
  ensure_env_secret .env.demo LLM_SHIELD_API_KEY
  ensure_env_secret .env.demo LLM_SHIELD_ENCRYPTION_KEY
  ensure_env_secret .env.demo SEARXNG_SECRET
  settings_file=.env.demo
  env_args=(--env-file .env.example --env-file .env.demo)
else
  if [[ ! -f .env ]]; then
    fail "Production requires .env. Copy .env.example to .env and configure the secrets and at least one LiteLLM route."
    exit 1
  fi
  normalize_env_newlines .env
  ensure_env_secret .env LLM_SHIELD_API_KEY
  ensure_env_secret .env LLM_SHIELD_ENCRYPTION_KEY
  ensure_env_secret .env SEARXNG_SECRET
  env_args=(--env-file .env)
  for key in POSTGRES_PASSWORD LITELLM_POSTGRES_PASSWORD LITELLM_MASTER_KEY LITELLM_SALT_KEY LLM_SHIELD_API_KEY LLM_SHIELD_ENCRYPTION_KEY SEARXNG_SECRET; do
    value="$(env_value .env "$key")"
    if [[ -z "$value" || "$value" == "sk-" ]]; then
      fail "Production setting $key is missing in .env."
      exit 1
    fi
  done
fi

if [[ "$mode" == "demo" ]]; then
  project="$(resolve_project_name "${ARTEX_DEMO_PROJECT_NAME:-}" "artex-demo" "$settings_file")"
else
  project="$(resolve_project_name "${ARTEX_PROJECT_NAME:-}" "artex" "$settings_file")"
fi
compose=(docker compose "${env_args[@]}" --project-name "$project" "${files[@]}")

prepare_chatgpt_auth_volume() {
  "${compose[@]}" --profile chatgpt-auth run --rm chatgpt-auth-permissions >/dev/null
}

chatgpt_auth_is_valid() {
  "${compose[@]}" --profile chatgpt-auth run --rm --no-deps \
    chatgpt-auth /app/validate_chatgpt_auth.py \
    >/dev/null 2>&1
}

configure_chatgpt_subscription() {
  local answer current
  current="$(env_value "$settings_file" LITELLM_CHATGPT_MODEL)"
  if [[ -t 0 ]]; then
    section "Optional AI provider"
    printf '  Add a ChatGPT/Codex subscription alongside the provider in %b%s%b?\n' "$bold" "$settings_file" "$reset"
    printf '  %bThe OAuth token stays in a dedicated Docker volume.%b\n\n' "$dim" "$reset"
    read -r -p "$(printf '%bEnable ChatGPT/Codex? [y/N] › %b' "$cyan" "$reset")" answer
    if [[ "$answer" =~ ^[Yy]$ ]]; then
      if [[ -z "$current" ]]; then
        current="chatgpt/gpt-5.6-sol"
      fi
      info "Building the pinned LiteLLM image used by the authentication flow…"
      "${compose[@]}" build llm-gateway >/dev/null
      info "Preparing the protected authentication volume…"
      prepare_chatgpt_auth_volume
      if chatgpt_auth_is_valid; then
        success "Reusing the existing ChatGPT/Codex authentication."
      else
        info "Open the URL below, sign in to ChatGPT, and enter the device code."
        printf '\n'
        "${compose[@]}" --profile chatgpt-auth run --rm chatgpt-auth
        # The authentication container validates the persisted file before it
        # exits successfully, so a second disposable container is unnecessary.
        success "ChatGPT/Codex authentication verified."
      fi
      set_env_value "$settings_file" LITELLM_CHATGPT_MODEL "$current"
      success "Enabled the additional LiteLLM route: artex-codex."
    else
      set_env_value "$settings_file" LITELLM_CHATGPT_MODEL ""
      info "ChatGPT/Codex disabled; any existing authentication volume was preserved."
    fi
  elif [[ -n "$current" ]]; then
    "${compose[@]}" build llm-gateway >/dev/null
    prepare_chatgpt_auth_volume
    if ! chatgpt_auth_is_valid; then
      fail "LITELLM_CHATGPT_MODEL is configured but no valid authentication exists. Run ./deploy.sh $mode up interactively."
      exit 1
    fi
  fi
}

if [[ "$action" == "up" ]]; then
  configure_chatgpt_subscription
  if [[ "$mode" == "production" ]]; then
    validate_provider_settings .env
  fi
elif [[ "$action" == "restart" && "$mode" == "production" ]]; then
  validate_provider_settings .env
fi

case "$action" in
  up)
    section "Deploying $project"
    info "Building images and waiting for healthy services…"
    "${compose[@]}" up -d --build --wait
    section "Ready"
    artex_bind="$(effective_setting ARTEX_HTTPS_BIND 127.0.0.1:8787)"
    litellm_bind="$(effective_setting LITELLM_HTTPS_BIND 127.0.0.1:4000)"
    searxng_bind="$(effective_setting SEARXNG_HTTPS_BIND 127.0.0.1:8080)"
    printf '  %-12s %bhttps://%s%b\n' 'Artex' "$cyan" "$artex_bind" "$reset"
    printf '  %-12s %bhttps://%s/ui/%b\n' 'LiteLLM' "$cyan" "$litellm_bind" "$reset"
    printf '  %-12s %bhttps://%s%b\n' 'SearXNG' "$cyan" "$searxng_bind" "$reset"
    warn "The bundled TLS certificate is self-signed; trust it only on this workstation."
    ;;
  down)
    section "Stopping $project"
    "${compose[@]}" down
    success "Environment stopped. Persistent volumes were preserved."
    ;;
  restart)
    section "Restarting $project"
    "${compose[@]}" down
    "${compose[@]}" up -d --build --wait
    success "Environment restarted and healthy."
    ;;
  status)
    section "Service status · $project"
    "${compose[@]}" ps
    ;;
  logs)
    section "Live logs · $project"
    info "Press Ctrl+C to stop following logs."
    "${compose[@]}" logs -f --tail=200
    ;;
  delete)
    if [[ -t 0 ]]; then
      section "Delete $project"
      warn "This removes the project's containers, networks, and persistent volumes."
      read -r -p "$(printf '%bType y to confirm [y/N] › %b' "$red" "$reset")" answer
      [[ "$answer" =~ ^[Yy]$ ]] || { info "Canceled. No resources were changed."; exit 0; }
    elif [[ "${ARTEX_CONFIRM_DELETE:-}" != "yes" ]]; then
      fail "Non-interactive deletion requires ARTEX_CONFIRM_DELETE=yes."
      exit 1
    fi
    "${compose[@]}" down --volumes --remove-orphans
    success "Deleted only resources owned by Compose project '$project'."
    ;;
esac
