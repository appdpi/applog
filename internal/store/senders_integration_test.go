package store

import (
	"context"
	"errors"
	"testing"
)

func TestIntegrationSenderConfig(t *testing.T) {
	st := testStore(t)
	defer st.Close()
	ctx := context.Background()
	const sender = "itest-sender-config"
	if _, err := st.pool.Exec(ctx, `DELETE FROM sender_configs WHERE sender=$1`, sender); err != nil {
		t.Fatal(err)
	}
	defer func() {
		_, _ = st.pool.Exec(ctx, `DELETE FROM sender_configs WHERE sender=$1`, sender)
	}()

	name := "集成测试采集端"
	disabled := false
	if err := st.UpdateSender(ctx, sender, SenderPatch{DisplayName: &name, Enabled: &disabled}); err != nil {
		t.Fatalf("预注册失败: %v", err)
	}
	rows, err := st.ListSenders(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var got *SenderConfig
	for i := range rows {
		if rows[i].Sender == sender {
			got = &rows[i]
		}
	}
	if got == nil {
		t.Fatal("预注册的发送端未出现在列表")
	}
	if got.DisplayName != name || got.Enabled {
		t.Fatalf("配置未生效: %+v", got)
	}

	enabled := true
	empty := ""
	if err := st.UpdateSender(ctx, sender, SenderPatch{Enabled: &enabled, Note: &empty}); err != nil {
		t.Fatalf("更新失败: %v", err)
	}
	rows, err = st.ListSenders(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range rows {
		if row.Sender == sender && (!row.Enabled || row.DisplayName != name) {
			t.Fatalf("局部更新错误: %+v", row)
		}
	}
	if !st.senderEnabled(ctx, sender) {
		t.Fatal("senderEnabled 应为 true")
	}
}

func TestIntegrationSenderEnabledDefault(t *testing.T) {
	st := testStore(t)
	defer st.Close()
	ctx := context.Background()
	if !st.senderEnabled(ctx, "itest-not-configured") {
		t.Fatal("未配置的发送端应默认启用")
	}
}

func TestIntegrationSenderStorageBytesIncludesFacts(t *testing.T) {
	st := testStore(t)
	defer st.Close()
	ctx := context.Background()
	ingestDir(t, st, fixturePath("real"), fixtureReceived)
	sizes, err := st.senderTableSizes(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, table := range factTables {
		if sizes[table] <= 0 {
			t.Fatalf("事实表 %s 大小未进入发送端估算: %v", table, sizes)
		}
	}
	est, err := st.SenderStorageBytes(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(est) == 0 {
		t.Fatal("发送端存储估算为空")
	}
	for sender := range est {
		got, err := st.SenderStorageBytesFor(ctx, sender)
		if err != nil || got <= 0 {
			t.Fatalf("单发送端存储估算异常: sender=%s bytes=%d err=%v", sender, got, err)
		}
		break
	}
	if _, err := st.SenderStorageBytesFor(ctx, "itest-missing-sender"); !errors.Is(err, ErrSenderNotFound) {
		t.Fatalf("不存在的发送端应返回 ErrSenderNotFound: %v", err)
	}
}
