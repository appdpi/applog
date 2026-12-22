import type { ProfileSection } from "@/api/applog";

/** 图表右上角滑块的中文短标签；按 section key 固定，避免后端标题过长撑破卡片。 */
const SECTION_LABELS: Record<string, string> = {
  "device-apps": "应用",
  "device-domains": "域名",
  "device-peers": "对端",
  "device-protocols": "协议",
  "device-ports": "端口",
  "app-domains": "域名",
  "app-peers": "对端",
  "app-protocols": "协议",
  "app-ports": "端口",
  "app-devices": "设备",
  "peer-devices": "设备",
  "peer-apps": "应用",
  "peer-protocols": "协议",
  "peer-ports": "端口",
  "domain-status": "应答状态",
  "domain-qtypes": "查询类型",
  "domain-clients": "客户端",
  "domain-upstreams": "上游 DNS",
  "domain-answers": "应答 IP"
};

/** 趋势图滑块标签：同一张卡里切换不同口径的折线。 */
const TREND_LABELS: Record<string, string> = {
  "device-trend": "流量",
  "device-app-trend": "应用",
  "device-category-trend": "分类",
  "peer-trend": "流量",
  "app-trend-bytes": "流量",
  "app-trend-packets": "包流数",
  "domain-queries": "查询量",
  "domain-quality": "质量"
};

export function sectionLabel(section: ProfileSection): string {
  return SECTION_LABELS[section.key] ?? section.title.replace(/构成|趋势|分布|TopN/g, "").trim();
}

export function trendLabel(section: ProfileSection): string {
  return TREND_LABELS[section.key] ?? sectionLabel(section);
}
