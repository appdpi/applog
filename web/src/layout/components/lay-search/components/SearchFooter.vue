<script setup lang="ts">
import { useNav } from "@/layout/hooks/useNav";

withDefaults(defineProps<{ total?: number }>(), {
  total: 0
});

const { device } = useNav();
</script>

<template>
  <div class="search-footer">
    <span class="search-footer-item">
      <kbd>Enter</kbd>
      <span>确认</span>
    </span>
    <span class="search-footer-item">
      <kbd>↑</kbd>
      <kbd>↓</kbd>
      <span>切换</span>
    </span>
    <span class="search-footer-item">
      <kbd>Esc</kbd>
      <span>关闭</span>
    </span>
    <p v-if="device !== 'mobile' && total > 0" class="search-footer-total">
      {{ `${total} 个结果` }}
    </p>
  </div>
</template>

<style lang="scss" scoped>
.search-footer {
  display: flex;
  gap: 16px;
  align-items: center;
  min-height: 42px;
  padding: 0 16px;
  color: var(--rp-subtle);
  background: var(--rp-overlay);
  border-top: 1px solid var(--rp-line);
  font-size: 11px;
}

.search-footer-item {
  display: inline-flex;
  gap: 5px;
  align-items: center;
  white-space: nowrap;

  kbd {
    display: inline-flex;
    align-items: center;
    justify-content: center;
    min-width: 20px;
    height: 20px;
    padding: 0 5px;
    color: var(--rp-subtle);
    background: var(--rp-surface);
    border: 1px solid var(--rp-line);
    border-radius: 4px;
    font-family: var(--rp-font-mono);
    font-size: 10px;
    line-height: 1;
    box-shadow: 0 1px 0 var(--rp-line);
  }
}

.search-footer-total {
  margin-left: auto;
  color: var(--rp-subtle);
}
</style>
