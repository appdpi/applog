package store

import (
	"context"
	"testing"
)

func TestIntegrationExportJobs(t *testing.T) {
	st := testStore(t)
	defer st.Close()
	ctx := context.Background()
	job, err := st.CreateExportJob(ctx, "admin", "top", `{"dim":"app"}`)
	if err != nil {
		t.Fatal(err)
	}
	if job.ID == 0 || job.Status != "pending" {
		t.Fatalf("创建任务异常: %+v", job)
	}
	if err := st.StartExportJob(ctx, job.ID); err != nil {
		t.Fatal(err)
	}
	if err := st.FinishExportJob(ctx, job.ID, "top.csv", "/tmp/top.csv", ""); err != nil {
		t.Fatal(err)
	}
	got, err := st.GetExportJob(ctx, job.ID)
	if err != nil || got.Status != "done" || got.Filename != "top.csv" {
		t.Fatalf("任务完成态异常: %+v %v", got, err)
	}
	rows, err := st.ListExportJobs(ctx, "admin", true, 10)
	if err != nil || len(rows) != 1 {
		t.Fatalf("任务列表异常: %v %v", rows, err)
	}
	if _, err := st.CreateExportJob(ctx, "viewer", "dns", `{}`); err != nil {
		t.Fatal(err)
	}
	mine, err := st.ListExportJobs(ctx, "admin", false, 10)
	if err != nil || len(mine) != 1 || mine[0].CreatedBy != "admin" {
		t.Fatalf("普通用户应只看自己的导出任务: %+v %v", mine, err)
	}
	all, err := st.ListExportJobs(ctx, "", true, 10)
	if err != nil || len(all) != 2 {
		t.Fatalf("管理员应看全部导出任务: %+v %v", all, err)
	}
}

func TestIntegrationExportJobKinds(t *testing.T) {
	st := testStore(t)
	defer st.Close()
	ctx := context.Background()
	for _, kind := range []string{"domain-intel", "traffic", "devices"} {
		if _, err := st.CreateExportJob(ctx, "admin", kind, `{}`); err != nil {
			t.Fatalf("创建导出任务区间 %s: %v", kind, err)
		}
	}
}
