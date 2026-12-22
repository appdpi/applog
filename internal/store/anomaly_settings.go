package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
)

// AnomalyThresholds 是异常中心的启发式阈值；默认值与历史硬编码一致。
type AnomalyThresholds struct {
	RetransPct           float64 `json:"retrans_pct"`
	RetransBaseMult      float64 `json:"retrans_base_mult"`
	RTTMissingMinFlows   int64   `json:"rtt_missing_min_flows"`
	RTTMissingPct        float64 `json:"rtt_missing_pct"`
	RTTMinUS             int64   `json:"rtt_min_us"`
	RTTBaseMult          float64 `json:"rtt_base_mult"`
	DNSMinQueries        int64   `json:"dns_min_queries"`
	DNSTimeoutPct        float64 `json:"dns_timeout_pct"`
	DNSP95MS             float64 `json:"dns_p95_ms"`
	UpstreamMinResponses int64   `json:"upstream_min_responses"`
	UpstreamTimeoutPct   float64 `json:"upstream_timeout_pct"`
	NXDomainMinHits      int64   `json:"nxdomain_min_hits"`
	NXDomainPct          float64 `json:"nxdomain_pct"`
	DNSPairingMin        float64 `json:"dns_pairing_min"`
	DNSNoErrorMin        float64 `json:"dns_noerror_min"`
	RSTPct               float64 `json:"rst_pct"`
}

// DefaultAnomalyThresholds 返回默认阈值。
func DefaultAnomalyThresholds() AnomalyThresholds {
	return AnomalyThresholds{
		RetransPct: 2, RetransBaseMult: 2,
		RTTMissingMinFlows: 500, RTTMissingPct: 80,
		RTTMinUS: 100000, RTTBaseMult: 2,
		DNSMinQueries: 100, DNSTimeoutPct: 5, DNSP95MS: 1000,
		UpstreamMinResponses: 50, UpstreamTimeoutPct: 10,
		NXDomainMinHits: 10, NXDomainPct: 20,
		DNSPairingMin: 0.9, DNSNoErrorMin: 0.8,
		RSTPct: 10,
	}
}

// LoadAnomalyThresholdsStrict 读取阈值；未配置返回默认值，存储或配置损坏时返回错误。
func (s *Store) LoadAnomalyThresholdsStrict(ctx context.Context) (AnomalyThresholds, error) {
	out := DefaultAnomalyThresholds()
	var raw []byte
	err := s.pool.QueryRow(ctx, `SELECT value FROM app_settings WHERE key='anomalies'`).Scan(&raw)
	if errors.Is(err, pgx.ErrNoRows) {
		return out, nil
	}
	if err != nil {
		return out, fmt.Errorf("读取异常阈值: %w", err)
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return DefaultAnomalyThresholds(), fmt.Errorf("解析异常阈值: %w", err)
	}
	return normalizeAnomalyThresholds(out), nil
}

// LoadAnomalyThresholds 读取阈值；缺省/损坏时回退默认值，供异步评估热路径使用。
func (s *Store) LoadAnomalyThresholds(ctx context.Context) AnomalyThresholds {
	out, err := s.LoadAnomalyThresholdsStrict(ctx)
	if err != nil {
		return DefaultAnomalyThresholds()
	}
	return out
}

func normalizeAnomalyThresholds(v AnomalyThresholds) AnomalyThresholds {
	d := DefaultAnomalyThresholds()
	if v.RetransPct <= 0 || v.RetransPct > 100 {
		v.RetransPct = d.RetransPct
	}
	if v.RetransBaseMult < 1 || v.RetransBaseMult > 20 {
		v.RetransBaseMult = d.RetransBaseMult
	}
	if v.RTTMissingMinFlows < 1 {
		v.RTTMissingMinFlows = d.RTTMissingMinFlows
	}
	if v.RTTMissingPct <= 0 || v.RTTMissingPct > 100 {
		v.RTTMissingPct = d.RTTMissingPct
	}
	if v.RTTMinUS < 1000 {
		v.RTTMinUS = d.RTTMinUS
	}
	if v.RTTBaseMult < 1 || v.RTTBaseMult > 20 {
		v.RTTBaseMult = d.RTTBaseMult
	}
	if v.DNSMinQueries < 1 {
		v.DNSMinQueries = d.DNSMinQueries
	}
	if v.DNSTimeoutPct <= 0 || v.DNSTimeoutPct > 100 {
		v.DNSTimeoutPct = d.DNSTimeoutPct
	}
	if v.DNSP95MS <= 0 {
		v.DNSP95MS = d.DNSP95MS
	}
	if v.UpstreamMinResponses < 1 {
		v.UpstreamMinResponses = d.UpstreamMinResponses
	}
	if v.UpstreamTimeoutPct <= 0 || v.UpstreamTimeoutPct > 100 {
		v.UpstreamTimeoutPct = d.UpstreamTimeoutPct
	}
	if v.NXDomainMinHits < 1 {
		v.NXDomainMinHits = d.NXDomainMinHits
	}
	if v.NXDomainPct <= 0 || v.NXDomainPct > 100 {
		v.NXDomainPct = d.NXDomainPct
	}
	if v.DNSPairingMin <= 0 || v.DNSPairingMin > 1 {
		v.DNSPairingMin = d.DNSPairingMin
	}
	if v.DNSNoErrorMin <= 0 || v.DNSNoErrorMin > 1 {
		v.DNSNoErrorMin = d.DNSNoErrorMin
	}
	if v.RSTPct <= 0 || v.RSTPct > 100 {
		v.RSTPct = d.RSTPct
	}
	return v
}

// SaveAnomalyThresholds 校验并保存阈值。
func (s *Store) SaveAnomalyThresholds(ctx context.Context, v AnomalyThresholds) error {
	if v.DNSPairingMin < 0 || v.DNSPairingMin > 1 || v.DNSNoErrorMin < 0 || v.DNSNoErrorMin > 1 {
		return errors.New("配对率/成功率阈值需要在 0–1 之间")
	}
	v = normalizeAnomalyThresholds(v)
	raw, _ := json.Marshal(v)
	_, err := s.pool.Exec(ctx, `INSERT INTO app_settings (key, value) VALUES ('anomalies', $1::jsonb)
		ON CONFLICT (key) DO UPDATE SET value=$1::jsonb`, string(raw))
	return err
}
