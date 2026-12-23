# gobrowser

纯 Go、零 CGO 的轻量级浏览器最小闭环（T0~T7）。

## 数据链路

```
HTML -> DOM <-> JS -> CSSOM -> Layout -> Render Tree -> Draw Commands -> ggcanvas -> GPU
```

## 分层与依赖倒置

| 包 | 职责 | 关键依赖 |
|---|---|---|
| `internal/host` | 窗口、事件循环、图形后端选择 | gogpu |
| `internal/render` | ggcanvas 封装、字体、MeasureText | gg、ggcanvas、gofont |
| `internal/dom` | HTML 解析建树 + 变更 API + 脏标记 | x/net/html |
| `internal/css` | 声明解析、选择器匹配、ComputedStyle | cascadia |
| `internal/layout` | 盒模型布局，绝对坐标计算 | 仅依赖 `layout.Measurer` 接口 |
| `internal/paint` | 布局树 -> 与图形库无关的绘制指令 | 仅依赖 layout/css 数据结构 |
| `internal/js` | JS 引擎接口 + moejs DOM 桥接 | MoeForge/moejs |
| `internal/base` | Loader 接口 + HTTP 实现、MediaPlayer 占位 | net/http |

`layout.Engine` 通过 `Measurer` 接口向渲染层索取文本度量，不直接依赖 gg；`paint` 层输出纯指令，便于替换渲染后端或做离屏导出；`js.Engine` / `base.Loader` / `base.MediaPlayer` 均为接口，可插拔替换。

## 已支持的 HTML / CSS 子集

- **HTML**：`x/net/html` 提供完整 HTML5 解析与容错；DOM 保留元素/文本节点，支持 `<div>`、`<p>`、`<h1~h6>`、`<span>` 等标签嵌套与 `<style>` / 内联 `style` / 内联 `<script>`。
- **CSS 继承规则**：仅 `color` / `font-size` / `font-weight` / `line-height` 继承；`display` / `margin` / `padding` / `background-color` 为非继承属性，各节点独立取 UA 默认初始值（避免文本节点与行内子元素错误继承父级盒模型属性）。
- **布局**：块级流（div/p/h1~h6 等）+ 行内流（span/文本同行混排、超宽换行），盒模型 margin/padding，`display: none` 跳过。
- **颜色**：`#rgb` / `#rrggbb` / `rgb(r,g,b)` / 148 个 CSS 具名色（`golang.org/x/image/colornames`）/ `transparent`。

## JS 交互与脏标记

- `document.title`、`getElementById(id)`、元素 `id`/`tagName`/`innerHTML`/`textContent`/`style.*`/`setAttribute` 已桥接，支持 ES2015+（箭头函数、class、解构等）。
- DOM 变更后同步更新 `htmlNode` 树（保证 cascadia 选择器仍有效）并递增 `Document.Revision`，触发 `OnDirty`；渲染层在下一帧 `OnDraw` 执行重排重绘，避免整树立即重算。
- 内联 `<script>` 在页面加载后由 moejs 执行一次；`src` 外链脚本暂不加载。

## 构建与运行

```bash
CGO_ENABLED=0 go build -o gobrowser.exe .
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -o gobrowser_amd64.exe .

./gobrowser.exe                     # 窗口模式，内置 hello 页面（含 JS 脚本）
./gobrowser.exe -html demo.html     # 加载本地 HTML
./gobrowser.exe -url http://...     # 从 HTTP(S) 加载 HTML
./gobrowser.exe -png hello.png      # 离屏渲染导出 PNG（不启动窗口）
./gobrowser.exe -gpu software       # 指定图形后端
```

## 本机环境注意

- 本机 Go 默认 386，`go get` 会自动切到 go1.27.0 toolchain；`gogpu/gg` 要求 Go >= 1.27。
- RTX 3060 上 DX12 后端 `CreateFence` 报 E_INVALIDARG，Vulkan 无 HAL instance；默认使用 `-gpu software`（GDI 显示），可稳定运行。
- 字体使用 `golang.org/x/image/font/gofont` 内嵌字库，零外部字体文件依赖；仅含拉丁字形，中文需另加载系统 TTF。

## 测试

```bash
CGO_ENABLED=0 go test -v ./...
```
