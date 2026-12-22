package ingest

import (
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/suling/applog/internal/model"
	"github.com/suling/applog/internal/store"
)

type fakeIngestor struct {
	recs    []*model.Record
	rejects []model.Reject
	meta    store.BatchMeta
	calls   int
	err     error
}

func (f *fakeIngestor) Ingest(_ context.Context, recs []*model.Record, rejects []model.Reject, meta store.BatchMeta) (store.IngestResult, error) {
	f.calls++
	f.recs, f.rejects, f.meta = recs, rejects, meta
	if f.err != nil {
		return store.IngestResult{}, f.err
	}
	return store.IngestResult{Accepted: len(recs), Rejected: len(rejects)}, nil
}

func newMux(f *fakeIngestor) *http.ServeMux {
	mux := http.NewServeMux()
	New(f, "tok", 1<<20).Register(mux)
	return mux
}

func gzipBody(t *testing.T, s string) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	if _, err := zw.Write([]byte(s)); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return &buf
}

func post(mux *http.ServeMux, body *bytes.Buffer, gz bool, token string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, "/v1/ingest", body)
	req.Header.Set("Content-Type", "application/x-ndjson")
	if gz {
		req.Header.Set("Content-Encoding", "gzip")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)
	return w
}

func TestGzipNDJSON(t *testing.T) {
	f := &fakeIngestor{}
	mux := newMux(f)
	body := gzipBody(t, strings.Join([]string{
		`{"v":1,"t":"ip","seq":1,"ts":1796682553,"sender":"s","boot":1,"dev":"192.0.2.1","in_bytes":1}`,
		`{"v":1,"t":"dns","seq":2,"ts":1796682553,"sender":"s","boot":1,"dev":"192.0.2.1","qname":"a.example"}`,
		``,
	}, "\n"))
	w := post(mux, body, true, "tok")
	if w.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
	}
	if len(f.recs) != 2 {
		t.Fatalf("解析到 %d 条", len(f.recs))
	}
	if f.meta.ContentEncoding != "gzip" {
		t.Fatalf("ContentEncoding=%q", f.meta.ContentEncoding)
	}
	if f.meta.BytesReceived == 0 {
		t.Fatalf("BytesReceived 未统计")
	}
}

func TestPlainNDJSON(t *testing.T) {
	f := &fakeIngestor{}
	mux := newMux(f)
	body := bytes.NewBufferString(`{"v":1,"t":"ip","seq":1,"ts":1796682553,"sender":"s","boot":1,"dev":"192.0.2.1"}` + "\n")
	w := post(mux, body, false, "tok")
	if w.Code != http.StatusOK || len(f.recs) != 1 {
		t.Fatalf("status=%d recs=%d body=%s", w.Code, len(f.recs), w.Body.String())
	}
	if f.meta.ContentEncoding != "" {
		t.Fatalf("不应标记 gzip: %q", f.meta.ContentEncoding)
	}
}

func TestAuthRequired(t *testing.T) {
	f := &fakeIngestor{}
	mux := newMux(f)
	body := bytes.NewBufferString("{}\n")
	w := post(mux, body, false, "wrong")
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("status=%d", w.Code)
	}
	if f.calls != 0 {
		t.Fatal("鉴权失败仍调用了入库")
	}
}

func TestMalformedGoesToDeadLetter(t *testing.T) {
	f := &fakeIngestor{}
	mux := newMux(f)
	body := bytes.NewBufferString("not-json\n" + `{"v":1,"t":"ip","seq":2,"ts":1796682553,"sender":"s","boot":1,"dev":"192.0.2.1"}` + "\n")
	w := post(mux, body, false, "tok")
	if w.Code != http.StatusOK {
		t.Fatalf("status=%d", w.Code)
	}
	if len(f.recs) != 1 || len(f.rejects) != 1 {
		t.Fatalf("recs=%d rejects=%d", len(f.recs), len(f.rejects))
	}
}

// 数据库失败必须返回 5xx，appdpi 才会保留 spool 重试。
func TestStoreFailureIs5xx(t *testing.T) {
	f := &fakeIngestor{err: errors.New("db down")}
	mux := newMux(f)
	body := bytes.NewBufferString(`{"v":1,"t":"ip","seq":1,"ts":1796682553,"sender":"s","boot":1,"dev":"192.0.2.1"}` + "\n")
	w := post(mux, body, false, "tok")
	if w.Code < 500 {
		t.Fatalf("status=%d，应为 5xx", w.Code)
	}
}

func TestGzipMagicWithoutHeader(t *testing.T) {
	f := &fakeIngestor{}
	mux := newMux(f)
	body := gzipBody(t, `{"v":1,"t":"ip","seq":1,"ts":1796682553,"sender":"s","boot":1,"dev":"192.0.2.1"}`+"\n")
	// 不设置 Content-Encoding，靠魔数识别。
	req := httptest.NewRequest(http.MethodPost, "/v1/ingest", body)
	req.Header.Set("Content-Type", "application/x-ndjson")
	req.Header.Set("Authorization", "Bearer tok")
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)
	if w.Code != http.StatusOK || len(f.recs) != 1 {
		t.Fatalf("status=%d recs=%d body=%s", w.Code, len(f.recs), w.Body.String())
	}
	if f.meta.ContentEncoding != "gzip" {
		t.Fatalf("应以魔数识别 gzip: %q", f.meta.ContentEncoding)
	}
}

// appdpi c0596ca 的 Authorization 头缺少结尾 CRLF，值会粘上 "Connection: close"。
// applog 必须能消费已部署设备的请求，否则 token 鉴权永远 401。
func TestAppdpiMalformedAuthHeader(t *testing.T) {
	f := &fakeIngestor{}
	mux := newMux(f)
	body := bytes.NewBufferString(`{"v":1,"t":"ip","seq":1,"ts":1796682553,"sender":"s","boot":1,"dev":"192.0.2.1"}` + "\n")
	req := httptest.NewRequest(http.MethodPost, "/v1/ingest", body)
	req.Header.Set("Content-Type", "application/x-ndjson")
	req.Header.Set("Authorization", "Bearer tokConnection: close")
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
	}
}
