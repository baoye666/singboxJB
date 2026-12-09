#!/usr/bin/env bash
set -euo pipefail

# 在 WSL ext4 缓存目录完成交叉编译与 dpkg 打包，规避 /mnt/c 无 POSIX metadata 导致 DEBIAN 权限异常
SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
PROJECT_DIR="$(cd "$SCRIPT_DIR/.." && pwd)"
BUILD_DIR="${BUILD_DIR:-$HOME/.cache/singboxjb-build}"

export THEOS="${THEOS:-$HOME/theos}"
export PATH="$THEOS/bin:/usr/local/go/bin:$HOME/go/bin:$PATH"

SDK="$THEOS/sdks/iPhoneOS16.5.sdk"
CLANG="$THEOS/toolchain/linux/iphone/bin/clang"
CLANGXX="$THEOS/toolchain/linux/iphone/bin/clang++"
LDID="$THEOS/toolchain/linux/iphone/bin/ldid"

if [ ! -d "$SDK" ]; then
  echo "Missing iOS SDK: $SDK" >&2
  exit 1
fi
if [ ! -x "$LDID" ]; then
  echo "Missing ldid: $LDID" >&2
  exit 1
fi

echo "[1/4] Syncing source to ext4 build dir: $BUILD_DIR"
mkdir -p "$BUILD_DIR"
rsync -a --delete \
  --exclude 'packages' \
  --exclude '.theos' \
  --exclude 'layout/usr' \
  "$PROJECT_DIR/" "$BUILD_DIR/"

# 修正从 Windows 同步过来的目录/文件权限与换行符（避免 0777 触发 dpkg-deb 报错）
chmod -R a+rX,go-w "$BUILD_DIR/layout" "$BUILD_DIR/entitlements" "$BUILD_DIR/Resources" "$BUILD_DIR/app"
find "$BUILD_DIR/layout/Library" "$BUILD_DIR/Resources" -type f -exec chmod 0644 {} +
find "$BUILD_DIR/layout/DEBIAN" -type f -exec sed -i 's/\r$//' {} +
chmod 0755 "$BUILD_DIR/layout/DEBIAN" "$BUILD_DIR/layout/DEBIAN/postinst" "$BUILD_DIR/layout/DEBIAN/prerm"
sed -i 's/\r$//' "$BUILD_DIR/scripts/build_deb.sh"

echo "[2/4] Cross-compiling singboxd (GOOS=ios GOARCH=arm64)..."
cd "$BUILD_DIR/daemon"
mkdir -p "$BUILD_DIR/layout/usr/libexec/singboxjb"

GOOS=ios \
GOARCH=arm64 \
CGO_ENABLED=1 \
CC="$CLANG" \
CXX="$CLANGXX" \
CGO_CFLAGS="-target arm64-apple-ios15.0 -isysroot $SDK -arch arm64 -miphoneos-version-min=15.0" \
CGO_CXXFLAGS="-target arm64-apple-ios15.0 -isysroot $SDK -arch arm64 -miphoneos-version-min=15.0" \
CGO_LDFLAGS="-target arm64-apple-ios15.0 -isysroot $SDK -arch arm64 -miphoneos-version-min=15.0" \
go build -trimpath \
  -tags "with_gvisor,with_quic,with_dhcp,with_wireguard,with_utls,with_clash_api" \
  -o "$BUILD_DIR/layout/usr/libexec/singboxjb/singboxd" \
  .

chmod 0755 "$BUILD_DIR/layout/usr/libexec/singboxjb/singboxd"
"$LDID" -S"$BUILD_DIR/entitlements/singboxd.plist" "$BUILD_DIR/layout/usr/libexec/singboxjb/singboxd"

echo "[3/4] Building SingBoxJB.app and Rootless .deb via Theos..."
cd "$BUILD_DIR"
rm -rf "$BUILD_DIR/packages"
make package FINALPACKAGE=1

echo "[4/4] Copying package back to $PROJECT_DIR/packages/..."
mkdir -p "$PROJECT_DIR/packages"
cp -f "$BUILD_DIR"/packages/*.deb "$PROJECT_DIR/packages/"

DEB_FILE="$(ls -1t "$PROJECT_DIR"/packages/*.deb | head -n 1)"
echo "Build succeeded: $DEB_FILE"
dpkg-deb -I "$DEB_FILE"
