import type { App } from "vue";
import * as echarts from "echarts/core";
import {
  LineChart,
  BarChart,
  PieChart,
  GraphChart,
  TreemapChart,
  HeatmapChart,
  ScatterChart,
  MapChart
} from "echarts/charts";
import {
  GridComponent,
  TooltipComponent,
  LegendComponent,
  DataZoomComponent,
  ToolboxComponent,
  TitleComponent,
  VisualMapComponent,
  GeoComponent
} from "echarts/components";
import { CanvasRenderer } from "echarts/renderers";

const { use } = echarts;

/**
 * ECharts 按需注册，禁止 `import * as echarts from "echarts"` 全量引入。
 * @see https://echarts.apache.org/handbook/zh/basics/import/#按需引入-echarts
 */
use([
  LineChart,
  BarChart,
  PieChart,
  GraphChart,
  TreemapChart,
  HeatmapChart,
  ScatterChart,
  MapChart,
  GridComponent,
  TooltipComponent,
  LegendComponent,
  DataZoomComponent,
  ToolboxComponent,
  TitleComponent,
  VisualMapComponent,
  GeoComponent,
  CanvasRenderer
]);

export function useEcharts(app: App) {
  app.config.globalProperties.$echarts = echarts;
}

export default echarts;
