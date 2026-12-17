#!/bin/sh
set -eu

source_config=/app/config.yaml
effective_config=/tmp/litellm-effective-config.yaml
rendered_config=/tmp/litellm-rendered-config.yaml

case "${LLM_PSEUDONYMIZATION_ENABLED:-true}" in
  true)
    cp "$source_config" "$effective_config"
    printf '%s\n' 'Artex LLM pseudonymization: ENABLED (fail-closed)'
    ;;
  false)
    # Remove exactly the top-level guardrails section. The next top-level key
    # terminates the block, so unrelated LiteLLM settings remain unchanged.
    awk '
      /^guardrails:[[:space:]]*$/ { dropping = 1; next }
      dropping && /^[^[:space:]#]/ { dropping = 0 }
      !dropping { print }
    ' "$source_config" > "$effective_config"
    if grep -q '^guardrails:' "$effective_config"; then
      printf '%s\n' 'Failed to disable pseudonymization safely.' >&2
      exit 65
    fi
    printf '%s\n' 'WARNING: Artex LLM pseudonymization is DISABLED; raw data may reach the provider.' >&2
    ;;
  *)
    printf '%s\n' 'LLM_PSEUDONYMIZATION_ENABLED must be exactly true or false.' >&2
    exit 64
    ;;
esac

remove_deployment() {
  begin="$1"
  end="$2"
  input="$3"
  output="$4"
  awk -v begin="$begin" -v end="$end" '
    index($0, begin) { dropping = 1; next }
    index($0, end) { dropping = 0; next }
    !dropping { print }
  ' "$input" > "$output"
}

require_pair() {
  first_name="$1"
  first_value="$2"
  second_name="$3"
  second_value="$4"
  if { [ -n "$first_value" ] && [ -z "$second_value" ]; } || { [ -z "$first_value" ] && [ -n "$second_value" ]; }; then
    printf '%s\n' "$first_name and $second_name must either both be set or both be empty." >&2
    exit 69
  fi
}

deepseek_model="${LITELLM_DEEPSEEK_MODEL:-}"
deepseek_key="${LITELLM_DEEPSEEK_API_KEY:-}"
local_model="${LITELLM_LOCAL_MODEL:-}"
local_base="${LITELLM_LOCAL_API_BASE:-}"
chatgpt_model="${LITELLM_CHATGPT_MODEL:-}"

require_pair LITELLM_DEEPSEEK_MODEL "$deepseek_model" LITELLM_DEEPSEEK_API_KEY "$deepseek_key"
require_pair LITELLM_LOCAL_MODEL "$local_model" LITELLM_LOCAL_API_BASE "$local_base"

route_count=0
stage_one=/tmp/litellm-stage-one.yaml
stage_two=/tmp/litellm-stage-two.yaml

if [ -n "$deepseek_model" ]; then
  cp "$effective_config" "$stage_one"
  route_count=$((route_count + 1))
  printf '%s\n' 'Artex LiteLLM route: artex-deepseek ENABLED'
else
  remove_deployment ARTEX_DEEPSEEK_DEPLOYMENT_BEGIN ARTEX_DEEPSEEK_DEPLOYMENT_END "$effective_config" "$stage_one"
  printf '%s\n' 'Artex LiteLLM route: artex-deepseek DISABLED'
fi

if [ -n "$local_model" ]; then
  export LITELLM_LOCAL_API_KEY="${LITELLM_LOCAL_API_KEY:-local-no-key}"
  cp "$stage_one" "$stage_two"
  route_count=$((route_count + 1))
  printf '%s\n' 'Artex LiteLLM route: artex-local ENABLED'
else
  if [ -n "${LITELLM_LOCAL_API_KEY:-}" ]; then
    printf '%s\n' 'LITELLM_LOCAL_API_KEY is set but LITELLM_LOCAL_MODEL is empty.' >&2
    exit 70
  fi
  remove_deployment ARTEX_LOCAL_DEPLOYMENT_BEGIN ARTEX_LOCAL_DEPLOYMENT_END "$stage_one" "$stage_two"
  printf '%s\n' 'Artex LiteLLM route: artex-local DISABLED'
fi

if [ -n "$chatgpt_model" ]; then
    auth_file="${CHATGPT_TOKEN_DIR:-/tokens/chatgpt}/${CHATGPT_AUTH_FILE:-auth.json}"
    if [ ! -s "$auth_file" ] || [ ! -r "$auth_file" ] || [ ! -w "$auth_file" ]; then
      printf '%s\n' 'LITELLM_CHATGPT_MODEL is set but auth.json is missing or not writable. Run the installation wizard.' >&2
      exit 66
    fi
    cp "$stage_two" "$rendered_config"
    route_count=$((route_count + 1))
    printf '%s\n' 'Artex ChatGPT/Codex subscription route: ENABLED'
else
    remove_deployment ARTEX_CHATGPT_DEPLOYMENT_BEGIN ARTEX_CHATGPT_DEPLOYMENT_END "$stage_two" "$rendered_config"
    if grep -q 'model_name: artex-codex' "$rendered_config"; then
      printf '%s\n' 'Failed to disable the ChatGPT/Codex deployment safely.' >&2
      exit 67
    fi
    printf '%s\n' 'Artex ChatGPT/Codex subscription route: DISABLED'
fi

if [ "$route_count" -eq 0 ]; then
  printf '%s\n' 'No LiteLLM routes are configured. Configure DeepSeek, ChatGPT/Codex, or a local model.' >&2
  exit 68
fi

exec litellm --config "$rendered_config" --port 4000
