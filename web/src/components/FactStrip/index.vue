<script setup lang="ts">
defineOptions({ name: "FactStrip" });

export interface Fact {
  label: string;
  value: string;
  caption?: string;
  /** CSS 变量色，用于标签点。 */
  tint?: string;
}

withDefaults(
  defineProps<{
    facts: Fact[];
  }>(),
  {}
);
</script>

<template>
  <div v-if="facts.length" class="fact-strip">
    <div v-for="fact in facts" :key="fact.label" class="fact-card">
      <div class="fact-label">
        <i v-if="fact.tint" class="fact-dot" :style="{ background: fact.tint }" />
        <span>{{ fact.label }}</span>
      </div>
      <div class="fact-value" :title="fact.value">{{ fact.value }}</div>
      <div v-if="fact.caption" class="fact-caption" :title="fact.caption">{{ fact.caption }}</div>
    </div>
  </div>
</template>

<style scoped>
.fact-strip {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(150px, 1fr));
  gap: 12px;
}

.fact-card {
  display: flex;
  flex-direction: column;
  min-width: 0;
  min-height: 78px;
  padding: 10px 12px;
  background: var(--rp-surface);
  border: 1px solid var(--rp-line);
  border-radius: var(--rp-radius-card);
}

.fact-label {
  display: flex;
  gap: 6px;
  align-items: center;
  overflow: hidden;
  font-size: 10.5px;
  color: var(--rp-subtle);
  text-overflow: ellipsis;
  white-space: nowrap;
}

.fact-dot {
  flex: none;
  width: 5px;
  height: 5px;
  border-radius: 999px;
}

.fact-value {
  margin-top: 6px;
  overflow: hidden;
  font-size: 17px;
  font-weight: 650;
  line-height: 1.2;
  color: var(--rp-text);
  text-overflow: ellipsis;
  white-space: nowrap;
  font-variant-numeric: tabular-nums;
}

.fact-caption {
  margin-top: 3px;
  overflow: hidden;
  font-size: 10.5px;
  color: var(--rp-subtle);
  text-overflow: ellipsis;
  white-space: nowrap;
}
</style>
