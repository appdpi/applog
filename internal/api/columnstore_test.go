package api

import "testing"

func TestNormalizeColumnstoreUpdate(t *testing.T) {
	two := 2
	zero := 0
	cases := []struct {
		name     string
		req      columnstoreUpdate
		wantMode string
		wantDays int
		wantErr  bool
	}{
		{name: "env", req: columnstoreUpdate{Mode: "env"}, wantMode: "env"},
		{name: "off", req: columnstoreUpdate{Mode: "off"}, wantMode: "off"},
		{name: "custom", req: columnstoreUpdate{Mode: "custom", AfterDays: &two}, wantMode: "custom", wantDays: 2},
		{name: "custom without days", req: columnstoreUpdate{Mode: "custom"}, wantErr: true},
		{name: "custom zero", req: columnstoreUpdate{Mode: "custom", AfterDays: &zero}, wantErr: true},
		{name: "legacy zero", req: columnstoreUpdate{AfterDays: &zero}, wantMode: "off"},
		{name: "legacy custom", req: columnstoreUpdate{AfterDays: &two}, wantMode: "custom", wantDays: 2},
		{name: "legacy missing", req: columnstoreUpdate{}, wantErr: true},
		{name: "unknown mode", req: columnstoreUpdate{Mode: "bogus"}, wantErr: true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			mode, days, err := normalizeColumnstoreUpdate(c.req)
			if (err != nil) != c.wantErr {
				t.Fatalf("err=%v wantErr=%v", err, c.wantErr)
			}
			if c.wantErr {
				return
			}
			if mode != c.wantMode || days != c.wantDays {
				t.Fatalf("mode=%q days=%d want mode=%q days=%d", mode, days, c.wantMode, c.wantDays)
			}
		})
	}
}

func TestColumnstoreModeFor(t *testing.T) {
	if got := columnstoreModeFor(false, 0); got != "env" {
		t.Fatalf("未配置应遵循环境变量: %q", got)
	}
	if got := columnstoreModeFor(true, 0); got != "off" {
		t.Fatalf("显式 0 应关闭: %q", got)
	}
	if got := columnstoreModeFor(true, 7); got != "custom" {
		t.Fatalf("显式阈值应为自定义: %q", got)
	}
}
