interface optionsItem {
  path: string;
  /** 搜索结果项不需要历史类型；进入历史后由 SearchModal 补齐。 */
  type?: "history" | "collect";
  meta: {
    icon?: string;
    title?: string;
    subtitle?: string;
  };
}

interface dragItem {
  oldIndex: number;
  newIndex: number;
}

interface Props {
  value: string;
  options: Array<optionsItem>;
}

export type { optionsItem, dragItem, Props };
