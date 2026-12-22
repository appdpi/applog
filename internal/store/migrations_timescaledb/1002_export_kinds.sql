-- 后台导出新增域名情报、策略事件、内网设备；保留归档类型。
-- 1001 基线会随原生迁移重新生成，1002 保证已部署的 Timescale 库也能升级。
ALTER TABLE export_jobs DROP CONSTRAINT IF EXISTS export_jobs_kind_check;
ALTER TABLE export_jobs ADD CONSTRAINT export_jobs_kind_check
    CHECK (kind IN ('top','sessions','dns','archive','domain-intel','traffic','devices'));
