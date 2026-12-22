-- appdpi DNS response 的全量 A/AAAA 应答与逐 IP 地理（answer_ips）。
-- 只增可选列；没有该字段的历史行保持 NULL，不影响既有 a/aaaa 读取与回退。
ALTER TABLE dns_events ADD COLUMN IF NOT EXISTS answer_ips jsonb;
