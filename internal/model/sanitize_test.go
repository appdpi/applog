package model

import "testing"

func TestSanitizeRecordStripsNUL(t *testing.T) {
	rec := &Record{
		Kind: "flow",
		Flow: &Flow{Domain: "exa\x00mple.com", SNI: "a\x00b", Host: "h\x00"},
		App:  &App{AppNameZh: "抖\x00音"},
	}
	SanitizeRecord(rec)
	if rec.Flow.Domain != "example.com" || rec.Flow.SNI != "ab" || rec.Flow.Host != "h" {
		t.Fatalf("flow 字段未清理: %+v", rec.Flow)
	}
	if rec.App.AppNameZh != "抖音" {
		t.Fatalf("应用名未清理: %q", rec.App.AppNameZh)
	}
}

func TestSanitizeRecordRemovesInvalidUTF8(t *testing.T) {
	rec := &Record{Kind: "flow", Flow: &Flow{Domain: "bad\xff.com"}}
	SanitizeRecord(rec)
	if rec.Flow.Domain != "bad.com" {
		t.Fatalf("非法 UTF-8 未清理: %q", rec.Flow.Domain)
	}
}
