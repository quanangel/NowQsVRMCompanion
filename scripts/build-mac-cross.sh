#!/bin/bash
# mac 交叉构建（记录 124）：WSL/Linux 内 Zig + macOS SDK 交叉编译 darwin arm64+amd64，
# 免 Docker、免 mac 真机。复刻 build/docker/Dockerfile.cross 官方配方。
#
# 用法（WSL 内，仓库根目录或任意位置）：
#   bash scripts/build-mac-cross.sh [产物输出目录]
#   默认输出到仓库 dist/NowQsVRMCompanion-mac-universal.zip
#
# 依赖：go、wails3 CLI（~/go/bin）、node/npm、python3、curl、xz、file
# 工具链装于 ~/mac-cross（首次自动下载：ziglang.org 直连 + GitHub SDK，
# GitHub 不可达时自动走 ghproxy.net 镜像断点续传）。
#
# 边界（务必知悉）：
# - 产物为 ad-hoc/未签名级：arm64 slice 带 Go 链接器自动附加的 ad-hoc 签名
#   （Apple Silicon 可运行），但正式分发需在 macOS 上 Developer ID 签名+公证
#   （wails3 task darwin:sign / sign:notarize）。本机测试：右键打开或 xattr -cr。
# - zig 默认 deployment target → 二进制 minos=13.0（官方 cross 配方同样剥
#   -mmacosx-version-min），实际要求 macOS 13 Ventura+；Info.plist 的 12.0
#   为 native 构建基线。
# - DMG 任务限 darwin 平台，交叉路线交付 .app 的 zip。
set -e

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
cd "$ROOT"
MC="${MAC_CROSS_DIR:-$HOME/mac-cross}"
OUT_DIR="${1:-$ROOT/dist}"
APP_NAME=NowQsVRMCompanion
SDK_SHA256=6e146275d19f027faa2e8354da5e0267513abf013b8f16ad65a231653a2b1c5d
GH_URL="https://github.com/joseluisq/macosx-sdks/releases/download/14.5/MacOSX14.5.sdk.tar.xz"
MIRROR="https://ghproxy.net/$GH_URL"

export PATH="$PATH:$HOME/go/bin:$MC"
export GOPROXY="${GOPROXY:-https://goproxy.cn,direct}"
export CGO_ENABLED=1
export CGO_CFLAGS="-w"

echo "== phase 1: toolchain ($MC) =="
mkdir -p "$MC"
cd "$MC"

if [ ! -d zig-linux-x86_64-0.14.0 ]; then
  echo "-- download zig 0.14.0"
  curl -fSL --retry 3 -o zig.tar.xz https://ziglang.org/download/0.14.0/zig-linux-x86_64-0.14.0.tar.xz
  tar -xJf zig.tar.xz && rm zig.tar.xz
fi
ZIG="$MC/zig-linux-x86_64-0.14.0/zig"
"$ZIG" version

if [ ! -d MacOSX14.5.sdk ]; then
  echo "-- download MacOSX14.5.sdk (resume + mirror fallback)"
  OK=0
  for i in 1 2 3 4 5 6 7 8; do
    SZ=$(stat -c%s sdk.tar.xz 2>/dev/null || echo 0)
    echo "attempt $i (have $SZ bytes)"
    if curl -fL -C - --speed-limit 2048 --speed-time 60 --connect-timeout 20 -o sdk.tar.xz "$MIRROR"; then
      OK=1; break
    fi
    sleep 5
    # 偶数轮试 GitHub 直连（可能恢复）
    if [ $((i % 2)) -eq 0 ]; then
      curl -fL -C - --speed-limit 2048 --speed-time 60 --connect-timeout 20 -o sdk.tar.xz "$GH_URL" && { OK=1; break; }
    fi
  done
  [ "$OK" -eq 1 ] || { echo SDK_DOWNLOAD_FAILED; exit 1; }
  xz -t sdk.tar.xz
  echo "$SDK_SHA256  sdk.tar.xz" | sha256sum -c -
  tar -xJf sdk.tar.xz
  rm -f sdk.tar.xz
fi
SDK="$MC/MacOSX14.5.sdk"

# wrappers（与 Dockerfile.cross 逐行一致：剥 -target/-mmacosx-version-min，
# 注 isysroot/include/lib/Frameworks）
for ARCH in arm64 amd64; do
  if [ "$ARCH" = arm64 ]; then TGT=aarch64-macos-none; else TGT=x86_64-macos-none; fi
  cat > "$MC/zcc-darwin-$ARCH" <<WRAP
#!/bin/sh
ARGS=""
SKIP_NEXT=0
for arg in "\$@"; do
    if [ \$SKIP_NEXT -eq 1 ]; then SKIP_NEXT=0; continue; fi
    case "\$arg" in
        -target) SKIP_NEXT=1 ;;
        -mmacosx-version-min=*) ;;
        *) ARGS="\$ARGS \$arg" ;;
    esac
done
exec "$ZIG" cc -fno-sanitize=all -target $TGT -isysroot "$SDK" -I"$SDK/usr/include" -L"$SDK/usr/lib" -F"$SDK/System/Library/Frameworks" -w \$ARGS
WRAP
  chmod +x "$MC/zcc-darwin-$ARCH"
done

# ObjC 冒烟（双架构）
cat > "$MC/hello.m" <<'OBJC'
#import <Foundation/Foundation.h>
int main() { @autoreleasepool { NSLog(@"mac-cross-ok"); } return 0; }
OBJC
for ARCH in arm64 amd64; do
  "$MC/zcc-darwin-$ARCH" "$MC/hello.m" -framework Foundation -o "$MC/hello-$ARCH"
  file "$MC/hello-$ARCH" | grep -q 'Mach-O' || { echo SMOKE_FAIL_$ARCH; exit 1; }
done
echo TOOLCHAIN_OK

echo "== phase 2: build ($ROOT) =="
cd "$ROOT"
command -v wails3 >/dev/null || { echo "wails3 CLI not found (go install github.com/wailsapp/wails/v3/cmd/wails3@latest)"; exit 1; }

echo "-- frontend rebuild"
(cd frontend && npm run build)

# lipo 会覆盖 bin/$APP_NAME：若现有产物非 darwin（如 Linux ELF）先备份
if [ -f "bin/$APP_NAME" ] && ! file "bin/$APP_NAME" | grep -q 'Mach-O'; then
  cp -v "bin/$APP_NAME" "bin/$APP_NAME-prev.bak"
fi

for ARCH in arm64 amd64; do
  echo "-- build darwin $ARCH"
  # private_mac_apis：WKWebView 无公开透明 API，必须此 tag 才编译 drawsBackground=NO
  # 路径（默认构建为 no-op→主界面白底不透明）；仅影响 darwin，非 App Store 分发可用。
  CC="$MC/zcc-darwin-$ARCH" GOOS=darwin GOARCH=$ARCH \
    go build -tags production,private_mac_apis -trimpath -buildvcs=false -ldflags="-w -s" \
    -o "bin/$APP_NAME-darwin-$ARCH" .
  file "bin/$APP_NAME-darwin-$ARCH"
done

echo "-- lipo universal"
wails3 tool lipo -output "bin/$APP_NAME" -input "bin/$APP_NAME-darwin-amd64" -input "bin/$APP_NAME-darwin-arm64"
rm -f "bin/$APP_NAME-darwin-amd64" "bin/$APP_NAME-darwin-arm64"
file "bin/$APP_NAME"

echo "-- app bundle (codesign:skip off-mac)"
wails3 task darwin:create:app:bundle

echo "-- zip (python3, 保留 unix 权限位)"
(cd bin && python3 -m zipfile -c "$APP_NAME-mac-universal.zip" "$APP_NAME.app")
sha256sum "bin/$APP_NAME-mac-universal.zip"

mkdir -p "$OUT_DIR"
cp -v "bin/$APP_NAME-mac-universal.zip" "$OUT_DIR/"
echo MAC_CROSS_DONE