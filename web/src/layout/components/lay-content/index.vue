<script setup lang="ts">
import LayFrame from "../lay-frame/index.vue";
import { useTags } from "@/layout/hooks/useTag";
import { useGlobal, isNumber } from "@pureadmin/utils";
import BackTopIcon from "@/assets/svg/back_top.svg?component";
import { computed } from "vue";
import { usePermissionStoreHook } from "@/store/modules/permission";
import type { RouteLocationNormalizedLoaded } from "vue-router";

// 管理页的 ?tab= 只是页内状态，不应触发整页重建；否则 Element Plus 的
// 页签下划线每次都会从最左侧重新滑入，而不是从上一个页签滑到新页签。
function pageKey(route: RouteLocationNormalizedLoaded): string {
  return route.name === "Admin" ? route.path : route.fullPath;
}

const props = defineProps({
  fixedHeader: Boolean
});

const { showModel } = useTags();
const { $storage, $config } = useGlobal<GlobalPropertiesApi>();

const isKeepAlive = computed(() => {
  return $config?.KeepAlive;
});

const hideTabs = computed(() => {
  return $storage?.configure.hideTabs;
});

const stretch = computed(() => {
  return $storage?.configure.stretch;
});

const layout = computed(() => {
  return $storage?.layout.layout === "vertical";
});

const getMainWidth = computed(() => {
  return isNumber(stretch.value)
    ? stretch.value + "px"
    : stretch.value
      ? "1440px"
      : "100%";
});

const getSectionStyle = computed(() => {
  return [
    hideTabs.value && layout ? "padding-top: 48px;" : "",
    !hideTabs.value && layout
      ? showModel.value == "chrome"
        ? "padding-top: 85px;"
        : "padding-top: 81px;"
      : "",
    hideTabs.value && !layout.value ? "padding-top: 48px;" : "",
    !hideTabs.value && !layout.value
      ? showModel.value == "chrome"
        ? "padding-top: 85px;"
        : "padding-top: 81px;"
      : "",
    `--app-header-height: ${
      hideTabs.value ? "48px" : showModel.value == "chrome" ? "85px" : "81px"
    };`,
    props.fixedHeader
      ? ""
      : `padding-top: 0;${
          hideTabs.value
            ? "min-height: calc(100vh - 48px);"
            : "min-height: calc(100vh - 56px);"
        }`
  ];
});

</script>

<template>
  <section
    :class="[fixedHeader ? 'app-main' : 'app-main-nofixed-header']"
    :style="getSectionStyle"
  >
    <router-view>
      <template #default="{ Component, route }">
        <LayFrame :currComp="Component" :currRoute="route">
          <template #default="{ Comp, fullPath, frameInfo }">
            <el-scrollbar
              v-if="fixedHeader"
              :wrap-style="{
                display: 'flex',
                'flex-wrap': 'wrap',
                'max-width': getMainWidth,
                margin: '0 auto',
                transition: 'all 300ms cubic-bezier(0.4, 0, 0.2, 1)'
              }"
              :view-style="{
                display: 'flex',
                flex: 'auto',
                overflow: 'hidden',
                'flex-direction': 'column'
              }"
            >
              <el-backtop
                title="回到顶部"
                target=".app-main .el-scrollbar__wrap"
              >
                <BackTopIcon />
              </el-backtop>
              <div class="grow">
                <!-- 不使用页面切换动画：后台标签页/无合成器环境下 transitionend 不触发会导致路由视图卡住 -->
                <keep-alive
                  v-if="isKeepAlive"
                  :include="usePermissionStoreHook().cachePageList"
                >
                  <component
                    :is="Comp"
                    :key="pageKey(route)"
                    :frameInfo="frameInfo"
                    class="main-content"
                  />
                </keep-alive>
                <component
                  :is="Comp"
                  v-else
                  :key="pageKey(route)"
                  :frameInfo="frameInfo"
                  class="main-content"
                />
              </div>
            </el-scrollbar>
            <div v-else class="grow">
              <keep-alive
                v-if="isKeepAlive"
                :include="usePermissionStoreHook().cachePageList"
              >
                <component
                  :is="Comp"
                  :key="pageKey(route)"
                  :frameInfo="frameInfo"
                  class="main-content"
                />
              </keep-alive>
              <component
                :is="Comp"
                v-else
                :key="pageKey(route)"
                :frameInfo="frameInfo"
                class="main-content"
              />
            </div>
          </template>
        </LayFrame>
      </template>
    </router-view>

  </section>
</template>

<style scoped>
.app-main {
  position: relative;
  width: 100%;
  height: 100vh;
  overflow-x: hidden;
}

.app-main-nofixed-header {
  position: relative;
  display: flex;
  flex-direction: column;
  width: 100%;
}

.main-content {
  margin: 0;
  /* 信息查询页：去掉卡片外的灰色留白，内容区与卡片同色并占满可用宽度 */
  background: var(--app-bg);
  min-height: 100%;
}
</style>
