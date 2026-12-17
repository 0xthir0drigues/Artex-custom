#!/bin/sh
set -eu

repo_dir=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
cd "$repo_dir"

project="${ARTEX_TEST_PROJECT:-artex-validation-$$}"
export COMPOSE_PROJECT_NAME="$project"
export POSTGRES_PASSWORD="${POSTGRES_PASSWORD:-ArtexComposeTestOnly2026}"
export ARTEX_TEST_DB_PASSWORD="${ARTEX_TEST_DB_PASSWORD:-ArtexGoTestOnly2026}"
export ARTEX_SMOKE_PASSWORD="${ARTEX_SMOKE_PASSWORD:-Container-Smoke-2026!}"
export ARTEX_IMAGE="${ARTEX_IMAGE:-$project:runtime}"
export ARTEX_VERSION="${ARTEX_VERSION:-container-validation}"
export LITELLM_POSTGRES_PASSWORD="${LITELLM_POSTGRES_PASSWORD:-LiteLLMDbTestOnly2026}"
export LITELLM_MASTER_KEY="${LITELLM_MASTER_KEY:-sk-litellm-master-container-test-only}"
export LITELLM_SALT_KEY="${LITELLM_SALT_KEY:-sk-litellm-salt-container-test-only}"
export LLM_SHIELD_API_KEY="${LLM_SHIELD_API_KEY:-sk-shield-container-test-only}"
# Ephemeral QA-only 256-bit key. The QA project and its volumes are deleted by
# the EXIT trap; production always uses the independently generated .env value.
export LLM_SHIELD_ENCRYPTION_KEY="${LLM_SHIELD_ENCRYPTION_KEY:-8f71d3c9b0a24e56c8d1f4739ab6e025fbc8927136d5e40a97c1b82e6f34ad59}"
export LITELLM_LOCAL_MODEL="${LITELLM_LOCAL_MODEL:-openai/artex-mock}"
export LITELLM_LOCAL_API_KEY="${LITELLM_LOCAL_API_KEY:-container-local-only}"
export LITELLM_LOCAL_API_BASE="${LITELLM_LOCAL_API_BASE:-http://llm-mock:8080/v1}"
export SEARXNG_SECRET="${SEARXNG_SECRET:-sk-searxng-container-test-only}"

dc() {
  docker compose -f compose.yaml -f qa/compose.yaml --profile test "$@"
}

cleanup() {
  dc down --volumes --remove-orphans >/dev/null 2>&1 || true
}
trap cleanup EXIT HUP INT TERM

dc build artex llm-gateway tool-runner browser-runner browser-fixture web-test go-test python-runtime-test database-tooling-test smoke llm-mock gateway-key-init gateway-audit gateway-privacy frontend-e2e tool-runner-e2e browser-runner-e2e browser-agent-e2e searxng-agent-e2e
dc run --rm go-test
dc run --rm --no-deps python-runtime-test
dc run --rm --no-deps database-tooling-test
dc up -d --no-build --wait artex llm-mock llm-gateway browser-fixture
dc run --rm --no-deps browser-runner-e2e
dc run --rm --no-deps frontend-e2e
dc run --rm --no-deps -e ARTEX_BASE_URL=http://artex:8787 tool-runner-e2e
dc run --rm --no-deps -e ARTEX_BASE_URL=http://artex:8787 browser-agent-e2e
dc run --rm --no-deps -e ARTEX_BASE_URL=http://artex:8787 searxng-agent-e2e
dc run --rm --no-deps smoke
dc run --rm --no-deps gateway-audit
dc run --rm --no-deps gateway-privacy

printf '%s\n' "Container validation passed for project $project"
