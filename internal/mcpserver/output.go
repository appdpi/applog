package mcpserver

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// ToolOutput 是所有 MCP 工具的统一返回包络。
type ToolOutput struct {
	Data any          `json:"data"`
	Meta ResponseMeta `json:"meta"`
}

// ResponseMeta 提供时间范围、采样口径、分页与裁剪信息。
type ResponseMeta struct {
	From        string   `json:"from,omitempty"`
	To          string   `json:"to,omitempty"`
	Interval    string   `json:"interval,omitempty"`
	Sender      string   `json:"sender,omitempty"`
	Sampled     bool     `json:"sampled"`
	Sampling    any      `json:"sampling,omitempty"`
	RowCount    int      `json:"row_count,omitempty"`
	Total       *int64   `json:"total,omitempty"`
	Page        int      `json:"page,omitempty"`
	Limit       int      `json:"limit,omitempty"`
	HasMore     bool     `json:"has_more,omitempty"`
	NextCursor  string   `json:"next_cursor,omitempty"`
	Truncated   bool     `json:"truncated"`
	Warnings    []string `json:"warnings,omitempty"`
	QueryMS     int64    `json:"query_ms"`
	LastIngest  string   `json:"last_ingest_at,omitempty"`
	IngestLagMS *int64   `json:"ingest_lag_ms,omitempty"`
}

func formatTime(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339)
}

// parseRange 解析 [from, to) 时间窗口；缺省最近 24 小时，并强制最大跨度。
func parseRange(now time.Time, fromS, toS string, maxDays int) (time.Time, time.Time, error) {
	now = now.UTC()
	to := now
	from := to.Add(-24 * time.Hour)
	if v := strings.TrimSpace(toS); v != "" {
		t, err := parseArgTime(v)
		if err != nil {
			return from, to, fmt.Errorf("to 参数非法: %v", err)
		}
		to = t
	}
	if v := strings.TrimSpace(fromS); v != "" {
		t, err := parseArgTime(v)
		if err != nil {
			return from, to, fmt.Errorf("from 参数非法: %v", err)
		}
		from = t
	}
	if !from.Before(to) {
		return from, to, errors.New("from 必须早于 to")
	}
	if maxDays < 1 {
		maxDays = 1
	}
	if to.Sub(from) > time.Duration(maxDays)*24*time.Hour {
		return from, to, fmt.Errorf("查询范围超过 %d 天上限", maxDays)
	}
	if from.Year() < 2000 || to.Year() > 2100 {
		return from, to, errors.New("时间范围非法")
	}
	return from, to, nil
}

func parseArgTime(s string) (time.Time, error) {
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t.UTC(), nil
	}
	if t, err := time.Parse("2006-01-02 15:04:05", s); err == nil {
		return t.UTC(), nil
	}
	if t, err := time.Parse("2006-01-02", s); err == nil {
		return t.UTC(), nil
	}
	return time.Time{}, errors.New("需要 RFC3339 时间（如 2026-12-16T08:00:00Z）")
}

func encodeCursor(ts time.Time, id int64) string {
	if id <= 0 || ts.IsZero() {
		return ""
	}
	return base64.RawURLEncoding.EncodeToString([]byte(fmt.Sprintf("%d:%d", ts.UnixNano(), id)))
}

func decodeCursor(s string) (time.Time, int64, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return time.Time{}, 0, nil
	}
	raw, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil {
		return time.Time{}, 0, errors.New("cursor 非法")
	}
	nsPart, idPart, ok := strings.Cut(string(raw), ":")
	if !ok {
		return time.Time{}, 0, errors.New("cursor 非法")
	}
	ns, err1 := strconv.ParseInt(nsPart, 10, 64)
	id, err2 := strconv.ParseInt(idPart, 10, 64)
	if err1 != nil || err2 != nil || ns <= 0 || id <= 0 {
		return time.Time{}, 0, errors.New("cursor 非法")
	}
	return time.Unix(0, ns).UTC(), id, nil
}

func decodeJSONValue(raw json.RawMessage) any {
	if len(raw) == 0 {
		return nil
	}
	var v any
	if err := json.Unmarshal(raw, &v); err != nil {
		return string(raw)
	}
	return v
}

func normalizeLimit(limit, def, max int) (int, error) {
	if limit == 0 {
		return def, nil
	}
	if limit < 0 {
		return 0, errors.New("limit 必须为正数")
	}
	if limit > max {
		limit = max
	}
	return limit, nil
}

func addWarning(meta *ResponseMeta, msg string) {
	for _, w := range meta.Warnings {
		if w == msg {
			return
		}
	}
	meta.Warnings = append(meta.Warnings, msg)
}

// fitToolOutput 在工具返回前强制响应预算；超限时优先减半数组，再截断长字符串。
func fitToolOutput(out ToolOutput, maxBytes int) ToolOutput {
	if maxBytes <= 0 {
		return out
	}
	buf, err := json.Marshal(out)
	if err != nil || len(buf) <= maxBytes {
		return out
	}
	raw, err := json.Marshal(out.Data)
	if err != nil {
		out.Data = map[string]any{"summary": "响应序列化失败"}
		out.Meta.Truncated = true
		return out
	}
	var data any
	if err := json.Unmarshal(raw, &data); err != nil {
		out.Data = map[string]any{"summary": "响应序列化失败"}
		out.Meta.Truncated = true
		return out
	}
	out.Meta.Truncated = true
	addWarning(&out.Meta, fmt.Sprintf("响应超过 %d 字节上限，数据已裁剪", maxBytes))
	for i := 0; i < 64; i++ {
		if len(buf) <= maxBytes {
			break
		}
		next, changed := shrinkArrays(data)
		if !changed {
			next, changed = shrinkStrings(data, 512)
		}
		if !changed {
			break
		}
		data = next
		out.Data = data
		if buf, err = json.Marshal(out); err != nil {
			break
		}
	}
	if err != nil || len(buf) > maxBytes {
		out.Data = map[string]any{"summary": "响应超过大小上限，数据已省略"}
		out.Meta.Truncated = true
	}
	return out
}

func shrinkArrays(v any) (any, bool) {
	switch x := v.(type) {
	case []any:
		changed := false
		for i := range x {
			if nv, ok := shrinkArrays(x[i]); ok {
				x[i] = nv
				changed = true
			}
		}
		if len(x) > 1 {
			keep := (len(x) + 1) / 2
			x = x[:keep]
			changed = true
		}
		return x, changed
	case map[string]any:
		changed := false
		for k, val := range x {
			if nv, ok := shrinkArrays(val); ok {
				x[k] = nv
				changed = true
			}
		}
		return x, changed
	default:
		return v, false
	}
}

func shrinkStrings(v any, maxLen int) (any, bool) {
	switch x := v.(type) {
	case string:
		runes := []rune(x)
		if len(runes) > maxLen {
			return string(runes[:maxLen]) + "...", true
		}
		return x, false
	case []any:
		changed := false
		for i := range x {
			if nv, ok := shrinkStrings(x[i], maxLen); ok {
				x[i] = nv
				changed = true
			}
		}
		return x, changed
	case map[string]any:
		changed := false
		for k, val := range x {
			if nv, ok := shrinkStrings(val, maxLen); ok {
				x[k] = nv
				changed = true
			}
		}
		return x, changed
	default:
		return v, false
	}
}
