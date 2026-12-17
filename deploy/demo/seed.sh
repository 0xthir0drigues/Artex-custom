#!/bin/sh
set -eu
: "${ARTEX_PG_DSN:?ARTEX_PG_DSN is required}"
psql "$ARTEX_PG_DSN" -v ON_ERROR_STOP=1 -f /seed/schema.sql
psql "$ARTEX_PG_DSN" -v ON_ERROR_STOP=1 -f /seed/demo-seed.sql
