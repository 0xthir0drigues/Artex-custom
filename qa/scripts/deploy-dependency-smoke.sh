#!/usr/bin/env bash
set -Eeuo pipefail

repo_dir="${1:-/repo}"
work_dir="$(mktemp -d)"
trap 'rm -rf "$work_dir"' EXIT

cp "$repo_dir/deploy.sh" "$work_dir/deploy.sh"
cp "$repo_dir/.env.example" "$work_dir/.env.example"
chmod 0755 "$work_dir/deploy.sh"
mkdir -p "$work_dir/no-docker" "$work_dir/fake-bin"
ln -s "$(command -v dirname)" "$work_dir/no-docker/dirname"

expect_failure() {
  local expected_status="$1" expected_text="$2"
  shift 2
  local output status
  set +e
  output="$("$@" 2>&1)"
  status=$?
  set -e
  if [[ "$status" -ne "$expected_status" ]]; then
    printf 'expected status %s, got %s\n%s\n' "$expected_status" "$status" "$output" >&2
    exit 1
  fi
  if [[ "$output" != *"$expected_text"* ]]; then
    printf 'expected output containing %q\n%s\n' "$expected_text" "$output" >&2
    exit 1
  fi
}

expect_failure 127 "Docker was not found" \
  env PATH="$work_dir/no-docker" /usr/local/bin/bash "$work_dir/deploy.sh" production status

cp "$repo_dir/qa/fixtures/fake-docker.sh" "$work_dir/fake-bin/docker"
chmod 0755 "$work_dir/fake-bin/docker"

test_path="$work_dir/fake-bin:$PATH"
expect_failure 127 "Docker Compose v2 is unavailable" \
  env FAKE_DOCKER_MODE=no-compose PATH="$test_path" bash "$work_dir/deploy.sh" production status
expect_failure 1 "daemon is unavailable" \
  env FAKE_DOCKER_MODE=no-daemon PATH="$test_path" bash "$work_dir/deploy.sh" production status

output="$(env FAKE_DOCKER_MODE=ok PATH="$test_path" bash "$work_dir/deploy.sh" demo status 2>&1)"
if [[ "$output" != *"Service status · artex-demo"* ]]; then
  printf 'successful dependency check did not reach the selected action\n%s\n' "$output" >&2
  exit 1
fi

printf 'deploy dependency checks passed\n'
