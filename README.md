# gobrowser

纯 Go、零 CGO 的轻量级浏览器最小闭环（T0~T7 + P0~P7-C 批次1~2 全部完成）。
标签基线对齐 **W3C HTML 5.2（2017）**，CSS 对齐 CSS 2.1 + Selectors Level 3/4 子集，定位/浮动扩展对齐 CSS 2.1 §9/§10、Flexbox 对齐 **CSS Flexible Box Layout Module Level 1（2018-11-06 CR）**、表格布局对齐 CSS 2.1 §17（auto/fixed 列宽与折叠边框）、`overflow` 与滚动对齐 CSS 2.1 §11.1.1、`position: sticky` 对齐 CSS Positioned Layout Level 3；以 **Chrome 109** 为高频特性目标基线，已落地 `calc()`/`var()`、`@media`、`@layer`/`@property`/`lh`/逻辑属性、`@font-face`、阴影/渐变背景/文本与视觉属性、伪元素与 L4 选择器子集、`::-webkit-scrollbar`/`scrollbar-gutter`/`overscroll-behavior`/`inert`；JS 语言对齐 **ECMAScript 2022（ES13）**。标准选型、架构分层与演进路线的完整说明见 [`整体设计.md`](整体设计.md)，剩余能力与分级见 [`todo清单.md`](todo清单.md)。

## 数据链路

```
HTML -> DOM <-> JS -> CSSOM -> Layout -> Render Tree -> Draw Commands -> ggcanvas -> GPU
```

## 分层与依赖倒置

| 包 | 职责 | 关键依赖 |
|---|---|---|
| `internal/host` | 窗口、事件循环、图形后端选择 | gogpu |
| `internal/browser` | 窗口地址栏 UI 与地址规范化 | paint、css、render |
| `internal/render` | ggcanvas 封装、字体、MeasureText | gg、ggcanvas、gofont |
| `internal/dom` | HTML 解析建树 + 变更 API + 脏标记 | x/net/html |
| `internal/css` | 声明解析、选择器匹配、ComputedStyle | cascadia |
| `internal/layout` | 盒模型布局，绝对坐标计算 | 仅依赖 `layout.Measurer` 接口 |
| `internal/paint` | 布局树 -> 与图形库无关的绘制指令 | 仅依赖 layout/css 数据结构 |
| `internal/js` | JS 引擎接口 + moejs DOM 桥接 | MoeForge/moejs |
| `internal/base` | Loader 接口 + HTTP 实现、MediaPlayer 占位 | net/http |

`layout.Engine` 通过 `Measurer` 接口向渲染层索取文本度量，不直接依赖 gg；`paint` 层输出纯指令，便于替换渲染后端或做离屏导出；`js.Engine` / `base.Loader` / `base.MediaPlayer` 均为接口，可插拔替换。

## 已支持的 HTML / CSS 子集

- **HTML**：`x/net/html` 提供完整 HTML5 解析与容错；DOM 保留元素/文本节点，支持 HTML 5.2 常见语义标签、`<style>` / 内联 `style` / 内联 `<script>`。
- **HTML 5.2 UA 默认样式（P0）**：`h1~h6`、`strong/b`、`em/i`、`u/ins`、`s/del`、`mark`、`small/sub/sup`、`code/kbd/samp/pre`、`br`、`hr`、`ul/ol/li`（圆点/序号）、`dl/dt/dd`、`blockquote`、`a`、`[hidden]`。`<pre>` 保留空白，普通文本折叠连续空白并保留行内边界空格。
- **CSS 继承规则**：`color` / `font-size` / `font-weight` / `font-style` / `font-family` / `line-height` / `text-align` / `text-decoration` / `white-space` / `visibility` / `list-style` 继承；`display` / `margin` / `padding` / `background-color` 等非继承属性各节点独立取 UA 初始值。
- **CSS 属性（P0/P1 基础）**：`color`、`background`/`background-color`、`font-size`/`font-weight`/`font-style`/`font-family`、`display`（block/inline/inline-block/list-item/flex/inline-flex/none）、`margin`/`padding`（含 1~4 值简写与 auto）、`width`/`height`/`min-width`/`max-width`/`box-sizing`、`border`/`border-width`/`border-style`/`border-color`/`border-radius`、`line-height`、`text-align`、`text-decoration`、`white-space`、`vertical-align`、`visibility`、`opacity`、`list-style`；支持 `!important`。
- **长度与颜色单位**：`px`/`pt`/`em`/`rem`/`%`/`vw`/`vh` 与 `calc()` 多单位线性组合；`#rgb`/`#rgba`/`#rrggbb`/`#rrggbbaa`/`rgb()`/`rgba()`/`hsl()`/`hsla()`/148 个 CSS 具名色/`transparent`。
- **布局**：块级流 + 行内流（嵌套行内元素、按词/按字断行、行内对齐、行内块原子盒、垂直外边距折叠、列表标记、`br` 换行），`display: none` 跳过。
- **字体**：`gofont` 内嵌 8 套字形（常规/粗体/斜体/粗斜体 × 无衬线/等宽），零外部字体文件依赖。
- **外部资源（P1）**：`<link rel="stylesheet">` 与 `<base href>` 支持相对路径解析；`<img>` 支持 PNG/JPEG/GIF 解码、固有尺寸、HTML `width`/`height` 属性、CSS 宽高与等比缩放、加载失败时显示 `alt`。
- **事件与表单（P2）**：动态伪类 `:hover` / `:active` / `:focus`（内部属性映射，保持与 Selectors L3 相同的特异性）；命中测试与冒泡分发；`input`（text/search/password/email/url/tel/number/checkbox/radio/button/submit/reset）、`button`、`textarea`、`select/option`、`form` 的 UA 样式、绘制与默认交互（勾选/互斥、文本输入、退格、提交/重置）。
- **定位与层叠（P3，CSS 2.1 §9/§10）**：`position: static/relative/absolute/fixed`、`top`/`right`/`bottom`/`left`（含负值）、包含块（非 static 祖先 padding box / 视口）、`z-index`（含负值，按 CSS 2.1 Appendix E 绘制顺序并同步命中测试）；`float: left/right` 与 `clear: left/right/both`，行内文本绕排与父容器包含浮动。
- **Flexbox（P3，CSS Flexible Box Layout L1）**：`display: flex` / `inline-flex`、`flex-direction`、`flex-wrap`、`justify-content`、`align-items`、`align-content`、`align-self`、`flex-grow` / `flex-shrink` / `flex-basis` / `flex` 简写、`order`、`gap` / `row-gap` / `column-gap`；空白匿名 flex item 不渲染。
- **中文字体（P4）**：内嵌 `gofont` 拉丁字形 + 系统 CJK 字体（TTF/TTC）按字形回退，中英混排正常显示；`-font` 可显式指定单一字体文件。
- **脚本与定时器（P4）**：按文档顺序加载执行外链 `<script src>`（非经典 `type` 跳过）；`window.setTimeout` / `setInterval` / `clearTimeout` / `clearInterval`，窗口模式由帧更新驱动，离屏模式可由 `-virtual-time` 推进虚拟时钟。
- **现代 HTML 元素（P4）**：`<details>` / `<summary>` 展开折叠与 `toggle` 事件、`<dialog>` 的 `open` / `show()` / `showModal()` / `close()`（含居中与半透明遮罩）、`<template>` 内容 inert（不渲染、不被选择器命中、不执行内部脚本，可通过 `content.innerHTML` 读写）。
- **Canvas 2D 子集（P4/P5）**：`<canvas>` 替换元素（HTML `width`/`height` 属性、CSS 宽高），`getContext('2d')` 支持 `fillStyle` / `strokeStyle`（颜色或渐变对象）/ `lineWidth` / `globalAlpha` / `font` / `lineCap` / `lineJoin`、`fillRect` / `strokeRect` / `clearRect`、`beginPath` / `moveTo` / `lineTo` / `rect` / `arc` / `closePath` / `fill` / `stroke` / `clip`、`fillText` / `strokeText`、`save` / `restore`、`createLinearGradient` / `createRadialGradient` + `addColorStop`、`drawImage`（`<img>` 与 `<canvas>`，支持 3/5/8/9 参形式）、`isPointInPath`；P7-B 补齐 `translate` / `rotate` / `scale` / `transform` / `setTransform` / `resetTransform` / `getTransform`、`roundRect`、`measureText`、`getImageData` / `putImageData`、`toDataURL`。
- **表格布局（P4/P5，CSS 2.1 §17）**：`table-layout: auto`（最小/最大内容宽度水填充算法，默认值）与 `fixed`（`<col>`/`<colgroup>` 与首行单元格宽度、其余均分）、`caption`、`thead`/`tbody`/`tfoot`、`colspan`/`rowspan` 网格分配、匿名 `table-cell` 包装、单元格 `vertical-align`（top/middle/bottom）、`border-collapse: collapse` 边框冲突消解（宽度优先、来源优先级次之）。
- **overflow 与 sticky（P5）**：`overflow: visible/hidden/auto/scroll` 容器裁剪（含嵌套裁剪与命中测试同步）、元素 `scrollTop` / `scrollLeft` 滚动偏移；`position: sticky` 按最近 `overflow` 容器或视口吸附，并受父容器约束，绘制于普通流内容之上。
- **滚动交互闭环（P6）**：滚轮事件（像素/行/页增量，`preventDefault` 可取消）、方向键/翻页键/Home/End/Space 默认滚动、文档与内层容器滚动范围钳制、10px overlay 滚动条（不占布局宽度）、`fixed` 定位不受祖先滚动影响；命中测试与绘制共享累积滚动与裁剪交集。
- **链接与历史导航（P6）**：`<a href>` 点击跳转（本地文件与 HTTP）、同页 `#fragment` 锚点滚动、`location` / `history` 对象、`load` / `DOMContentLoaded` / `hashchange` / `scroll` / `resize` 窗口事件；页面切换以 `pageState` 为边界重建上下文并维护历史栈。
- **Chrome 109 高频特性（P7-A）**：自定义属性 `var(--name, fallback)` 与 `calc()`；`@media`（`min/max-width`、`min/max-height`、`orientation`、`prefers-color-scheme`、`prefers-reduced-motion`，`-dark-mode` 可模拟深色）与 `@font-face`（本地/HTTP 字体）；`min-height` / `max-height`、`aspect-ratio`；`text-indent` / `letter-spacing` / `word-spacing` / `text-overflow: ellipsis` / `text-transform` / `word-break`；`box-shadow` / `text-shadow`、`background-image`（`url()` 与 `linear-gradient()`）、`background-size` / `position` / `repeat`、`outline` / `accent-color` / `cursor`。
- **伪元素与 L4 选择器（P7-B 首批）**：`::before` / `::after`（`content` 字符串与 `attr()` 组合，合成文本盒参与常规行内流）、`::placeholder`（颜色可自定义）；`:is()` / `:where()` 展开、`:has()` 与 `:has(> X)` 子组合器、`:focus-visible`、`:checked`、`:disabled`。
- **表单与存储（P7-B 批次2）**：`<textarea>` 多行编辑（Enter 换行）、`<select>` 下拉弹层与 `change` 事件；约束校验 `required` / `pattern` / `minlength` / `maxlength` / `type=email|url` / `setCustomValidity`，`validity` / `checkValidity()` / `reportValidity()`、`:valid` / `:invalid` 与提交拦截；`localStorage` / `sessionStorage` / `document.cookie`（按 origin 隔离，localStorage 与 Cookie 持久化到 `%LOCALAPPDATA%/miniBrowser/storage`）。
- **响应式图片与多背景（P7-B 批次3）**：`<picture>` / `<source media|type>`、`srcset`（`w`/`x` 描述符）与 `sizes` 媒体条件、`loading="lazy"` 视口外延迟；CSS 多背景图层（逗号分层、首层在上）、`background-clip` / `background-origin`（`border-box`/`padding-box`/`content-box`）、`conic-gradient(from <angle>, ...)`；`html` 背景透明时 `body` 背景传播到整个画布。
- **Observers 与滚动行为（P7-B 批次4）**：`MutationObserver` / `ResizeObserver` / `IntersectionObserver`（`observe`/`unobserve`/`disconnect`/`takeRecords`）；`scroll-behavior: smooth`、`scroll-snap-type` / `scroll-snap-align`、`scroll-padding` / `scroll-margin`。
- **网络 API 与 ES Modules（P7-B 批次5）**：`URL` / `URLSearchParams`、`fetch`（Promise + `Response.text()`/`json()`/`headers`）、`XMLHttpRequest`（同步/异步、`responseType='json'`）；`<script type="module">` 与 `<script type="importmap">`（`imports` / `scopes`）。
- **Grid / transform / 动画 / 视觉特效（P7-B 批次6）**：CSS Grid L1（`fr`/`px`/`%`/`auto`/`minmax`/`repeat` 轨道、`grid-column`/`grid-row` 线号与 `span`、`gap`、稀疏自动放置与对齐）；CSS `transform` 与独立 `translate`/`rotate`/`scale`、`transform-origin`；`@keyframes` / `animation` / `transition`（颜色、数值、长度、矩阵插值与缓动）；`filter`（`grayscale`/`sepia`/`invert`/`brightness`/`contrast`/`saturate`/`opacity`）与 `mix-blend-mode`（`multiply`/`screen`/`overlay`）。
- **级联层 / 注册属性 / 逻辑属性与滚动行为（P7-C）**：`@layer`（跨样式表全局层顺序、未分层覆盖与 `!important` 层序反转）、`@property`（`syntax` 类型校验、`inherits`、`initial-value`）、`lh`/`rlh` 单位、逻辑属性（`margin`/`padding`/`inset`/`border` 的 `inline`/`block`、`inline-size`/`block-size`）；`overscroll-behavior`（滚动链与 `contain`/`none` 阻断）、`scrollbar-gutter`（`stable`/`stable both-edges`）、`::-webkit-scrollbar` 外观定制（宽度、轨道与滑块背景/圆角）、HTML `inert`（命中与焦点屏蔽）。
- **CSSOM View `matchMedia`（Chrome 9+）**：`window.matchMedia(query)` 返回 `MediaQueryList`（`media` / `matches` 实时求值、`change` 事件、`addEventListener` / `removeEventListener` 与旧版 `addListener` / `removeListener`），复用 `@media` 求值引擎，视口与深色模式变化时派发 `change`。
- **文档事件与动态视口单位（Chrome 108+）**：`document.addEventListener` / `removeEventListener` / `dispatchEvent` 与 `hidden` / `visibilityState`（`SetDocumentHidden` 派发 `visibilitychange`）；`requestAnimationFrame` / `cancelAnimationFrame` 全局别名与 `window.devicePixelRatio`；`element.style.animationDelay` 等动画样式属性；`svh`/`lvh`/`dvh`/`svw`/`lvw`/`dvw` 动态视口单位；column flex 交叉轴拉伸到容器宽、主轴 `flex:1` 分配确定高度后 `justify-content:center` 垂直居中；离屏虚拟时间同步驱动 RAF 帧。
- **工程化与网络健壮性**：GitHub Actions CI、MIT 许可、黄金图像素回归、单元测试与性能基准；节点级局部重排（CSS 增量级联、视觉-only 跳过 Layout、隔离边界子树重排）；HTTP 请求显式 `User-Agent: miniBrowser/1.0`（规避 CDN 对 Go 默认 UA 的 403 拦截）；进程级共享 `CookieJar` 使 `document.cookie` 与 HTTP 请求同源互通，支持 `Set-Cookie` + `location.reload()` 的 JS Cookie 校验挑战页；初始加载失败时渲染内置错误页而非崩溃。
- **Chrome 109 视觉对齐（zwc.cn 对比收敛）**：`mask-image` / `-webkit-mask-image`（`radial-gradient` 径向遮罩，离屏合成按 alpha 逐像素相乘）；`-webkit-text-stroke`（可继承描边，经 `FacePlain` 规避 CJK MultiFace 无矢量轮廓的限制）；`clamp(min, val, max)` 与绝对长度渐变色标（如 `1px` 网格硬线）；`background-position` 区分百分比与绝对长度、`inset` 简写与负值、`ch`/`ex` 单位、`border-radius` 百分比按自身短边解析、`background-color` 遵守圆角裁剪、`border-*-color` 与 `dashed`/`dotted` 单边分色边框、`roundedRectSDF` 光晕衰减；内联 SVG 子集（`path`/`circle`/`line`/`rect`）；Canvas 全屏 `clearRect` 清空历史命令避免动画累积；行盒高度由 CSS `line-height` 决定；flex 测量性调用保存并恢复 `Children` 防止文本逐字破碎。对齐后关键元素垂直几何与 Chrome 一致（偏差 ≤0.2px），0 JS 异常。
- **F12 FPS 面板与渲染缓存优化**：窗口模式按 **F12** 切换右上角 FPS HUD（滑动窗口平均 FPS、帧间隔、CSS+Layout+Paint 管线耗时、页面指令数、帧时间直方图；作为浏览器覆盖层绘制，不派发给页面脚本）。渲染热路径优化：渐变位图按参数签名缓存（800×600 全屏径向渐变命中 ~4.4µs vs 冷启动 ~34.5ms，约 7800×；页面导航时清空）、`mask-image` 径向遮罩改用 t² 索引的 1024 级 alpha LUT + `Pix` 直访消除逐像素 `Sqrt`、`box-shadow` SDF 与渐变光栅化改用 `Pix` 直访、`FontBook.MeasureTextStyled` 度量缓存（`BenchmarkPipeline/Layout` 1.78ms→0.35ms，Full 2.75ms→1.38ms）、`refreshCommands` 复用缓冲减少每帧分配。
- **分段性能诊断与静态背景层合成缓存**：`-profile` + `-profile-frames N` 把单帧拆为 `frame / pipe / raster / present / rest` 及逐命令耗时并落日志，`-no-backdrop` 关闭缓存做 A/B 对比。定位出 `zwc.cn` 低帧率根因是 CPU 逐命令光栅化（raster 占 99%，其中全屏背景层占 83%），而非布局管线或 GPU 呈现。`internal/render/backdrop_cache.go` 将连续静态全屏背景段（`.glow`/`.grid`/`.vignette` 等）按视觉签名预合成为 1:1 预乘 RGBA 位图，命中后以整数 `Pix` 直访 source-over 合成，绕过 `DrawImageEx` 的 bilinear pattern fill 与 `.grid` 每帧离屏平铺+遮罩重建；`background-position` 量化到像素使 `drift` 动画可缓存（误差 ≤1px），祖先 overflow 裁剪在离屏合成时一并应用。像素等价单测锁定与逐条绘制差异 ≤2/255。实测软件后端单帧 `987.8ms → 207.8ms`（约 4.75×，FPS 1.0→4.8），视觉一致。
- **全屏 Rect 与 Canvas 快速合成**：`internal/render/fastblit.go` 新增 `fillSolidRect`（轴对齐、无圆角大面积纯色矩形走整数 `Pix` 直访，绕过 `DrawRectangle+Fill` 多边形光栅化）与 `blendImageScaled`（最近邻缩放 + 预乘 source-over，复现 gg 软件后端 `ImagePattern.ColorAt` 把预乘字节当 straight 用、Fill 再预乘一次的语义，支持祖先 overflow 裁剪与 CSS 拉伸）。仅用于无变换/滤镜/混合的安全命令，A/B 像素等价单测锁定 ≤3/255。实测剩余热点 `Canvas/blit` 80.3ms→`Canvas/fast` 2.5ms（32×）、`Rect/full` 41.7ms×2→`Rect/fast` 2.3ms×2（18×），软件后端单帧 `207.8ms → 101.6ms`（累计约 9.7×，FPS 4.8→9.8），视觉一致。注：软件 `-gpu software` 后端下 GPU 仅负责纹理上传+呈现（present≈3.8ms，占 4%），换硬件后端无法降低 CPU 光栅化；本机 RTX 3060 的 DX12 因纯 Go HAL（`gogpu/wgpu` `internal/hal/dx12`）`CreateFence E_INVALIDARG` 不可用，Vulkan 无 ICD。
- **多核并行像素合成与白色背景直填**：`internal/render/parallel.go` 新增 `parallelRows`，把纯 `Pix` 直访合成函数（`blendPremulOver`、`fillSolidRect`、`blendImageScaled`）按行带切分给多 goroutine（上限 8 路，各写不同行带无需加锁），利用本机 24 逻辑处理器——此前所有绘制串行跑在 gogpu 单个 render thread 上，1 核满载在任务管理器里仅显示 ~4% 总 CPU。全屏白色背景改由 `dst.Pix` 整块填 `0xFF`（不透明白即全 255），绕过 `DrawRectangle+Fill` 多边形光栅化（`BgWhite` 18.8ms→1.3ms）。实测软件后端单帧 `105.2ms → 75.0ms`（FPS 9.5→13.3；`Backdrop/cached` 8.7→2.6ms、`Canvas/fast` 2.9→0.8ms）。`TestParallelBlitBitExact` 锁定串行(1 路)与并行(8 路)逐字节完全一致，零视觉损失。瓶颈仍为单线程 gg 光栅化的 Text/Canvas/gen/Border 等剩余项，要进一步逼近 60 FPS 需按层分组并行预渲染或 GPU 合成器。
- **文本行 coverage 位图缓存**：`internal/render/text_cache.go` 将整条 `CmdText` 以白色渲染成 coverage 位图并按 ink 紧包围盒裁剪，缓存 key 仅含文本/样式/子像素相位（不含颜色），命中后按当前颜色 `gg.RGBA` 量化着色并 1:1 `Pix` 直访 source-over 合成（可 `parallelRows` 并行），绕过 `cc.DrawString → text.Draw → draw.DrawMask` 逐字形光栅化与通用合成。颜色/透明度呼吸动画与纯平移 `transform`（`A=D=1,B=C=0`，即 CSS `translateY` 入场动画）均不影响命中——缓存条件允许纯平移并把平移量叠加到基线与裁剪区；`-webkit-text-stroke` 因双色需排除。子像素相位纳入 key（Float64 精确比较）保证字形 subpixel 光栅化与逐条绘制等价。实测 `zwc.cn` 文本 `9.9ms×21 → 4.9ms×20 + 2.0ms×1`（20 条命中、1 条 272px 描边大字回退），单帧 `66.2ms → 60.9ms`（FPS 15.1→16.4）。`TestTextSpritePixelEquivalent` / `ColorAnimationHit` / `TranslationEquivalent` 锁定与原路径偏差 ≤2/255，`TestTextSpriteBlitBitExact` 锁定串行/并行逐字节一致。
- **纯色矩形快路径放宽至裁剪相交与任意尺寸**：诊断静态表单页（`index.html`，315 行无 JS）卡顿发现瓶颈并非命令数（212 条）而是 `fillSolidRect` 的过窄门槛 `clipCoversRect && W,H>=200` 把超视口 body 背景（800×918）与宽矮色条挡回 gg 多边形光栅化（单条 9~39ms）。`internal/render/fastblit.go` 新增 `solidRectPixel` / `fillSolidRectClipped`，先按祖先矩形裁剪 `clip` 相交再走 `Pix` 直访；`render.go` 的 `CmdRect` 门槛改为仅要求 `W,H>0` 且无圆角/变换/滤镜/混合，不再要求 clip 全覆盖或达到 200×200。窗口 profile 显示 raster `55.7ms → 31.9ms`，此前 38.96/15.89/9ms 大矩形热点消失、116 个矩形全部命中 `Rect/fast`（2.7ms/frame）；基准 `BenchmarkSolidRectPolygon` 20.06ms → `BenchmarkSolidRectFast` 0.63ms（约 32×）。`TestFillSolidRectClippedPixelEquivalent` 锁定超视口/宽矮/半透明/裁剪相交情形与 gg 原生路径偏差 ≤2/255。
- **系统字体路径探测进程级缓存**：继续诊断同一页面发现 `Text/fast` 仍占 15.4ms/frame（raster 一半），细分打点定位到 `textBaselineY` 前置段的 `BaselineOffset → verticalMetricsPath → resolveSystemFontPath / cjkFontPaths` 每条文本都遍历字体目录做 `os.Stat`（Windows 约 397µs/次 × 30 条 ≈ 12ms），而文本 coverage 缓存命中后 blit 仅 0.5ms/frame。`internal/render/font_system.go` 为 `resolveSystemFontPath` 加 `(family,bold,italic)` 进程级缓存（含空结果），`font.go` 为 `cjkFontPaths` 加 `sync.Once` 缓存；系统字体运行期不变，缓存后 `BenchmarkBaselineY` 397µs → 0.36µs（约 1100×）。窗口 profile `Text/fast` 15.4ms → 0.5ms、`Text/pre` 15.0ms → 0.0ms，整帧 raster `31.2ms → 15.1ms`（累计较最初 55.7ms 约 3.7×）。`TestSystemFontPathCache` 锁定缓存幂等性，`TestTextSpriteCrossFrameHit` 锁定文本缓存跨帧命中。
- **1px 实线边框 Pix 直访快路径**：继续诊断同一页面发现 `Border` 占 3.5ms/frame（x15），根因是 `drawBorder` 用 `gg.DrawRectangle+Stroke` 走多边形光栅化，且整数中心线上 1px 线被抗锯齿拆成跨两行各 50% 的淡线（与 Chrome 实心 1px 有偏差）。`internal/render/fastblit.go` 新增 `solidBorderShape` / `solidBorderRects` / `fillSolidBorderClipped`：轴对齐、单色、实线、1px 边框拆成 4 个整数像素矩形（顶/底含角、左/右仅中段避免角点叠加），中心线按 `floor(X)` 取整使边框盒外边缘落在整数像素时正好占据该列；`render.go` 的 `CmdBorder` 走 `Pix` 直访（支持祖先裁剪相交），`visual.go` 的 `drawBorder` 慢路径复用同一套矩形保证像素等价。窗口 profile `Border` 合计 3.5ms/frame → 1.5ms（8 条命中 `Border/fast`、7 条圆角边框保留慢路径），整帧 raster `15.1ms → 12.7~14.0ms`；基准 `BenchmarkSolidBorderStroke` 1.33ms → `BenchmarkSolidBorderFast` 0.05ms（约 26×）。`TestSolidBorderPixelEquivalent` 锁定超视口/裁剪/半透明/角点偏差 ≤2/255，`TestSolidBorderShapeGuards` 锁定圆角/宽边框/虚线/legend 断开不误入；testPage 8 页 Chrome 对比无实质退化（05_table MAE 4.91→4.87、06_form 3.68→3.68、07_flex 3.02→3.03、08_grid 1.26→1.23，均持平或略优）。
- **圆角矩形 coverage 位图缓存 + 快路径 opacity 语义修正**：继续诊断同一页面发现剩余热点集中在圆角光栅化（`Rect/round` 7 条、`Border` 圆角 7 条、`Scrollbar` track+thumb），相同尺寸/圆角在帧间高度重复。`internal/render/roundrect_cache.go` 以白色把圆角形状渲染成 coverage 位图，按 `(w,h,radius,fx,fy)` 缓存（亚像素相位纳入 key 保证抗锯齿等价），命中后复用 `blitTextSprite` 同一着色口径 1:1 `Pix` 直访合成，接入 `CmdRect` 圆角分支与 `CmdScrollbar` track/thumb；`main.go` 页面导航时清缓存。诊断中顺带发现快路径把 `cmd.Opacity` 又乘了一次 `Color.A`，而慢路径只用已含 opacity 的 `Color.A`（`withOpacity`）——导致半透明矩形双重乘、`Opacity=0` 的工具栏命令被门槛挡住；统一改为以 `Color.A` 为准、去掉 `cmd.Opacity > 0` 门槛。基准 `BenchmarkRoundRectRasterize` 121µs → `BenchmarkRoundRectCached` 16µs（约 7.6×）；窗口 profile 7 条圆角全命中 `Rect/roundFast`、`Scrollbar` 2.5→0.3ms、慢路径 `Rect/round` 消失，整帧 raster `12.7~14.0ms → 9.2ms`（累计较最初 55.7ms 约 6×）。`TestRoundRectCachedPixelEquivalent` 6 例（亚像素/半透明/裁剪/圆形）≤2/255、`TestRoundRectCrossFrameHit` 锁定跨帧命中；testPage 8 页 Chrome 对比无退化。
- **边框描边 coverage 位图缓存**：继续优化同一页面剩余慢路径 `Border`（圆角/虚线/dotted/legend 骑边框/粗线描边，7 条 1.6ms/frame）。`internal/render/border_cache.go` 以白色调用 `drawBorder` 渲染成 coverage 位图，按 `(w,h,radius,lineWidth,borderStyle,hasTopGap,topGapX1,topGapX2,fx,fy)` 缓存（相对 topGap 偏移与亚像素相位纳入 key 保证抗锯齿等价），命中后复用 `blitRoundRect` 着色合成，接入 `CmdBorder` 慢路径分支；`main.go` 导航时 `ClearBorderCache()`。四色圆弧（无法用单色 coverage 表达）与实心 1px 边框（已有 `fillSolidBorderClipped` 快路径）排除。基准 `BenchmarkBorderStrokeRound` 165µs → `BenchmarkBorderCached` 9.6µs（约 17×）；窗口 profile 7 条慢路径边框全命中 `Border/cache` 0.5ms/frame、慢路径 `Border` 消失，整帧 raster 9.4ms。`TestBorderCachedPixelEquivalent` 8 例（圆角/虚线/点线/骑边框/亚像素/半透明/裁剪）≤3/255、`TestBorderCacheGuards`、`TestBorderCrossFrameHit` 锁定行为；testPage 8 页 Chrome 对比无退化。
- **textarea 默认 rows 与 Flex border-box 交叉轴高度修复**：修复 `demo_p7b_pseudo.html` 中 `<textarea>`（无 `rows` 属性）被压成扁线、占位符与输入文本掉出框外、`:focus-visible` 虚线框错位的问题。两处根因：① `internal/css/compute.go` 仅在显式 `rows` 属性时才设 textarea 高度，HTML 标准默认 `rows=2`，且高度公式硬编码 `+6`（UA padding 2px+border 1px）未反映作者样式覆盖后的 `padding:5px 8px`；现默认 `rows=2`，按 `rows×行高 + 实际 padding + 边框` 计算（content-box 仅算内容高），作者显式 height 优先。② `internal/layout/flex.go` 的 `flexCrossSize` 对显式 `height`/`width` 且 `box-sizing:border-box` 的 flex 项直接返回 border-box 值作为 `it.cross`（内容尺寸语义），作为 `forcedH` 传入 `layoutBoxContent` 后又叠加一次 padding+border（42px→54px）；现按 box-sizing 扣除 padding+border。修复后 textarea border-box 高度 41.9px 与 Chrome 109 一致（原 12px 塌陷），`TestTextareaDefaultRowsHeight` / `TestFlexBorderBoxCrossSize` 锁定行为；全量测试与 testPage 8 页 Chrome 对比无退化。
- **真实站点兼容性完善（sammikao.com）**：以 `sammikao.com` 为样本补齐现代站点常用能力，欢迎页与 `home.html` 均 0 JS 异常、全部外链脚本与样式加载成功。JS/DOM 补强（`internal/js/compat.go`）：`element.style.setProperty` / `getPropertyValue` / `removeProperty` / `cssText`、`document.createRange` + `Range.setStart` / `setEnd` / `selectNodeContents` / `getBoundingClientRect` / `getClientRects`（配合 `SetTextMeasurer` 按字体度量逐字定位）、`performance.now` / `timeOrigin`、`document.fonts.ready` / `check` / `load`、`document.write` / `writeln`（`golang.org/x/net/html` 解析注入的 `<script>`/`<link>`/`<style>` 并由宿主同步加载执行）、元素 `querySelector` / `querySelectorAll`，`window` 指向全局对象使 `window.foo=x` 与裸标识符 `foo` 互通。CSS/渲染补强：`background-clip: text` + `-webkit-text-fill-color`（`internal/render/text_gradient.go` 多层渐变按字形 coverage 裁切，不再画成整块矩形）、`mask-image: linear-gradient` + `mask-size` + `mask-position` + `mask-repeat`（`internal/render/text_mask.go` 水平扫染遮罩，供逐字歌词染色）、WebP 图片解码（`golang.org/x/image/webp`）、`ParseBackgroundSize` 括号安全分割支持 `calc()`、`css.Length.ResolveY` 百分比高度按纵轴解析（修复 `body{height:100%}` 被算成宽度导致 flex 页脚落到视口外）、`css.Engine.AppendStyleText` 动态追加样式表、`layoutPositioned` 索引循环修复嵌套 absolute/fixed 子元素停留在 0×0、`parallelRows` 单行区间不再跳过回调。已知未覆盖：`Verse Serif` woff2/OTTO-CFF 子集字体（gg 仅支持 sfnt/TTF，回退系统宋体）、Tailwind Play CDN（451KB 运行时 JIT 生成 utility CSS）、歌词双层文字盒对齐细节。

## JS 交互与脏标记

- `document.title` / `body` / `head` / `documentElement` / `scrollingElement`、`getElementById` / `querySelector` / `querySelectorAll` / 元素 `querySelector` / `querySelectorAll` / `createElement` / `createTextNode` / `createRange` / `write` / `writeln` / `fonts`；`element.style.setProperty` / `getPropertyValue` / `removeProperty` / `cssText`、`performance.now`；元素 `id` / `tagName` / `className` / `classList` / `innerHTML` / `textContent` / `children` / `parentNode` / `style.*` / `setAttribute` / `getAttribute` / `removeAttribute` / `appendChild` / `removeChild` / `addEventListener` / `removeEventListener` / `focus` / `blur` / `click`，表单 `value` / `checked` / `disabled` / `type` / `name` / `placeholder`、`form.submit()` / `form.reset()`、`window.setTimeout` / `clearTimeout` / `setInterval` / `clearInterval`、`window.requestAnimationFrame` / `cancelAnimationFrame`、`<details>` / `<dialog>` 的 `open` 与 `show()` / `showModal()` / `close()`、`<template>.content.innerHTML`、`<canvas>.width` / `height` / `getContext('2d')`、元素 `scrollTop` / `scrollLeft` / `scrollWidth` / `scrollHeight` / `clientWidth` / `clientHeight` / `scrollIntoView()` / `getBoundingClientRect()`、`window.innerWidth` / `innerHeight` / `scrollX` / `scrollY` / `scrollTo` / `scrollBy`、`location` / `history`、`window.addEventListener`（`load` / `DOMContentLoaded` / `hashchange` / `scroll` / `resize`）、`getComputedStyle()`（含 `getPropertyValue`）、`firstChild` / `lastChild` / `nextSibling` / `previousSibling` / `childNodes` / `dataset` / `offsetWidth` / `offsetHeight` / `insertBefore` / `replaceChild` / `cloneNode` / `remove` / `matches` / `closest` / `getElementsByTagName` / `getElementsByClassName`、`new Event(type, options)` / `dispatchEvent` / `addEventListener` 捕获阶段与 `options.once`，以及 `window` / `console.log` 已桥接，语言基线为 ECMAScript 2022（ES13）。
- DOM 变更后同步更新 `htmlNode` 树（保证 cascadia 选择器仍有效），递增 `Document.Revision`、记录变更目标节点 `DirtyRoots` 并触发 `OnDirty`；渲染层在下一帧 `OnDraw` 执行分层增量重排重绘。

## 节点级增量重排

脏标记从「整树重排」升级为分层增量管线（`incremental.go` + `internal/css/delta.go` + `internal/layout/incremental.go`），按变更影响级别逐级处理，结果与全量管线**像素级等价**：

| 级别 | 触发条件 | 处理 |
|---|---|---|
| L1 增量样式级联 | DOM 变更目标节点 | `ComputeDelta` 只重算脏节点子树样式（继承 + CSS 变量从父样式出发，与整树级联严格等价），其余复用缓存 |
| L2 视觉属性变更 | 仅颜色/背景/阴影/transform/opacity 等纯绘制字段变化 | 跳过 Layout，仅刷新 `Box.Style` 后重绘 |
| L3 子树局部重排 | 变更落在「显式 height + `overflow != visible`」的隔离边界内，且子树无 absolute/fixed/sticky | `LayoutSubtree` 只重排该边界子树并复现 `buildBox` 编号顺序，其余 Box 复用 |
| 全量降级 | 视口/样式表变化、`:has()`/兄弟/结构选择器、动画改写样式、变更越出隔离边界 | 全量 CSS + Layout，保证正确性 |

- 隔离边界的选取与样式失效集合由 `layout.Analyze` / `css.CollectInvalidated` 判定；`PaintOrder` 按 `buildBox` 先序（真实子节点先于合成伪元素、同节点拆分文本盒共享编号）重排，保持绘制顺序稳定。
- 200 段落页面基准（`BenchmarkIncrementalPipeline`）：全量 ~35.6ms/帧 → 视觉-only ~0.88ms（**40×**）、子树局部重排 ~1.13ms（**31×**）。
- 等价性由 `incremental_test.go`（7 类变更 + 视口变化，逐像素比对）、`internal/css/delta_test.go`、`internal/layout/incremental_test.go` 锁定。

- 内联与外链 `<script>` 在页面加载后按文档顺序由 moejs 执行一次；`setTimeout` / `setInterval` 由宿主 `OnUpdate` 驱动，离屏模式可用 `-virtual-time` 推进虚拟时钟。

## 构建与运行

```bash
# Windows 无控制台窗口构建（双击 build.bat 或执行下面命令；-s -w 剥离符号与 DWARF，体积约 37 MiB -> 26 MiB）
CGO_ENABLED=0 go build -ldflags="-s -w -H windowsgui" -o gobrowser.exe .
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -ldflags="-s -w -H windowsgui" -o gobrowser_amd64.exe .

./gobrowser.exe                     # 窗口模式，内置 hello 页面（含 JS 脚本）
./gobrowser.exe -log run.log        # 无控制台时把日志写入文件，便于排错
./gobrowser.exe -html demo.html     # 加载本地 HTML
./gobrowser.exe -url http://...     # 从 HTTP(S) 加载 HTML
./gobrowser.exe -png hello.png      # 离屏渲染导出 PNG（不启动窗口）
./gobrowser.exe -html demo_p0_en.html -width 800 -height 1200 -png p0.png
./gobrowser.exe -html demo_form.html -width 800 -height 700 -png form.png
./gobrowser.exe -html demo_p3.html -width 800 -height 780 -png p3.png
./gobrowser.exe -html demo_p4_cn.html -width 760 -height 520 -png p4_cn.png
./gobrowser.exe -html demo_p4_script.html -width 620 -height 220 -virtual-time 300 -png p4_script.png
./gobrowser.exe -html demo_p4_modern.html -width 760 -height 460 -virtual-time 200 -png p4_modern.png
./gobrowser.exe -html demo_p4_canvas.html -width 520 -height 400 -png p4_canvas.png
./gobrowser.exe -html demo_p4_table.html -width 700 -height 420 -png p4_table.png
./gobrowser.exe -html demo_p5_canvas.html -width 500 -height 360 -png p5_canvas.png
./gobrowser.exe -html demo_p5_table.html -width 660 -height 460 -png p5_table.png
./gobrowser.exe -html demo_p5_overflow.html -width 620 -height 320 -png p5_overflow.png
./gobrowser.exe -html demo_p6_scroll.html -width 620 -height 340 -png p6_scroll.png
./gobrowser.exe -html demo_p7_css.html -width 720 -height 460 -png p7_css.png
./gobrowser.exe -html demo_p7_css.html -dark-mode -width 720 -height 460 -png p7_css_dark.png
./gobrowser.exe -html demo_p7b_pseudo.html -width 720 -height 430 -png p7b_pseudo.png
./gobrowser.exe -html demo_p7c_css.html -width 720 -height 640 -png p7c_css.png
./gobrowser.exe -html demo_p7c_scroll.html -width 700 -height 420 -png p7c_scroll.png
./gobrowser.exe -font C:/Windows/Fonts/simhei.ttf -html demo_p4_cn.html -png p4_cn.png  # 指定单一 CJK 字体
./gobrowser.exe -gpu software       # 指定图形后端
```

## 窗口模式地址栏

启动窗口后顶部提供 44px 地址栏，方便直接测试网页：

- `Ctrl+L` 聚焦地址栏（或点击输入框），聚焦时整段地址高亮选中，直接输入或 `Ctrl+V` 粘贴即可替换；按 `Enter` 或点 `Go` 导航，`Esc` 取消并恢复当前地址。已聚焦时再次点击输入框可定位光标做局部编辑，`Ctrl+A` 重新全选。
- 启动时自动关闭原生输入法接管（`SetIMEEnabled(false)`），避免中文输入法拦截 `WM_KEYDOWN/WM_CHAR` 导致地址栏收不到网址按键；若需输入中文路径，可先复制路径再用 `Ctrl+V` 粘贴。
- 支持 `http://...` / `https://...`、本地绝对路径与相对路径（相对当前页目录，目录自动补 `index.html`）、`file:///` URL，以及裸域名（自动补 `https://`）；加载失败时在地址栏显示红色错误提示并保留当前页面。
- `<` 后退、`>` 前进、`R` 刷新、`F5` 刷新；点击页面内 `<a href>`、锚点与 `history.back()` 均会同步更新地址栏。
- 地址栏占据窗口顶部 44px，页面视口为剩余高度；所有指针/滚轮坐标已做偏移，离屏 `-png` 导出模式不显示地址栏，不影响黄金图回归。

## 本机环境注意

- `gogpu/gg` 要求 Go >= 1.27；本机默认 Go 1.20.14 不识别 `go 1.27.0`，已安装 Go 1.27.0 于 `C:/Users/Administrator/sdk/go1.27.0/go/bin/go.exe`，依赖代理使用 `GOPROXY=https://goproxy.io,direct`。
- RTX 3060 上 DX12 后端 `CreateFence` 报 E_INVALIDARG，Vulkan 无 HAL instance；默认使用 `-gpu software`（GDI 显示），可稳定运行。
- 字体使用 `golang.org/x/image/font/gofont` 内嵌拉丁字库 + 系统 CJK 字体回退；`-font` 显式指定后不再自动探测系统字体（单一来源）。

## 测试

```bash
CGO_ENABLED=0 go test -v ./...                      # 全量单元测试（含 dom / event 与增量等价性）
CGO_ENABLED=0 go test -run '^$' -bench Benchmark .  # 管线各阶段 + 增量管线性能基准
```

### Chrome 一致性测试页（testPage/）

`testPage/` 下提供从基本文字到 HTML 基本标签、行内样式、字体，再到表格、表单、Flex、Grid 的递进测试页（`01_text.html` / `02_tags.html` / `03_inline_style.html` / `04_fonts.html` / `05_table.html` / `06_form.html` / `07_flex.html` / `08_grid.html`），配套一键对比脚本与工具：

```bash
bash testPage/run_compare.sh [宽度] [高度]   # 默认 800x600，生成 gobrowser 与 Chrome 离屏 PNG 并输出 MAE/垂直偏移
go run testPage/compare.go <go.png> <chrome.png>     # 单页像素 MAE 与 ink 行互相关偏移
go run testPage/inspect.go <html>                    # 打印布局盒几何（Y/高度/margin）
```

以本机 Chrome 109 headless 为基准（800×600）：基本文字、字体族/字号/字重、颜色、加粗/斜体、对齐、边框、背景、列表符号、链接均一致；发现并修复了相邻块级垂直 margin 折叠被元素间纯空白文本节点打断的问题（`internal/layout/layout.go`，`TestAdjacentBlockMarginCollapseAcrossWhitespace` 锁定）。修复后 `02_tags` MAE 11.55→7.27、垂直偏移 −116→−5px，`03_inline_style` 10.78→6.24、偏移 −34→−3px，`zwc.cn` / `sammikao.com` 回归无退化。字体层面：`internal/render/font_system.go` 提供跨平台系统字体族候选探测（零 CGO、纯 Go 解析 TTF/OTF/TTC，按 `GOOS` 分 Windows/macOS/Linux 候选目录，仅运行时探测系统已安装字体、不打包），`FontBook` 按「`@font-face` 自定义 > 系统字体族 > 内嵌 gofont 兜底」优先级选源，并新增 `layout.FamilyStyledMeasurer` 让布局度量与绘制选用同一字体族（否则系统字体下换行宽度不符）；已覆盖通用族 `sans-serif`/`serif`/`monospace` 与 Arial/Times New Roman/Georgia/Consolas/微软雅黑/宋体/黑体/等线等常见中西文字体，探测失败一律回退内嵌 gofont，中文缺失字形由系统 CJK 回退链补全。字体族差异收敛在探测层，主链路无平台分支，追求「每个平台贴近该平台 Chrome」而非跨平台像素级一致。行高层面：`internal/render/font_metrics.go` 轻量解析 sfnt/TTF/OTF/TTC 的 `head`+`hhea` 表，按 Chrome 的 `(ascent - descent + lineGap)/unitsPerEm` 计算 `line-height: normal`；`internal/css/compute.go` 经 `SetLineHeightProvider` 注入，使 `normal` 作为可继承关键字按元素自身字体解析（通用正文族取主字体与 CJK 回退字体的较大行高），Windows CJK 回退链优先纳入 Noto Sans SC。修复后 `03_inline_style` MAE 6.08→4.45、`04_fonts` 17.87→14.64（垂直偏移 +48→−3px，相关系数 0.618→0.838）、`01_text` 相关系数 0.538→0.816（偏移 +78→+28px），`zwc.cn` / `sammikao.com` 回归无退化。折叠层面：`internal/layout/layout.go` 进一步实现父子 margin-top 折叠链（CSS 2.1 §8.3.1，无边框/内边距/未建立 BFC 时沿首 in-flow 块级子链折叠为 max，BFC 阻断），并让 `em` 单位的 margin/padding 以元素自身字号解析、UA 标题与段落外边距对齐 Chrome 的 em 系数（h1~h6 0.67/0.83/1/1.33/1.67/2.33em、p 1em）。修复后 `01_text` MAE 16.77→12.47（偏移 +28→+3px，相关系数 0.816→0.915）、`02_tags` 7.40→5.91（相关度 0.551→0.754）、`03_inline_style` 相关度 0.974→0.995，`zwc.cn` / `sammikao.com` 回归无退化。

**基线 ink 顶对齐与覆盖面扩展**：`internal/render/font_metrics.go` 的 `hheaMetrics` 在 `head+hhea` 基础上额外保留 ascent/descent，新增 `FontBook.BaselineOffset` / `textBaselineY`：按 Chrome 行盒基线 `ascent + (lineH - (ascent+descent))/2`（消去 lineH 后相对文本片段盒为 `ascent + (ggH - (ascent+descent))/2`）取代旧的固定 `0.85*size` 近似，消除 `04_fonts` 大字号默认族 ink 顶偏高约 4~8px 的系统性偏差（`paint.Command.HheaBaseline` 仅对布局层文本盒启用，UI 文本保持旧近似）。进一步补齐：根元素不参与父子 margin 折叠（CSS 2.1 §8.3.1）、折叠链与兄弟折叠的 `em` 以元素自身字号解析、相邻兄弟折叠不受父级 padding 影响；UA 标题字号 h3/h5/h6 对齐 Chrome 的 1.17/0.83/0.75em、`pre/code/kbd/samp` 默认 medium 字号 13px 与 `pre` 1em 外边距、`textarea` `rows` 属性决定默认高度；`border-box` 显式高度扣除内边距/边框；Grid 跨行项拉伸填满跨度与非 stretch 对齐按固有宽收缩；Flex column 显式高度按 content-box 解释。新增 `05_table` / `06_form` / `07_flex` / `08_grid` 后 8 页对比（800×600，MAE / 相关度）：`01_text` 11.62/0.906、`02_tags` 6.21/0.739、`03_inline_style` 3.53/0.994、`04_fonts` 13.36/0.865（垂直偏移 0px）、`05_table` 4.91/0.712、`06_form` 4.48/0.336（偏移 −1px）、`07_flex` 3.02/0.974、`08_grid` 1.26/0.999；`zwc.cn` 与 `sammikao.com` 回归无退化，全量测试通过。

**表单原生控件外观对齐 Chrome 109**：`internal/css/compute.go` 的 UA 样式表对齐 Chrome Windows 109 默认控件值——文本类 input `#767676` 边框 / `178×22` / `padding 1px 2px` / 直角、checkbox/radio `13×13`（radio `border-radius:50%`）、button/输入按钮 `#f0f0f0` 背景与尺寸、textarea `161px` 与 `padding 2px 2px`、select `86×20` 与箭头留白；`internal/render/controls.go` 勾选态改为强调色蓝底白勾（默认 `#0075FF`，`accent-color` 可覆盖）、radio 蓝色圆环+圆点、select 实心倒三角箭头、textarea 右下角 resize 斜线手柄，密码掩码改 `•`；`paint.Command.BorderRect` 传递 border-box 供控件内部视觉贴边。`fieldset` 首个 `legend` 骑在顶边框上（`internal/layout/layout.go` 上移 legend 并 shrink-to-fit、`paint.Command.HasTopGap` 让顶边框在 legend 处断开并下移 legend 半高、`drawBorder` 顶边半像素对齐）。`06_form` MAE 4.48→3.73、偏移 −1→+2px，新增 `TestFormControlUAStyles` / `TestLegendRidesFieldsetBorder` 锁定；`zwc.cn` 与 `sammikao.com` 回归无退化，全量测试通过。

**行内基线对齐**：`internal/layout/layout.go` 为含 inline-block 的行实现 CSS 基线对齐（此前所有行内块按盒顶对齐），`baselineFromTop` / `offsetFromBoxTop` / `descent` 由 `flushInline` 求行盒基线并平移整棵盒子树；`Engine.Baseline`（`FontBaselineProvider`）由 `main.go` 注入 `FontBook.FontAscentDescent`（hhea ascent/descent）。依据 Chrome 109 实测：单行文本控件（label/input/select/button）基线为内部文本基线 `border+padding+contentH/2+(ascent-descent)/2`，textarea/checkbox/radio 基线取 border-box 底边（不含下外边距），因此 `Bio` 标签自然下移到 textarea 下部。纯文本行保持 half-leading 逻辑不变。`06_form` MAE 3.73→3.68、corr 0.470→0.480，其余 7 页不变，新增 `TestInlineBlockBaselineAlignment` 锁定。残留差异：woff2/OTTO-CFF 子集字体无法由 gg 解析、gg 与 Chrome 字形光栅化墨迹粗细差异、hhea normal 行高 16.1px 与 Chrome 取整 16px 的逐行累积（约 1~2px）、`align-items`（双轴）非 stretch 场景。

### 黄金图回归

7 个代表性 demo 的离屏渲染结果与 `testdata/golden/*.png` 基线逐像素比对（允许单通道 ≤2、差异像素 ≤0.05% 的抗锯齿容差），默认跳过以免拖慢常规测试：

```bash
GOLDEN_UPDATE=1 CGO_ENABLED=0 go test -run TestGoldenImages -count=1 .  # 重生成基线（改动渲染后）
GOLDEN_CHECK=1  CGO_ENABLED=0 go test -run TestGoldenImages -count=1 .  # 回归比对
```

### CI

`.github/workflows/ci.yml` 在每次 push / PR 到 `main` 时执行零 CGO 全量测试，以及 windows/386、windows/amd64 交叉编译。

## 许可

MIT License，见 `LICENSE`。
