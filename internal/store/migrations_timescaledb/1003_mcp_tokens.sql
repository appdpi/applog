-- 后台管理的只读 MCP token 表；1001 基线会随原生迁移重新生成，1003 保证已部署的 Timescale 库也能升级。
CREATE TABLE IF NOT EXISTS mcp_tokens (
    id          bigserial PRIMARY KEY,
    name        text NOT NULL,
    prefix      text NOT NULL,
    token_hash  text NOT NULL UNIQUE,
    enabled     boolean NOT NULL DEFAULT true,
    created_by  text NOT NULL DEFAULT '',
    created_at  timestamptz NOT NULL DEFAULT now(),
    expires_at  timestamptz,
    revoked_at  timestamptz
);
