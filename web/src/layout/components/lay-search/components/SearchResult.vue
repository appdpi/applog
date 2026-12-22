<script setup lang="ts">
import type { Props } from "../types";
import { useResizeObserver } from "@pureadmin/utils";
import { useRenderIcon } from "@/components/ReIcon/src/hooks";
import { ref, computed, getCurrentInstance, onMounted } from "vue";
import EnterOutlined from "@/assets/svg/enter_outlined.svg?component";

interface Emits {
  (e: "update:value", val: string): void;
  (e: "enter"): void;
}

const resultRef = ref();
const innerHeight = ref();
const emit = defineEmits<Emits>();
const instance = getCurrentInstance()!;
const props = withDefaults(defineProps<Props>(), {});

const itemStyle = computed(() => {
  return item => {
    const selected = item?.path === active.value;
    return {
      background: selected ? "var(--rp-hl-low)" : "",
      color: selected ? "var(--rp-text)" : "",
      fontSize: "14px"
    };
  };
});

const active = computed({
  get() {
    return props.value;
  },
  set(val: string) {
    emit("update:value", val);
  }
});

/** 鼠标移入 */
async function handleMouse(item) {
  active.value = item.path;
}

function handleTo(item) {
  // 触屏没有 hover；点击时先同步选中项，保证 Enter 逻辑打开当前点击的结果。
  active.value = item.path;
  emit("enter");
}

function resizeResult() {
  // el-scrollbar max-height="calc(90vh - 140px)"
  innerHeight.value = window.innerHeight - window.innerHeight / 10 - 140;
}

useResizeObserver(resultRef, resizeResult);

function handleScroll(index: number) {
  const curInstance = instance?.proxy?.$refs[`resultItemRef${index}`];
  if (!curInstance) return 0;
  const curRef = curInstance[0] as ElRef;
  const scrollTop = curRef.offsetTop + 128; // 128 两个result-item（56px+56px=112px）高度加上下margin（8px+8px=16px）
  return scrollTop > innerHeight.value ? scrollTop - innerHeight.value : 0;
}

onMounted(() => {
  resizeResult();
});

defineExpose({ handleScroll });
</script>

<template>
  <div ref="resultRef" class="result">
    <div
      v-for="(item, index) in options"
      :key="item.path"
      :ref="'resultItemRef' + index"
      class="result-item"
      :class="{ 'is-active': item.path === active }"
      :style="itemStyle(item)"
      @click="handleTo(item)"
      @mouseenter="handleMouse(item)"
    >
      <span class="result-item__icon">
        <component :is="useRenderIcon(item.meta?.icon)" />
      </span>
      <span class="result-item-main">
        <span class="result-item-title">{{ item.meta?.title }}</span>
        <span v-if="item.meta?.subtitle" class="result-item-subtitle">{{ item.meta?.subtitle }}</span>
      </span>
      <EnterOutlined class="result-item__enter" />
    </div>
  </div>
</template>

<style lang="scss" scoped>
.result {
  padding: 2px 0 6px;

  &-item {
    display: flex;
    align-items: center;
    min-height: 44px;
    padding: 5px 12px;
    margin-top: 4px;
    cursor: pointer;
    background: transparent;
    border: 1px solid transparent;
    border-radius: 8px;
    transition:
      background 0.15s ease,
      border-color 0.15s ease;

    &:hover,
    &.is-active {
      background: var(--rp-hl-low);
      border-color: var(--rp-line);
    }

    &__icon {
      display: flex;
      flex: 0 0 auto;
      align-items: center;
      justify-content: center;
      width: 20px;
      height: 20px;
      margin-right: 10px;
      color: var(--rp-subtle);
    }

    &__icon :deep(svg) {
      width: 17px;
      height: 17px;
    }

    &-main {
      display: flex;
      flex: 1;
      flex-direction: column;
      gap: 2px;
      min-width: 0;
    }

    &-title {
      overflow: hidden;
      font-size: 13px;
      color: var(--rp-text);
      text-overflow: ellipsis;
      white-space: nowrap;
    }

    &-subtitle {
      overflow: hidden;
      font-size: 11px;
      color: var(--rp-subtle);
      text-overflow: ellipsis;
      white-space: nowrap;
    }

    &__enter {
      flex: 0 0 auto;
      width: 18px;
      height: 18px;
      color: var(--rp-muted);
      opacity: 0;
    }

    &:hover &__enter,
    &.is-active &__enter {
      opacity: 1;
    }
  }
}
</style>
