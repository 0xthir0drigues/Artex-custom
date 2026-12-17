#!/bin/sh
set -eu

repo_dir=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
cd "$repo_dir"

if [ ! -f .env ]; then
  printf '%s\n' 'qa/run-real-llm-e2e.sh requires the real provider settings in .env.' >&2
  exit 64
fi

project="${ARTEX_REAL_LLM_TEST_PROJECT:-artex-real-llm-e2e-$$}"
export COMPOSE_PROJECT_NAME="$project"
export POSTGRES_PASSWORD="${POSTGRES_PASSWORD:-ArtexRealLLME2EPostgres2026}"
export ARTEX_SMOKE_PASSWORD="${ARTEX_SMOKE_PASSWORD:-Real-LLM-E2E-2026!}"
export ARTEX_IMAGE="${ARTEX_IMAGE:-$project:runtime}"
export ARTEX_VERSION="${ARTEX_VERSION:-real-llm-e2e}"
export LITELLM_POSTGRES_PASSWORD="${LITELLM_POSTGRES_PASSWORD:-LiteLLMRealE2EDb2026}"
export LITELLM_MASTER_KEY="${LITELLM_MASTER_KEY:-sk-litellm-real-e2e-master-only}"
export LITELLM_SALT_KEY="${LITELLM_SALT_KEY:-sk-litellm-real-e2e-salt-only}"
export LLM_SHIELD_API_KEY="${LLM_SHIELD_API_KEY:-sk-shield-real-e2e-only}"
export LLM_SHIELD_ENCRYPTION_KEY="${LLM_SHIELD_ENCRYPTION_KEY:-8f71d3c9b0a24e56c8d1f4739ab6e025fbc8927136d5e40a97c1b82e6f34ad59}"
export SEARXNG_SECRET="${SEARXNG_SECRET:-sk-searxng-real-e2e-only}"

dc() {
  docker compose --env-file .env \
    -f compose.yaml \
    -f qa/compose.yaml \
    -f qa/compose.real-llm.yaml \
    --profile test "$@"
}

cleanup() {
  dc down --volumes --remove-orphans >/dev/null 2>&1 || true
}
trap cleanup EXIT HUP INT TERM

# The standard QA mock is built because qa/compose.yaml retains it as a health
# dependency, but qa/compose.real-llm.yaml removes every gateway route to it.
dc config --quiet
dc build artex tool-runner llm-mock gateway-key-init searxng-real-llm-e2e
dc up -d --no-build --wait artex llm-gateway searxng
dc run --rm --no-deps searxng-real-llm-e2e

printf '%s\n' "Real-model web_search E2E passed for isolated project $project"
