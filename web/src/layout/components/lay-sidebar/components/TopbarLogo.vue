<script setup lang="ts">
import { useNav } from "@/layout/hooks/useNav";

const { title, getLogo } = useNav();

// 顶栏 Logo 宽度只跟随侧边栏宽度；侧边栏折叠不影响它。
const logoWidth = "var(--app-sidebar-width, 210px)";
</script>

<template>
  <router-link
    :to="'/dashboard'"
    class="topbar-logo"
    :style="{ width: logoWidth }"
    :title="title"
  >
    <img :src="getLogo()" alt="logo" />
    <span class="topbar-logo-title">{{ title }}</span>
  </router-link>
</template>

<style lang="scss" scoped>
.topbar-logo {
  display: flex;
  flex: 0 0 auto;
  align-items: center;
  height: 56px;
  padding-left: 16px;
  overflow: hidden;
  text-decoration: none;
}

.topbar-logo img {
  display: block;
  flex: 0 0 auto;
  width: 28px;
  height: 28px;
}

.topbar-logo-title {
  margin-left: 10px;
  overflow: hidden;
  font-size: 17px;
  font-weight: 650;
  line-height: 56px;
  color: var(--app-text);
  text-overflow: ellipsis;
  white-space: nowrap;
}
</style>
