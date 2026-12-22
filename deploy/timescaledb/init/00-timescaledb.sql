-- 仅在新数据卷第一次初始化时执行。
-- 已有数据卷不会执行 /docker-entrypoint-initdb.d 下的脚本。
\set ON_ERROR_STOP on

CREATE EXTENSION IF NOT EXISTS timescaledb CASCADE;
