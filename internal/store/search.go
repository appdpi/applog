package store

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
)

// SearchItem 是全局搜索的一个可点击对象；Kind/Key 与画像路由一一对应。
type SearchItem struct {
	Kind     string `json:"kind"` // app / device / domain / peer
	Key      string `json:"key"`  // 画像 key：应用 ID、内网 IP、域名、对端 IP
	Title    string `json:"title"`
	Subtitle string `json:"subtitle,omitempty"`
}

// SearchObjects 在已建画像的实体中搜索：应用、内网设备、域名、对端。
// limit 为每个类别最多返回条数；结果按 app → device → domain → peer 排列。
// kinds 为空表示搜索全部类别；传入时只搜索指定类别（供筛选框联想按字段限定范围）。
func (s *Store) SearchObjects(ctx context.Context, query string, limit int, kinds ...string) ([]SearchItem, error) {
	query = strings.TrimSpace(query)
	if query == "" {
		return []SearchItem{}, nil
	}
	if limit <= 0 {
		limit = 8
	}
	if limit > 20 {
		limit = 20
	}
	wanted := map[string]bool{}
	for _, kind := range kinds {
		if kind != "" {
			wanted[kind] = true
		}
	}
	all := len(wanted) == 0
	out := make([]SearchItem, 0, limit*4)
	if all || wanted["app"] {
		if err := s.searchApps(ctx, query, limit, &out); err != nil {
			return nil, err
		}
	}
	if all || wanted["device"] {
		if err := s.searchDevices(ctx, query, limit, &out); err != nil {
			return nil, err
		}
	}
	if all || wanted["domain"] {
		if err := s.searchDomains(ctx, query, limit, &out); err != nil {
			return nil, err
		}
	}
	if all || wanted["peer"] {
		if err := s.searchPeers(ctx, query, limit, &out); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// ResolveAppByName 按精确应用名（英文 name 或中文 name_zh，忽略大小写）解析应用 ID。
func (s *Store) ResolveAppByName(ctx context.Context, name string) (int64, bool, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return 0, false, nil
	}
	var id int64
	err := s.pool.QueryRow(ctx, `
		SELECT app_id FROM apps
		WHERE lower(name) = lower($1) OR lower(name_zh) = lower($1)
		ORDER BY last_seen DESC
		LIMIT 1`, name).Scan(&id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return 0, false, nil
		}
		return 0, false, fmt.Errorf("解析应用名称: %w", err)
	}
	return id, true, nil
}

func (s *Store) searchApps(ctx context.Context, query string, limit int, out *[]SearchItem) error {
	rows, err := s.pool.Query(ctx, `
		SELECT app_id, COALESCE(name,''), COALESCE(name_zh,''), COALESCE(category,'')
		FROM apps
		WHERE position(lower($1) IN lower(COALESCE(name,''))) > 0
		   OR position(lower($1) IN lower(COALESCE(name_zh,''))) > 0
		   OR app_id::text = $1
		   OR position(lower($1) IN app_id::text) > 0
		ORDER BY CASE
			WHEN app_id::text = $1 THEN 0
			WHEN lower(COALESCE(name_zh,'')) = lower($1) OR lower(COALESCE(name,'')) = lower($1) THEN 1
			WHEN left(lower(COALESCE(name_zh,'')), length($1)) = lower($1)
			  OR left(lower(COALESCE(name,'')), length($1)) = lower($1) THEN 2
			ELSE 3 END,
			last_seen DESC
		LIMIT $2`, query, limit)
	if err != nil {
		return fmt.Errorf("搜索应用: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var name, nameZh, category string
		if err := rows.Scan(&id, &name, &nameZh, &category); err != nil {
			return err
		}
		title := nameZh
		if title == "" {
			title = name
		}
		if title == "" {
			title = "应用 #" + strconv.FormatInt(id, 10)
		}
		parts := []string{"应用 #" + strconv.FormatInt(id, 10)}
		if category != "" {
			parts = append(parts, category)
		}
		if nameZh != "" && name != "" && !strings.EqualFold(name, nameZh) {
			parts = append(parts, name)
		}
		*out = append(*out, SearchItem{
			Kind: "app", Key: strconv.FormatInt(id, 10), Title: title,
			Subtitle: strings.Join(parts, " · "),
		})
	}
	return rows.Err()
}

func (s *Store) searchDevices(ctx context.Context, query string, limit int, out *[]SearchItem) error {
	rows, err := s.pool.Query(ctx, `
		WITH matched AS (
			SELECT DISTINCT ON (dev) dev, COALESCE(hostname,'') AS hostname,
			       COALESCE(mac,'') AS mac, last_ts
			FROM device_assets
			WHERE position(lower($1) IN lower(dev)) > 0
			   OR position(lower($1) IN lower(COALESCE(hostname,''))) > 0
			   OR position(lower($1) IN lower(COALESCE(mac,''))) > 0
			ORDER BY dev, last_ts DESC
		)
		SELECT dev, hostname, mac FROM matched
		ORDER BY CASE
			WHEN lower(dev) = lower($1) THEN 0
			WHEN left(lower(dev), length($1)) = lower($1) THEN 1
			ELSE 2 END,
			last_ts DESC
		LIMIT $2`, query, limit)
	if err != nil {
		return fmt.Errorf("搜索内网设备: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var dev, hostname, mac string
		if err := rows.Scan(&dev, &hostname, &mac); err != nil {
			return err
		}
		parts := []string{"内网设备"}
		if hostname != "" {
			parts = append(parts, hostname)
		}
		if mac != "" {
			parts = append(parts, mac)
		}
		*out = append(*out, SearchItem{
			Kind: "device", Key: dev, Title: dev,
			Subtitle: strings.Join(parts, " · "),
		})
	}
	return rows.Err()
}

func (s *Store) searchDomains(ctx context.Context, query string, limit int, out *[]SearchItem) error {
	rows, err := s.pool.Query(ctx, `
		SELECT d.domain,
		       COALESCE(NULLIF(a.name_zh,''), NULLIF(a.name,''), NULLIF(d.app_name,''), '')
		FROM domains d LEFT JOIN apps a ON a.app_id = d.app_id
		WHERE position(lower($1) IN lower(d.domain)) > 0
		ORDER BY CASE
			WHEN lower(d.domain) = lower($1) THEN 0
			WHEN left(lower(d.domain), length($1)) = lower($1) THEN 1
			ELSE 2 END,
			d.last_seen DESC NULLS LAST
		LIMIT $2`, query, limit)
	if err != nil {
		return fmt.Errorf("搜索域名: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var domain, appName string
		if err := rows.Scan(&domain, &appName); err != nil {
			return err
		}
		parts := []string{"域名"}
		if appName != "" && !strings.EqualFold(appName, "unknown") {
			parts = append(parts, "应用 "+appName)
		}
		*out = append(*out, SearchItem{
			Kind: "domain", Key: domain, Title: domain,
			Subtitle: strings.Join(parts, " · "),
		})
	}
	return rows.Err()
}

func (s *Store) searchPeers(ctx context.Context, query string, limit int, out *[]SearchItem) error {
	rows, err := s.pool.Query(ctx, `
		WITH matched AS (
			SELECT DISTINCT ON (peer) peer, COALESCE(country,'') AS country,
			       COALESCE(province,'') AS province, COALESCE(city,'') AS city,
			       COALESCE(isp,'') AS isp, last_ts
			FROM peer_geo
			WHERE position(lower($1) IN lower(peer)) > 0
			ORDER BY peer, last_ts DESC
		)
		SELECT peer, country, province, city, isp FROM matched
		ORDER BY CASE
			WHEN lower(peer) = lower($1) THEN 0
			WHEN left(lower(peer), length($1)) = lower($1) THEN 1
			ELSE 2 END,
			last_ts DESC
		LIMIT $2`, query, limit)
	if err != nil {
		return fmt.Errorf("搜索对端: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var peer, country, province, city, isp string
		if err := rows.Scan(&peer, &country, &province, &city, &isp); err != nil {
			return err
		}
		parts := []string{"对端"}
		for _, value := range []string{country, province, city, isp} {
			if value != "" {
				parts = append(parts, value)
			}
		}
		*out = append(*out, SearchItem{
			Kind: "peer", Key: peer, Title: peer,
			Subtitle: strings.Join(parts, " · "),
		})
	}
	return rows.Err()
}
