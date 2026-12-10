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
LDID="$THEOS/toolchain/linux/iphone/bin/ldid"
LD64="$(command -v ld64.lld || command -v ld64.lld-18 || true)"

if [ ! -d "$SDK" ]; then
  echo "Missing iOS SDK: $SDK" >&2
  exit 1
fi
if [ ! -x "$LDID" ]; then
  echo "Missing ldid: $LDID" >&2
  exit 1
fi
if [ -z "$LD64" ]; then
  echo "Missing ld64.lld (required for cronet-go / naive outbound), install lld in WSL: sudo apt install -y lld" >&2
  exit 1
fi

echo "[1/4] Syncing source to ext4 build dir: $BUILD_DIR"
mkdir -p "$BUILD_DIR"
rsync -a --delete \
  --exclude 'packages' \
  --exclude '.theos' \
  --exclude '.git' \
  --exclude 'layout/usr' \
  "$PROJECT_DIR/" "$BUILD_DIR/"

# 修正从 Windows 同步过来的目录/文件权限与换行符（避免 0777 触发 dpkg-deb 报错）
chmod -R a+rX,go-w "$BUILD_DIR/layout" "$BUILD_DIR/entitlements" "$BUILD_DIR/Resources" "$BUILD_DIR/app"
find "$BUILD_DIR/layout/Library" "$BUILD_DIR/Resources" -type f -exec chmod 0644 {} +
find "$BUILD_DIR/layout/DEBIAN" -type f -exec sed -i 's/\r$//' {} +
chmod 0755 "$BUILD_DIR/layout/DEBIAN" "$BUILD_DIR/layout/DEBIAN/postinst" "$BUILD_DIR/layout/DEBIAN/prerm"
sed -i 's/\r$//' "$BUILD_DIR/scripts/build_deb.sh"

echo "[2/4] Cross-compiling singboxd (GOOS=ios GOARCH=arm64, with_naive_outbound)..."
WRAP_BIN=$(mktemp -d)
trap 'rm -rf "$WRAP_BIN"' EXIT
cat << 'EOF' > "$WRAP_BIN/ld"
#!/usr/bin/env python3
import os, sys
args = sys.argv[1:]
out = ["-flavor", "darwin"]
has_arch = False
has_plat = False
i = 0
while i < len(args):
    a = args[i]
    if a == "-iphoneos_version_min" and i + 1 < len(args):
        out += ["-platform_version", "ios", args[i + 1], "16.5"]
        has_plat = True
        i += 2
        continue
    if a == "-platform_version":
        has_plat = True
    if a == "-arch":
        has_arch = True
    out.append(a)
    i += 1
if not has_arch:
    out = ["-flavor", "darwin", "-arch", "arm64"] + out[2:]
if not has_plat:
    out = ["-flavor", "darwin", "-platform_version", "ios", "15.0", "16.5"] + out[2:]
os.execv(os.environ["REAL_LD64"], [os.environ["REAL_LD64"]] + out)
EOF
chmod +x "$WRAP_BIN/ld"
cat << EOF > "$WRAP_BIN/clang-ios"
#!/bin/sh
export REAL_LD64="$LD64"
exec "$CLANG" -B"$WRAP_BIN" "\$@"
EOF
chmod +x "$WRAP_BIN/clang-ios"

cd "$BUILD_DIR/daemon"
mkdir -p "$BUILD_DIR/layout/usr/libexec/singboxjb"

GOOS=ios \
GOARCH=arm64 \
CGO_ENABLED=1 \
CC="$WRAP_BIN/clang-ios" \
CXX="$WRAP_BIN/clang-ios" \
CGO_CFLAGS="-target arm64-apple-ios15.0 -isysroot $SDK -arch arm64 -miphoneos-version-min=15.0" \
CGO_CXXFLAGS="-target arm64-apple-ios15.0 -isysroot $SDK -arch arm64 -miphoneos-version-min=15.0" \
CGO_LDFLAGS="-target arm64-apple-ios15.0 -isysroot $SDK -arch arm64 -miphoneos-version-min=15.0 -Wl,-dead_strip" \
go build -trimpath \
  -tags "with_gvisor,with_quic,with_dhcp,with_wireguard,with_utls,with_clash_api,with_naive_outbound" \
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
