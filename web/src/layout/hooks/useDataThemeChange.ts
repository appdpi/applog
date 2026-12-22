import { ref } from "vue";
import { useGlobal } from "@pureadmin/utils";

export type ThemeMode = "light" | "dark" | "system";

const themeMode = ref<ThemeMode>("light");
let systemListenerBound = false;

function normalizeMode(value?: string): ThemeMode {
  if (value === "dark" || value === "system") return value;
  return "light";
}

function systemPrefersDark(): boolean {
  return (
    typeof window !== "undefined" &&
    window.matchMedia?.("(prefers-color-scheme: dark)").matches === true
  );
}

function applyDocumentTheme() {
  if (typeof document === "undefined") return;
  const dark =
    themeMode.value === "dark" ||
    (themeMode.value === "system" && systemPrefersDark());
  document.documentElement.classList.toggle("dark", dark);
}

function bindSystemListener() {
  if (systemListenerBound || typeof window === "undefined") return;
  const media = window.matchMedia?.("(prefers-color-scheme: dark)");
  if (!media) return;
  media.addEventListener("change", () => {
    if (themeMode.value === "system") applyDocumentTheme();
  });
  systemListenerBound = true;
}

/**
 * 只保留亮色/暗色/自动三种主题模式。
 * 布局模式、标签页风格等自定义选项已经移除，不再读写。
 */
export function useDataThemeChange() {
  const { $storage } = useGlobal<GlobalPropertiesApi>();
  themeMode.value = normalizeMode($storage?.layout?.overallStyle);

  function persist() {
    if (!$storage?.layout) return;
    // responsive-storage 以整体赋值触发持久化；只改嵌套字段不会写回 localStorage。
    $storage.layout = {
      ...$storage.layout,
      overallStyle: themeMode.value,
      darkMode:
        themeMode.value === "dark" ||
        (themeMode.value === "system" && systemPrefersDark())
    };
  }

  function dataThemeChange(overall?: string) {
    themeMode.value = normalizeMode(overall ?? themeMode.value);
    applyDocumentTheme();
    persist();
  }

  function setThemeMode(mode: ThemeMode) {
    dataThemeChange(mode);
  }

  bindSystemListener();
  applyDocumentTheme();

  return {
    overallStyle: themeMode,
    setThemeMode,
    dataThemeChange
  };
}
