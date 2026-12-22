# syntax=docker/dockerfile:1
FROM node:22-alpine AS web
RUN corepack enable
WORKDIR /web
COPY web/package.json web/pnpm-lock.yaml web/pnpm-workspace.yaml ./
RUN pnpm install --frozen-lockfile
COPY web/ ./
RUN pnpm build

FROM golang:1.26-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/applog ./cmd/applog \
    && CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/applog-mcp ./cmd/applog-mcp

FROM alpine:3.21
RUN apk add --no-cache ca-certificates tzdata \
    && adduser -D -u 10001 applog
COPY --from=build /out/applog /usr/local/bin/applog
COPY --from=build /out/applog-mcp /usr/local/bin/applog-mcp
COPY --from=web /web/dist /app/web/dist
WORKDIR /app
# 后台导出默认写到 data/exports；镜像内先创建并交给非 root 用户，
# 否则容器里 /app 不可写，任务会以“创建导出目录失败”结束。
RUN mkdir -p /app/data/exports && chown -R applog:applog /app/data
USER applog
EXPOSE 8080
ENTRYPOINT ["applog"]
CMD ["-web-dir", "/app/web/dist", "-listen", ":8080"]
