package store

import (
	"context"
	"testing"
	"time"
)

func TestIntegrationDeadLetterHistory(t *testing.T) {
	st := testStore(t)
	defer st.Close()
	ctx := context.Background()
	base := time.Date(2026, 12, 2, 8, 0, 0, 0, time.UTC)
	seed := []struct {
		sender, typ, reason string
		ts                  time.Time
	}{
		{"s1", "flow", "坏行1", base},
		{"s1", "dns", "坏行2", base.Add(time.Hour)},
		{"s2", "flow", "坏行3", base.Add(2 * time.Hour)},
		{"s1", "flow", "坏行4", base.Add(3 * time.Hour)},
	}
	for _, row := range seed {
		if _, err := st.pool.Exec(ctx, `INSERT INTO ingest_errors(received_at,sender,type,reason)
			VALUES($1,$2,$3,$4)`, row.ts, row.sender, row.typ, row.reason); err != nil {
			t.Fatal(err)
		}
	}

	first, err := st.ListDeadLetters(ctx, DeadLetterQuery{Page: 1, PageSize: 2})
	if err != nil || first.Total != 4 || len(first.Rows) != 2 || first.Rows[0].Reason != "坏行4" {
		t.Fatalf("死信首屏分页异常: %+v %v", first, err)
	}
	second, err := st.ListDeadLetters(ctx, DeadLetterQuery{Page: 2, PageSize: 2})
	if err != nil || second.Total != 4 || len(second.Rows) != 2 || second.Rows[0].Reason != "坏行2" {
		t.Fatalf("死信第二页异常: %+v %v", second, err)
	}

	bySender, err := st.ListDeadLetters(ctx, DeadLetterQuery{Sender: "s1"})
	if err != nil || bySender.Total != 3 {
		t.Fatalf("发送端筛选异常: %+v %v", bySender, err)
	}
	from := base.Add(time.Hour)
	to := base.Add(3 * time.Hour)
	ranged, err := st.ListDeadLetters(ctx, DeadLetterQuery{From: &from, To: &to})
	if err != nil || ranged.Total != 2 {
		t.Fatalf("死信半开时间筛选异常: %+v %v", ranged, err)
	}
}
