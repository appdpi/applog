package store

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestIntegrationSystemEvents(t *testing.T) {
	st := testStore(t)
	defer st.Close()
	ctx := context.Background()

	key := "itest-" + time.Now().UTC().Format("150405.000000000")
	created, err := st.EmitSystemEvent(ctx, "warning", "test", key, "测试事件", map[string]any{"k": "v"})
	if err != nil || !created {
		t.Fatalf("首次事件应创建: %v %v", created, err)
	}
	// 同 kind/key 6h 内去重。
	created, err = st.EmitSystemEvent(ctx, "warning", "test", key, "测试事件", nil)
	if err != nil || created {
		t.Fatalf("重复事件应跳过: %v %v", created, err)
	}
	rows, err := st.ListSystemEvents(ctx, "test", "", true, 50)
	if err != nil || len(rows) == 0 {
		t.Fatalf("列表应有事件: %v %v", len(rows), err)
	}
	n, err := st.UnackedEventCount(ctx)
	if err != nil || n == 0 {
		t.Fatalf("未读数异常: %d %v", n, err)
	}
	var ackID int64
	for _, row := range rows {
		if row.Key == key {
			ackID = row.ID
		}
	}
	if ackID == 0 {
		t.Fatal("未找到刚创建的事件")
	}
	if _, err := st.AckSystemEvents(ctx, ackID); err != nil {
		t.Fatal(err)
	}
	after, _ := st.UnackedEventCount(ctx)
	if after >= n {
		t.Fatalf("标记已读后未读数未减少: %d -> %d", n, after)
	}
}

func TestIntegrationNotifySettingsAndWebhook(t *testing.T) {
	st := testStore(t)
	defer st.Close()
	ctx := context.Background()

	received := make(chan string, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case received <- r.Header.Get("X-Applog-Signature"):
		default:
		}
		w.WriteHeader(200)
	}))
	defer srv.Close()

	defer func() { _ = st.SaveNotify(ctx, NotifySettings{Enabled: false, Events: []string{}}) }()
	if err := st.SaveNotify(ctx, NotifySettings{
		WebhookURL: srv.URL, Secret: "itest-secret", Enabled: true, Events: []string{"test"},
	}); err != nil {
		t.Fatal(err)
	}
	cfg := st.LoadNotify(ctx)
	if cfg.WebhookURL != srv.URL || cfg.Secret != "itest-secret" || !cfg.Enabled {
		t.Fatalf("通知配置读取不一致: %+v", cfg)
	}
	if !st.NotifySecretConfigured(ctx) {
		t.Fatal("应检测到密钥已配置")
	}
	// 不改 secret 时保留原值。
	if err := st.SaveNotify(ctx, NotifySettings{WebhookURL: srv.URL, Enabled: true, Events: []string{"test"}}); err != nil {
		t.Fatal(err)
	}
	if st.LoadNotify(ctx).Secret != "itest-secret" {
		t.Fatal("空 secret 不应清空原密钥")
	}
	if _, err := st.EmitSystemEvent(ctx, "info", "test", "hook-"+time.Now().UTC().Format("150405.000000000"), "webhook 测试", nil); err != nil {
		t.Fatal(err)
	}
	select {
	case sig := <-received:
		if sig == "" || len(sig) < 10 {
			t.Fatalf("缺少签名头: %q", sig)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("webhook 未在 5s 内收到投递")
	}
}

func TestIntegrationSenderCoverage(t *testing.T) {
	st := testStore(t)
	defer st.Close()
	rows, err := st.SenderCoverage(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range rows {
		if r.HostnamePct < 0 || r.HostnamePct > 100 || r.AppNamePct < 0 || r.AppNamePct > 100 {
			t.Fatalf("覆盖率越界: %+v", r)
		}
	}
}

func TestIntegrationNotifyDeliveryEventTitle(t *testing.T) {
	st := testStore(t)
	defer st.Close()
	ctx := context.Background()
	key := "delivery-title-" + time.Now().UTC().Format("150405.000000000")
	var eventID int64
	if err := st.pool.QueryRow(ctx, `INSERT INTO system_events(level,kind,key,title)
		VALUES('info','test',$1,'投递标题测试') RETURNING id`, key).Scan(&eventID); err != nil {
		t.Fatal(err)
	}
	defer func() {
		_, _ = st.pool.Exec(ctx, `DELETE FROM notify_deliveries WHERE event_id=$1`, eventID)
		_, _ = st.pool.Exec(ctx, `DELETE FROM system_events WHERE id=$1`, eventID)
	}()
	if _, err := st.pool.Exec(ctx, `INSERT INTO notify_deliveries(event_id,url,status,http_status,attempts,error,ts)
		VALUES($1,'http://127.0.0.1:9/hook','failed',500,3,'HTTP 500',now())`, eventID); err != nil {
		t.Fatal(err)
	}
	rows, err := st.ListNotifyDeliveries(ctx, 100)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, row := range rows {
		if row.EventID == eventID {
			found = true
			if row.EventTitle != "投递标题测试" || row.URL != "http://127.0.0.1:9/hook" {
				t.Fatalf("投递标题/URL 不一致: %+v", row)
			}
		}
	}
	if !found {
		t.Fatalf("未找到刚写入的投递记录: event_id=%d rows=%d", eventID, len(rows))
	}
}
