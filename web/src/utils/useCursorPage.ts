import { ref, type Ref } from "vue";

export interface CursorPage<T> {
  rows: T[];
  next_cursor: string;
  has_more: boolean;
}

/**
 * vxe-table + keyset（next_cursor）分页的公共状态。
 * 只保留游标栈用于“上一页”，不会一次拉全量。
 */
export function useCursorPage<T>(
  fetcher: (cursor: string) => Promise<CursorPage<T>>,
  pageSize: Ref<number>
) {
  const rows = ref([]) as Ref<T[]>;
  const loading = ref(false);
  const page = ref(1);
  const cursor = ref("");
  const cursorStack = ref<string[]>([""]);
  const nextCursor = ref("");
  const hasMore = ref(false);

  async function fetchPage() {
    loading.value = true;
    try {
      const res = await fetcher(cursor.value);
      rows.value = res?.rows ?? [];
      nextCursor.value = res?.next_cursor ?? "";
      hasMore.value = Boolean(res?.has_more);
    } catch {
      rows.value = [];
      nextCursor.value = "";
      hasMore.value = false;
    } finally {
      loading.value = false;
    }
  }

  function reset() {
    page.value = 1;
    cursor.value = "";
    cursorStack.value = [""];
    nextCursor.value = "";
    hasMore.value = false;
    void fetchPage();
  }

  function next() {
    if (!hasMore.value || !nextCursor.value || loading.value) return;
    cursorStack.value.push(nextCursor.value);
    cursor.value = nextCursor.value;
    page.value += 1;
    void fetchPage();
  }

  function prev() {
    if (page.value <= 1 || loading.value) return;
    page.value -= 1;
    cursor.value = cursorStack.value[page.value - 1] ?? "";
    void fetchPage();
  }

  function handlePageSize() {
    reset();
  }

  return {
    rows,
    loading,
    page,
    pageSize,
    hasMore,
    fetchPage,
    reset,
    next,
    prev,
    handlePageSize
  };
}
