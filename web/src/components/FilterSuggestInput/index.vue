<script setup lang="ts">
import { computed } from "vue";
import {
  searchObjects,
  type GlobalSearchItem,
  type GlobalSearchKind
} from "@/api/applog";

defineOptions({ name: "FilterSuggestInput" });

interface Suggestion extends GlobalSearchItem {
  /** el-autocomplete 回填到输入框的值。 */
  value: string;
}

const props = withDefaults(
  defineProps<{
    modelValue?: string;
    kind?: GlobalSearchKind;
    placeholder?: string;
    clearable?: boolean;
  }>(),
  {
    modelValue: "",
    kind: undefined,
    placeholder: "",
    clearable: true
  }
);

const emit = defineEmits<{
  "update:modelValue": [value: string];
  select: [item: GlobalSearchItem];
}>();

const value = computed({
  get: () => props.modelValue ?? "",
  set: v => emit("update:modelValue", v)
});

let requestSeq = 0;

/** 联想按字段限定类别，避免 IP 输入框返回应用/域名等无关结果。 */
function fetchSuggestions(queryString: string, cb: (items: Suggestion[]) => void) {
  const seq = ++requestSeq;
  const q = queryString.trim();
  if (!q || !props.kind) {
    cb([]);
    return;
  }
  void searchObjects(q, 8, props.kind)
    .then(res => {
      if (seq !== requestSeq) return;
      cb(
        (res?.items ?? []).map(item => ({
          ...item,
          value:
            item.kind === "app" && item.title && !item.title.startsWith("应用 #")
              ? item.title
              : item.key
        }))
      );
    })
    .catch(() => {
      if (seq === requestSeq) cb([]);
    });
}

function handleSelect(item: Suggestion) {
  emit("select", item);
}
</script>

<template>
  <el-autocomplete
    v-model="value"
    :fetch-suggestions="fetchSuggestions"
    :debounce="250"
    :placeholder="placeholder"
    :clearable="clearable"
    value-key="value"
    popper-class="filter-suggest-popper"
    @select="handleSelect"
  >
    <template #default="{ item }">
      <div class="filter-suggest-item">
        <span class="filter-suggest-title">{{ item.title }}</span>
        <span v-if="item.subtitle" class="filter-suggest-subtitle">{{ item.subtitle }}</span>
      </div>
    </template>
  </el-autocomplete>
</template>

<style lang="scss" scoped>
.filter-suggest-item {
  display: flex;
  flex-direction: column;
  gap: 1px;
  line-height: 1.35;
}

.filter-suggest-title {
  overflow: hidden;
  font-size: 13px;
  color: var(--rp-text);
  text-overflow: ellipsis;
  white-space: nowrap;
}

.filter-suggest-subtitle {
  overflow: hidden;
  font-size: 11px;
  color: var(--rp-subtle);
  text-overflow: ellipsis;
  white-space: nowrap;
}
</style>

<style lang="scss">
.filter-suggest-popper {
  min-width: 280px !important;
  max-width: 440px;
}

.filter-suggest-popper .el-autocomplete-suggestion__list {
  padding: 4px 0;
}

.filter-suggest-popper .el-autocomplete-suggestion li {
  height: auto;
  padding: 6px 12px;
  line-height: 1.35;
}

.filter-suggest-popper .el-autocomplete-suggestion li.highlighted {
  background: var(--rp-hl-low);
}
</style>
