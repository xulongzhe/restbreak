#!/bin/sh
# 重新生成程序图标，并把资源编译成 Go 能链接的 .syso 文件。
#
# 只有改了 internal/icon 里的画法才需要跑这个。平时编译不需要：
# 生成好的 .syso 已经提交在仓库里，go build 会自动把它链接进去。
#
# 用法：./scripts/gen-icon.sh
set -eu

ROOT=$(cd "$(dirname "$0")/.." && pwd)
cd "$ROOT"

command -v x86_64-w64-mingw32-windres >/dev/null 2>&1 || {
  echo "缺少 x86_64-w64-mingw32-windres。Debian/Ubuntu 上装：sudo apt install binutils-mingw-w64-x86-64"
  exit 1
}

echo "==> 生成 assets/app.ico"
go run ./cmd/genicon -o assets/app.ico

echo "==> 编译资源成 .syso"
# 文件名里的 _windows_amd64 是 Go 的命名约定：这个文件只参与 windows/amd64 的构建，
# 编其他平台时自动忽略，不会报「文件格式不对」。
cd assets
x86_64-w64-mingw32-windres app.rc -O coff -o ../cmd/restbreak/rc_windows_amd64.syso

echo "==> 完成"
ls -l "$ROOT/assets/app.ico" "$ROOT/cmd/restbreak/rc_windows_amd64.syso"
