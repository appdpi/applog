# 画像地图数据

- `world.zh.json`：由 [Umami](https://github.com/umami-software/umami) 的 `datamaps.world.json` 生成，保留 ISO3 边界；图中 `properties.name` 已按 ISO2 地区码转换为中文名，另存 `name_en`/`iso2`/`iso3` 以便匹配。南极洲已移除。
- `china.json`：省级边界来自阿里云 [DataV.GeoAtlas](https://datav.aliyun.com/portal/school/atlas/area_selector) 的 `100000_full.json`。

地图只用于展示已聚合的画像地理分布，不向浏览器发送单条会话原始 GeoIP 记录。

地图边界数据仅用于展示地理分布，版权归 Umami、阿里云 DataV 及原始数据提供方所有；本仓库不复制 Umami 的渲染组件代码。
