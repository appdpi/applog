package store

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/suling/applog/internal/config"
)

func TestIntegrationMCPSettings(t *testing.T) {
	st := testStore(t)
	ctx := context.Background()
	t.Cleanup(func() {
		_ = st.DeleteMCPSettings(context.Background())
		st.pool.Close()
	})
	if _, configured, err := st.LoadMCPSettings(ctx); err != nil || configured {
		t.Fatalf("初始不应有数据库覆盖: configured=%v err=%v", configured, err)
	}
	in := config.DefaultMCPRuntimeSettings()
	in.Enabled = false
	in.AllowedOrigins = []string{"https://one.example", "http://127.0.0.1:3000"}
	in.RateLimitPerMin = 0
	in.MaxSpanDays = 14
	in.QueryTimeoutSeconds = 25
	in.MaxResponseBytes = 8192
	in.MaxConcurrentQueries = 5
	in.EnabledTools = []string{config.MCPToolTop, config.MCPToolListAssets}
	in.AllowEnvToken = false
	if err := st.SaveMCPSettings(ctx, in); err != nil {
		t.Fatalf("SaveMCPSettings: %v", err)
	}
	got, configured, err := st.LoadMCPSettings(ctx)
	if err != nil || !configured {
		t.Fatalf("LoadMCPSettings: configured=%v err=%v", configured, err)
	}
	if !reflect.DeepEqual(got, in) {
		t.Fatalf("设置未往返:\n got=%+v\nwant=%+v", got, in)
	}
	if err := st.SaveMCPSettings(ctx, config.MCPRuntimeSettings{}); err == nil {
		t.Fatal("非法设置应被拒绝")
	}
	// nil EnabledTools 归一化为全部工具；Enabled=false 时允许空工具列表。
	disabled := config.DefaultMCPRuntimeSettings()
	disabled.Enabled = false
	disabled.EnabledTools = []string{}
	if err := st.SaveMCPSettings(ctx, disabled); err != nil {
		t.Fatalf("保存禁用设置: %v", err)
	}
	got, configured, err = st.LoadMCPSettings(ctx)
	if err != nil || !configured || got.Enabled || len(got.EnabledTools) != 0 {
		t.Fatalf("禁用设置读取异常: %+v configured=%v err=%v", got, configured, err)
	}
	if err := st.DeleteMCPSettings(ctx); err != nil {
		t.Fatal(err)
	}
	if _, configured, err := st.LoadMCPSettings(ctx); err != nil || configured {
		t.Fatalf("删除后应回退默认: configured=%v err=%v", configured, err)
	}
}

func TestIntegrationMCPTokens(t *testing.T) {
	st := testStore(t)
	ctx := context.Background()
	t.Cleanup(func() {
		_, _ = st.pool.Exec(context.Background(), `TRUNCATE mcp_tokens`)
		st.pool.Close()
	})
	secret, token, err := st.CreateMCPToken(ctx, "ci-agent", nil, "admin")
	if err != nil {
		t.Fatalf("CreateMCPToken: %v", err)
	}
	if !strings.HasPrefix(secret, mcpTokenPrefix) || len(secret) < len(mcpTokenPrefix)+40 {
		t.Fatalf("secret 格式异常: %q", secret)
	}
	if token.Prefix != secret[:len(mcpTokenPrefix)+mcpTokenDisplaySuffix] {
		t.Fatalf("prefix=%q", token.Prefix)
	}
	if !token.Enabled || token.Status != MCPTokenStatusActive || token.CreatedBy != "admin" ||
		token.ExpiresAt != nil || token.RevokedAt != nil || token.ID <= 0 {
		t.Fatalf("token=%+v", token)
	}
	tokens, err := st.ListMCPTokens(ctx)
	if err != nil || len(tokens) != 1 || tokens[0].ID != token.ID || tokens[0].Prefix != token.Prefix {
		t.Fatalf("ListMCPTokens=%+v err=%v", tokens, err)
	}
	lookup, found, err := st.LookupMCPToken(ctx, secret)
	if err != nil || !found || lookup.ID != token.ID || !lookup.ActiveAt(time.Now().UTC()) {
		t.Fatalf("LookupMCPToken found=%v token=%+v err=%v", found, lookup, err)
	}
	if _, found, err := st.LookupMCPToken(ctx, secret+"-wrong"); err != nil || found {
		t.Fatalf("错误 secret 不应命中: found=%v err=%v", found, err)
	}
	if _, found, err := st.LookupMCPToken(ctx, ""); err != nil || found {
		t.Fatalf("空 secret 不应命中: found=%v err=%v", found, err)
	}
	if tok, _, err := st.GetMCPToken(ctx, token.ID); err != nil || tok.ID != token.ID {
		t.Fatalf("GetMCPToken=%+v err=%v", tok, err)
	}
	if _, ok, err := st.GetMCPToken(ctx, 999999); err != nil || ok {
		t.Fatalf("不存在的 id: ok=%v err=%v", ok, err)
	}

	disabled, err := st.SetMCPTokenEnabled(ctx, token.ID, false)
	if err != nil || disabled.Enabled || disabled.Status != MCPTokenStatusDisabled {
		t.Fatalf("禁用结果=%+v err=%v", disabled, err)
	}
	lookup, _, _ = st.LookupMCPToken(ctx, secret)
	if lookup.ActiveAt(time.Now().UTC()) {
		t.Fatal("禁用 token 不应有效")
	}
	enabled, err := st.SetMCPTokenEnabled(ctx, token.ID, true)
	if err != nil || !enabled.Enabled || enabled.Status != MCPTokenStatusActive {
		t.Fatalf("启用结果=%+v err=%v", enabled, err)
	}

	// 过期 token：即使 enabled=true 也不可用。
	past := time.Now().UTC().Add(-time.Hour)
	_, expired, err := st.CreateMCPToken(ctx, "expired", &past, "admin")
	if err != nil {
		t.Fatalf("创建过期 token: %v", err)
	}
	if expired.Status != MCPTokenStatusExpired || expired.ActiveAt(time.Now().UTC()) {
		t.Fatalf("过期 token=%+v", expired)
	}
	expEnabled, err := st.SetMCPTokenEnabled(ctx, expired.ID, true)
	if err != nil || expEnabled.Status != MCPTokenStatusExpired {
		t.Fatalf("过期 token 仍应显示过期: %+v err=%v", expEnabled, err)
	}

	revoked, err := st.RevokeMCPToken(ctx, token.ID)
	if err != nil || revoked.Status != MCPTokenStatusRevoked || revoked.Enabled || revoked.RevokedAt == nil {
		t.Fatalf("撤销结果=%+v err=%v", revoked, err)
	}
	lookup, _, _ = st.LookupMCPToken(ctx, secret)
	if lookup.ActiveAt(time.Now().UTC()) {
		t.Fatal("撤销 token 不应有效")
	}
	again, err := st.RevokeMCPToken(ctx, token.ID)
	if err != nil || again.RevokedAt == nil || !again.RevokedAt.Equal(*revoked.RevokedAt) {
		t.Fatalf("重复撤销应幂等并保留时间: %+v err=%v", again, err)
	}
	if _, err := st.SetMCPTokenEnabled(ctx, token.ID, true); !errors.Is(err, ErrMCPTokenRevoked) {
		t.Fatalf("已撤销 token 不能启用: err=%v", err)
	}
	if _, err := st.SetMCPTokenEnabled(ctx, 999999, true); !errors.Is(err, ErrMCPTokenNotFound) {
		t.Fatalf("不存在 token 应返回 ErrMCPTokenNotFound: err=%v", err)
	}
	if _, err := st.RevokeMCPToken(ctx, 999999); !errors.Is(err, ErrMCPTokenNotFound) {
		t.Fatalf("撤销不存在 token 应返回 ErrMCPTokenNotFound: err=%v", err)
	}
}
