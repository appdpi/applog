// 这里存放本地图标，在 src/layout/index.vue 文件中加载，避免在首启动加载
import { getSvgInfo } from "@pureadmin/utils";
import { addIcon } from "@iconify/vue/dist/offline";

// https://icon-sets.iconify.design/ep/?keyword=ep
import EpHomeFilled from "~icons/ep/home-filled?raw";
import EpHouse from "~icons/ep/house?raw";
import EpOdometer from "~icons/ep/odometer?raw";
import EpTrophy from "~icons/ep/trophy?raw";
import EpConnection from "~icons/ep/connection?raw";
import EpAim from "~icons/ep/aim?raw";
import EpSearch from "~icons/ep/search?raw";
import EpTrendCharts from "~icons/ep/trend-charts?raw";
import EpDataLine from "~icons/ep/data-line?raw";
import EpDataAnalysis from "~icons/ep/data-analysis?raw";
import EpWarning from "~icons/ep/warning?raw";
import EpCpu from "~icons/ep/cpu?raw";
import EpMonitor from "~icons/ep/monitor?raw";
import EpDownload from "~icons/ep/download?raw";
import EpCollection from "~icons/ep/collection?raw";
import EpDocument from "~icons/ep/document?raw";
import EpSetting from "~icons/ep/setting?raw";
import EpPieChart from "~icons/ep/pie-chart?raw";
import EpShare from "~icons/ep/share?raw";
import EpOperation from "~icons/ep/operation?raw";
import EpBell from "~icons/ep/bell?raw";
import EpCompass from "~icons/ep/compass?raw";
import EpLightning from "~icons/ep/lightning?raw";
import EpTimer from "~icons/ep/timer?raw";
import EpBox from "~icons/ep/box?raw";
import EpCircleCheck from "~icons/ep/circle-check?raw";

// https://icon-sets.iconify.design/ri/?keyword=ri
import RiSearchLine from "~icons/ri/search-line?raw";
import RiInformationLine from "~icons/ri/information-line?raw";

const icons = [
  // Element Plus Icon: https://github.com/element-plus/element-plus-icons
  ["ep/home-filled", EpHomeFilled],
  ["ep/house", EpHouse],
  ["ep/odometer", EpOdometer],
  ["ep/trophy", EpTrophy],
  ["ep/connection", EpConnection],
  ["ep/aim", EpAim],
  ["ep/search", EpSearch],
  ["ep/trend-charts", EpTrendCharts],
  ["ep/data-line", EpDataLine],
  ["ep/data-analysis", EpDataAnalysis],
  ["ep/warning", EpWarning],
  ["ep/cpu", EpCpu],
  ["ep/monitor", EpMonitor],
  ["ep/download", EpDownload],
  ["ep/collection", EpCollection],
  ["ep/document", EpDocument],
  ["ep/setting", EpSetting],
  ["ep/pie-chart", EpPieChart],
  ["ep/share", EpShare],
  ["ep/operation", EpOperation],
  ["ep/bell", EpBell],
  ["ep/compass", EpCompass],
  ["ep/lightning", EpLightning],
  ["ep/timer", EpTimer],
  ["ep/box", EpBox],
  ["ep/circle-check", EpCircleCheck],
  // Remix Icon: https://github.com/Remix-Design/RemixIcon
  ["ri/search-line", RiSearchLine],
  ["ri/information-line", RiInformationLine]
];

// 本地菜单图标，后端在路由的 icon 中返回对应的图标字符串并且前端在此处使用 addIcon 添加即可渲染菜单图标
icons.forEach(([name, icon]) => {
  addIcon(name as string, getSvgInfo(icon as string));
});
