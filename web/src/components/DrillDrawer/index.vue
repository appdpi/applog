<script setup lang="ts">
defineOptions({ name: "DrillDrawer" });

withDefaults(
  defineProps<{
    modelValue: boolean;
    title: string;
    subtitle?: string;
    size?: string;
  }>(),
  { subtitle: "", size: "680px" }
);

const emit = defineEmits<{ "update:modelValue": [value: boolean] }>();
</script>

<template>
  <el-drawer
    :model-value="modelValue"
    :title="title"
    :size="size"
    append-to-body
    destroy-on-close
    class="drill-drawer"
    @update:model-value="emit('update:modelValue', $event as boolean)"
  >
    <div v-if="subtitle" class="drill-sub">{{ subtitle }}</div>
    <slot />
  </el-drawer>
</template>

<style lang="scss">
/* 抽屉 append-to-body 传送后 scoped 样式失效，这里用全局选择器。 */
.drill-drawer .el-drawer__header {
  margin-bottom: 0;
  padding: 14px 18px;
  font-weight: 600;
  color: var(--rp-text);
  border-bottom: 1px solid var(--rp-line);
}

.drill-drawer .el-drawer__body {
  padding: 12px 18px;
  overflow: auto;
}

.drill-drawer .drill-sub {
  margin-bottom: 10px;
  font-size: 12px;
  color: var(--rp-subtle);
}
</style>
