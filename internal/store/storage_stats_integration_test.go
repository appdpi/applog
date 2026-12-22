package store

import (
	"context"
	"testing"
	"time"
)

func TestIntegrationStorageStats(t *testing.T) {
	st := testStore(t)
	defer st.Close()
	ctx := context.Background()
	managed, err := st.ManagedBytes(ctx)
	if err != nil || managed <= 0 {
		t.Fatalf("托管字节异常: %d %v", managed, err)
	}
	stats, err := st.StorageStats(ctx, time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	if stats.ManagedBytes <= 0 || stats.DBSizeBytes <= 0 {
		t.Fatalf("容量视图异常: %+v", stats)
	}
	if len(stats.Tables) != len(ManagedTables) {
		t.Fatalf("表数量=%d 期望=%d", len(stats.Tables), len(ManagedTables))
	}
	if stats.Retention.FlowDays <= 0 {
		t.Fatalf("保留设置未加载: %+v", stats.Retention)
	}
}
