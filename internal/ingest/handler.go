// Package ingest 实现 appdpi 的 HTTP 日志投递端。
package ingest

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/suling/applog/internal/model"
	"github.com/suling/applog/internal/store"
)

// Ingestor 是入库接口，便于测试替换。
type Ingestor interface {
	Ingest(context.Context, []*model.Record, []model.Reject, store.BatchMeta) (store.IngestResult, error)
}

// ingestAuth 是发送端令牌鉴权接口（由 store.Store 实现）。
type ingestAuth interface {
	IngestMode(context.Context) (string, error)
	ResolveIngestToken(context.Context, string) (sender string, enabled bool, found bool, err error)
	TouchSenderToken(context.Context, string, string)
	SenderHasToken(context.Context, string) (bool, error)
}

// Handler 处理 POST /v1/ingest。
type Handler struct {
	st      Ingestor
	token   string
	maxBody int64
	maxLine int

	rejMu   sync.Mutex
	rejects map[string]*rejectState
}

type rejectState struct {
	count int
	since time.Time
}

// New 构造 ingest handler。
func New(st Ingestor, token string, maxBodyBytes int64) *Handler {
	if maxBodyBytes <= 0 {
		maxBodyBytes = 64 << 20
	}
	return &Handler{st: st, token: token, maxBody: maxBodyBytes, maxLine: 1 << 20,
		rejects: map[string]*rejectState{}}
}

// Register 注册路由。
func (h *Handler) Register(mux *http.ServeMux) {
	mux.Handle("POST /v1/ingest", h)
}

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	started := time.Now()
	boundSender, ok := h.authenticate(w, r)
	if !ok {
		return
	}
	ct := r.Header.Get("Content-Type")
	if ct != "" && !strings.HasPrefix(ct, "application/x-ndjson") &&
		!strings.HasPrefix(ct, "application/json") && !strings.HasPrefix(ct, "text/plain") {
		writeErr(w, http.StatusUnsupportedMediaType, "Content-Type 必须是 application/x-ndjson")
		return
	}

	body := http.MaxBytesReader(w, r.Body, h.maxBody)
	var reader io.Reader = body
	encoding := r.Header.Get("Content-Encoding")
	if strings.Contains(strings.ToLower(encoding), "gzip") {
		zr, err := gzip.NewReader(body)
		if err != nil {
			writeErr(w, http.StatusBadRequest, "gzip 解压失败")
			return
		}
		defer zr.Close()
		reader = zr
	} else {
		// 有的客户端不写 Content-Encoding 但发了 gzip 魔数，按魔数兜底。
		br := bufio.NewReaderSize(body, 64<<10)
		if magic, err := br.Peek(2); err == nil && magic[0] == 0x1f && magic[1] == 0x8b {
			zr, err := gzip.NewReader(br)
			if err != nil {
				writeErr(w, http.StatusBadRequest, "gzip 解压失败")
				return
			}
			defer zr.Close()
			reader = zr
			encoding = "gzip"
		} else {
			reader = br
		}
	}

	counter := &countingReader{r: reader}
	recs := make([]*model.Record, 0, 64)
	var rejects []model.Reject
	br := bufio.NewReaderSize(counter, 256<<10)
	lines := 0
	for {
		line, err := readLine(br, h.maxLine)
		// 部分采集端会在字段里混入 0x00；PostgreSQL 的 text 不接受 NUL，
		// 会让整批（含死信）写入失败并返回 503，整条链路停摆。
		if bytes.IndexByte(line, 0) >= 0 {
			line = bytes.ReplaceAll(line, []byte{0}, nil)
		}
		if len(line) > 0 {
			if len(strings.TrimSpace(string(line))) > 0 {
				lines++
				rec, perr := model.ParseLine(line)
				if perr != nil {
					rejects = append(rejects, model.Reject{Line: string(line), Reason: perr.Error()})
				} else {
					// 字段级统一清洗：NUL/非法 UTF-8 会让 PostgreSQL 整批写入失败
					model.SanitizeRecord(rec)
					recs = append(recs, rec)
				}
			}
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			var mbe *http.MaxBytesError
			if errors.As(err, &mbe) {
				writeErr(w, http.StatusRequestEntityTooLarge, "请求体超过上限")
				return
			}
			writeErr(w, http.StatusBadRequest, "读取请求体失败: "+err.Error())
			return
		}
	}

	if boundSender != "" {
		for _, rec := range recs {
			if rec.Sender != boundSender {
				h.noteReject(r, "令牌与发送端不匹配")
				writeErr(w, http.StatusForbidden, "令牌与发送端不匹配")
				return
			}
		}
	} else if auth, ok := h.st.(ingestAuth); ok && len(recs) > 0 {
		// 兼容模式下没有携带令牌：如果这批记录来自已启用令牌的发送端，必须拒绝。
		seen := make(map[string]bool, 4)
		for _, rec := range recs {
			if seen[rec.Sender] {
				continue
			}
			seen[rec.Sender] = true
			has, err := auth.SenderHasToken(r.Context(), rec.Sender)
			if err == nil && has {
				h.noteReject(r, "已启用令牌未携带")
				writeErr(w, http.StatusUnauthorized, "该发送端已启用令牌，请携带 Bearer token")
				return
			}
		}
	}

	meta := store.BatchMeta{
		RemoteAddr:      r.RemoteAddr,
		ContentEncoding: encoding,
		BytesReceived:   counter.n,
		Lines:           lines,
		ReceivedAt:      started.UTC(),
	}
	res, err := h.st.Ingest(r.Context(), recs, rejects, meta)
	if err != nil {
		log.Printf("ingest 失败 remote=%s lines=%d bytes=%d: %v", r.RemoteAddr, lines, counter.n, err)
		// 503 让 appdpi 保留 spool 并重试；数据库恢复后补发成功。
		writeErr(w, http.StatusServiceUnavailable, "入库失败，请稍后重试")
		return
	}
	log.Printf("ingest ok remote=%s lines=%d accepted=%d dup=%d rejected=%d expired=%d bytes=%d dur=%s",
		r.RemoteAddr, lines, res.Accepted, res.Duplicates, res.Rejected, res.Expired,
		counter.n, time.Since(started).Round(time.Millisecond))
	writeJSON(w, http.StatusOK, res)
}

// readLine 读取一行（含换行符），超长时按上限截断并返回错误。
func readLine(br *bufio.Reader, limit int) ([]byte, error) {
	var buf []byte
	for {
		chunk, err := br.ReadSlice('\n')
		if len(buf)+len(chunk) > limit {
			// 丢弃该行剩余部分，返回错误让调用方拒绝这一行。
			for err == nil {
				_, err = br.ReadSlice('\n')
			}
			return buf, fmt.Errorf("单行超过 %d 字节", limit)
		}
		buf = append(buf, chunk...)
		if err == bufio.ErrBufferFull {
			continue
		}
		return buf, err
	}
}

type countingReader struct {
	r io.Reader
	n int64
}

func (c *countingReader) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.n += int64(n)
	return n, err
}

// authenticate 校验令牌并返回绑定的发送端；ok=false 时已写出错误响应。
// noteReject 统计鉴权失败；同一来源 10 分钟内满 20 次发一次系统事件（事件侧还有 6h 冷却）。
func (h *Handler) noteReject(r *http.Request, reason string) {
	key := r.RemoteAddr
	if host, _, err := net.SplitHostPort(r.RemoteAddr); err == nil {
		key = host
	}
	now := time.Now()
	h.rejMu.Lock()
	st := h.rejects[key]
	if st == nil || now.Sub(st.since) > 10*time.Minute {
		st = &rejectState{since: now}
		h.rejects[key] = st
	}
	st.count++
	n := st.count
	h.rejMu.Unlock()
	if n < 20 || n%20 != 0 {
		return
	}
	if sink, ok := h.st.(interface {
		EmitSystemEvent(context.Context, string, string, string, string, map[string]any) (bool, error)
	}); ok {
		go sink.EmitSystemEvent(context.Background(), "warning", "token_reject", key,
			"发送端令牌拒绝激增", map[string]any{"ip": key, "reason": reason, "count": n})
	}
}

func (h *Handler) authenticate(w http.ResponseWriter, r *http.Request) (string, bool) {
	got := bearer(r)
	auth, hasAuth := h.st.(ingestAuth)
	if !hasAuth {
		if h.token != "" && subtle.ConstantTimeCompare([]byte(got), []byte(h.token)) != 1 {
			h.noteReject(r, "错误令牌")
			h.noteReject(r, "错误令牌")
			writeErr(w, http.StatusUnauthorized, "Bearer token 错误")
			return "", false
		}
		return "", true
	}
	mode, _ := auth.IngestMode(r.Context())
	if got != "" {
		sender, enabled, found, err := auth.ResolveIngestToken(r.Context(), got)
		if err != nil {
			log.Printf("校验发送端令牌失败: %v", err)
			writeErr(w, http.StatusServiceUnavailable, "鉴权暂时不可用，请稍后重试")
			return "", false
		}
		if found {
			if !enabled {
				h.noteReject(r, "发送端已停用")
				writeErr(w, http.StatusForbidden, "发送端已停用")
				return "", false
			}
			auth.TouchSenderToken(r.Context(), sender, r.RemoteAddr)
			return sender, true
		}
		// 带了令牌但匹配不到任何发送端：兼容模式下，配了全局令牌必须匹配；
		// 完全没配置鉴权（开发环境）时按旧行为放行，避免历史令牌被误判。
		if mode != "strict" {
			if h.token == "" {
				return "", true
			}
			if subtle.ConstantTimeCompare([]byte(got), []byte(h.token)) == 1 {
				return "", true
			}
		}
		h.noteReject(r, "错误令牌")
		writeErr(w, http.StatusUnauthorized, "Bearer token 错误")
		return "", false
	}
	if mode == "strict" {
		h.noteReject(r, "缺少令牌")
		writeErr(w, http.StatusUnauthorized, "需要发送端令牌")
		return "", false
	}
	// 兼容模式：没有令牌时，只有全局令牌也未配置（开发环境）才放行。
	if h.token != "" {
		h.noteReject(r, "缺少令牌")
		writeErr(w, http.StatusUnauthorized, "缺少 Bearer token")
		return "", false
	}
	return "", true
}

func bearer(r *http.Request) string {
	h := r.Header.Get("Authorization")
	if len(h) > 7 && strings.EqualFold(h[:7], "bearer ") {
		return normalizeToken(strings.TrimSpace(h[7:]))
	}
	return ""
}

// normalizeToken 兼容 appdpi c0596ca 的已知缺陷：HTTP 请求的 Authorization
// 头缺少结尾 CRLF，值会与下一行 "Connection: close" 粘在一起。
// 正常客户端不受影响；上游修复后可以删除本函数。
func normalizeToken(v string) string {
	lower := strings.ToLower(v)
	if i := strings.LastIndex(lower, "connection:"); i >= 0 {
		if rest := strings.TrimSpace(lower[i+len("connection:"):]); rest == "close" || rest == "keep-alive" {
			return strings.TrimSpace(v[:i])
		}
	}
	return v
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}
