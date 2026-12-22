package ingest

import (
	"bytes"
	"context"
	"net/http"
	"strings"
	"testing"
)

type fakeAuth struct {
	fakeIngestor
	mode     string
	tokens   map[string]string // token -> sender
	enabled  map[string]bool
	hasToken map[string]bool
	touched  string
}

func (f *fakeAuth) IngestMode(context.Context) (string, error) { return f.mode, nil }
func (f *fakeAuth) ResolveIngestToken(_ context.Context, token string) (string, bool, bool, error) {
	s, ok := f.tokens[token]
	if !ok {
		return "", false, false, nil
	}
	return s, f.enabled[s], true, nil
}
func (f *fakeAuth) TouchSenderToken(_ context.Context, sender, _ string) { f.touched = sender }
func (f *fakeAuth) SenderHasToken(_ context.Context, sender string) (bool, error) {
	return f.hasToken[sender], nil
}

func newMuxWithAuth(f *fakeAuth, global string) *http.ServeMux {
	mux := http.NewServeMux()
	New(f, global, 1<<20).Register(mux)
	return mux
}

func TestIngestTokenAuth(t *testing.T) {
	const line = `{"v":1,"t":"ip","seq":1,"ts":1730000000,"sender":"aa","boot":1,"dev":"192.0.2.1","in_bytes":1,"out_bytes":1}`
	cases := []struct {
		name    string
		mode    string
		global  string
		token   string
		body    string
		tokens  map[string]string
		enabled map[string]bool
		hasTok  map[string]bool
		want    int
	}{
		{"正确令牌", "compat", "", "good", line, map[string]string{"good": "aa"}, map[string]bool{"aa": true}, map[string]bool{"aa": true}, 200},
		{"错误令牌", "compat", "", "bad", line, map[string]string{"good": "aa"}, map[string]bool{"aa": true}, map[string]bool{"aa": true}, 401},
		{"令牌与发送端不匹配", "compat", "", "good", strings.Replace(line, `"aa"`, `"bb"`, 1), map[string]string{"good": "aa"}, map[string]bool{"aa": true}, map[string]bool{"aa": true}, 403},
		{"停用发送端", "compat", "", "good", line, map[string]string{"good": "aa"}, map[string]bool{"aa": false}, map[string]bool{"aa": true}, 403},
		{"兼容模式无令牌但发送端已配置", "compat", "", "", line, nil, nil, map[string]bool{"aa": true}, 401},
		{"兼容模式无令牌且未配置", "compat", "", "", line, nil, nil, nil, 200},
		{"严格模式无令牌", "strict", "", "", line, nil, nil, nil, 401},
		{"全局令牌兜底", "compat", "global", "global", line, nil, nil, nil, 200},
		{"全局令牌不能替代发送端令牌", "compat", "global", "global", line, nil, nil, map[string]bool{"aa": true}, 401},
		{"未配置鉴权时忽略未知令牌", "compat", "", "whatever", line, nil, nil, nil, 200},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := &fakeAuth{mode: c.mode, tokens: c.tokens, enabled: c.enabled, hasToken: c.hasTok}
			mux := newMuxWithAuth(f, c.global)
			rec := post(mux, bytes.NewBufferString(c.body), false, c.token)
			if rec.Code != c.want {
				t.Fatalf("状态码=%d 期望=%d body=%s", rec.Code, c.want, rec.Body.String())
			}
		})
	}
}
