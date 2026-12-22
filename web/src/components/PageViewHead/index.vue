<script setup lang="ts">
import { computed } from "vue";
import { useRoute } from "vue-router";

defineOptions({ name: "PageViewHead" });

const props = defineProps<{ title?: string }>();

const route = useRoute();
const pageTitle = computed(() => props.title || String(route.meta?.title ?? ""));
</script>

<template>
  <!-- 板块标题在内容区左上角，右侧固定「可视化 / 表格」切换位；
       标题来自路由 meta，避免各页重复传参。 -->
  <div class="view-head">
    <div class="view-head__left">
      <h1 class="view-head__title">{{ pageTitle }}</h1>
      <div class="view-head__scope"><slot /></div>
    </div>
    <div class="view-head__right">
      <slot name="actions" />
      <slot name="toggle" />
    </div>
  </div>
</template>

<style scoped>
.view-head {
  display: flex;
  flex: none;
  gap: 12px;
  align-items: center;
  justify-content: space-between;
  min-height: 40px;
}

.view-head__left {
  display: flex;
  gap: 10px;
  align-items: baseline;
  min-width: 0;
}

.view-head__title {
  flex: none;
  margin: 0;
  font-size: 18px;
  font-weight: 600;
  line-height: 1.4;
  letter-spacing: 0.2px;
  color: var(--app-title);
}

.view-head__scope {
  display: flex;
  gap: 8px;
  align-items: center;
  min-width: 0;
  font-size: 12px;
  color: var(--rp-subtle);
}

.view-head__scope:empty {
  display: none;
}

.view-head__right {
  display: flex;
  gap: 8px;
  align-items: center;
}
</style>
