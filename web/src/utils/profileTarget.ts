import type { Router } from "vue-router";
import type { LocationQueryRaw, RouteLocationNamedRaw } from "vue-router";

export type ProfileKind = "device" | "app" | "domain" | "peer";

/**
 * 画像路由的唯一入口。key 分别对应：设备 IP、应用 ID、域名、对端 IP。
 * 页面传入当前查询窗口，新标签页打开后保持同一时间/发送端上下文。
 */
export function profileTarget(
  kind: ProfileKind,
  key: string | number,
  query: LocationQueryRaw = {}
): RouteLocationNamedRaw {
  const value = String(key);
  switch (kind) {
    case "app":
      return { name: "AppProfile", params: { id: value }, query };
    case "domain":
      return { name: "DomainProfile", params: { qname: value }, query };
    case "peer":
      return { name: "PeerProfile", params: { ip: value }, query };
    case "device":
    default:
      return { name: "DeviceProfile", params: { dev: value }, query };
  }
}

/** 图表图形点击用：保留当前页，在新标签打开画像。 */
export function openProfileTab(
  router: Router,
  kind: ProfileKind,
  key: string | number | undefined | null,
  query: LocationQueryRaw = {}
): void {
  if (key === undefined || key === null || key === "") return;
  const href = router.resolve(profileTarget(kind, key, query)).href;
  window.open(href, "_blank", "noopener,noreferrer");
}

/** 列出图表数据项的实体画像类型；非对象维度返回 undefined。 */
export function profileKindOfDim(dim: string): ProfileKind | undefined {
  switch (dim) {
    case "app":
      return "app";
    case "dev":
    case "device":
      return "device";
    case "domain":
      return "domain";
    case "peer":
      return "peer";
    default:
      return undefined;
  }
}

export function profileKeyOfDim(dim: string, row: { key?: string; label?: string; app_id?: number }): string {
  if (dim === "app") return String(row.app_id ?? row.key ?? "");
  return String(row.key ?? row.label ?? "");
}
