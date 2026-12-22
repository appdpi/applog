package store

import (
	"context"
	"testing"
	"time"
)

func TestIntegrationIngestTokens(t *testing.T) {
	st := testStore(t)
	defer st.Close()
	ctx := context.Background()
	const sender = "itest-token-sender"
	cleanup := func() {
		_, _ = st.pool.Exec(ctx, `DELETE FROM sender_configs WHERE sender=$1`, sender)
	}
	cleanup()
	defer cleanup()

	plain, prefix, prev, err := st.IssueSenderToken(ctx, sender, 7)
	if err != nil {
		t.Fatalf("生成令牌: %v", err)
	}
	if len(plain) != 32 || len(prefix) != 8 || prev != nil {
		t.Fatalf("首次生成结果异常: plain=%d prefix=%q prev=%v", len(plain), prefix, prev)
	}
	got, enabled, found, err := st.ResolveIngestToken(ctx, plain)
	if err != nil || !found || got != sender || !enabled {
		t.Fatalf("令牌解析异常: sender=%q enabled=%v found=%v err=%v", got, enabled, found, err)
	}
	if has, err := st.SenderHasToken(ctx, sender); err != nil || !has {
		t.Fatalf("SenderHasToken 应为 true: %v %v", has, err)
	}

	plain2, _, prev2, err := st.IssueSenderToken(ctx, sender, 7)
	if err != nil || plain2 == plain {
		t.Fatalf("轮换失败: %v", err)
	}
	if prev2 == nil || prev2.Before(time.Now().Add(6*24*time.Hour)) {
		t.Fatalf("宽限期异常: %v", prev2)
	}
	if _, _, found, _ := st.ResolveIngestToken(ctx, plain); !found {
		t.Fatal("宽限期内的旧令牌应仍可解析")
	}
	if _, _, found, _ := st.ResolveIngestToken(ctx, plain2); !found {
		t.Fatal("新令牌应可解析")
	}

	// 宽限期过期后旧令牌失效
	if _, err := st.pool.Exec(ctx,
		`UPDATE sender_configs SET prev_token_expires_at=now()-interval '1 minute' WHERE sender=$1`, sender); err != nil {
		t.Fatal(err)
	}
	if _, _, found, _ := st.ResolveIngestToken(ctx, plain); found {
		t.Fatal("过期旧令牌不应可用")
	}

	// 停用后仍能解析但 enabled=false（由 handler 拒绝）
	if err := st.UpdateSender(ctx, sender, SenderPatch{Enabled: boolPtr(false)}); err != nil {
		t.Fatal(err)
	}
	if _, enabled, found, _ := st.ResolveIngestToken(ctx, plain2); !found || enabled {
		t.Fatalf("停用状态异常: found=%v enabled=%v", found, enabled)
	}

	if err := st.RevokeSenderToken(ctx, sender); err != nil {
		t.Fatal(err)
	}
	if _, _, found, _ := st.ResolveIngestToken(ctx, plain2); found {
		t.Fatal("吊销后令牌不应可用")
	}
	if has, _ := st.SenderHasToken(ctx, sender); has {
		t.Fatal("吊销后 SenderHasToken 应为 false")
	}
}

func boolPtr(b bool) *bool { return &b }
