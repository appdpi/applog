package store

import (
	"context"
	"testing"
	"time"
)

func TestIntegrationTrafficJoinCoverage(t *testing.T) {
	st := testStore(t)
	defer st.Close()
	ctx := context.Background()
	ts := time.Now().UTC().Truncate(time.Second)

	if _, err := st.pool.Exec(ctx, `INSERT INTO traffic_events
		(sender, boot, seq, ts, dev, dst, flow_id, policy_id, action, kind)
		VALUES
		('tj', 1, 1, $1, '10.0.0.1', '1.1.1.1', 'flow-match', 101, 'deny', 'deny'),
		('tj', 1, 2, $1, '10.0.0.1', '1.1.1.1', 'flow-edge', 102, 'allow', 'permit'),
		('tj', 1, 3, $1, '10.0.0.1', '1.1.1.1', 'flow-out', 103, 'deny', 'deny'),
		('tj', 1, 4, $1, '10.0.0.1', '1.1.1.1', NULL, 104, 'deny', 'deny'),
		('tj', 1, 5, $1, '10.0.0.1', '1.1.1.1', '', 105, 'deny', 'deny')`, ts); err != nil {
		t.Fatalf("插入 traffic_events: %v", err)
	}
	if _, err := st.pool.Exec(ctx, `INSERT INTO flow_events
		(sender, boot, seq, ts, dev, peer, flow_id)
		VALUES
		('tj', 1, 1, $1, '10.0.0.1', '1.1.1.1', 'flow-match'),
		('tj', 1, 2, $2, '10.0.0.1', '1.1.1.1', 'flow-edge'),
		('tj', 1, 3, $3, '10.0.0.1', '1.1.1.1', 'flow-out')`,
		ts.Add(9*time.Minute), ts.Add(10*time.Minute), ts.Add(11*time.Minute)); err != nil {
		t.Fatalf("插入 flow_events: %v", err)
	}

	join, err := st.TrafficJoin(ctx, TrafficJoinFilter{
		From:   ts.Add(-time.Hour),
		To:     ts.Add(time.Hour),
		Sender: "tj",
	})
	if err != nil {
		t.Fatal(err)
	}
	if join.Total != 5 || join.WithID != 3 || join.Matched != 1 || join.Unmatched != 2 {
		t.Fatalf("覆盖统计错误: %+v", join)
	}
	if join.Coverage < 0.333 || join.Coverage > 0.334 {
		t.Fatalf("覆盖率错误: %+v", join)
	}
	if len(join.Rows) != 3 {
		t.Fatalf("策略分组数量错误: %+v", join.Rows)
	}
	want := []TrafficJoinRow{
		{PolicyID: 101, Action: "deny", Flows: 1, Matched: 1},
		{PolicyID: 102, Action: "allow", Flows: 1, Matched: 0},
		{PolicyID: 103, Action: "deny", Flows: 1, Matched: 0},
	}
	for i := range want {
		if join.Rows[i] != want[i] {
			t.Fatalf("策略分组第 %d 行错误: 得到 %+v，期望 %+v", i, join.Rows[i], want[i])
		}
	}
}
