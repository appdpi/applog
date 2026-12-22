<script setup lang="ts">
import { onBeforeUnmount, onMounted, ref } from "vue";

defineOptions({ name: "AppTable", inheritAttrs: false });

// 默认保持全站 ellipsis + 悬浮提示；页内需要自动换行/行内展开时显式关闭。
const props = withDefaults(defineProps<{ showOverflow?: boolean; virtualX?: boolean }>(), {
  showOverflow: true,
  virtualX: true
});

// 表头横向位置不再由 JS 每帧回写 scrollLeft：表体在合成线程按屏幕刷新率滚动，
// 而 rAF 在手机主线程掉帧时会掉到 30fps 甚至更低，表头必然被甩开并追帧回弹。
// 支持滚动驱动动画的浏览器改用合成线程同步：把表头克隆到固定层，用表体
// scroller 的 scroll timeline 驱动 translate3d，滚动期间主线程不参与逐帧同步。
const supportsCompositorHeader =
  typeof CSS !== "undefined" &&
  typeof CSS.supports === "function" &&
  CSS.supports("animation-timeline: --app-table-x") &&
  CSS.supports("scroll-timeline-name: --app-table-x");
const supportsScrollEnd =
  typeof window !== "undefined" && "onscrollend" in window;

// 窄屏（≤640px）vxe 的表体/表头各有一个可滚动 inner-wrapper，
// vxe 自身的横向同步在这种情况下失效（表体滚动表头不动，列会错位）。
// 这里接管同步：支持滚动驱动动画时用合成线程，不支持时退回 JS 同步。
const tableRef = ref<any>(null);
let bodyEl: HTMLElement | null = null;
let bodyOuter: HTMLElement | null = null;
let headerWrapper: HTMLElement | null = null;
let headEl: HTMLElement | null = null;
let fixedRight: HTMLElement | null = null;
let activeScroller: HTMLElement | null = null;
let compositorHeader = supportsCompositorHeader;
// 表头克隆层：固定定位并放在表体 scroller 内，才能引用它的 scroll timeline。
let ghostEl: HTMLElement | null = null;
let ghostActive = false;
let ghostIdleTimer: number | undefined;
let lastLeft = 0;
let lastFauxSync = 0;
// 不支持滚动驱动动画时的旧同步路径。
let syncRaf = 0;
let lastScrollAt = 0;
// 表底吸附条：镜像横向滚动条 + 分页区（slot=dock），随表格滚动容器吸底
const shellEl = ref<HTMLElement | null>(null);
const fauxEl = ref<HTMLElement | null>(null);
const scrollWidth = ref(0);
let resizeObserver: ResizeObserver | null = null;
// 只按"宽度变化"触发表格重算：vxe 自带 auto-resize 会读父高->写子高形成自激循环
// （表格高度每 600ms 增长数百 px，页面滚动条越来越短），这里改为自管宽度重算。
let lastWidth = 0;
let recalcTimer: number | undefined;

function recalculate() {
  const table = tableRef.value;
  if (typeof table?.recalculate === "function") table.recalculate(true);
  measure();
}

function scheduleRecalc(width: number) {
  if (width === lastWidth) return;
  lastWidth = width;
  if (recalcTimer) window.clearTimeout(recalcTimer);
  recalcTimer = window.setTimeout(() => {
    recalcTimer = undefined;
    recalculate();
  }, 80);
}


function scrollableBody(): HTMLElement | null {
  const outerW = bodyOuter?.scrollWidth ?? 0;
  const innerW = bodyEl?.scrollWidth ?? 0;
  return innerW >= outerW ? bodyEl : bodyOuter;
}

// 镜像条宽度跟随真实表格内容宽度。只在绑定、尺寸变化、重算时测量；
// 滚动回调内不读取 scrollWidth，避免每次真实触摸开始/结束都触发同步布局。
function measure() {
  const scroller = scrollableBody();
  const nextScroller = scroller ?? bodyEl;
  const scrollerChanged = nextScroller !== activeScroller;
  activeScroller = nextScroller;
  const width = scroller?.scrollWidth ?? 0;
  if (width && Math.abs(width - scrollWidth.value) > 1) scrollWidth.value = width;
  if (compositorHeader) {
    if (scrollerChanged) updateScrollTimeline();
    updateGhostRange();
    if (ghostActive) positionGhost();
  }
}

function updateScrollTimeline() {
  const scroller = activeScroller;
  for (const el of [bodyEl, bodyOuter]) {
    if (!el) continue;
    if (el === scroller) {
      el.style.setProperty("scroll-timeline-name", "--app-table-x");
      el.style.setProperty("scroll-timeline-axis", "x");
    } else {
      el.style.removeProperty("scroll-timeline-name");
      el.style.removeProperty("scroll-timeline-axis");
    }
  }
}

function updateGhostRange() {
  if (!ghostEl) return;
  const scroller = activeScroller ?? bodyEl;
  if (!scroller) return;
  const max = Math.max(0, scroller.scrollWidth - scroller.clientWidth);
  ghostEl.style.setProperty("--app-table-x-max", `${max}px`);
}

function ensureGhost() {
  if (!compositorHeader || ghostEl || !bodyEl) return;
  const ghost = document.createElement("div");
  ghost.className = "app-table-header-ghost";
  ghost.setAttribute("aria-hidden", "true");
  bodyEl.appendChild(ghost);
  ghostEl = ghost;
}

function setHeaderOffset(left: number) {
  if (headEl) headEl.style.transform = `translate3d(${-left}px, 0, 0)`;
}

// 表头克隆层只在横向滚动期间显示；位置和宽度对齐真实表头，宽度扣掉固定右列，
// 固定右列表头仍由原生的固定列层负责，二者在视觉上拼接。
function positionGhost() {
  if (!ghostEl || !headerWrapper) return;
  const rect = headerWrapper.getBoundingClientRect();
  const clearance = fixedRight?.getBoundingClientRect().width ?? 0;
  ghostEl.style.left = `${rect.left}px`;
  ghostEl.style.top = `${rect.top}px`;
  ghostEl.style.width = `${Math.max(0, rect.width - clearance)}px`;
  ghostEl.style.height = `${rect.height}px`;
}

function activateGhost() {
  if (!compositorHeader || !ghostEl || !headerWrapper) return;
  const clone = headerWrapper.cloneNode(true) as HTMLElement;
  clone.removeAttribute("id");
  ghostEl.replaceChildren(clone);
  positionGhost();
  ghostEl.classList.add("is-active");
  headerWrapper.style.visibility = "hidden";
  ghostActive = true;
  updateGhostRange();
}

function deactivateGhost() {
  if (!ghostActive) return;
  const scroller = activeScroller ?? bodyEl;
  const left = scroller?.scrollLeft ?? 0;
  setHeaderOffset(left);
  if (headerWrapper) headerWrapper.style.visibility = "";
  ghostEl?.classList.remove("is-active");
  ghostActive = false;
  if (ghostIdleTimer) window.clearTimeout(ghostIdleTimer);
  ghostIdleTimer = undefined;
}

// scrollend 绑定真实滚动结束；定时器只作为兜底。主线程掉帧时 120ms 定时器
// 可能先于队列里的滚动事件执行，必须给足够余量，否则会在滑动中途撤掉克隆层。
function scheduleGhostIdle() {
  if (ghostIdleTimer) window.clearTimeout(ghostIdleTimer);
  ghostIdleTimer = window.setTimeout(() => {
    ghostIdleTimer = undefined;
    deactivateGhost();
  }, supportsScrollEnd ? 1200 : 120);
}

function onBodyScrollEnd() {
  if (compositorHeader && ghostActive) deactivateGhost();
}

// 页面/外层容器滚动时表头 sticky 位置会变化，克隆层是固定定位，必须退出。
function onWindowScrollCapture(evnt: Event) {
  if (!ghostActive) return;
  const target = evnt.target as Node | null;
  if (target === activeScroller || target === bodyEl || target === bodyOuter) {
    return;
  }
  if (target === fauxEl.value) return;
  deactivateGhost();
}

function syncFaux(left: number) {
  const faux = fauxEl.value;
  if (!faux || Math.abs(faux.scrollLeft - left) <= 0.5) return;
  lastFauxSync = left;
  faux.scrollLeft = left;
}

// 旧路径：只做位置同步，不读取宽度：表头与镜像条跟随表体的当前 scrollLeft。
function syncScrollPositions() {
  const scroller = activeScroller ?? bodyEl;
  const left = scroller?.scrollLeft ?? 0;
  if (headEl && Math.abs(headEl.scrollLeft - left) > 0.5) {
    headEl.scrollLeft = left;
  }
  syncFaux(left);
}

// 表头横向位置完全由本组件接管（JS 或 scroll timeline），用户也没有可横向
// 拖动的表头滚动区；vxe 的 header-scroll 监听若再执行会把旧位置反写回表体，
// 所以任何表头 scroll 事件都直接屏蔽，不能依赖时间窗（主线程掉帧会超时）。
function onHeaderScroll(evnt: Event) {
  evnt.stopImmediatePropagation();
}

// 高刷屏上 scroll 事件可能按 60Hz 派发，而表体在合成线程按屏幕刷新率滚动；
// 只在 scroll 回调里同步会让表头落后，停止后还要追几帧，表现为细微颤动/回弹。
// 滚动期间用 rAF 逐帧读取表体位置，事件结束后再补一次同步并回收循环。
function frameSync() {
  syncRaf = 0;
  syncScrollPositions();
  if (lastScrollAt && performance.now() - lastScrollAt < 120) {
    syncRaf = requestAnimationFrame(frameSync);
  } else {
    lastScrollAt = 0;
  }
}

function markScroll() {
  syncScrollPositions();
  lastScrollAt = performance.now();
  if (!syncRaf) syncRaf = requestAnimationFrame(frameSync);
}

function onBodyScroll() {
  const scroller = activeScroller ?? bodyEl;
  if (!scroller) return;
  if (compositorHeader) {
    const left = scroller.scrollLeft;
    if (Math.abs(left - lastLeft) <= 0.5) {
      // 只滚了纵向（表内滚动）时退出克隆层，表头继续走原生 sticky。
      if (ghostActive) deactivateGhost();
      return;
    }
    lastLeft = left;
    if (!ghostActive) activateGhost();
    scheduleGhostIdle();
    syncFaux(left);
    return;
  }
  markScroll();
}

// 反向：拖镜像条带动表体。同步镜像条时浏览器产生的异步 scroll 回声，
// 按"最近一次程序化写入值"过滤，不能按表体当前位置判断（高刷滚动中会差一帧）。
function onFauxScroll() {
  const faux = fauxEl.value;
  if (!faux) return;
  const left = faux.scrollLeft;
  if (Math.abs(left - lastFauxSync) <= 1) return;
  const scroller = activeScroller ?? bodyEl;
  if (!scroller) return;
  // 用户拖镜像条时也要推进基准值，否则拖回上一次程序化写入的位置（常见是 0）
  // 会被当成回声忽略，表体不再跟手。
  lastFauxSync = left;
  if (Math.abs(scroller.scrollLeft - left) <= 1) return;
  scroller.scrollLeft = left;
}

function bind() {
  const el: HTMLElement | undefined = tableRef.value?.$el;
  if (!el) return;
  bodyOuter = el.querySelector(".vxe-table--body-wrapper");
  bodyEl = el.querySelector(".vxe-table--body-inner-wrapper");
  headerWrapper = el.querySelector(".vxe-table--header-wrapper.body--wrapper");
  headEl =
    headerWrapper?.querySelector(".vxe-table--header-inner-wrapper") ??
    el.querySelector(".vxe-table--header-inner-wrapper");
  fixedRight = el.querySelector(".vxe-table--fixed-right-wrapper");
  compositorHeader = supportsCompositorHeader && !!bodyEl && !!headerWrapper;
  if (compositorHeader) {
    ensureGhost();
    compositorHeader = !!ghostEl;
  }
  if (compositorHeader) {
    shellEl.value?.classList.add("is-compositor-header");
  }
  headEl?.addEventListener("scroll", onHeaderScroll, { capture: true, passive: true });
  // 固定右列会盖住滚动区最后一段，给内容补出等宽留白，右边缘才可达
  const pad = fixedRight?.getBoundingClientRect().width ?? 0;
  if (pad > 0) el.style.setProperty("--vxe-clearance", `${Math.round(pad)}px`);
  bodyEl?.addEventListener("scroll", onBodyScroll, { passive: true });
  bodyOuter?.addEventListener("scroll", onBodyScroll, { passive: true });
  bodyEl?.addEventListener("scrollend", onBodyScrollEnd, { passive: true });
  bodyOuter?.addEventListener("scrollend", onBodyScrollEnd, { passive: true });
  window.addEventListener("scroll", onWindowScrollCapture, { capture: true, passive: true });
  measure();
  if (compositorHeader) {
    const scroller = activeScroller ?? bodyEl;
    lastLeft = scroller?.scrollLeft ?? 0;
    setHeaderOffset(lastLeft);
  }
  const width = shellEl.value?.clientWidth ?? el.clientWidth;
  lastWidth = width;
  resizeObserver = new ResizeObserver(entries => {
    measure();
    const target = entries[0]?.target;
    const nextWidth = (target === shellEl.value ? shellEl.value?.clientWidth : el.clientWidth) ?? 0;
    if (nextWidth > 0) scheduleRecalc(nextWidth);
  });
  if (shellEl.value) resizeObserver.observe(shellEl.value);
  if (el) resizeObserver.observe(el);
  // 挂载后再算一次：卡片内定高表格要靠这一步拿到父高（auto-resize 已关闭）
  window.setTimeout(recalculate, 120);
}

onMounted(() => {
  // vxe 首次渲染后再绑定，避免拿到空节点
  requestAnimationFrame(() => setTimeout(bind, 60));
});

onBeforeUnmount(() => {
  bodyEl?.removeEventListener("scroll", onBodyScroll);
  bodyOuter?.removeEventListener("scroll", onBodyScroll);
  bodyEl?.removeEventListener("scrollend", onBodyScrollEnd);
  bodyOuter?.removeEventListener("scrollend", onBodyScrollEnd);
  window.removeEventListener("scroll", onWindowScrollCapture, { capture: true });
  headEl?.removeEventListener("scroll", onHeaderScroll, { capture: true });
  if (syncRaf) cancelAnimationFrame(syncRaf);
  syncRaf = 0;
  if (ghostIdleTimer) window.clearTimeout(ghostIdleTimer);
  ghostIdleTimer = undefined;
  ghostEl?.remove();
  ghostEl = null;
  ghostActive = false;
  if (headerWrapper) headerWrapper.style.visibility = "";
  for (const target of [bodyEl, bodyOuter]) {
    target?.style.removeProperty("scroll-timeline-name");
    target?.style.removeProperty("scroll-timeline-axis");
  }
  shellEl.value?.classList.remove("is-compositor-header");
  resizeObserver?.disconnect();
  resizeObserver = null;
});

// 行内展开/收起后，页面可要求 vxe 重新计算列宽与行高。
function recalcRowHeight(row: unknown) {
  return tableRef.value?.recalcRowHeight(row);
}
function recalcRowHeights(rows: unknown[]) {
  return Promise.all(rows.map(row => recalcRowHeight(row)));
}

defineExpose({ recalculate, recalcRowHeight, recalcRowHeights });
</script>

<template>
  <!-- 全站统一表格壳：列宽可拖、单层边框、行 hover；其余属性由调用页透传。 -->
  <div ref="shellEl" class="app-table-shell">
  <vxe-table
    ref="tableRef"
    v-bind="$attrs"
    :column-config="{ minWidth: 96, resizable: true }"
    :scroll-x="{ enabled: true, gt: 0 }"
    :virtual-x-config="props.virtualX ? undefined : { enabled: false }"
    :auto-resize="false"
    :row-config="{ isHover: true, isCurrent: true }"
    :border="false"
    :show-overflow="props.showOverflow"
    size="medium"
  >
    <slot />
  </vxe-table>
  <div class="app-table-dock">
    <div ref="fauxEl" class="app-table-hscroll" @scroll.passive="onFauxScroll">
      <div class="app-table-hscroll__inner" :style="{ width: scrollWidth + 'px' }" />
    </div>
    <slot name="dock" />
  </div>
  </div>
</template>

<style>
.app-table-shell .vxe-table--header-wrapper.body--wrapper {
  overflow: hidden !important;
}

/* 合成线程表头模式下，原表头不再作为横向滚动容器，改为 translate3d 定位；
   滚动期间隐藏原表头，由固定克隆层跟随表体 scroll timeline。 */
.app-table-shell.is-compositor-header
  .vxe-table--header-wrapper.body--wrapper
  > .vxe-table--header-inner-wrapper {
  overflow: visible !important;
}

.app-table-shell .app-table-header-ghost {
  position: fixed;
  z-index: 3;
  display: none;
  overflow: hidden;
  pointer-events: none;
}

.app-table-shell .app-table-header-ghost.is-active {
  display: block;
}

.app-table-shell .app-table-header-ghost > .vxe-table--header-wrapper {
  position: static !important;
  top: auto !important;
  left: auto !important;
  width: 100% !important;
  height: 100% !important;
  overflow: hidden !important;
}

.app-table-shell .app-table-header-ghost
  > .vxe-table--header-wrapper
  > .vxe-table--header-inner-wrapper {
  width: 100% !important;
  overflow: visible !important;
  animation: app-table-header-x linear both;
  animation-timeline: --app-table-x;
  will-change: transform;
}

@keyframes app-table-header-x {
  to {
    transform: translate3d(calc(-1 * var(--app-table-x-max, 0px)), 0, 0);
  }
}
</style>
