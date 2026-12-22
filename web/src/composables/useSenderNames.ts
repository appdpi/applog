import { ref } from "vue";
import { getDevices } from "@/api/applog";

// 发送端名称映射：全站共用一份缓存，避免每个页面各自请求 /devices。
// 查询/展示统一只显示名称；未配置名称时才回退到 sender。需要配置定位的
// 后台发送端/令牌管理页面单独显示原始 Sender 列。
const names = ref<Record<string, string>>({});
let started = false;

function ensureLoaded() {
  if (started) return;
  started = true;
  getDevices()
    .then(res => {
      const m: Record<string, string> = {};
      for (const row of res?.rows ?? []) {
        if (row.name) m[row.sender] = row.name;
      }
      names.value = m;
    })
    .catch(() => {
      started = false;
    });
}

export function useSenderNames() {
  ensureLoaded();
  const senderLabel = (sender?: string): string => {
    if (!sender) return "未知 sender";
    const name = names.value[sender];
    return name || sender;
  };
  const refresh = () => {
    started = false;
    ensureLoaded();
  };
  return { senderLabel, refresh };
}
