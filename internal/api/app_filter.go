package api

import (
	"context"
	"strconv"
	"strings"
)

// appFilterID 解析 app_id 筛选：数字直接作为应用 ID；非数字按精确应用名
// （英文 name 或中文 name_zh）解析为 ID。找不到精确名称时返回 -1，表示空结果。
func (s *Server) appFilterID(ctx context.Context, raw string) (int64, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return 0, nil
	}
	if id, err := strconv.ParseInt(raw, 10, 64); err == nil {
		if id > 0 {
			return id, nil
		}
		return 0, nil
	}
	id, ok, err := s.st.ResolveAppByName(ctx, raw)
	if err != nil {
		return 0, err
	}
	if !ok {
		return -1, nil
	}
	return id, nil
}
