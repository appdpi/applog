import { defineStore } from "pinia";
import {
  store,
  getConfig,
  storageLocal,
  responsiveStorageNameSpace
} from "../utils";

const cachedEpThemeColor = () =>
  storageLocal().getItem<StorageConfigs>(
    `${responsiveStorageNameSpace()}layout`
  )?.epThemeColor;

// 模板默认蓝 #409EFF 视为未设置，统一迁移到 applog 的青绿主色。
const defaultEpThemeColor = () => {
  const cached = cachedEpThemeColor();
  if (!cached || cached.toUpperCase() === "#409EFF") {
    return getConfig().EpThemeColor ?? "#1677ff";
  }
  return cached;
};

export const useEpThemeStore = defineStore("pure-epTheme", {
  state: () => ({
    epThemeColor: defaultEpThemeColor(),
    epTheme:
      storageLocal().getItem<StorageConfigs>(
        `${responsiveStorageNameSpace()}layout`
      )?.theme ?? getConfig().Theme
  }),
  getters: {
    getEpThemeColor(state) {
      return state.epThemeColor;
    },
    /** 用于mix导航模式下hamburger-svg的fill属性 */
    fill(state) {
      if (state.epTheme === "light") {
        return "#409eff";
      } else {
        return "#fff";
      }
    }
  },
  actions: {
    setEpThemeColor(newColor: string): void {
      const layout = storageLocal().getItem<StorageConfigs>(
        `${responsiveStorageNameSpace()}layout`
      );
      this.epTheme = layout?.theme;
      this.epThemeColor = newColor;
      if (!layout) return;
      layout.epThemeColor = newColor;
      storageLocal().setItem(`${responsiveStorageNameSpace()}layout`, layout);
    }
  }
});

export function useEpThemeStoreHook() {
  return useEpThemeStore(store);
}
