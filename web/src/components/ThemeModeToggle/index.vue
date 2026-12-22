<script setup lang="ts">
import { computed } from "vue";
import { useDataThemeChange, type ThemeMode } from "@/layout/hooks/useDataThemeChange";
import SunLine from "~icons/ri/sun-line";
import MoonLine from "~icons/ri/moon-line";
import ComputerLine from "~icons/ri/computer-line";

defineOptions({ name: "ThemeModeToggle" });

const { overallStyle, setThemeMode } = useDataThemeChange();

const modes: Array<{ value: ThemeMode; label: string; icon: unknown }> = [
  { value: "light", label: "亮色", icon: SunLine },
  { value: "dark", label: "暗色", icon: MoonLine },
  { value: "system", label: "自动", icon: ComputerLine }
];

const mode = computed(() => overallStyle.value);
</script>

<template>
  <div class="theme-mode-group" role="group" aria-label="主题模式">
    <button
      v-for="item in modes"
      :key="item.value"
      type="button"
      class="theme-mode-button"
      :class="{ active: mode === item.value }"
      :title="`主题：${item.label}`"
      :aria-label="item.label"
      @click="setThemeMode(item.value)"
    >
      <IconifyIconOffline :icon="item.icon" />
    </button>
  </div>
</template>
