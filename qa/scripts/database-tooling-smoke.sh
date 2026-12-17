#!/bin/sh
set -eu

for command_name in \
  jdbc-query odbcinst isql iusql tsql sqlite3 redis-cli mongo isql-fb \
  ldapsearch snmpget snmpwalk ipmitool showmount rpcinfo; do
  command -v "$command_name" >/dev/null
done

drivers=$(jdbc-query --list-drivers)
printf '%s' "$drivers" | grep -q 'org.postgresql.Driver'
printf '%s' "$drivers" | grep -q 'org.mariadb.jdbc.Driver'
printf '%s' "$drivers" | grep -q 'org.sqlite.JDBC'
printf '%s' "$drivers" | grep -q 'org.h2.Driver'

h2=$(JDBC_USER=sa JDBC_PASSWORD='Container-JDBC-Test-Secret!' \
  jdbc-query --url 'jdbc:h2:mem:artexqa;DB_CLOSE_DELAY=-1' \
  --query 'SELECT 42 AS ANSWER' --max-rows 2)
printf '%s' "$h2" | grep -q '"product":"H2"'
printf '%s' "$h2" | grep -q '"ANSWER"'
printf '%s' "$h2" | grep -q '"42"'
if printf '%s' "$h2" | grep -q 'Container-JDBC-Test-Secret'; then
  echo 'JDBC password leaked in successful output' >&2
  exit 1
fi

sqlite=$(jdbc-query --url 'jdbc:sqlite:/tmp/artex-jdbc-qa.db' \
  --query 'SELECT sqlite_version() AS VERSION' --max-rows 2)
printf '%s' "$sqlite" | grep -q '"product":"SQLite"'
printf '%s' "$sqlite" | grep -q '"VERSION"'

odbc_drivers=$(odbcinst -q -d)
printf '%s' "$odbc_drivers" | grep -q '\[SQLite3\]'
printf '%s' "$odbc_drivers" | grep -q '\[PostgreSQL Unicode\]'
printf '%s' "$odbc_drivers" | grep -q '\[MariaDB Unicode\]'
printf 'SELECT 73 AS answer;\n' \
  | iusql 'DRIVER=SQLite3;Database=/tmp/artex-odbc-qa.db' -b -v \
  | grep -q '73'

python3 -c 'import pyodbc, pymongo, redis'

solid_output=/tmp/artex-solid-qa-output
if printf '%s\n' 'Solid-Secret-2026!' \
  | jdbc-query --driver qa.FakeSolidDriver \
      --url 'jdbc:solid://127.0.0.1:1301' \
      --user 'fixture-user' --password-stdin >"$solid_output" 2>&1; then
  echo 'fake solidDB driver unexpectedly connected' >&2
  exit 1
fi
grep -q 'fixture rejected' "$solid_output"
if grep -q -E 'Solid-Secret-2026|fixture-user' "$solid_output"; then
  echo 'solidDB URL credentials leaked in error output' >&2
  exit 1
fi

printf '%s\n' 'Database tooling validation passed'
