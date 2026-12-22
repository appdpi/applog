#!/bin/sh
# 用法: APPLOG_TEST_DSN=... scripts/loadgen.sh
set -eu
DSN="${APPLOG_TEST_DSN:?需要 APPLOG_TEST_DSN}"
psql "$DSN" -v ON_ERROR_STOP=1 -f "$(dirname "$0")/loadgen.sql"
