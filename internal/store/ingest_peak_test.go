package store

import (
	"testing"

	"github.com/suling/applog/internal/model"
)

func TestSnapshotKeyCarriesPeakBps(t *testing.T) {
	in, out := int64(20_000_000), int64(7_500_000)
	rec := &model.Record{Kind: model.TypeIP, IP: &model.IP{
		Dev: "192.0.2.10", InBpsMax: &in, OutBpsMax: &out,
	}}
	key, err := snapshotKey(rec)
	if err != nil {
		t.Fatalf("snapshotKey: %v", err)
	}
	if key.inBpsMax == nil || *key.inBpsMax != in || key.outBpsMax == nil || *key.outBpsMax != out {
		t.Fatalf("peak not carried: in=%v out=%v", key.inBpsMax, key.outBpsMax)
	}

	// 采集端未上报峰值时保持 0，入库侧 GREATEST 会退回计数器差均值
	plain := &model.Record{Kind: model.TypeIP, IP: &model.IP{Dev: "192.0.2.11"}}
	key2, err := snapshotKey(plain)
	if err != nil {
		t.Fatalf("snapshotKey: %v", err)
	}
	if key2.inBpsMax != nil || key2.outBpsMax != nil {
		t.Fatalf("absent peak should be nil, got in=%v out=%v", key2.inBpsMax, key2.outBpsMax)
	}
}
