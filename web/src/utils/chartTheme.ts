import { computed, ref } from "vue";

/** 全局主题版本：html.dark 变化时触发所有图表重新取色。 */
const isDark = ref(false);
let observer: MutationObserver | null = null;

function sync() {
  if (typeof document !== "undefined") {
    isDark.value = document.documentElement.classList.contains("dark");
  }
}

if (typeof document !== "undefined" && !observer) {
  sync();
  observer = new MutationObserver(sync);
  observer.observe(document.documentElement, {
    attributes: true,
    attributeFilter: ["class"]
  });
}

function cssVar(name: string, fallback: string): string {
  if (typeof document === "undefined") return fallback;
  const value = getComputedStyle(document.documentElement).getPropertyValue(name).trim();
  return value || fallback;
}

/** 分类取色：DOM/SVG 里可直接用 CSS 变量；ECharts 里请改用 useChartTheme().palette（已解析为具体色值）。 */
export function chartColor(index: number): string {
  return `var(--rp-c${(index % 8) + 1})`;
}

/** 把 #rrggbb 色 a 向 b 混合 t（0–1），供 ECharts 渐变/热力底色使用（canvas 不能解析 CSS 变量）。 */
export function mixHex(a: string, b: string, t: number): string {
  const parse = (value: string): [number, number, number] | null => {
    const hex = value.trim().replace(/^#/, "");
    const full = hex.length === 3 ? hex.split("").map(ch => ch + ch).join("") : hex;
    if (!/^[0-9a-fA-F]{6}$/.test(full)) return null;
    return [0, 2, 4].map(i => parseInt(full.slice(i, i + 2), 16)) as [number, number, number];
  };
  const ca = parse(a);
  const cb = parse(b);
  if (!ca || !cb) return b;
  const mixed = ca.map((channel, i) => Math.round(channel + (cb[i] - channel) * Math.max(0, Math.min(1, t))));
  return `#${mixed.map(channel => channel.toString(16).padStart(2, "0")).join("")}`;
}

export function useChartTheme() {
  const palette = computed(() => {
    // 依赖 isDark 使切换主题时重新读取 CSS 变量
    void isDark.value;
    return Array.from({ length: 8 }, (_, i) =>
      cssVar(`--rp-c${i + 1}`, "#4080ff")
    );
  });

  const text = computed(() => {
    void isDark.value;
    return cssVar("--rp-subtle", "#86909c");
  });

  const axisLine = computed(() => {
    void isDark.value;
    return cssVar("--rp-line", "#e5e6eb");
  });

  const splitLine = computed(() => {
    void isDark.value;
    return cssVar("--rp-line", "#e5e6eb");
  });

  const surface = computed(() => {
    void isDark.value;
    return cssVar("--rp-surface", "#ffffff");
  });

  const onColor = computed(() => {
    void isDark.value;
    return cssVar("--rp-on-color", "#ffffff");
  });

  const tooltip = computed(() => ({
    confine: true,
    backgroundColor: cssVar("--rp-surface", "#ffffff"),
    borderColor: cssVar("--rp-line", "#e5e6eb"),
    borderWidth: 1,
    textStyle: { color: cssVar("--rp-text", "#1d2129"), fontSize: 12 },
    extraCssText: "box-shadow: 0 6px 16px rgba(0,0,0,.12); border-radius: 8px;"
  }));

  const fg = computed(() => {
    void isDark.value;
    return cssVar("--rp-text", "#1d2129");
  });

  /** 语义色（已解析为具体色值，供 ECharts/canvas 使用；DOM/SVG 可直接用 var()）。 */
  /**
   * 统一图例预设：条目少时右上横排，多时改为可滚动单行，
   * 避免在窄卡里挤压成两三个字。
   */
  const legendPreset = (count: number) =>
    computed(() => {
      void isDark.value;
      const many = count > 5;
      return {
        type: many ? ("scroll" as const) : ("plain" as const),
        top: 0,
        right: 0,
        icon: "circle",
        itemWidth: 8,
        itemHeight: 8,
        itemGap: many ? 12 : 10,
        pageIconSize: 8,
        textStyle: { color: text.value, fontSize: 10 },
        ...(many ? { width: "58%" } : {})
      };
    });

  const semantic = computed(() => ({
    foam: cssVar("--rp-foam", "#35c48d"),
    love: cssVar("--rp-love", "#f2696c"),
    gold: cssVar("--rp-gold", "#ffc24b"),
    rose: cssVar("--rp-rose", "#f78fb8"),
    pine: cssVar("--rp-pine", "#35c48d"),
    muted: cssVar("--rp-hl-med", "#e5e6eb")
  }));

  const legend = computed(() => ({
    icon: "circle",
    itemWidth: 8,
    itemHeight: 8,
    itemGap: 16,
    textStyle: { fontSize: 12, color: cssVar("--rp-subtle", "#86909c") }
  }));

  return {
    isDark,
    palette,
    fg,
    semantic,
    legendPreset,
    text,
    axisLine,
    splitLine,
    surface,
    onColor,
    tooltip,
    legend
  };
}
