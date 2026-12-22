<script setup lang="ts">
import { useNav } from "@/layout/hooks/useNav";
import LaySearch from "../lay-search/index.vue";
import ThemeModeToggle from "@/components/ThemeModeToggle/index.vue";
import LayNavMix from "../lay-sidebar/NavMix.vue";
import LaySidebarFullScreen from "../lay-sidebar/components/SidebarFullScreen.vue";
import LaySidebarBreadCrumb from "../lay-sidebar/components/SidebarBreadCrumb.vue";
import LaySidebarTopCollapse from "../lay-sidebar/components/SidebarTopCollapse.vue";

import LogoutCircleRLine from "~icons/ri/logout-circle-r-line";
import Setting from "~icons/ri/settings-3-line";
import { UserFilled } from "@element-plus/icons-vue";

const {
  layout,
  device,
  logout,
  pureApp,
  username,
  isAdmin,
  goAdmin,
  toggleSideBar
} = useNav();
</script>

<template>
  <div class="navbar">
    <div class="navbar-left">
      <LaySidebarTopCollapse
        v-if="layout === 'vertical'"
        class="hamburger-container"
        :is-active="pureApp.sidebar.opened"
        @toggleClick="toggleSideBar"
      />
      <!-- 页面模块标题已移到内容区左上角，顶栏不再重复 -->
      <LaySidebarBreadCrumb v-if="false" class="breadcrumb-container" />
      <LayNavMix v-if="layout === 'mix'" />
    </div>

    <div v-if="layout === 'vertical'" class="navbar-center">
      <LaySearch id="header-search" />
    </div>

    <div v-if="layout === 'vertical'" class="navbar-right">
      <LaySearch class="navbar-search-icon" compact />
      <LaySidebarFullScreen id="full-screen" />
      <ThemeModeToggle />
      <el-dropdown trigger="click">
        <span class="el-dropdown-link navbar-bg-hover select-none">
          <el-icon class="navbar-avatar" aria-hidden="true"><UserFilled /></el-icon>
          <p v-if="username">{{ username }}</p>
        </span>
        <template #dropdown>
          <el-dropdown-menu class="logout">
            <el-dropdown-item v-if="isAdmin" @click="goAdmin">
              <IconifyIconOffline :icon="Setting" style="margin: 5px" />
              系统管理
            </el-dropdown-item>
            <el-dropdown-item divided @click="logout">
              <IconifyIconOffline :icon="LogoutCircleRLine" style="margin: 5px" />
              退出系统
            </el-dropdown-item>
          </el-dropdown-menu>
        </template>
      </el-dropdown>
    </div>
  </div>
</template>

<style lang="scss" scoped>
.navbar {
  display: flex;
  align-items: center;
  width: 100%;
  height: 52px;
  /* 左右内边距对称，搜索框的 flex 居中才与主内容容器完全一致。 */
  padding: 0 12px;
  color: var(--rp-text);
  background: var(--rp-surface);
  border-bottom: 1px solid var(--rp-line);
}

.navbar-left {
  display: flex;
  flex: 1 1 0;
  align-items: center;
  min-width: 0;
}

.navbar-center {
  flex: 0 1 420px;
  width: min(420px, 36vw);
  margin: 0 24px;
}

.navbar-right {
  display: flex;
  flex: 1 1 0;
  align-items: center;
  justify-content: flex-end;
  gap: 2px;
  min-width: 0;
  height: 52px;
}

.navbar-search-icon {
  display: none;
}

.hamburger-container {
  display: flex;
  align-items: center;
  height: 100%;
  margin-right: 4px;
  cursor: pointer;
}

.breadcrumb-container {
  display: none;
  min-width: 0;
  margin-left: 0;
  font-size: 12px;
}

.el-dropdown-link {
  display: flex;
  align-items: center;
  gap: 7px;
  height: 32px;
  padding: 0 8px;
  margin-left: 4px;
  color: var(--rp-text);
  cursor: pointer;
  border-radius: 6px;

  &:hover {
    background: var(--rp-hl-low);
  }

  p {
    max-width: 92px;
    overflow: hidden;
    font-size: 12px;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  img {
    width: 22px;
    height: 22px;
    border-radius: 50%;
  }
}

.logout {
  width: 132px;

  ::v-deep(.el-dropdown-menu__item) {
    display: inline-flex;
    flex-wrap: wrap;
    min-width: 100%;
  }
}

@media (max-width: 1200px) {
  .navbar-center {
    display: none;
  }

  .navbar-search-icon {
    display: block;
  }
}
</style>
