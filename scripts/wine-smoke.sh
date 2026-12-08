#!/bin/sh
# 在没有 Windows 机器的机器上，用 Wine + 虚拟屏幕把程序真跑一遍并截图。
#
# 它验证的是「画面」：屏幕被冻结、压暗、顶部状态条画出来了、底下内容还看得见。
# 它验证不了「输密码」和「提示音」—— 虚拟环境里没有真实的键盘焦点和音频设备。
#
# 用法：./scripts/wine-smoke.sh [输出目录]
# 如果 wine 加载器不在 PATH，用 WINE=/path/to/wine64 覆盖。
set -eu

OUT=${1:-/tmp/restbreak-smoke}
DISPLAY_NUM=${DISPLAY_NUM:-:87}
SCREEN=${SCREEN:-1600x900}
WINE=${WINE:-wine}
ROOT=$(cd "$(dirname "$0")/.." && pwd)

for tool in "$WINE" Xvfb import convert; do
  command -v "$tool" >/dev/null 2>&1 || { echo "缺少 $tool，先装上再来"; exit 1; }
done

# 界面库（Fyne）要 CGO，交叉编译 Windows 版得带上 MinGW 的编译器。
if ! command -v x86_64-w64-mingw32-gcc >/dev/null 2>&1; then
  echo "缺少交叉编译工具：sudo apt install gcc-mingw-w64-x86-64" >&2
  exit 1
fi

mkdir -p "$OUT"

# 用一个一次性的 Wine 前缀：每次都干净，也不会动你自己平时用的那份。
# Wine 的进程是跟前缀绑定的，共用前缀时上一次残留的窗口会串到这一轮来，
# 表现就是截图全黑（它其实画在旧的那块屏幕上了）。
export WINEPREFIX="$OUT/wineprefix"
export WINEDEBUG=-all

cleanup() {
  [ -n "${APP_PID:-}" ] && kill "$APP_PID" 2>/dev/null || true
  [ -n "${XVFB_PID:-}" ] && kill "$XVFB_PID" 2>/dev/null || true
  # 关掉这个前缀的 wineserver，别留一堆后台进程。
  wineboot -k >/dev/null 2>&1 || true
}
trap cleanup EXIT INT TERM

echo "==> 编译"
CGO_ENABLED=1 GOOS=windows GOARCH=amd64 CC=x86_64-w64-mingw32-gcc \
  go build -trimpath -o "$OUT/RestBreak.exe" "$ROOT/cmd/restbreak"

echo "==> 起虚拟屏幕 $DISPLAY_NUM ($SCREEN)"
Xvfb "$DISPLAY_NUM" -screen 0 "${SCREEN}x24" >"$OUT/xvfb.log" 2>&1 &
XVFB_PID=$!
sleep 2
export DISPLAY=$DISPLAY_NUM

echo "==> 初始化 Wine 前缀（第一次会慢一点）"
"$WINE" wineboot --init >"$OUT/wineboot.log" 2>&1 || true
sleep 5

# 程序读这个环境变量决定配置文件放哪；冒烟模式则是启动后立刻进入休息。
CFG_DIR="$WINEPREFIX/drive_c/rbconfig-smoke"
mkdir -p "$CFG_DIR"
export RESTBREAK_CFG='C:\rbconfig-smoke\config.json'
export RESTBREAK_SMOKE=1
export RESTBREAK_DEBUG=1

echo "==> 先铺一个记事本当「干活的内容」"
printf '这是休息前屏幕上的内容\r\n第二行\r\n' >"$CFG_DIR/before.txt"
"$WINE" explorer /desktop=rb,"$SCREEN" notepad.exe 'C:\rbconfig-smoke\before.txt' >"$OUT/notepad.log" 2>&1 &
sleep 10
# 把记事本铺满整屏，这样截图能直观看出「底下内容还在，只是被压暗了」。
if command -v xdotool >/dev/null 2>&1; then
  for w in $(xdotool search --name "记事本" 2>/dev/null || true); do
    xdotool windowmove "$w" 0 0 windowsize "$w" 1590 880 2>/dev/null || true
  done
  sleep 2
fi
import -window root "$OUT/1-before.png"

echo "==> 启动程序（冒烟模式：直接进入休息）"
"$WINE" explorer /desktop=rb,"$SCREEN" "$OUT/RestBreak.exe" >"$OUT/app.log" 2>&1 &
APP_PID=$!
sleep 12
import -window root "$OUT/2-frozen.png"

echo "==> 检查结果"
# 只检查冻结画面本身。不跟冻结前比亮度：Wine 起虚拟桌面的时机不好把握，
# 两次截图的窗口布局未必一样，那种对比既会假过也会假失败。
bar=$(convert "$OUT/2-frozen.png" -colorspace Gray -crop 420x46+590+14 +repage -format "%[fx:maxima]" info:)
# 状态条下方是一整片内容区：如果被纯色盖死，标准差会接近 0。
content=$(convert "$OUT/2-frozen.png" -colorspace Gray -crop 1600x700+0+120 +repage -format "%[fx:standard_deviation]" info:)
brightest=$(convert "$OUT/2-frozen.png" -colorspace Gray -crop 1600x700+0+120 +repage -format "%[fx:maxima]" info:)

echo "    状态条区域最亮点：$bar（应接近 1，说明字画出来了）"
echo "    内容区标准差：$content（应大于 0.05，说明底下画面还看得见）"
echo "    内容区最亮点：$brightest（应小于 1，说明整屏被压暗了）"

fail=0
awk "BEGIN{exit !($bar > 0.5)}" || { echo "!! 状态条没画出来"; fail=1; }
awk "BEGIN{exit !($content > 0.05)}" || { echo "!! 内容区一片纯色，遮罩可能把画面盖死了"; fail=1; }
awk "BEGIN{exit !($brightest < 0.99)}" || { echo "!! 内容区有未压暗的纯白，遮罩可能没盖全"; fail=1; }
if [ -f "$CFG_DIR/restbreak.log" ]; then
  grep -q "遮罩已铺开" "$CFG_DIR/restbreak.log" || {
    echo "!! 日志里没有「遮罩已铺开」"; fail=1; }
else
  echo "!! 找不到程序日志"; fail=1
fi

if [ $fail -eq 0 ]; then
  echo "==> 通过。截图在 $OUT"
else
  echo "==> 失败，看 $OUT 里的 app.log / restbreak.log"
  exit 1
fi
