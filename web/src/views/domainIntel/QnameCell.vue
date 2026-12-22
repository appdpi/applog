<script setup lang="ts">
import { nextTick, onBeforeUnmount, onMounted, ref, watch } from "vue";

const props = withDefaults(defineProps<{ text: string; maxLines?: number; href?: string }>(), {
  maxLines: 2,
  href: ""
});
const emit = defineEmits<{ (e: "resize"): void }>();

const expanded = ref(false);
const overflow = ref(false);
const rootEl = ref<HTMLElement | null>(null);
const measureEl = ref<HTMLElement | null>(null);
let observer: ResizeObserver | null = null;

function measure() {
  const el = measureEl.value;
  if (!el) return;
  const lineHeight = parseFloat(getComputedStyle(el).lineHeight) || 18.75;
  overflow.value = el.scrollHeight > lineHeight * props.maxLines + 1;
}

async function measureAfterRender() {
  await nextTick();
  measure();
}

function toggle() {
  expanded.value = !expanded.value;
  emit("resize");
}

watch(() => props.text, async () => {
  expanded.value = false;
  await measureAfterRender();
});
watch(() => props.maxLines, measureAfterRender);

onMounted(() => {
  measureAfterRender();
  if (rootEl.value) {
    observer = new ResizeObserver(() => measure());
    observer.observe(rootEl.value);
  }
});

onBeforeUnmount(() => observer?.disconnect());
</script>

<template>
  <div ref="rootEl" class="qname-cell">
    <span ref="measureEl" class="qname-measure" aria-hidden="true">{{ text }}</span>
    <div v-if="!expanded" class="qname-clamp-wrap" :class="{ 'has-more': overflow }">
      <a
        v-if="href"
        :href="href"
        target="_blank"
        rel="noopener noreferrer"
        class="profile-link qname-text qname-clamp"
        @click.stop
      >{{ text }}</a>
      <span v-else class="qname-text qname-clamp">{{ text }}</span>
      <button
        v-if="overflow"
        type="button"
        class="qname-toggle"
        aria-label="展开完整域名"
        @click.stop="toggle"
      >+</button>
    </div>
    <span v-else class="qname-text">
      <a
        v-if="href"
        :href="href"
        target="_blank"
        rel="noopener noreferrer"
        class="profile-link qname-text"
        @click.stop
      >{{ text }}</a>
      <template v-else>{{ text }}</template><button
        type="button"
        class="qname-toggle"
        aria-label="收起完整域名"
        @click.stop="toggle"
      >−</button>
    </span>
  </div>
</template>

<style scoped>
.qname-cell {
  position: relative;
  width: 100%;
  line-height: 1.5;
}
.qname-measure,
.qname-text {
  line-height: 1.5;
  white-space: normal;
  overflow-wrap: anywhere;
}
.qname-measure {
  position: absolute;
  top: 0;
  left: 0;
  width: 100%;
  visibility: hidden;
  pointer-events: none;
}
.qname-clamp {
  display: -webkit-box;
  -webkit-box-orient: vertical;
  -webkit-line-clamp: 2;
  overflow: hidden;
}
.qname-clamp-wrap {
  position: relative;
}
.qname-clamp-wrap.has-more .qname-clamp {
  padding-right: 16px;
}
.qname-clamp-wrap .qname-toggle {
  position: absolute;
  right: 0;
  bottom: 0;
}
.qname-text .qname-toggle {
  margin-left: 4px;
  vertical-align: middle;
}
.qname-toggle {
  border: 0;
  background: transparent;
  color: var(--el-color-primary);
  cursor: pointer;
  padding: 0 2px;
  font-size: 14px;
  line-height: 1;
}
.qname-toggle:hover {
  color: var(--el-color-primary-light-3);
}
</style>
