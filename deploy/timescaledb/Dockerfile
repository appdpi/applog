# syntax=docker/dockerfile:1
# 仅用于 PostgreSQL 18 + TimescaleDB POC/新部署；不要在现有生产 pgdata 上验证。
ARG TIMESCALEDB_IMAGE=timescale/timescaledb:2.29.3-pg18
FROM ${TIMESCALEDB_IMAGE}

# 构建期确认镜像真正包含 TimescaleDB 扩展。
RUN set -eux; \
    test -f "$(pg_config --sharedir)/extension/timescaledb.control"; \
    pg_config --version

# 只在新数据卷第一次 initdb 时执行；已有数据卷不会重跑。
COPY deploy/timescaledb/init/00-timescaledb.sql /docker-entrypoint-initdb.d/00-timescaledb.sql
