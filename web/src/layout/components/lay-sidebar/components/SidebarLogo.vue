<script setup lang="ts">
import { getTopMenu } from "@/router/utils";
import { useNav } from "@/layout/hooks/useNav";

defineProps({
  collapse: Boolean
});

const { title, getLogo } = useNav();
const version = __APP_INFO__.pkg.version;
</script>

<template>
  <div class="sidebar-logo-container" :class="{ collapses: collapse }">
    <transition name="sidebarLogoFade">
      <router-link
        v-if="collapse"
        key="collapse"
        :title="title"
        class="sidebar-logo-link"
        :to="getTopMenu()?.path ?? '/'"
      >
        <img :src="getLogo()" alt="logo" />
        <span class="sidebar-title">{{ title }}</span>
        <span class="sidebar-version">v{{ version }}</span>
      </router-link>
      <router-link
        v-else
        key="expand"
        :title="title"
        class="sidebar-logo-link"
        :to="getTopMenu()?.path ?? '/'"
      >
        <img :src="getLogo()" alt="logo" />
        <span class="sidebar-title">{{ title }}</span>
        <span class="sidebar-version">v{{ version }}</span>
      </router-link>
    </transition>
  </div>
</template>

<style lang="scss" scoped>
.sidebar-logo-container {
  position: relative;
  flex: 0 0 auto;
  width: 100%;
  height: 52px;
  overflow: hidden;

  .sidebar-logo-link {
    display: flex;
    flex-wrap: nowrap;
    align-items: center;
    height: 100%;
    padding-left: 16px;

    img {
      display: inline-block;
      width: 28px;
      height: 28px;
    }

    .sidebar-title {
      display: inline-block;
      margin: 0 0 0 10px;
      overflow: hidden;
      text-overflow: ellipsis;
      font-size: 17px;
      font-weight: 650;
      line-height: 52px;
      color: var(--rp-text);
      white-space: nowrap;
    }

    .sidebar-version {
      margin: 2px 0 0 8px;
      padding: 1px 5px;
      font-family: var(--rp-font-mono);
      font-size: 9px;
      font-weight: 500;
      line-height: 14px;
      color: var(--rp-subtle);
      background: var(--rp-overlay);
      border-radius: 4px;
      white-space: nowrap;
    }
  }
}
</style>
