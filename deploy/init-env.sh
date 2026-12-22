#!/usr/bin/env bash
# 生成 deploy/.env：复制 .env.example，并用 openssl rand 替换所有需要用户设置的占位值。
# 只在本机生成密钥；不联网、不启动容器、不会打印生成的密码或 token。
set -Eeuo pipefail
umask 077

SCRIPT_DIR="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd -P)"
TEMPLATE="$SCRIPT_DIR/.env.example"
ENV_FILE="$SCRIPT_DIR/.env"
FORCE=0

usage() {
  cat <<'USAGE'
用法：
  ./init-env.sh          在脚本所在目录生成 .env；若 .env 已存在则拒绝覆盖
  ./init-env.sh --force  备份已有 .env 后重新生成
  ./init-env.sh --help   显示本帮助

脚本会：
  1. 把 deploy/.env.example 复制为 deploy/.env（权限 600）；
  2. 调用 openssl rand 生成随机值；
  3. 替换 POSTGRES_PASSWORD、APPLOG_ADMIN_PASSWORD、APPLOG_INGEST_TOKEN、
     APPLOG_JWT_SECRET、APPLOG_MCP_TOKEN 的 change-me-* 占位值；
  4. 检查是否还有带 change-me 的值，然后提示下一步启动命令。

输出位置始终是脚本所在目录（通常为 deploy/.env），与调用时所在目录无关。
USAGE
}

while [[ $# -gt 0 ]]; do
  case "$1" in
    -h|--help)
      usage
      exit 0
      ;;
    -f|--force)
      FORCE=1
      ;;
    *)
      echo "错误：未知参数 $1" >&2
      usage >&2
      exit 2
      ;;
  esac
  shift
done

if ! command -v openssl >/dev/null 2>&1; then
  echo "错误：未找到 openssl，无法生成随机密钥。请先安装 openssl（例如 apt-get install openssl）。" >&2
  exit 1
fi

if [[ ! -f "$TEMPLATE" ]]; then
  echo "错误：找不到模板文件 $TEMPLATE" >&2
  exit 1
fi

if [[ -e "$ENV_FILE" ]]; then
  if [[ "$FORCE" -ne 1 ]]; then
    echo "错误：$ENV_FILE 已存在，不会覆盖已有密码和 token。" >&2
    echo "如需重新生成，请先备份并删除该文件，或执行：$0 --force" >&2
    exit 1
  fi
  backup="${ENV_FILE}.bak.$(date +%Y%m%d-%H%M%S).$$"
  cp -p "$ENV_FILE" "$backup"
  echo "已备份现有 .env：$backup"
fi

cp "$TEMPLATE" "$ENV_FILE"
chmod 600 "$ENV_FILE"

generate_secret() {
  local bytes="$1" value
  if ! value="$(openssl rand -hex "$bytes")"; then
    echo "错误：openssl rand 生成随机值失败。" >&2
    exit 1
  fi
  printf '%s' "$value"
}

replace_placeholder() {
  local key="$1" placeholder="$2" value="$3" tmp
  tmp="$(mktemp "${ENV_FILE}.tmp.XXXXXX")"
  if ! awk -v key="$key" -v placeholder="$placeholder" -v value="$value" '
    BEGIN {
      target = key "=" placeholder
      replacement = key "=" value
      found = 0
    }
    {
      if ($0 == target) {
        print replacement
        found = 1
      } else {
        print
      }
    }
    END {
      if (!found) exit 2
    }
  ' "$ENV_FILE" >"$tmp"; then
    rm -f "$tmp"
    echo "错误：模板中找不到 ${key}=${placeholder}，.env.example 可能已被修改。" >&2
    exit 1
  fi
  mv "$tmp" "$ENV_FILE"
}

# 随机值均使用十六进制，避免密码/token 中的特殊字符在 URL、shell 或 .env 中需要转义。
replace_placeholder "POSTGRES_PASSWORD" "change-me-db" "$(generate_secret 24)"
replace_placeholder "APPLOG_INGEST_TOKEN" "change-me-ingest" "$(generate_secret 32)"
replace_placeholder "APPLOG_ADMIN_PASSWORD" "change-me-admin" "$(generate_secret 16)"
replace_placeholder "APPLOG_JWT_SECRET" "change-me-jwt-secret" "$(generate_secret 32)"
replace_placeholder "APPLOG_MCP_TOKEN" "change-me-mcp-token" "$(generate_secret 32)"

leftover="$(grep -nE '^[A-Za-z_][A-Za-z0-9_]*=change-me' "$ENV_FILE" || true)"
if [[ -n "$leftover" ]]; then
  echo "错误：以下占位值仍未替换，请检查模板或手动修改：" >&2
  printf '%s\n' "$leftover" >&2
  exit 1
fi

cat <<INFO
已生成：$ENV_FILE（权限 600）

已用 openssl rand 随机生成并写入：
  POSTGRES_PASSWORD
  APPLOG_ADMIN_PASSWORD
  APPLOG_INGEST_TOKEN
  APPLOG_JWT_SECRET
  APPLOG_MCP_TOKEN

管理员账号与密码、入库 token、MCP token 都在 .env 中；请在私有终端查看，例如：
  grep '^APPLOG_ADMIN_' "$ENV_FILE"
  grep '^APPLOG_INGEST_TOKEN=' "$ENV_FILE"
  grep '^APPLOG_MCP_TOKEN=' "$ENV_FILE"

下一步：
  cd "$SCRIPT_DIR"
  docker compose up -d --build --wait
  docker compose ps

详细说明见：$SCRIPT_DIR/README.md
INFO
