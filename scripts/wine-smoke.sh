#!/bin/sh
# 在没有 Windows 机器的机器上，用 Wine + 虚拟屏幕把程序真跑一遍并截图。
#
# 它验证的是「画面」：屏幕被冻结、压暗、顶部状态条画出来了。
# 它验证不了「输密码」和「提示音」—— 虚拟环境里没有真实输入焦点和音频设备。
#
# 用法：./scripts/wine-smoke.sh [输出目录]
# 如果 wine 启动器不在 PATH 或者要指定 64 位加载器，用 WINE=/path/to/wine64 覆盖。
set -eu

OUT=${1:-/tmp/restbreak-smoke}
DISPLAY_NUM=${DISPLAY_NUM:-:87}
SCREEN=${SCREEN:-1600x900}
ROOT=$(cd "$(dirname "$0")/.." && pwd)

WINE=${WINE:-wine}

for tool in "$WINE" Xvfb import convert xdotool; do
  command -v "$tool" >/dev/null 2>&1 || { echo "缺少 $tool，先装上再来"; exit 1; }
done

mkdir -p "$OUT"
WINEPREFIX=${WINEPREFIX:-$HOME/.restbreak-wine}
export WINEPREFIX WINEDEBUG=-all

echo "==> 编译"
GOOS=windows GOARCH=amd64 go build -trimpath -o "$OUT/RestBreak.exe" "$ROOT/cmd/restbreak"

echo "==> 起虚拟屏幕 $DISPLAY_NUM ($SCREEN)"
Xvfb "$DISPLAY_NUM" -screen 0 "${SCREEN}x24" >"$OUT/xvfb.log" 2>&1 &
XVFB_PID=$!
trap 'kill $XVFB_PID 2>/dev/null || true' EXIT
sleep 2
export DISPLAY=$DISPLAY_NUM

echo "==> 初始化 Wine 前缀（第一次会慢一点）"
"$WINE" wineboot --init >"$OUT/wineboot.log" 2>&1 || true
sleep 3

# 程序读这个环境变量决定配置文件放哪，冒烟模式则是启动后立刻进入休息。
CFG_DIR="$WINEPREFIX/drive_c/rbconfig-smoke"
mkdir -p "$CFG_DIR"
export RESTBREAK_CFG='C:\rbconfig-smoke\config.json'
export RESTBREAK_SMOKE=1
export RESTBREAK_DEBUG=1

echo "==> 先铺一个记事本当「干活的内容」"
printf '这是休息前屏幕上的内容\r\n第二行\r\n' >"$CFG_DIR/before.txt"
"$WINE" explorer /desktop=rb,"$SCREEN" notepad.exe 'C:\rbconfig-smoke\before.txt' >"$OUT/notepad.log" 2>&1 &
sleep 8
import -window root "$OUT/1-before.png"

echo "==> 启动程序（冒烟模式：直接进入休息）"
"$WINE" explorer /desktop=rb,"$SCREEN" "$OUT/RestBreak.exe" >"$OUT/app.log" 2>&1 &
APP_PID=$!
sleep 10
import -window root "$OUT/2-frozen.png"

echo "==> 检查结果"
before=$(convert "$OUT/1-before.png" -colorspace Gray -format "%[fx:mean]" info:)
frozen=$(convert "$OUT/2-frozen.png" -colorspace Gray -format "%[fx:mean]" info:)
bar=$(convert "$OUT/2-frozen.png" -colorspace Gray -crop 420x46+590+14 +repage -format "%[fx:maxima]" info:)

echo "    冻结前平均亮度：$before"
echo "    冻结后平均亮度：$frozen"
echo "    状态条区域最亮点：$bar"

fail=0
# 压暗之后整体应该明显变暗。
awk "BEGIN{exit !($frozen < $before * 0.9)}" || { echo "!! 屏幕没有被压暗，遮罩可能没盖上"; fail=1; }
# 状态条里应该有接近白色的文字。
awk "BEGIN{exit !($bar > 0.5)}" || { echo "!! 状态条没画出来"; fail=1; }
if [ -f "$WINEPREFIX/drive_c/rbconfig-smoke/restbreak.log" ]; then
  grep -q "遮罩已铺开" "$WINEPREFIX/drive_c/rbconfig-smoke/restbreak.log" || {
    echo "!! 日志里没有「遮罩已铺开」"; fail=1; }
fi

kill $APP_PID 2>/dev/null || true
if [ $fail -eq 0 ]; then
  echo "==> 通过。截图在 $OUT"
else
  echo "==> 失败，看 $OUT 里的日志"
  exit 1
fi
