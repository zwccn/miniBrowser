## 一句话定位

**Chrome 109（2023 年 1 月 11 日发布，V8 10.9）的语言基线是 ES2023，CSS 基线相当于 "CSS Level 3 后期 + Level 4 的一部分"。**

它对你有特殊意义：**Chrome 109 是最后一个支持 Windows 7 / 8 / 8.1 / 32 位 Windows 的版本**（Chrome 110 起不再构建这些平台的二进制）。国内政企、工控、信创替代过渡期里那批还没下线的 Win7 机器，网页能力天花板就是 109——把它定为你那个 Go 浏览器的兼容性目标，是选得很准的一档。

------

## 一、JS 版本：**完整 ES2023**

Chrome 109 的 V8 10.9 把 ES2015→ES2023 六个版本的语言特性全部落地，但**不覆盖 ES2024**。

| 边界          | 状态           | 说明                                                         |
| ------------- | -------------- | ------------------------------------------------------------ |
| ES2015–ES2020 | ✅ 全量         | class、模块、Promise、`Proxy`/`Reflect`、解构、`async/await`、可选链 `?.`、空值合并 `??`（均在 Chrome 80 前齐） |
| **ES2021**    | ✅ 全量         | `String.replaceAll`、逻辑赋值 `&&=`、`Promise.any`、`WeakRef`/`FinalizationRegistry`、Numeric separators（Chrome 85） |
| **ES2022**    | ✅ 全量         | 类公有/私有字段与私有方法、`static {}` 块（94）、`# accessor`（91）、顶层 `await`（89）、`Array.at`（92）、`Object.hasOwn`（93）、`Error.cause`（93）、RegExp `d` flag（91）、SHA top-level await in modules |
| **ES2023**    | ✅ 全量         | `Array.prototype.findLast/findLastIndex`（97）、Hashbang `#!`（91）、Symbols as WeakMap keys（91） |
| **ES2024**    | ❌ **基本没有** | `Object.groupBy` / `Map.groupBy`（116）、RegExp **`v` flag**（112）、`Promise.withResolvers`（119）、`ArrayBuffer.transfer/resize`（110/117）、well-formed JSON.stringify（111）——**109 上一个都跑不通** |
| 更新          | ❌              | `Array.fromAsync`(123)、Iterator helpers `.map/.filter/.take`(122/123)、`Float16Array`(127)、Temporal（至今未发布） |

**对你项目的含义**：moejs 的基线本来就 ≥ES2022 且 test262 全绿，**语言层已经天然满足 Chrome 109 目标**，不需要再补任何语法工作。

------

## 二、CSS：Chrome 109 的**已有**清单

| 模块         | Chrome 109 支持                                              | 落地版本      |
| ------------ | ------------------------------------------------------------ | ------------- |
| **选择器**   | Selectors L3 全量 + L4 大部分：`:is()` / `:where()` / `:not()` 复杂参数 | 88            |
|              | **`:has()`（父选择器）**                                     | **105**       |
|              | `:focus-visible`、`:default`、`:checked`、`:enabled`         | 86            |
| **层叠**     | 自定义属性 `var()`、`@property`                              | 49 / 85       |
|              | **`@layer` 级联层**                                          | **99**        |
|              | `!important`、Origin、Specificity 完整                       | —             |
| **布局**     | Flexbox L1（含 **`gap`**）                                   | 84            |
|              | **CSS Grid L1**（除 subgrid）                                | 57            |
|              | **Container Queries（尺寸查询 + `cqw/ch/cqmin` 单位）**      | **105**       |
|              | `position: sticky`                                           | 56            |
|              | 逻辑属性（`margin-inline`、`inset-block` 等）                | 87–89         |
|              | `aspect-ratio`                                               | 88            |
|              | `content-visibility: auto`                                   | 85            |
| **视觉**     | `border-radius`、`box-shadow`、多背景、4 类渐变（含 `conic-gradient` 69） | —             |
|              | `filter`（53）、`backdrop-filter`（76）、`mix-blend-mode`（41） | —             |
|              | **独立变换属性 `translate` / `rotate` / `scale`**            | **104**       |
|              | `accent-color`                                               | 93            |
| **滚动**     | `scroll-snap`（69）、`scroll-behavior`（61）、`overscroll-behavior`（63）、`scrollbar-gutter`（94）、`::-webkit-scrollbar` | —             |
| **文本**     | `font-variation-settings`（60）、`font-optical-sizing`（88）、`@font-face` `size-adjust`（92）、`text-decoration-thickness/underline-offset`（87）、`hyphenate-limit-chars`、`word-break`/`line-break`、`-webkit-line-clamp` | —             |
|              | **`lh` / `rlh` 单位（109 新增）**、`@font-face` 描述符 `auto` 值（109 新增） | **109**       |
| **动画**     | `@keyframes`、`transition`、WAAPI `Element.animate`、`animation-composition`（112? 谨慎） | 36+           |
| **媒体查询** | `@media (range)` 新语法、`prefers-color-scheme`、`prefers-reduced-motion` | 104 / 76 / 74 |
| **MathML**   | **MathML Core（109 首次支持）**                              | **109**       |

### ⚠️ Chrome 109 **没有**的 CSS（最容易误判的十个）

| 特性                                                         | 实际首发版本                                                 |
| ------------------------------------------------------------ | ------------------------------------------------------------ |
| **CSS Nesting 原生嵌套**                                     | **112**（109 只有需 flag 的 dev trial，写生产代码会静默失效） |
| `color-mix()`、`oklch()` / `lab()` / `color()`               | **111**                                                      |
| `popover` / `anchor positioning`（125）、`:nth-child(An+B of S)`（112） | ≥112                                                         |
| `subgrid`                                                    | **117**                                                      |
| `text-wrap: balance` / `pretty`                              | **114 / 118**                                                |
| View Transitions（`view-transition-name`）                   | **111**                                                      |
| Style Queries（`@container style()`）                        | **111**                                                      |
| Scroll-driven animations（`animation-timeline`）             | **115**                                                      |
| `float: inline-start/end`                                    | **118**                                                      |
| `scrollbar-width` / `scrollbar-color`（标准版）              | **121**                                                      |

**结论**：Chrome 109 ≈ **"CSS3 完整 + CSS4 的前 60%"**，而且正好卡在原生嵌套发布前一步。用 109 做基线，意味着** Sass/PostCSS 转译在你的目标用户那里仍然是刚需**——这反而是个好消息：你的样式层不需要实现 nesting。

------

## 三、HTML5 与 Web API

### 标签层

| 在 109                                                       | 不在 109                                                     |
| ------------------------------------------------------------ | ------------------------------------------------------------ |
| `<dialog>` + `showModal()`（105）、`inert` 属性（102）、`<picture>`/`srcset`/`sizes`、`loading="lazy"`、`<template>`、`<slot>`/Shadow DOM、`<details>`/`<summary>`、`<main>`/语义化标签全量 | **`popover` / `popovertarget`**（114）、**`<search>`**（119）、**`<fenced-frame>`**（116）、可定制 `<select>`（123/132）、`contenteditable="plaintext-only"`（更晚） |

### API 层（**有**）

| 类别          | 支持项                                                       |
| ------------- | ------------------------------------------------------------ |
| **模块**      | ES Modules（61）、**Import Maps（89）**、`rel="modulepreload"`（91）、顶层 await |
| **组件**      | Custom Elements v1（54）、Shadow DOM v1（53）、Element Internals（77）、ARIA IDL reflection（81） |
| **存储**      | IndexedDB、Cache API、Cookie Store（87）、Storage Buckets、**OPFS（桌面 102；Android 由 109 补齐）** |
| **网络**      | `fetch`、`AbortController`、Streams、Compression Streams（80）、**WebTransport + BYOB reader（109 新增）**、Service Worker、Push、**CHIPS 分区 Cookie（109 新增）** |
| **多媒体**    | `<video>/<audio>`、Media Source Extensions、**WebCodecs（94）**、WebRTC、AudioWorklet（66）、Media Session、`suppressLocalAudioPlayback`（109）、Conditional Focus（109） |
| **图形**      | **WebGL2（56）**、OffscreenCanvas（69）、`ctx.roundRect()`（99）、`canvas.toBlob` |
| **观测/性能** | IntersectionObserver（51）、ResizeObserver（64）、`structuredClone`（98）、BroadcastChannel（54）、Layout Instability（77）、`PerformanceResourceTiming` 响应码（109）、Speculation Rules（109 扩到同站跨源预渲染） |
| **设备/系统** | File System Access（86）、Clipboard API（66）、Web Share、Wake Lock（84）、Credential Management（83）、WebUSB/WebHID/Web Serial（89）、Bluetooth、Gamepad、Sensor |

### API 层（**没有**，做兼容性测试时要排除）

| 缺失项                                               | 首发版本                                                   |
| ---------------------------------------------------- | ---------------------------------------------------------- |
| **WebGPU**                                           | **113** ← 对做浏览器/图形项目最关键的一条。109 只有 WebGL2 |
| Popover API                                          | 114                                                        |
| `Array.fromAsync`、Iterator helpers                  | 122–123                                                    |
| View Transitions API                                 | 111                                                        |
| WebAssembly GC / SIMD 之后新增（128 等）             | 晚于 109                                                   |
| `navigator.storage` 部分扩展、`getHighEntropyValues` | 已有，但 Client Hints 字段较少                             |

------

## 四、把 Chrome 109 当作目标基线，对照你的设计稿

接上一轮那份评估，如果 **109 是靶子**，差距分布是这样的：

| 层             | Chrome 109 要求                                              | 你当前设计                                           | 差距性质                                  |
| -------------- | ------------------------------------------------------------ | ---------------------------------------------------- | ----------------------------------------- |
| JS 语言        | ES2023                                                       | moejs ≥ES2022 且 test262 全绿                        | **已达标，零工作量**                      |
| DOM/事件       | Element/Node 全量 + `getBoundingClientRect`、`getComputedStyle`、`classList`、Shadow DOM | 有基础子集，**无测量 API**                           | 中等，纯体力活                            |
| **布局**       | **block + inline + float + position(全五档) + flex + grid L1 + container queries** | **只有 block + inline，无 position/float/flex/grid** | **← 唯一的硬骨头，也是决定成败的一层**    |
| 盒/背景/边框   | L3 完整（多层背景、圆角、阴影、渐变）                        | 部分                                                 | 小                                        |
| **渲染帧循环** | `setTimeout`/`rAF`/事件循环                                  | **P4 未排期**                                        | **成本极低、价值极高，必须提到 P0**       |
| **脚本加载**   | `<script src>` + ES Modules + **Import Maps**                | **P4 未排期**                                        | **同上，不补就永远只能跑内联 demo**       |
| **文本**       | 系统字体 + shaping + CJK + `lh` 单位 + 换行连字              | **仅拉丁内嵌字库**                                   | **中文字体是国产化的准入条件，不能放 P4** |
| 图形           | WebGL2 + Canvas 2D + **MathML Core**                         | 无                                                   | 大；建议先只补 Canvas 2D，WebGL 后置      |
| 网络/安全      | CORS、Cookie、SOP、Service Worker                            | 有 `x/net` 基础                                      | 中                                        |

**一句判断**：以 Chrome 109 为基线，你缺的**不是任何"新特性"，而是 2008–2015 年就该有完的地基**——`position`/`float`/`flex`、`setTimeout`、`<script src>`、`getComputedStyle`、中文字体。这五件事做完，"能打开真实网页"就成立了；109 之后的特性（嵌套、`color-mix`、WebGPU、popover）全部可以合法地写进"不支持"清单，反而让规范边界干净。

------

需要我按这个 109 基线，把上一轮的 P0–P4 路线图重排成一版**带工作量估算和 WPT 测试目录锚点**的达标计划，或者整理成一份可以直接放进 README / 对外说明的《兼容性声明：本浏览器支持范围 = Chrome 109 的 X 子集，明确不支持 Y》？