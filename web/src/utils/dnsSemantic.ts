/** DNS 结果语义色与短标签：多个页面共用，避免各页各写一套导致颜色不一致。 */

const RCODE_SHORT: Record<string, string> = {
  "0": "NOERROR",
  "1": "FORMERR",
  "2": "SERVFAIL",
  "3": "NXDOMAIN",
  "4": "NOTIMP",
  "5": "REFUSED"
};

export function rcodeShort(value?: number | string): string {
  const key = String(value ?? "");
  return RCODE_SHORT[key] ?? (key ? `RCODE ${key}` : "无返回值");
}

/** 0 成功绿、2 服务失败红、1/3 格式或不存在金、5 拒绝橙、4 未实现紫、缺失灰。 */
export function rcodeColor(value?: number | string): string {
  switch (String(value ?? "")) {
    case "0":
      return "var(--rp-foam)";
    case "2":
      return "var(--rp-love)";
    case "1":
    case "3":
      return "var(--rp-gold)";
    case "5":
      return "var(--rp-rose)";
    case "":
      return "var(--rp-hl-med)";
    default:
      return "var(--rp-c3)";
  }
}

export function statusShort(key?: string): string {
  const map: Record<string, string> = {
    ok: "成功",
    pending: "无方向",
    nxdomain: "NXDOMAIN",
    servfail: "SERVFAIL",
    timeout: "超时",
    refused: "REFUSED",
    other: "其他"
  };
  return map[String(key ?? "")] ?? (String(key ?? "") || "无标记");
}

/** 成功绿、无方向灰、NX 金、故障/超时红、拒绝橙、其他紫。 */
export function statusColor(key?: string): string {
  switch (String(key ?? "")) {
    case "ok":
      return "var(--rp-foam)";
    case "pending":
      return "var(--rp-hl-med)";
    case "nxdomain":
      return "var(--rp-gold)";
    case "servfail":
    case "timeout":
      return "var(--rp-love)";
    case "refused":
      return "var(--rp-rose)";
    default:
      return "var(--rp-c3)";
  }
}
