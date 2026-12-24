# miniBrowser 特性 TODO 清单（Chrome 109 基线）

> 基线说明：Chrome 109（2023-01-11，V8 10.9）≈ ES2023 + CSS Level 3 完整 + Level 4 前 60%。
> JS 语言层由 moejs 提供，已满足 ES2023；本清单仅记录 **Chrome 109 已有、miniBrowser 尚未实现** 的能力。
> 评估文档：`docs/chrome109.md`（其第 4 节为早期设计稿对照，已过时）。
> 当前代码基线：P0~P6、P7-A、P7-B 全部 15 项，以及 P7-C 批次1~2（8 项）均已完成；Container Queries、`content-visibility: auto`、Shadow DOM/Custom Elements 与 SVG/音视频/WebGL2 按用户确认暂缓或单独立项。

## 工作量标记

- **S**：约 0.5–1 天，局部解析/绘制属性
- **M**：约 1–3 天，需新增子系统或跨层联动
- **L**：约 3–7 天，涉及布局/合成主干
- **XL**：1 周以上，独立大模块

---

## P7-A：高频 × 小/中工作量（ROI 最高） — 已完成 ✅

| # | 特性 | Chrome 109 首发 | 工作量 | 状态 |
|---|------|----------------|--------|------|
| A1 | `calc()` 数值表达式（多单位线性组合、嵌套展开） | 26 | S | 已完成 |
| A2 | CSS 自定义属性 `var()`（继承、回退、循环保护） | 49 | S–M | 已完成 |
| A3 | `@media`（`min/max-width`、`min/max-height`、`prefers-color-scheme`、`prefers-reduced-motion`、`orientation`；`-dark-mode`） | 早期 / 76 | M | 已完成 |
| A4 | `min-height` / `max-height` | 早期 | S | 已完成 |
| A5 | `text-indent` / `letter-spacing` / `word-spacing` | 早期 | S | 已完成 |
| A6 | `text-overflow: ellipsis` + `white-space: nowrap` | 早期 | S | 已完成 |
| A7 | `box-shadow` / `text-shadow` | 10 / 早期 | S–M | 已完成（多层矩形近似模糊） |
| A8 | `background-image` / `size` / `position` / `repeat` + `linear-gradient` | 早期 | M | 已完成（单图） |
| A9 | `outline` / `accent-color` / `cursor` | 早期 / 93 | S | 已完成 |
| A10 | `aspect-ratio` | 88 | S | 已完成 |
| A11 | `getComputedStyle()`（含 `getPropertyValue`） | 早期 | S–M | 已完成 |
| A12 | DOM 补齐：`insertBefore`、`replaceChild`、`cloneNode`、`firstChild`/`nextSibling`、`childNodes`、`dataset`、`closest`、`matches`、`getElementsByTagName/ClassName`、`remove()`、`offsetWidth/Height` | 早期 | S–M | 已完成 |
| A13 | `Event` 构造 + `dispatchEvent` + 捕获阶段 + `options.once` | 早期 | M | 已完成 |
| A14 | `text-transform`、`word-break` / `overflow-wrap`（CJK 换行） | 早期 | S | 已完成（`overflow-wrap` 解析，长词折行已有） |
| A15 | `@font-face`（本地/HTTP 字体） | 早期 | M | 已完成 |

> 已知近似：阴影模糊以多层递减透明度矩形近似；`letter-spacing` 逐 rune 绘制；`dataset` 对已存在 `data-*` 双向同步（新增字段需先 `setAttribute`）；`getComputedStyle` 返回属性快照；`background-image` 仅单图（多背景见 B6）。

## P7-B：高频 × 大工作量 / 中频 × 中小工作量 — 全部完成 ✅

| # | 特性 | Chrome 109 首发 | 工作量 | 状态 |
|---|------|----------------|--------|------|
| B1 | CSS Grid L1（除 subgrid） | 57 | L | 已完成（`grid-template-columns/rows` 的 `fr`/`px`/`%`/`auto`/`minmax`/`repeat`、`grid-auto-*`、`grid-column`/`grid-row` 线号与 `span`、`grid-auto-flow`、稀疏自动放置、`gap`、`justify-items`/`align-items`/`justify-content`/`align-content`） |
| B2 | `transform` + 独立 `translate`/`rotate`/`scale` | 36 / 104 | L | 已完成（`matrix`/`translate*`/`scale*`/`rotate`/`skewX/Y`、`transform-origin`、独立属性按规范顺序组合、绘制指令 CTM 传播） |
| B3 | `@keyframes` + `transition` + `animation` | 36+ | L | 已完成（`@keyframes`/`@-webkit-keyframes`、`animation`/`transition` 简写与长手、颜色/数值/长度/变换矩阵插值、缓动函数、迭代与填充模式、主循环时钟驱动） |
| B4 | `::before` / `::after` / `::placeholder` 伪元素 | 早期 | M | 已完成（`content` 字符串与 `attr()` 组合、合成文本盒参与行内流、表单占位符与自定义颜色） |
| B5 | L4 选择器 `:is()` / `:where()` / `:has()` / `:focus-visible` / `:checked` / `:disabled` | 88 / 105 / 86 | M | 已完成（`:is`/`:where` 展开、`:has(> X)` 子组合器、`:focus-visible` 属性映射；`:checked`/`:disabled` 由 cascadia 原生支持） |
| B6 | 多背景 / `background-clip`/`origin` / `conic-gradient` | 69 | M–L | 已完成（逗号分层、首层在上、`background` 简写重置图层、`background-clip`/`origin` 三盒、画布背景传播、`conic-gradient(from <angle>, ...)`） |
| B7 | `<textarea>` 多行编辑、`<select>` 下拉、表单校验（`required`/`pattern`） | 早期 | M | 已完成（Enter 换行、下拉弹层与 `change`、`validity`/`checkValidity`/`reportValidity`/`setCustomValidity`、`:valid`/`:invalid` 与提交拦截） |
| B8 | `<picture>` / `srcset` / `sizes` / `loading="lazy"` | 早期 | M | 已完成（`<source media|type>` 选择、`w`/`x` 描述符与 `sizes` 媒体条件、视口外延迟加载） |
| B9 | Canvas 2D 剩余：`translate/rotate/scale/setTransform`、`roundRect`、`measureText`、`getImageData`/`putImageData`、`toDataURL` | 99 | M | 已完成（含 `transform`/`resetTransform`/`getTransform`，ImageData.data 为普通 JS Array，roundRect 统一圆角） |
| B10 | `fetch` / `XMLHttpRequest` + `URL` / `URLSearchParams` | 早期 | M–L | 已完成（真实 Promise、Response.text/json/headers/clone、同步与异步 XHR、`responseType=json`、URL 全属性双向读写与 searchParams 同步） |
| B11 | `localStorage` / `sessionStorage` / `document.cookie` | 早期 | M | 已完成（按 origin 隔离，localStorage 与 Cookie 持久化到 `%LOCALAPPDATA%/miniBrowser/storage`） |
| B12 | `ResizeObserver` / `MutationObserver` / `IntersectionObserver` | 64 / 51 | M | 已完成（DOM 变更记录 + 微任务近似投递；`observe`/`unobserve`/`disconnect`/`takeRecords`；`contentRect`/`borderBoxSize`/`intersectionRatio`/`rootBounds`/`rootMargin`/`threshold`） |
| B13 | `scroll-behavior: smooth`、`scroll-snap`、`scroll-padding`/`scroll-margin` | 61 / 69 | M | 已完成（`x/y/both` + `proximity/mandatory`、`start/center/end`、`scroll-padding`/`scroll-margin` 四边与单边、300ms 缓动平滑滚动） |
| B14 | ES Modules（`<script type="module">`）+ Import Maps | 61 / 89 | M–L | 已完成（moejs Importer 同源模块图、静态 import/export、`<script type="importmap">` 的 `imports`/`scopes` 精确与前缀映射、相对路径解析） |
| B15 | `filter` / `backdrop-filter` / `mix-blend-mode` | 53 / 76 / 41 | L | 已完成（`grayscale`/`sepia`/`invert`/`brightness`/`contrast`/`saturate`/`opacity` 颜色矩阵滤镜应用于纯色/渐变/图片/Canvas；`mix-blend-mode` 的 `multiply`/`screen`/`overlay` 与 `isolation: isolate`；`backdrop-filter` 仅解析未做实时背景采样） |

## P7-C：低频 × 中小工作量 — 已完成 ✅

| # | 特性 | Chrome 109 首发 | 工作量 | 状态 |
|---|------|----------------|--------|------|
| C1a | `@layer` 级联层 | 99 | M | 已完成（`@layer` 语句与块、匿名层、跨 `<style>`/`<link>` 全局层顺序、未分层覆盖、普通与 `!important` 层序反转） |
| C1b | `@property` 自定义属性注册 | 85 | M | 已完成（`syntax` 类型校验、`inherits`、`initial-value`、`getComputedStyle().getPropertyValue('--x')` 可读计算快照） |
| C1c | `lh` / `rlh` 单位 + 逻辑属性 | 109 / 87–89 | S–M | 已完成（`lh`/`rlh` 与 `calc()` 组合、`margin/padding/inset/border` 的 `inline/block` 映射、`inline-size`/`block-size`、`text-align: start/end`） |
| C2a | `overscroll-behavior` | 63 | M | 已完成（`x`/`y` 与双值、滚轮触底后滚动链传播、`contain`/`none` 阻断） |
| C2b | `scrollbar-gutter` | 94 | S–M | 已完成（`stable`、`stable both-edges`；overlay 轨道预留与反向非交互 gutter） |
| C2c | `::-webkit-scrollbar` 外观定制 | 早期 | M | 已完成（`width`/`height`、`-track`/`-thumb` 的 `background` 与 `border-radius`；绘制与命中几何同步） |
| C3a | `inert` 属性 | 102 | S | 已完成（沿 DOM 继承、命中测试与焦点屏蔽、滚动条命中排除） |

> 已知近似：`@layer` 不涉及 `@import ... layer()`；`@property` 支持 `<color>`/`<length>`/`<length-percentage>`/`<percentage>`/`<number>`/`<integer>`/`<angle>`/`<*>` 与逗号联合语法，不做 typed 动画插值；逻辑属性仅按水平书写模式 `horizontal-tb` 映射且四边边框共用一个 `BorderWidth`/`BorderColor`；`overscroll-behavior: contain` 与 `none` 在无原生回弹的实现中等价；`scrollbar-gutter` 在 overlay 滚动条下仅体现为轨道预留，不改变布局宽度；`::-webkit-scrollbar` 不支持按钮与滚动条角部子伪元素；`inert` 不改变视觉外观（按规范不强制灰显）。

## P7-C 后置 / 单独立项（用户确认）

| # | 特性 | Chrome 109 首发 | 工作量 | 状态 |
|---|------|----------------|--------|------|
| C1 | Container Queries（尺寸查询 + `cqw`/`ch`/`cqmin`） | 105 | L | 暂缓（需布局主干二次评估） |
| C2 | `content-visibility: auto` | 85 | L | 暂缓（需屏幕外子树跳过布局/绘制） |
| C3 | Shadow DOM / Custom Elements / `<slot>` | 54–102 | XL | 单独立项（全链路重构） |
| C4 | SVG 全量、MathML Core、`<video>`/`<audio>`、WebGL2、WebCodecs/WebRTC | 56–109 | XL | 单独立项（暂不做） |

## 工程化工具（便于测试验证）

| 工具 | 状态 | 说明 |
|---|---|---|
| 窗口模式地址栏 | 已完成 ✅ | 顶部 44px 地址栏：`Ctrl+L` 聚焦、文本编辑、后退/前进/刷新/前往按钮；支持 `http(s)://`、`file://`、本地绝对/相对路径（目录自动补 `index.html`）、裸域名自动补 `https://`，加载失败在地址栏红色提示；离屏 `-png` 模式不显示，不影响黄金图回归 |
| GitHub Actions CI | 已完成 ✅ | `.github/workflows/ci.yml`：push/PR 触发零 CGO 全量 `go test -count=1 ./...` + windows/386、windows/amd64 交叉编译 |
| 黄金图回归 | 已完成 ✅ | `golden_test.go` + `testdata/golden/*.png`（7 用例）：`GOLDEN_CHECK=1` 逐像素比对，`GOLDEN_UPDATE=1` 重生成基线 |
| 单元测试补齐 | 已完成 ✅ | `internal/dom`、`internal/event` 补单测；顺带修复 `AppendChild`/`InsertBefore`/`ReplaceChild` 环检测方向反转的 bug；`TestHitTestTransform` 验证 transform 逆 CTM 命中测试（该能力实际已实现，`整体设计.md` §5.3 旧说明已过时） |
| 节点级增量重排 | 已完成 ✅ | `incremental.go` + `internal/css/delta.go` + `internal/layout/incremental.go`：DOM `DirtyRoots` 追踪、L1 增量样式级联、L2 视觉属性跳过 Layout、L3 隔离边界子树局部重排、其余全量降级；`incremental_test.go` 7 类变更逐像素等价，200 段落基准视觉-only 40×/子树 31× 加速 |

## 明确不做（Chrome 109 本身不支持，或超出轻量内嵌渲染器定位）

原生 CSS Nesting（112）、`color-mix()`/`oklch()`/`lab()`（111）、`popover`（114）、`subgrid`（117）、`text-wrap: balance`（114）、View Transitions（111）、`scrollbar-width`（121）、WebGPU（113）、`Array.fromAsync`（123）、CSS 动画滚动驱动（115）、完整 Fetch/Worker/Storage 体系。
