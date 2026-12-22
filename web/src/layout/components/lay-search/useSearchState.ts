import { ref } from "vue";

/** 顶栏搜索按钮与搜索弹窗共享的状态，避免响应式切换时出现两个弹窗。 */
const show = ref(false);

export function useSearchState() {
  return { show };
}
