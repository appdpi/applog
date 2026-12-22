package store

import (
	"context"
	"testing"
	"time"
)

func TestIntegrationAuditAndStorage(t *testing.T) {
	st := testStore(t)
	defer st.Close()
	ctx := context.Background()
	if err := st.AddAudit(ctx, AuditEntry{Username: "admin", Action: "login", Target: "auth", IP: "127.0.0.1", Result: "ok"}); err != nil {
		t.Fatal(err)
	}
	page, err := st.ListAudit(ctx, AuditQuery{Action: "login", PageSize: 10})
	if err != nil || len(page.Rows) != 1 || page.Rows[0].Username != "admin" || page.Total != 1 {
		t.Fatalf("审计列表异常: %+v %v", page, err)
	}
	// 让原生分区和 Timescale chunk 都存在，避免测试依赖前序用例留下的分区。
	spanDay := time.Date(2026, 12, 8, 0, 0, 0, 0, time.UTC)
	if err := st.EnsurePartitions(ctx, spanDay, spanDay); err != nil {
		t.Fatal(err)
	}
	if _, err := st.pool.Exec(ctx, `INSERT INTO flow_events (sender,boot,seq,ts)
		VALUES ('span-it',1,1,$1)`, spanDay.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	spans, err := st.TableSpans(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(spans) == 0 {
		t.Fatal("分区范围为空")
	}
}

func TestIntegrationAuditFiltersAndPagination(t *testing.T) {
	st := testStore(t)
	defer st.Close()
	ctx := context.Background()
	base := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	seed := []struct {
		user, action string
		ts           time.Time
	}{
		{"admin", "login", base},
		{"admin2", "login", base.Add(time.Hour)},
		{"admin", "user_update", base.Add(2 * time.Hour)},
		{"viewer", "login", base.Add(3 * time.Hour)},
	}
	for _, row := range seed {
		if _, err := st.pool.Exec(ctx, `INSERT INTO audit_log(username,action,target,ip,result,detail,ts)
			VALUES($1,$2,'','127.0.0.1','ok','',$3)`, row.user, row.action, row.ts); err != nil {
			t.Fatal(err)
		}
	}

	page, err := st.ListAudit(ctx, AuditQuery{Action: "login", Page: 1, PageSize: 2})
	if err != nil || page.Total != 3 || len(page.Rows) != 2 || page.Rows[0].Username != "viewer" {
		t.Fatalf("动作筛选/首屏分页异常: %+v %v", page, err)
	}
	page2, err := st.ListAudit(ctx, AuditQuery{Action: "login", Page: 2, PageSize: 2})
	if err != nil || page2.Total != 3 || len(page2.Rows) != 1 || page2.Rows[0].Username != "admin" {
		t.Fatalf("第二页异常: %+v %v", page2, err)
	}

	partial, err := st.ListAudit(ctx, AuditQuery{Username: "ADMIN"})
	if err != nil || partial.Total != 3 {
		t.Fatalf("用户名子串匹配异常: %+v %v", partial, err)
	}
	combined, err := st.ListAudit(ctx, AuditQuery{Action: "login", Username: "admin"})
	if err != nil || combined.Total != 2 {
		t.Fatalf("动作与用户组合筛选异常: %+v %v", combined, err)
	}

	from := base.Add(30 * time.Minute)
	to := base.Add(2 * time.Hour)
	ranged, err := st.ListAudit(ctx, AuditQuery{From: &from, To: &to})
	if err != nil || ranged.Total != 1 {
		t.Fatalf("半开时间范围筛选异常: %+v %v", ranged, err)
	}
	edge, err := st.ListAudit(ctx, AuditQuery{Action: "user_update", From: &from, To: &to})
	if err != nil || edge.Total != 0 {
		t.Fatalf("结束边界不应包含相等时间行: %+v %v", edge, err)
	}
}
