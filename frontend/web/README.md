# FluentInstall 前端 · 动画 / 滚动 / 单行设置 / 赞助交流修复版

来源：本次上传的 `frontend.txt`（实为 ZIP）→ 重命名为 `frontend_input.zip` → 解压得到 `web/`。
本包是**在解压后的完整工程上直接修复**的结果，保留 `bindings/` 与 Wails 后端调用，未删任何界面。

## 本轮追加修复

### 1. 单选项设置项真正只要 1 行

上一版只把内容里的 `.set-row` 压成一行，但分组头仍是「标题 + 副标题」两行，
下面再挂一个内容行，视觉上依旧是 2 行（两块）。本轮新增 `expSingle()`：
**整个设置项 = 一个只有 exp-head 的分组**，图标 + 标题 + 控件同处一行，
说明收进 `title` 悬停提示；不再生成 `exp-body`、`.set-row` 或 `.exp-sub`。
8 个单选项分组（语言 / 启动页面 / 主题模式 / 强调色 / 窗口特效 / 字体 /
指定解锁内核 / 清单源更新方式）全部改为单行，控件交互照常。

### 2. 侧栏顺序：赞助和设置放重启 Steam 下方

`BOTTOM_ITEMS` 改为「赞助 → 设置」，`renderSidebar()` 把重启 Steam、
赞助、设置依次写入 `#navFoot`；`#navMain` 只放主页 / 搜索 / 功能项。
指示条轨道 `inset:0` 覆盖整个侧栏，位置计算不受影响。

### 3. 二维码点击直接打开图片，不再悬浮放大

删除 `.qr:hover` / `.pay-card:hover .qr` 的缩放放大与
`hover_to_zoom` 文案，改为 `data-act` 点击：赞助页走 `donate-open-qr`、
赞助对话框走 `sponsor-open-qr`，点击后直接用 ContentDialog 打开原图大图。
悬浮时 transform 不变（验收实测），只有点击才打开图片。

### 4. 赞助界面新增「交流」

赞助对话框与赞助页各新增「交流」区块，两个链接均走系统浏览器
（`FI.backend.Browser.OpenURL`）：

- 腾讯频道：https://pd.qq.com/s/fg1vd0v17
- Telegram：https://t.me/+vTrqXKpRJE9kNmVl

三语文案 `comm_title` / `comm_qq_channel` / `comm_telegram` /
`click_to_view_image` 已补齐。

**验收**：本轮 41 项专项验收 0 失败（单行几何 / 侧栏顺序与导航 /
悬浮不变 + 点击打开图片 / 交流链接与三语文案 / 11 页回归）；
上一轮 52 项动画与滚动验收同步回归 0 失败。

## 本次修复

### 1. 设置与部分界面无弹出动画

根因有三处：

- `router.js` 在同页 refresh 时给 `.view` 挂上 `no-anim`，并长期保留；CSS 里的
  `.view.active.no-anim` / `.view.no-anim .stagger > *` 把该视图及子元素的动画一并
  `animation: none !important`，导致后续分组、面板、弹出效果全部消失。
- 下拉浮层 `.combo-pop.open` 只用了纯透明度 `combo-fade`；折叠体 `exp-in` 也被改成
  纯淡入，都没有「弹出」的位移/缩放。
- 各页面大量「只替换 `innerHTML`」的局部重绘（D加密/脱壳/Uplay 标签页、搜索结果、
  游戏列表、账号/云存档/成就编辑器、对话框正文等）完全没有动画。

修复：

- 动画抑制改为**容器级精确抑制**：同页重绘时只给新插入的 `.stagger/.card-grid/.stat-grid`
  容器加 `no-anim`，不再挂在 `.view` 上，弹层动画不受影响；切页重新渲染时自动恢复入场动画。
- `.combo-pop.open` 恢复 `flyout-enter`（缩放 + 上浮弹出），`exp-in` 恢复位移弹出，
  新增通用 `fi-pop` 用于标签面板与局部重绘。
- 新增 `FI.ui.popIn(el)`：统一给局部重绘容器加弹出动画并顺带守护滚动位置，已接入 13 处重绘点。

> 下拉浮层此前已挂在 `document.body` 并用 data-combo-id 关联，恢复带 transform 的动画
> 不会破坏其 `position: fixed` 定位。

### 2. 设置点击壁纸自动回到顶部（并杜绝此现象）

根因：`goto()` 每次都执行 `view.classList.remove('active'); void offsetWidth; add('active')`。
`.view` 是 `display:none` 规则，短暂隐藏会让 `#content` 的可滚动高度塌陷，浏览器把
`scrollTop` 夹到 0；恢复显示后不会自动还原。点「选择图片/选择视频」会触发
`FI.router.refresh()`，于是必现回顶。`if (!isRefresh) scrollTop = 0` 那行并不能阻止它。

修复（三层保障，杜绝所有同类路径）：

- 同页重绘**不再移除/重加 `active`**、不隐藏视图，从源头消除高度塌陷；
- `goto()` 在重绘前记录 `scrollTop`，重绘后立即恢复，并用 `requestAnimationFrame` 在
  布局稳定后二次校准（应对图片/字体/异步区块引起的高度变化）；
- `hashchange` 同页、语言切换刷新、`rerenderExp()`、以及所有 `FI.ui.popIn()` 局部重绘
  都走同一守护；切页仍按预期回到顶部。

### 3. 设置选项只有一个项只要 1 行

设置分组头已经显示「标题 + 副标题」，内容里的 `.set-row` 又重复「标题 + 说明」两行文本。
现把单选项行改为紧凑单行：`标题 + 控件` 同一行，说明文字保留在分组头与 `title` 悬停提示中。
8 个单选项行由 66px 两行压到约 50px 一行，信息不丢失。

## 运行方式

本版是 **Wails v3 前端**：`js/backend.js` 为 ES module，需由 Wails 运行时提供
`/wails/runtime.js`，并通过 `../bindings/**` 调用 Go 后端（包内已含 bindings）。
请按原工程方式由 Wails 嵌入运行，或在 `npm run dev` 的 Wails 开发流程中使用；
纯浏览器直接双击 `index.html` 因缺少 Wails 运行时不会启动（与早期纯演示补全版不同）。

## 验收

Chromium + Playwright（注入 Wails runtime 桩以模拟真实环境）：

- **51 项专项验收：0 失败** —— 初次/同页重绘/切页往返的入场与弹出动画名、下拉
  `flyout-enter`、对话框 `popIn`、分组 `exp-in`、标签切换 `fi-pop-in`；
  24 个设置动作 + 开关/滑块/下拉/分段控件 + 连续 refresh + 同页 hash + 语言切换，
  逐项核对滚动位置零跳动；8 个设置行全部单行；11 个页面无白屏、无 JS 异常。
- 修复前后实测对比：点「选择图片」滚动位置 `1852 → 0`（修复前）变为
  `1747 → 1747`（修复后）；设置行 `2 行 / 66px` 变为 `1 行 / 52px`。

对比截图见 `screenshots/动画与滚动及设置行修复对比.png` 与
`screenshots/单行设置与赞助界面修复对比.png`。
