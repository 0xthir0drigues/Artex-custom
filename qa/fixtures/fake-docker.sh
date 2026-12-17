#!/usr/bin/env bash
set -eu

if [ -n "${FAKE_DOCKER_LOG:-}" ]; then
  printf '%s\n' "$*" >> "$FAKE_DOCKER_LOG"
fi

if [[ "${1:-}" == "compose" && "${2:-}" == "version" ]]; then
  [[ "${FAKE_DOCKER_MODE:-ok}" != "no-compose" ]]
  exit
fi

if [[ "${1:-}" == "info" ]]; then
  [[ "${FAKE_DOCKER_MODE:-ok}" != "no-daemon" ]]
  exit
fi

exit 0
