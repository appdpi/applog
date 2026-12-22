import { ref, watch } from "vue";

export type ViewMode = "chart" | "table";

const storageKeyOf = (key: string) => `applog:view:${key}`;

/**
 * 「可视化 | 详细信息」视图模式：选择记忆到 localStorage，下次进入保持。
 * 每个板块用独立的 key（一般是路由名）。
 */
export function useViewMode(key: string, initial: ViewMode = "chart") {
  let start = initial;
  try {
    const saved = localStorage.getItem(storageKeyOf(key));
    if (saved === "chart" || saved === "table") start = saved;
  } catch {
    /* localStorage 不可用时用默认值 */
  }
  const mode = ref<ViewMode>(start);
  watch(mode, value => {
    try {
      localStorage.setItem(storageKeyOf(key), value);
    } catch {
      /* 忽略写入失败 */
    }
  });
  return mode;
}
