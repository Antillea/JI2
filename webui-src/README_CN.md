# JI2 精简正式前端候选（已集成到 mtun/webui-src）

> **集成说明（2026-12-29）**：本目录已作为 JI2 仓库的前端源码目录落地，下面的“结构/重建”按集成后的实际路径为准：
> - 原 `ui/` 的内容直接放在本目录（`package.json`、`vite.config.ts`、`tsconfig.json`、`src/`、两个 LICENSE）。
> - 生产产物写入 **`../webui/`**（仍是 index.html / app.js / app.css / theme.js / favicon.svg 五个白名单文件），由 `python tools/package.py` 生成；脚本会校验生产包不含演示 fixture、远程资产与 Node 运行时。
> - **不再生成 `precompressed/`**：后端静态路由不支持这些文件，也不协商 gzip，嵌入只会重复占用体积。
> - 离线预览 HTML 与测试截图写到 `dist-demo/`（已在 `.gitignore`），不会进入 `../webui/`。
> - `tests/*.py` 的路径已改为集成后的布局（生产测试读取 `../webui/`，预览测试读取 `dist-demo/`）；预览测试在按 Escape 前等待一帧并断言弹窗确实关闭（原检查点未等待 effect 挂载，在本机 Chromium 上偶发失败）。

基于 JI2 公共 main 1f3f90e78633baa45b64aa4317e256d332fd2ed8、HomeLab OS b128cd8dc6aab20aa50fb98965334ab30e543b8e 的既有确认视觉。真实路由器、固件构建、板端 RAM/Flash 峰值与长时运行均未测试，用户确认后再集成。

## 结构
- webui/：候选生产入口，只有现有白名单 index.html/app.js/app.css/theme.js/favicon.svg，全部静态本地，无远程资产、无外链字体，无模拟数据。后端原 CSP 仍可使用。
- ui/src/：同一视觉组件、实际 JI2 同源 API adapter（ji2-api.ts）、独立预览 fixture（ji2-mock.ts）和两入口。预览 fixture 绝不应放入 webui/。
- precompressed/：可选逐文件 gzip 资源，当前 JI2 1f3f90e 静态路由不支持这些文件或协商 gzip，不能直接替换 webui 或同时嵌入重复体积。实际后端压缩接入需要单独评估和授权。
- JI2-精简正式版-离线UI预览.html：本地可双击打开的 UI 演示，合成数据、零外部网络。
- tests/：真实 Chromium 浏览器检查；生产使用 route interception 模拟服务，禁止真实网络调用。
- NOTICE.txt：HomeLab OS、Kubai 静态 SVG、Preact、Tailwind MIT 完整许可。品牌名属各权利人；设备图为通用示意，不是产品照片。

## 重建
在此检查点内的 ui/ 运行 npm ci；随后 npm run typecheck、npm run build:production、npm run build:preview，再从检查点根目录执行 python tools/package.py。生产候选只由 production-entry.tsx 构建。预览单独由 preview-entry.tsx 构建。没有 WebGL、遥测历史数据库、地图、容器、网盘、MCP 或源 HomeLab 其他服务。本地浏览器使用 Preact 10.29.8 的 React 兼容层、静态选定 SVG 和原始样式/控件；Tailwind 仅编译现有组件。
测试需 Python Playwright + 本地 Chromium（可设置 CHROMIUM_EXECUTABLE；默认 Playwright 自带浏览器），先完成上述两个构建/打包。执行 python tests/preview-browser.py 或 python tests/production-browser.py。测试仅本地文件与拦截 HTTP origin，绝不连接实际路由器。

## 实测资源大小（字节）
| 版本 | raw | gzip -9, mtime=0 |
|---|---:|---:|
| 上一版完整离线视觉预览 | 712075 | 160222 |
| 本轮最终离线视觉预览 | 192693 | 49297 |
| 本轮生产候选 webui 五文件 | 189925 | 48263 |
| 当前 JI2 main 原 webui 五文件 | 113364 | 27170 |

对比上一版，离线预览 raw 减少 72.94%，gzip 减少 69.23%；对比 JI2 现有功能界面，正式候选五文件 raw 增加 76561 B、gzip 增加 21093 B。不能由此推断固件最终 squashfs 压缩或 RAM 开销。仅作为 UI 视觉与业务候选。

## 实际验证
- TypeScript 与 Vite 两套构建通过；生产 JS 不含演示 fixture 标志。
- Chromium 158 实测六页、浅深色、移动412px及窄320px、过滤/终端详情/确认框；JS 异常、CSP违规及外部请求均 0。原版关键几何 44px / 50px / 328px 均保持。
- 原 JI2 CSP 的生产适配器使用本地 URL 拦截测试：登录、CSRF、同源，两次 TUN 累计计数差计算速率、LAN/WiFi/TUN 写入参数、留空新密钥不泄露旧密钥、部分失败提示、出口直连警告及 401 会话重置均通过。没有真实路由器测试、没有真实执行网络/系统写操作。
- 实际 WAN 计数及逐设备吞吐接口不存在，生产不显示虚假速率。TUN 仅按真实接口累计字节的差值与采样时间做图，无历史初样本时显示未采样；进程指标失效显示横杠。
- 轮询仅在可见的概览页、5 秒状态/15 秒终端且前一轮结束后启动下一次；配置页面按需读写；暂停及隐藏时不持续采样。Gzip 是候选离线预压缩大小，并未改变 JI2 后端。

