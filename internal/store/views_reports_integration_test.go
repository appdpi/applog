package store

import (
	"context"
	"testing"
	"time"
)

func TestIntegrationSavedViewsAndReports(t *testing.T) {
	st := testStore(t)
	defer st.Close()
	ctx := context.Background()
	v, err := st.CreateSavedView(ctx, "admin", "应用 Top", "/top", `{"dim":"app"}`)
	if err != nil || v.ID == 0 {
		t.Fatalf("保存视图: %+v %v", v, err)
	}
	views, err := st.ListSavedViews(ctx, "admin")
	if err != nil || len(views) != 1 {
		t.Fatalf("视图列表: %v %v", views, err)
	}
	if err := st.DeleteSavedView(ctx, v.ID, "admin"); err != nil {
		t.Fatal(err)
	}

	r, err := st.CreateReport(ctx, "admin", "日报", "summary", "{}", 24, "")
	if err != nil || r.ID == 0 {
		t.Fatalf("报表任务: %+v %v", r, err)
	}
	due, err := st.DueReports(ctx, time.Now().UTC())
	if err != nil || len(due) != 1 {
		t.Fatalf("到期报表: %v %v", due, err)
	}
	if err := st.FinishReport(ctx, r.ID, "ok", "report"); err != nil {
		t.Fatal(err)
	}
	due, err = st.DueReports(ctx, time.Now().UTC())
	if err != nil || len(due) != 0 {
		t.Fatalf("完成后的报表不应再到期: %v %v", due, err)
	}
	if _, err := st.CreateReport(ctx, "viewer", "viewer 报表", "summary", "{}", 24, ""); err != nil {
		t.Fatal(err)
	}
	mine, err := st.ListReports(ctx, "admin", false)
	if err != nil || len(mine) != 1 || mine[0].CreatedBy != "admin" {
		t.Fatalf("普通用户报表列表应只看自己: %+v %v", mine, err)
	}
	all, err := st.ListReports(ctx, "", true)
	if err != nil || len(all) != 2 {
		t.Fatalf("管理员报表列表应看全部: %+v %v", all, err)
	}
	if err := st.DeleteReport(ctx, r.ID, "viewer", false); err != ErrReportNotFound {
		t.Fatalf("不能删除他人报表，得到 %v", err)
	}
	if err := st.DeleteReport(ctx, r.ID, "", true); err != nil {
		t.Fatal(err)
	}
}
