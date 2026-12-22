<script setup lang="ts">
import { onBeforeUnmount, onMounted, ref } from "vue";
import { deviceDetection } from "@pureadmin/utils";
import { ElMessage } from "element-plus";
import { QuestionFilled } from "@element-plus/icons-vue";
import Fullscreen from "~icons/ri/fullscreen-fill";
import ExitFullscreen from "~icons/ri/fullscreen-exit-fill";

defineOptions({ name: "ChartHead" });

withDefaults(
  defineProps<{
    title: string;
    /** 表头右侧的一句简短说明。 */
    hint?: string;
    /** 鼠标移到问号上时浏览器原生 tooltip 展示的详细说明；缺省展示 hint。 */
    detail?: string;
    /** 标题前的小圆点颜色。 */
    dot?: string;
    /** 移动端是否显示全屏按钮；列表状态卡和表格卡关闭。 */
    fullscreen?: boolean;
  }>(),
  { hint: "", detail: "", dot: "", fullscreen: true }
);

type LockableScreenOrientation = ScreenOrientation & {
  lock?: (orientation: "landscape") => Promise<void>;
};

const headEl = ref<HTMLElement | null>(null);
const isMobile = deviceDetection();
const isCardFullscreen = ref(false);
const rotateTipVisible = ref(false);
let rotateTipTimer: number | undefined;

function getCard() {
  return headEl.value?.closest<HTMLElement>(".el-card") ?? null;
}

function onFullscreenChange() {
  const card = getCard();
  isCardFullscreen.value = Boolean(card && document.fullscreenElement === card);
  if (!isCardFullscreen.value) {
    rotateTipVisible.value = false;
    window.clearTimeout(rotateTipTimer);
    try {
      screen.orientation?.unlock?.();
    } catch {
      // 浏览器不支持方向解锁时无需处理。
    }
  }
}

function showRotateTip() {
  rotateTipVisible.value = true;
  window.clearTimeout(rotateTipTimer);
  rotateTipTimer = window.setTimeout(() => {
    rotateTipVisible.value = false;
  }, 4000);
}

async function lockLandscape() {
  const orientation = screen.orientation as
    | LockableScreenOrientation
    | undefined;
  if (!orientation?.lock) {
    if (!orientation?.type?.startsWith("landscape")) showRotateTip();
    return;
  }
  try {
    await orientation.lock("landscape");
  } catch {
    if (!orientation.type?.startsWith("landscape")) showRotateTip();
  }
}

async function toggleFullscreen() {
  const card = getCard();
  if (!card) return;
  if (document.fullscreenElement === card) {
    await document.exitFullscreen();
    return;
  }
  if (!card.requestFullscreen) {
    ElMessage.warning("当前浏览器不支持全屏");
    return;
  }
  try {
    await card.requestFullscreen();
    isCardFullscreen.value = true;
  } catch {
    ElMessage.warning("当前浏览器不支持全屏");
    return;
  }
  await lockLandscape();
}

onMounted(() =>
  document.addEventListener("fullscreenchange", onFullscreenChange)
);
onBeforeUnmount(() => {
  document.removeEventListener("fullscreenchange", onFullscreenChange);
  window.clearTimeout(rotateTipTimer);
});
</script>

<template>
  <div ref="headEl" class="chart-head">
    <span class="chart-head__title">
      <i v-if="dot" class="chart-head__dot" :style="{ background: dot }" />
      <span class="panel-title">{{ title }}</span>
    </span>
    <div class="chart-head__right">
      <slot />
      <span
        v-if="hint || (fullscreen && isMobile)"
        class="panel-hint chart-head__hint"
      >
        <el-icon v-if="hint" class="chart-head__help" :title="detail || hint">
          <QuestionFilled />
        </el-icon>
        <button
          v-if="fullscreen && isMobile"
          type="button"
          class="chart-head__fullscreen"
          :aria-label="isCardFullscreen ? '退出全屏' : '全屏查看'"
          :title="isCardFullscreen ? '退出全屏' : '全屏查看'"
          @click="toggleFullscreen"
        >
          <ExitFullscreen
            v-if="isCardFullscreen"
            class="chart-head__fullscreen-icon"
          />
          <Fullscreen v-else class="chart-head__fullscreen-icon" />
        </button>
        <span v-if="hint" class="chart-head__hint-text">{{ hint }}</span>
      </span>
    </div>
    <div v-if="rotateTipVisible" class="chart-head__rotate-tip" role="status">
      请横屏查看
    </div>
  </div>
</template>

<style scoped>
.chart-head {
  display: flex;
  flex: 1 1 auto;
  gap: 12px;
  align-items: center;
  justify-content: space-between;
  width: 100%;
  min-width: 0;
}

.chart-head__title {
  display: inline-flex;
  flex: none;
  gap: 6px;
  align-items: center;
  min-width: 0;
}

.chart-head__dot {
  flex: none;
  width: 5px;
  height: 5px;
  border-radius: 999px;
}

.chart-head__right {
  display: flex;
  flex: 1 1 auto;
  flex-wrap: wrap;
  gap: 8px 12px;
  align-items: center;
  justify-content: flex-end;
  min-width: 0;
}

.chart-head__hint {
  display: inline-flex;
  gap: 4px;
  align-items: center;
  justify-content: flex-end;
  min-width: 0;
  text-align: right;
}

.chart-head__help {
  flex: none;
  font-size: 13px;
  color: var(--rp-subtle);
  cursor: help;
}

.chart-head__hint-text {
  min-width: 0;
  line-height: 1.4;
}

.chart-head__fullscreen {
  display: inline-flex;
  flex: none;
  align-items: center;
  justify-content: center;
  width: 24px;
  height: 24px;
  padding: 0;
  color: var(--rp-subtle);
  cursor: pointer;
  background: transparent;
  border: 0;
  border-radius: 6px;
}

.chart-head__fullscreen:hover {
  color: var(--rp-pine);
  background: var(--rp-hl-low);
}

.chart-head__fullscreen-icon {
  width: 15px;
  height: 15px;
}

.chart-head__rotate-tip {
  position: fixed;
  top: 50%;
  left: 50%;
  z-index: 3000;
  padding: 8px 14px;
  font-size: 13px;
  color: #fff;
  pointer-events: none;
  background: rgb(0 0 0 / 72%);
  border-radius: 8px;
  transform: translate(-50%, -50%);
}
</style>
