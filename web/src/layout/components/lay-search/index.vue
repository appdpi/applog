<script setup lang="ts">
import { onKeyStroke } from "@vueuse/core";
import SearchModal from "./components/SearchModal.vue";
import { useSearchState } from "./useSearchState";

const props = withDefaults(
  defineProps<{
    /** 窄屏只显示放大镜图标。 */
    compact?: boolean;
  }>(),
  { compact: false }
);

const { show } = useSearchState();

function handleSearch() {
  show.value = !show.value;
}

if (!props.compact) {
  onKeyStroke(["k", "K"], event => {
    if (event.ctrlKey || event.metaKey) {
      event.preventDefault();
      show.value = !show.value;
    }
  });
}
</script>

<template>
  <div
    class="command-search-wrap"
    :class="{ 'command-search-wrap--compact': compact }"
  >
    <button
      type="button"
      class="command-search"
      :class="{ 'command-search--compact': compact }"
      :aria-label="compact ? '打开搜索' : '全局搜索'"
      :title="compact ? '搜索（Ctrl K）' : undefined"
      @click="handleSearch"
    >
      <IconifyIconOffline icon="ri/search-line" class="command-search__icon" />
      <template v-if="!compact">
        <span class="command-search__placeholder">搜索页面 / 应用 / IP / 域名…</span>
        <kbd class="command-search__kbd">Ctrl K</kbd>
      </template>
    </button>
    <SearchModal v-if="!compact" v-model:value="show" />
  </div>
</template>
<style scoped>
.command-search-wrap {
  width: 100%;
}

.command-search {
  display: flex;
  align-items: center;
  gap: 8px;
  width: 100%;
  height: 32px;
  padding: 0 10px 0 12px;
  color: var(--rp-subtle);
  cursor: pointer;
  background: var(--rp-overlay);
  border: 1px solid var(--rp-line);
  border-radius: 999px;
  transition:
    border-color 0.15s ease,
    background 0.15s ease;
}

.command-search:hover {
  color: var(--rp-text);
  background: var(--rp-hl-low);
  border-color: var(--rp-hl-high);
}

.command-search__icon {
  flex: 0 0 auto;
  width: 15px;
  height: 15px;
}

.command-search__placeholder {
  flex: 1;
  overflow: hidden;
  font-size: 12px;
  text-align: left;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.command-search__kbd {
  flex: 0 0 auto;
  padding: 2px 6px;
  color: var(--rp-subtle);
  background: var(--rp-surface);
  border: 1px solid var(--rp-line);
  border-radius: 4px;
  font-family: var(--rp-font-mono);
  font-size: 10px;
  line-height: 1.2;
}

.command-search-wrap--compact {
  flex: none;
  width: auto;
}

.command-search--compact {
  justify-content: center;
  width: 32px;
  padding: 0;
  color: var(--rp-subtle);
  background: transparent;
  border-color: transparent;
  border-radius: 8px;
}

.command-search--compact:hover {
  color: var(--rp-text);
  background: var(--rp-hl-low);
  border-color: transparent;
}
</style>
