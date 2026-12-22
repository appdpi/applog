package store

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/suling/applog/internal/config"
)

const serviceEndpointSettingsKey = "service_endpoints"

var ingestSink = struct {
	Ports []int
	IPs   []string
}{}

// SetIngestSink 记录采集端视角下 applog 的服务端点，用于排除访问
// applog 服务端点的会话。端点由 APPLOG_SERVICE_ENDPOINTS 显式配置。
func (s *Store) SetIngestSink(endpoints []config.ServiceEndpoint) {
	ports := make([]int, 0, len(endpoints))
	ips := make([]string, 0, len(endpoints))
	for _, endpoint := range endpoints {
		if endpoint.IP == "" || endpoint.Port <= 0 {
			continue
		}
		ports = append(ports, endpoint.Port)
		ips = append(ips, endpoint.IP)
	}
	ingestSink.Ports = ports
	ingestSink.IPs = ips
}

// DetectLocalIPs 返回本机所有非回环 IPv4 地址，仅作为未配置服务端点时的
// 开发环境回退；容器部署应显式配置 APPLOG_SERVICE_ENDPOINTS。
func DetectLocalIPs() []string {
	out := []string{}
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		return out
	}
	for _, addr := range addrs {
		ipnet, ok := addr.(*net.IPNet)
		if !ok || ipnet.IP.IsLoopback() {
			continue
		}
		if v4 := ipnet.IP.To4(); v4 != nil {
			out = append(out, v4.String())
		}
	}
	return out
}

// exclusionEnabled 读取「查询界面」里的排除开关（每次读一条配置，成本可忽略）。
func (s *Store) exclusionEnabled(ctx context.Context) bool {
	var raw []byte
	if err := s.pool.QueryRow(ctx, `SELECT value FROM app_settings WHERE key = 'query'`).Scan(&raw); err != nil {
		return false
	}
	return strings.Contains(string(raw), `"exclude_ingest": true`) || strings.Contains(string(raw), `"exclude_ingest":true`)
}

// ingestExcludedExpr 返回"该行是否属于 applog 服务端点流量"的 SQL 表达式。
// 参数 $n 为端口数组、$n+1 为 IP 数组，按 (端口, IP) 成对匹配。
func ingestExcludedExpr(portArg, ipArg int) string {
	return fmt.Sprintf("COALESCE((dport, peer) IN (SELECT port, peer FROM unnest($%d::int[], $%d::text[]) AS e(port, peer)), false)", portArg, ipArg)
}

// exclusionArgs 返回排除表达式需要的参数（端口数组、IP 数组）。
func exclusionArgs() ([]int, []string) {
	return append([]int(nil), ingestSink.Ports...), append([]string(nil), ingestSink.IPs...)
}

// RebuildExclusionAggregates 按当前服务端点排除口径重算近 7 天聚合。
func (s *Store) RebuildExclusionAggregates(ctx context.Context, now time.Time) error {
	if err := s.RebuildQoE(ctx, now.Add(-7*24*time.Hour), now.UTC().Truncate(time.Minute).Add(time.Minute)); err != nil {
		return fmt.Errorf("重算 QoE 聚合: %w", err)
	}
	if err := s.RebuildSessionAgg(ctx, now.Add(-7*24*time.Hour), now.UTC().Truncate(time.Hour).Add(time.Hour)); err != nil {
		return fmt.Errorf("重算会话聚合: %w", err)
	}
	return nil
}

// EnsureServiceEndpointExclusion 在服务端点配置发生变化后重算近 7 天聚合。
// applog 主进程调用；applog-mcp 只读，不触发重算。
func (s *Store) EnsureServiceEndpointExclusion(ctx context.Context) (changed, rebuilt bool, err error) {
	fingerprint, err := serviceEndpointFingerprint()
	if err != nil {
		return false, false, err
	}
	if len(fingerprint) == 0 {
		return false, false, nil
	}
	var previous []byte
	err = s.pool.QueryRow(ctx, `SELECT value FROM app_settings WHERE key = $1`, serviceEndpointSettingsKey).Scan(&previous)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return false, false, fmt.Errorf("读取服务端点配置指纹: %w", err)
	}
	if err == nil && bytes.Equal(previous, fingerprint) {
		return false, false, nil
	}
	settings, err := s.GetQuerySettings(ctx)
	if err != nil {
		return false, false, err
	}
	if settings.ExcludeIngest {
		if err := s.RebuildExclusionAggregates(ctx, time.Now()); err != nil {
			return false, false, err
		}
		rebuilt = true
	}
	if _, err := s.pool.Exec(ctx,
		`INSERT INTO app_settings (key, value, updated_at)
		 VALUES ($1, $2, now())
		 ON CONFLICT (key) DO UPDATE SET value=EXCLUDED.value, updated_at=now()`,
		serviceEndpointSettingsKey, fingerprint); err != nil {
		return false, false, fmt.Errorf("保存服务端点配置指纹: %w", err)
	}
	return true, rebuilt, nil
}

// serviceEndpointFingerprint 返回与端点顺序无关、可用于比较的 JSON 指纹。
func serviceEndpointFingerprint() ([]byte, error) {
	ports, ips := exclusionArgs()
	if len(ports) == 0 || len(ips) == 0 {
		return nil, nil
	}
	if len(ports) != len(ips) {
		return nil, fmt.Errorf("服务端点端口与 IP 数量不一致")
	}
	endpoints := make([]string, 0, len(ports))
	for i := range ports {
		endpoints = append(endpoints, net.JoinHostPort(ips[i], strconv.Itoa(ports[i])))
	}
	sort.Strings(endpoints)
	return json.Marshal(endpoints)
}
