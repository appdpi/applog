<script setup lang="ts">
import { computed } from "vue";

defineOptions({ name: "AppPager" });

const props = withDefaults(
  defineProps<{
    page: number;
    pageSize: number;
    pageSizes?: number[];
    total?: number;
    count?: number;
    hasMore?: boolean;
    mode?: "offset" | "cursor";
  }>(),
  {
    pageSizes: () => [20, 50, 100],
    total: 0,
    count: 0,
    hasMore: false,
    mode: "offset"
  }
);

const emit = defineEmits<{
  prev: [];
  next: [];
  "size-change": [size: number];
  "page-change": [page: number];
}>();

const pageCount = computed(() =>
  props.mode === "offset"
    ? Math.max(1, Math.ceil(props.total / props.pageSize))
    : props.page
);

const pages = computed(() => {
  if (props.mode !== "offset") return [];
  const total = pageCount.value;
  const start = Math.max(1, props.page - 2);
  const end = Math.min(total, start + 4);
  const list: number[] = [];
  for (let i = Math.max(1, end - 4); i <= end; i++) list.push(i);
  return list;
});

function changeSize(value: number) {
  emit("size-change", value);
}
</script>

<template>
  <div class="app-pager">
    <span class="app-pager-info">
      <template v-if="mode === 'offset'">共 {{ total }} 条记录</template>
      <template v-else>
        第 {{ page }} 页 · 本页 {{ count }} 条{{
          hasMore ? " · 还有更多" : " · 已到末尾"
        }}
      </template>
    </span>
    <el-select
      class="app-pager-size"
      :model-value="pageSize"
      size="small"
      @change="changeSize"
    >
      <el-option
        v-for="size in pageSizes"
        :key="size"
        :value="size"
        :label="`${size} 条/页`"
      />
    </el-select>
    <button
      class="app-pager-btn"
      type="button"
      :disabled="page <= 1"
      @click="emit('prev')"
    >
      ‹
    </button>
    <button
      v-for="item in pages"
      :key="item"
      type="button"
      class="app-pager-btn"
      :class="{ 'is-current': item === page }"
      @click="item === page ? null : emit('page-change', item)"
    >
      {{ item }}
    </button>
    <span v-if="mode === 'cursor'" class="app-pager-btn is-current">
      {{ page }}
    </span>
    <button
      class="app-pager-btn"
      type="button"
      :disabled="mode === 'offset' ? page >= pageCount : !hasMore"
      @click="emit('next')"
    >
      ›
    </button>
    <span v-if="mode === 'offset' && pageCount > 1" class="app-pager-total">
      / {{ pageCount }}
    </span>
  </div>
</template>

<style scoped>
.app-pager {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
  align-items: center;
  justify-content: flex-end;
  padding: 10px 0;
  border-top: 1px solid var(--app-border);
}

.app-pager-info {
  font-size: 12px;
  color: var(--app-muted);
}

.app-pager-size {
  width: 104px;
}

.app-pager-btn {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  min-width: 28px;
  height: 28px;
  padding: 0 6px;
  font-size: 12px;
  color: var(--app-text-secondary);
  cursor: pointer;
  background: var(--app-card);
  border: 1px solid var(--app-border);
  border-radius: 6px;
}

.app-pager-btn:hover:not(:disabled) {
  color: var(--app-primary);
  border-color: var(--app-primary);
}

.app-pager-btn:disabled {
  color: #bfbfbf;
  cursor: not-allowed;
  background: var(--app-card-soft);
}

.app-pager-btn.is-current {
  color: var(--app-primary);
  border-color: var(--app-primary);
}

.app-pager-total {
  font-size: 12px;
  color: var(--app-muted);
}
</style>
