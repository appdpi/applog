<script setup lang="ts">
import { useRoute } from "vue-router";
import { emitter } from "@/utils/mitt";
import { useNav } from "@/layout/hooks/useNav";
import { responsiveStorageNameSpace } from "@/config";
import { storageLocal, isAllEmpty } from "@pureadmin/utils";
import { findRouteByPath, getParentPaths } from "@/router/utils";
import { usePermissionStoreHook } from "@/store/modules/permission";
import { ref, computed, watch, onMounted, onBeforeUnmount } from "vue";
import LaySidebarLogo from "../lay-sidebar/components/SidebarLogo.vue";
import LaySidebarItem from "../lay-sidebar/components/SidebarItem.vue";

const route = useRoute();
const appVersion = __APP_INFO__.pkg.version;
const showLogo = ref(
  storageLocal().getItem<StorageConfigs>(
    `${responsiveStorageNameSpace()}configure`
  )?.showLogo ?? true
);

const {
  device,
  pureApp,
  isCollapse,
  tooltipEffect,
  menuSelect,
  toggleSideBar
} = useNav();

const subMenuData = ref([]);

const menuData = computed(() => {
  return pureApp.layout === "mix" && device.value !== "mobile"
    ? subMenuData.value
    : usePermissionStoreHook().wholeMenus;
});

/** Doona 式业务分组；仅按路径编组，权限过滤仍由 wholeMenus 决定。 */
const NAV_GROUPS = [
  {
    key: "overview",
    title: "总体概览",
    icon: "ep/house",
    paths: ["/dashboard", "/experience"]
  },
  {
    key: "traffic",
    title: "流量观测",
    icon: "ep/data-line",
    paths: ["/top", "/sessions", "/session-structure", "/traffic-intel"]
  },
  {
    key: "domain-device",
    title: "域名设备",
    icon: "ep/share",
    paths: ["/domain-intel", "/dns", "/dns-analysis", "/identification", "/devices", "/device-concurrency"]
  },
  {
    key: "governance",
    title: "治理系统",
    icon: "ep/box",
    paths: ["/anomalies", "/reports", "/export-jobs", "/saved-views", "/quality"]
  }
];

const GROUP_STATE_KEY = "applog-nav-groups";

function readGroupState(): Record<string, boolean> {
  try {
    return JSON.parse(localStorage.getItem(GROUP_STATE_KEY) || "{}");
  } catch {
    return {};
  }
}

const groupState = ref<Record<string, boolean>>(readGroupState());

function flatMenus(list: any[] = []): any[] {
  const out: any[] = [];
  list.forEach(item => {
    out.push(item);
    if (item.children?.length) out.push(...flatMenus(item.children));
  });
  return out;
}

const groupedMenus = computed(() => {
  if (pureApp.layout === "mix" && device.value !== "mobile") return [];
  const byPath = new Map(
    flatMenus(usePermissionStoreHook().wholeMenus).map(item => [
      item.path,
      item
    ])
  );
  return NAV_GROUPS.map(group => ({
    ...group,
    items: group.paths.map(path => byPath.get(path)).filter(Boolean)
  })).filter(group => group.items.length > 0);
});

function isGroupOpen(key: string): boolean {
  return isCollapse.value || groupState.value[key] !== false;
}

function toggleGroup(key: string) {
  groupState.value = {
    ...groupState.value,
    [key]: !isGroupOpen(key)
  };
  localStorage.setItem(GROUP_STATE_KEY, JSON.stringify(groupState.value));
}



// 最小宽度 = 最长菜单项（含图标，"全局总览" 实测 138px）+ 两个汉字（≈26px）+ 内边距
const SIDEBAR_MIN = 176;
const SIDEBAR_MAX = 360;
const SIDEBAR_KEY = "applog-sidebar-width";

function readSidebarWidth() {
  const value = Number(localStorage.getItem(SIDEBAR_KEY));
  return value >= SIDEBAR_MIN && value <= SIDEBAR_MAX ? value : 210;
}

function applySidebarWidth(width: number) {
  const next = Math.min(SIDEBAR_MAX, Math.max(SIDEBAR_MIN, width));
  document.documentElement.style.setProperty("--app-sidebar-width", `${next}px`);
  return next;
}

// 采集健康状态：/healthz 的 last_ingest_at，断流时侧边栏直接变红提示
const ingestOk = ref(true);
const ingestLagText = ref("");
let healthTimer: number | undefined;

async function loadHealth() {
  try {
    const res = await fetch("/healthz", { headers: { Accept: "application/json" } });
    if (!res.ok) return;
    const data = (await res.json()) as { ingest_lag_seconds?: number; ingest_stalled?: boolean };
    if (typeof data?.ingest_lag_seconds !== "number") return;
    ingestOk.value = !data.ingest_stalled;
    const lag = Number(data.ingest_lag_seconds);
    ingestLagText.value =
      lag < 90
        ? "刚刚入库"
        : lag < 3600
          ? `${Math.round(lag / 60)} 分钟前入库`
          : `${(lag / 3600).toFixed(1)} 小时前入库`;
  } catch {
    // 网络异常时保持上一次状态，避免误报断流
  }
}

onMounted(() => {
  void loadHealth();
  healthTimer = window.setInterval(loadHealth, 60000);
});

onBeforeUnmount(() => {
  if (healthTimer) window.clearInterval(healthTimer);
});

const sidebarWidth = ref(readSidebarWidth());
applySidebarWidth(sidebarWidth.value);

function startEdge(event: PointerEvent) {
  if (!pureApp.sidebar.opened) return;
  event.preventDefault();
  const startX = event.clientX;
  const startWidth = sidebarWidth.value;
  const target = event.currentTarget as HTMLElement;
  let moved = false;
  target.classList.add("dragging");
  document.documentElement.classList.add("sidebar-resizing");
  document.body.style.cursor = "col-resize";
  document.body.style.userSelect = "none";

  const onMove = (e: PointerEvent) => {
    if (Math.abs(e.clientX - startX) > 3) moved = true;
    if (moved) {
      sidebarWidth.value = applySidebarWidth(startWidth + e.clientX - startX);
    }
  };
  const onUp = () => {
    target.classList.remove("dragging");
    document.documentElement.classList.remove("sidebar-resizing");
    document.body.style.cursor = "";
    document.body.style.userSelect = "";
    window.removeEventListener("pointermove", onMove);
    window.removeEventListener("pointerup", onUp);
    if (moved) {
      localStorage.setItem(SIDEBAR_KEY, String(sidebarWidth.value));
    }
  };
  window.addEventListener("pointermove", onMove);
  window.addEventListener("pointerup", onUp, { once: true });
}

const loading = computed(() =>
  pureApp.layout === "mix" ? false : menuData.value.length === 0 ? true : false
);

const defaultActive = computed(() =>
  !isAllEmpty(route.meta?.activePath) ? route.meta.activePath : route.path
);

const activeGroupKey = computed(
  () =>
    groupedMenus.value.find(group =>
      group.items.some(
        item => item.path === route.path || item.path === defaultActive.value
      )
    )?.key
);

function getSubMenuData() {
  let path = "";
  path = defaultActive.value;
  subMenuData.value = [];
  // path的上级路由组成的数组
  const parentPathArr = getParentPaths(
    path,
    usePermissionStoreHook().wholeMenus
  );
  // 当前路由的父级路由信息
  const parenetRoute = findRouteByPath(
    parentPathArr[0] || path,
    usePermissionStoreHook().wholeMenus
  );
  if (!parenetRoute?.children) return;
  subMenuData.value = parenetRoute?.children;
}

watch(
  () => [route.path, usePermissionStoreHook().wholeMenus],
  () => {
    if (route.path.includes("/redirect")) return;
    getSubMenuData();
    menuSelect(route.path);
    if (device.value === "mobile" && pureApp.sidebar.opened) {
      pureApp.toggleSideBar(false, "resize");
    }
    const key = activeGroupKey.value;
    if (key && groupState.value[key] === false) {
      groupState.value = { ...groupState.value, [key]: true };
    }
  }
);

onMounted(() => {
  getSubMenuData();

  emitter.on("logoChange", key => {
    showLogo.value = key;
  });
});

onBeforeUnmount(() => {
  // 解绑`logoChange`公共事件，防止多次触发
  emitter.off("logoChange");
});
</script>

<template>
  <div
    v-loading="loading"
    :class="['sidebar-container', showLogo ? 'has-logo' : 'no-logo']"
    :inert="device === 'mobile' && !pureApp.sidebar.opened"
  >
    <LaySidebarLogo v-if="showLogo" :collapse="isCollapse" />
    <button
      v-if="device === 'mobile' && pureApp.sidebar.opened"
      type="button"
      class="mobile-sidebar-close"
      aria-label="收起侧边栏"
      @click="toggleSideBar"
    >
      <svg viewBox="0 0 16 16" aria-hidden="true">
        <path d="M3.5 3.5 12.5 12.5M12.5 3.5 3.5 12.5" />
      </svg>
    </button>
    <el-scrollbar
      wrap-class="scrollbar-wrapper"
      :class="[device === 'mobile' ? 'mobile' : 'pc']"
    >
      <el-menu
        unique-opened
        mode="vertical"
        popper-class="pure-scrollbar"
        class="outer-most select-none"
        :collapse="isCollapse"
        :collapse-transition="false"
        :popper-effect="tooltipEffect"
        :show-timeout="0"
        :hide-timeout="0"
        :default-active="defaultActive"
      >
        <template v-if="groupedMenus.length">
          <div
            v-for="group in groupedMenus"
            :key="group.key"
            class="nav-group"
          >
            <button
              v-if="!isCollapse"
              type="button"
              class="nav-group__title"
              :aria-expanded="isGroupOpen(group.key)"
              @click="toggleGroup(group.key)"
            >
              <span class="nav-group__label">
                <IconifyIconOffline :icon="group.icon" class="nav-group__icon" />
                <span>{{ group.title }}</span>
              </span>
              <svg
                class="nav-group__arrow"
                :class="{ 'is-open': isGroupOpen(group.key) }"
                viewBox="0 0 12 12"
                aria-hidden="true"
              >
                <path
                  d="M3 4.5 6 7.5 9 4.5"
                  fill="none"
                  stroke="currentColor"
                  stroke-width="1.4"
                  stroke-linecap="round"
                  stroke-linejoin="round"
                />
              </svg>
            </button>
            <div v-show="isGroupOpen(group.key)" class="nav-group__items">
              <LaySidebarItem
                v-for="routes in group.items"
                :key="routes.path"
                :item="routes"
                :base-path="routes.path"
                class="outer-most select-none"
              />
            </div>
          </div>
        </template>
        <template v-else>
          <LaySidebarItem
            v-for="routes in menuData"
            :key="routes.path"
            :item="routes"
            :base-path="routes.path"
            class="outer-most select-none"
          />
        </template>
      </el-menu>
    </el-scrollbar>
    <div v-if="!isCollapse" class="sidebar-foot" :title="ingestOk ? '采集正常' : '已超过 10 分钟没有新数据入库'">
      <span class="sidebar-foot__dot" :class="{ 'is-down': !ingestOk }" />
      <div class="sidebar-foot__copy">
        <span class="sidebar-foot__title">{{ ingestOk ? "APPLOG 在线" : "采集断流" }}</span>
        <span class="sidebar-foot__meta">v{{ appVersion }}{{ ingestLagText ? ` · ${ingestLagText}` : "" }}</span>
      </div>
    </div>
    <div
      v-if="pureApp.sidebar.opened"
      class="sidebar-resizer"
      title="拖动调整侧边栏宽度"
      @pointerdown="startEdge"
    />
  </div>
</template>

<style scoped>
.nav-group {
  padding: 0 8px;
}

.nav-group + .nav-group {
  margin-top: 2px;
}

.nav-group__title {
  display: flex;
  align-items: center;
  justify-content: space-between;
  width: 100%;
  height: 28px;
  padding: 0 10px;
  margin: 8px 0 2px;
  color: var(--rp-subtle);
  text-align: left;
  cursor: pointer;
  background: transparent;
  border: 0;
  font-size: 11px;
  font-weight: 600;
  letter-spacing: 0.04em;
}

.nav-group__title:hover {
  color: var(--rp-text);
}

.nav-group__label {
  display: flex;
  gap: 8px;
  align-items: center;
  min-width: 0;
}

.nav-group__icon {
  flex: 0 0 auto;
  width: 13px;
  height: 13px;
  color: currentColor;
}

.mobile-sidebar-close {
  position: absolute;
  top: 12px;
  right: 12px;
  z-index: 2003;
  display: flex;
  align-items: center;
  justify-content: center;
  width: 30px;
  height: 30px;
  padding: 0;
  color: var(--rp-subtle);
  cursor: pointer;
  background: var(--rp-overlay);
  border: 0;
  border-radius: 50%;
}

.mobile-sidebar-close:hover {
  color: var(--rp-text);
  background: var(--rp-hl-low);
}

.mobile-sidebar-close svg {
  width: 13px;
  height: 13px;
  fill: none;
  stroke: currentColor;
  stroke-width: 1.5;
  stroke-linecap: round;
}

.nav-group__arrow {
  width: 12px;
  height: 12px;
  transition: transform 0.18s ease;
}

.nav-group__arrow.is-open {
  transform: rotate(180deg);
}

.nav-group__items :deep(.el-menu-item),
.nav-group__items :deep(.el-sub-menu__title) {
  height: 34px !important;
  margin: 1px 0;
  border-radius: 6px;
}

.sidebar-foot__dot.is-down {
  background: var(--el-color-danger, #f56c6c) !important;
  box-shadow: 0 0 0 3px rgba(245, 108, 108, 0.16);
}

.sidebar-foot {
  display: flex;
  flex: 0 0 auto;
  align-items: center;
  gap: 8px;
  height: 46px;
  padding: 0 16px;
  margin: 4px 8px 8px;
  border-top: 1px solid var(--rp-line);
}

.sidebar-foot__dot {
  width: 6px;
  height: 6px;
  background: var(--rp-foam);
  border-radius: 999px;
  box-shadow: 0 0 0 3px color-mix(in srgb, var(--rp-foam) 16%, transparent);
}

.sidebar-foot__copy {
  display: flex;
  flex-direction: column;
  gap: 1px;
  min-width: 0;
}

.sidebar-foot__title {
  font-size: 11px;
  color: var(--rp-text);
}

.sidebar-foot__meta {
  font-size: 10px;
  color: var(--rp-subtle);
}

:deep(.el-loading-mask) {
  opacity: 0.45;
}

</style>
