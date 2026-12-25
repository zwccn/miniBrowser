#!/usr/bin/env bash
# 一键对比 testPage 下所有测试页的 gobrowser 与 Chrome 渲染结果。
# 用法: bash testPage/run_compare.sh [宽度] [高度]
set -e
cd "$(dirname "$0")/.."
W="${1:-800}"
H="${2:-600}"
CHROME="/c/Program Files/Google/Chrome/Application/chrome.exe"
WINPWD="$(pwd -W)"
mkdir -p testPage/out

for html in testPage/*.html; do
  name="$(basename "$html" .html)"
  echo "============================================================"
  echo "PAGE: $name ($W x $H)"
  echo "============================================================"
  ./gobrowser.exe -html "$html" -png "testPage/out/${name}_go.png" -width "$W" -height "$H" >/dev/null 2>&1
  "$CHROME" --headless=new --disable-gpu --no-sandbox --hide-scrollbars \
    --force-device-scale-factor=1 --window-size="${W},${H}" \
    --screenshot="${WINPWD}\\testPage\\out\\${name}_chrome.png" \
    "file:///${WINPWD}/${html}" >/dev/null 2>&1
  go run testPage/compare.go "testPage/out/${name}_go.png" "testPage/out/${name}_chrome.png"
done
