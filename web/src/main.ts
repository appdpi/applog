import App from "./App.vue";
import router from "./router";
import { setupStore } from "@/store";
import { getPlatformConfig } from "./config";
import { MotionPlugin } from "@vueuse/motion";
import { useEcharts } from "@/plugins/echarts";
import { createApp, type Directive } from "vue";
import { loadTimePresets } from "@/utils/time";
import { useElementPlus } from "@/plugins/elementPlus";
import { injectResponsiveStorage } from "@/utils/responsive";
import { ElTooltip } from "element-plus";

// vxe-table 按需引入：表格内核 + 表格依赖的 Loading/Tooltip + 分页组件。
// `vxe-pc-ui/es/ui` 只注入全局默认配置（loading 图标、尺寸等），不注册组件；
// 中文语言包由 vxe-table / vxe-pc-ui 内置的 zh-CN 默认加载。
import "vxe-pc-ui/es/ui";
import VxeUITable, { VxeUI } from "vxe-table";
import VxeLoading from "vxe-pc-ui/es/loading";
import VxeTooltip from "vxe-pc-ui/es/tooltip";
import { VxePager } from "vxe-pc-ui/es/pager";
import "vxe-table/lib/style.css";
import "vxe-pc-ui/lib/style.css";

// 全站表格空单元格统一显示半角短横线（vxe 默认填充全角空格）。
VxeUI.setConfig({ emptyCell: "-" });

// 引入重置样式
import "./style/reset.scss";
// 导入公共样式
import "./style/index.scss";
// 一定要在main.ts中导入tailwind.css，防止vite每次hmr都会请求src/style/index.scss整体css文件导致热更新慢的问题
import "./style/tailwind.css";
import "element-plus/dist/index.css";
// Doona × Arco Token 必须在 Element Plus 之后、applog 组件样式之前
import "./style/tokens.css";
// 导入字体图标
import "./assets/iconfont/iconfont.js";
import "./assets/iconfont/iconfont.css";
// applog 主题必须最后导入，覆盖 Element Plus 默认变量
import "./style/applog.scss";
import "./style/shell.scss";

// 折叠侧栏的菜单 tooltip 由 Element Plus 内部创建，没有暴露 hide-after；
// 默认 200ms 的延迟会让上一个 tooltip 与下一个重叠。全站 tooltip 统一零延迟。
const tooltipProps = ElTooltip.props as Record<string, { default?: unknown }> | undefined;
if (tooltipProps?.hideAfter) tooltipProps.hideAfter.default = 0;

const app = createApp(App);

// 自定义指令
import * as directives from "@/directives";
Object.keys(directives).forEach(key => {
  app.directive(key, (directives as { [key: string]: Directive })[key]);
});

// 全局注册@iconify/vue图标库
import {
  IconifyIconOffline,
  IconifyIconOnline,
  FontIcon
} from "./components/ReIcon";
app.component("IconifyIconOffline", IconifyIconOffline);
app.component("IconifyIconOnline", IconifyIconOnline);
app.component("FontIcon", FontIcon);

// 全局注册按钮级别权限组件
import { Auth } from "@/components/ReAuth";
import { Perms } from "@/components/RePerms";
app.component("Auth", Auth);
app.component("Perms", Perms);

// 全局注册vue-tippy
import "tippy.js/dist/tippy.css";
import "tippy.js/themes/light.css";
import VueTippy from "vue-tippy";
app.use(VueTippy);

getPlatformConfig(app).then(async config => {
  setupStore(app);
  app.use(router);
  await router.isReady();
  injectResponsiveStorage(app, config);
  app
    .use(MotionPlugin)
    .use(useElementPlus)
    .use(VxeUITable)
    .use(VxeLoading)
    .use(VxeTooltip)
    .use(VxePager)
    .use(useEcharts);
  // 快捷时间范围来自「查询与异常」配置，挂载前先加载，保证首屏默认选中第一项
  await loadTimePresets();
  app.mount("#app");
});
