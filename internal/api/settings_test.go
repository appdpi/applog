package api

import (
	"net/http/httptest"
	"testing"
	"time"

	"github.com/suling/applog/internal/store"
)

func TestParseRangeSpanLimit(t *testing.T) {
	old := querySpanLimitDays.Load()
	defer querySpanLimitDays.Store(old)

	querySpanLimitDays.Store(1)
	from := time.Now().UTC().Add(-48 * time.Hour).Format(time.RFC3339)
	to := time.Now().UTC().Format(time.RFC3339)
	req := httptest.NewRequest("GET", "/api/v1/overview?from="+from+"&to="+to, nil)
	if _, _, err := parseRange(req); err == nil {
		t.Fatal("超过跨度上限应返回错误")
	}

	querySpanLimitDays.Store(60)
	if _, _, err := parseRange(req); err != nil {
		t.Fatalf("正常范围不应报错: %v", err)
	}
}

func TestValidateRetentionSettings(t *testing.T) {
	ok := store.DefaultRetention()
	if err := validateRetentionSettings(ok); err != nil {
		t.Fatalf("默认值应合法: %v", err)
	}
	bad := ok
	bad.BatchesDays = 0
	if err := validateRetentionSettings(bad); err == nil {
		t.Fatal("0 天应被拒绝")
	}
	bad = ok
	bad.MaxQuerySpanDays = 999
	if err := validateRetentionSettings(bad); err == nil {
		t.Fatal("超上限应被拒绝")
	}
}
