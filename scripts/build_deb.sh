#!/usr/bin/env bash
set -euo pipefail

# 把源码同步到构建缓存目录后交叉编译 iOS daemon 与 App，再调用 Theos 打 Rootless deb。
# Linux(WSL) 分支保持原有 clang + ld64.lld + ldid 流程不变；
# macOS 分支使用 Xcode 的 clang 原生交叉编译（可产出 arm64e ABI v2），签名沿用实测通过的 ldid shim，
# 打包走 Theos 自带 dm.pl（gzip，因为 macOS 的 perl 缺 Compress::Raw::Lzma）。
SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
PROJECT_DIR="$(cd "$SCRIPT_DIR/.." && pwd)"
BUILD_DIR="${BUILD_DIR:-$HOME/.cache/singboxjb-build}"

# Control Center 模块默认不打包：它必须用 macOS 的 Xcode clang 编译（arm64e ObjC
# ptrauth 重定位）；Linux/WSL 工具链产出的 bundle 会让 iOS 16 SpringBoard 装载期 SIGBUS。
INCLUDE_CC="${INCLUDE_CC:-0}"
for arg in "$@"; do
  case "$arg" in
    --with-cc) INCLUDE_CC=1 ;;
    --no-cc)   INCLUDE_CC=0 ;;
    -h|--help)
      echo "用法: bash scripts/build_deb.sh [--with-cc|--no-cc]"
      echo "  --with-cc  把 Control Center 开关模块打进 deb（仅限 macOS；Linux 工具链不支持 arm64e ObjC ptrauth）"
      echo "  --no-cc    不打包 Control Center 模块（默认）"
      exit 0 ;;
    *) echo "未知参数: $arg" >&2; exit 2 ;;
  esac
done

export THEOS="${THEOS:-$HOME/theos}"
export PATH="$THEOS/bin:/usr/local/go/bin:$HOME/go/bin:$PATH"

HOST_OS="$(uname -s)"
SDK="$THEOS/sdks/iPhoneOS16.5.sdk"
GO_LDFLAGS=()

# 硬拦截：Linux 的 clang 不会给 ObjC 元数据签发 ptrauth 重定位，产物在 iOS 16 上必挂。
if [ "$HOST_OS" != "Darwin" ] && [ "$INCLUDE_CC" = "1" ]; then
  echo "错误: Linux 工具链不支持 arm64e ObjC ptrauth，请在 macOS 上构建 CC 模块" >&2
  echo "      （--with-cc / INCLUDE_CC=1 仅限 macOS）" >&2
  exit 1
fi

if [ "$HOST_OS" = "Darwin" ]; then
  CLANG="$(xcrun --sdk iphoneos -f clang 2>/dev/null || command -v clang || true)"
  CXX="$(xcrun --sdk iphoneos -f clang++ 2>/dev/null || echo "$CLANG")"
  # macOS 的 perl 缺少 Compress::Raw::Lzma，Theos 的 dm.pl 只能用 gzip
  export THEOS_PLATFORM_DEB_COMPRESSION_TYPE="${THEOS_PLATFORM_DEB_COMPRESSION_TYPE:-gzip}"
  # 去掉 DWARF 调试信息，缩小体积（仅 macOS 分支）
  GO_LDFLAGS=(-ldflags "-s -w")
  # 优先沿用真机预检实测通过的 ldid shim（ldid 参数翻译成 ad-hoc codesign）
  if [ -z "${TARGET_CODESIGN:-}" ]; then
    if [ -x "$HOME/bin/ldid" ]; then
      export TARGET_CODESIGN="$HOME/bin/ldid"
    else
      mkdir -p "$BUILD_DIR/.tools"
      cat > "$BUILD_DIR/.tools/ldid" <<'LDIDSHIM'
#!/bin/bash
# ldid shim: 把 ldid 的参数翻译成 ad-hoc codesign 调用
files=(); ent=""
for a in "$@"; do
  case "$a" in
    -S) ;;
    -S*) ent="${a#-S}";;
    -s|-u|-k|-M|-K|-C|-T|-I|-O|-A|-c|-e) ;;
    -*) ;;
    *) files+=("$a");;
  esac
done
cmd=(codesign -s - --force)
[ -n "$ent" ] && [ -f "$ent" ] && cmd+=(--entitlements "$ent")
exec "${cmd[@]}" "${files[@]}"
LDIDSHIM
      chmod +x "$BUILD_DIR/.tools/ldid"
      export TARGET_CODESIGN="$BUILD_DIR/.tools/ldid"
    fi
  fi
  export TARGET_CODESIGN_FLAGS="${TARGET_CODESIGN_FLAGS:--s - --force}"
  LDID="$TARGET_CODESIGN"
else
  CLANG="$THEOS/toolchain/linux/iphone/bin/clang"
  CXX="$CLANG"
  LDID="$THEOS/toolchain/linux/iphone/bin/ldid"
  LD64="$(command -v ld64.lld || command -v ld64.lld-18 || true)"
fi

if [ ! -d "$SDK" ]; then
  echo "缺少 iOS SDK: $SDK" >&2
  exit 1
fi
if [ -z "$CLANG" ] || [ ! -x "$CLANG" ]; then
  echo "缺少 clang: ${CLANG:-<none>}" >&2
  exit 1
fi
if [ "$HOST_OS" != "Darwin" ]; then
  if [ ! -x "$LDID" ]; then
    echo "缺少 ldid: $LDID" >&2
    exit 1
  fi
  if [ -z "$LD64" ]; then
    echo "缺少 ld64.lld（with_naive_outbound 依赖它），请在 WSL 执行: sudo apt install -y lld" >&2
    exit 1
  fi
fi
if ! command -v python3 >/dev/null 2>&1; then
  echo "缺少 python3（用于校验代码签名 entitlement）" >&2
  exit 1
fi

# entitlements/ 内容哈希（按相对路径排序，路径+内容参与摘要）
compute_entitlements_hash() {
  python3 - "$PROJECT_DIR/entitlements" <<'PYEOF'
import hashlib
import os
import sys

root = sys.argv[1]
digest = hashlib.sha256()
for dirpath, dirnames, filenames in os.walk(root):
    dirnames.sort()
    for name in sorted(filenames):
        path = os.path.join(dirpath, name)
        rel = os.path.relpath(path, root).replace(os.sep, "/")
        digest.update(rel.encode("utf-8"))
        digest.update(b"\0")
        with open(path, "rb") as handle:
            digest.update(handle.read())
        digest.update(b"\0")
print(digest.hexdigest())
PYEOF
}

echo "[1/5] 同步源码到构建目录: $BUILD_DIR"
mkdir -p "$BUILD_DIR"
CURRENT_ENTS_HASH="$(compute_entitlements_hash)"
ENT_HASH_FILE="$BUILD_DIR/.entitlements.sha256"
PREVIOUS_ENTS_HASH=""
if [ -f "$ENT_HASH_FILE" ]; then
  PREVIOUS_ENTS_HASH="$(tr -d '\r\n' < "$ENT_HASH_FILE")"
fi
if [ "$CURRENT_ENTS_HASH" != "$PREVIOUS_ENTS_HASH" ]; then
  echo "  entitlements/ 内容相对上次成功构建已变化（或首次构建），清理 Theos 缓存以强制 App 重签: $BUILD_DIR/.theos"
  rm -rf "$BUILD_DIR/.theos"
fi

rsync -a --delete \
  --exclude 'packages' \
  --exclude '.theos' \
  --exclude '.git' \
  --exclude 'layout/usr' \
  --exclude '.entitlements.sha256' \
  "$PROJECT_DIR/" "$BUILD_DIR/"

# 修正从 Windows 同步过来的目录/文件权限与换行符（避免 0777 触发 dpkg-deb 报错）
chmod -R a+rX,go-w "$BUILD_DIR/layout" "$BUILD_DIR/entitlements" "$BUILD_DIR/Resources" "$BUILD_DIR/app" "$BUILD_DIR/cc"
find "$BUILD_DIR/layout/Library" "$BUILD_DIR/Resources" "$BUILD_DIR/cc" -type f -not -path '*/.theos/*' -exec chmod 0644 {} +
if [ "$HOST_OS" = "Darwin" ]; then
  find "$BUILD_DIR/layout/DEBIAN" -type f -exec sed -i '' 's/\r$//' {} +
  sed -i '' 's/\r$//' "$BUILD_DIR/scripts/build_deb.sh"
else
  find "$BUILD_DIR/layout/DEBIAN" -type f -exec sed -i 's/\r$//' {} +
  sed -i 's/\r$//' "$BUILD_DIR/scripts/build_deb.sh"
fi
chmod 0755 "$BUILD_DIR/layout/DEBIAN" "$BUILD_DIR/layout/DEBIAN/postinst" "$BUILD_DIR/layout/DEBIAN/prerm"

# 清掉上一轮可能残留的 CC bundle，保证 INCLUDE_CC=0 时包里一定没有它
rm -rf "$BUILD_DIR/layout/Library/ControlCenter"

echo "[2/5] 交叉编译 singboxd (GOOS=ios GOARCH=arm64, with_naive_outbound)..."
mkdir -p "$BUILD_DIR/.tools"
mkdir -p "$BUILD_DIR/layout/usr/libexec/singboxjb"

if [ "$HOST_OS" = "Darwin" ]; then
  cd "$BUILD_DIR/daemon"
  GOOS=ios \
  GOARCH=arm64 \
  CGO_ENABLED=1 \
  CC="$CLANG" \
  CXX="$CXX" \
  CGO_CFLAGS="-target arm64-apple-ios15.0 -isysroot $SDK -arch arm64 -miphoneos-version-min=15.0" \
  CGO_CXXFLAGS="-target arm64-apple-ios15.0 -isysroot $SDK -arch arm64 -miphoneos-version-min=15.0" \
  CGO_LDFLAGS="-target arm64-apple-ios15.0 -isysroot $SDK -arch arm64 -miphoneos-version-min=15.0 -Wl,-dead_strip" \
  go build -trimpath "${GO_LDFLAGS[@]}" \
    -tags "with_gvisor,with_quic,with_dhcp,with_wireguard,with_utls,with_clash_api,with_naive_outbound" \
    -o "$BUILD_DIR/layout/usr/libexec/singboxjb/singboxd" \
    .
else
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
fi

chmod 0755 "$BUILD_DIR/layout/usr/libexec/singboxjb/singboxd"
"$LDID" -S"$BUILD_DIR/entitlements/singboxd.plist" "$BUILD_DIR/layout/usr/libexec/singboxjb/singboxd"

# ---------- entitlement 校验器（XML + DER，逐二进制与源 plist 比对） ----------
VERIFY_PY="$BUILD_DIR/.tools/verify_ents.py"
cat > "$VERIFY_PY" <<'PYEOF'
#!/usr/bin/env python3
"""校验 Mach-O 代码签名内的 entitlement（slot 5 = XML，slot 7 = DER）。"""
import gzip
import io
import lzma
import plistlib
import struct
import sys
import tarfile

MH_MAGIC_64 = 0xfeedfacf
FAT_MAGIC = 0xcafebabe
FAT_MAGIC_LE = 0xbebafeca
LC_CODE_SIGNATURE = 0x1d
CSMAGIC_XML = 0xfade7171
CSMAGIC_DER = 0xfade7172


def slices(data):
    magic = struct.unpack_from("<I", data, 0)[0]
    if magic == MH_MAGIC_64:
        return [(0, "thin")]
    if magic in (FAT_MAGIC, FAT_MAGIC_LE):
        count = struct.unpack_from(">I", data, 4)[0]
        out = []
        for index in range(count):
            cputype, cpusubtype, offset, size, align = struct.unpack_from(">iiIII", data, 8 + 20 * index)
            out.append((offset, "cputype=0x%x sub=0x%x" % (cputype & 0xffffffff, cpusubtype)))
        return out
    raise SystemExit("[verify] 不支持的 Mach-O magic: 0x%08x" % magic)


def entitlements(data, base):
    ncmds = struct.unpack_from("<I", data, base + 16)[0]
    offset = base + 32
    signature = None
    for _ in range(ncmds):
        cmd, cmdsize = struct.unpack_from("<II", data, offset)
        if cmd == LC_CODE_SIGNATURE:
            signature = struct.unpack_from("<II", data, offset + 8)
        offset += cmdsize
    if not signature:
        raise SystemExit("[verify] 没有 LC_CODE_SIGNATURE（未签名或签名损坏）")
    sig_off, sig_size = signature
    blob = data[base + sig_off: base + sig_off + sig_size]
    _, _, count = struct.unpack_from(">III", blob, 0)
    xml = None
    der = None
    for index in range(count):
        _, blob_off = struct.unpack_from(">II", blob, 12 + 8 * index)
        magic, length = struct.unpack_from(">II", blob, blob_off)
        payload = blob[blob_off + 8: blob_off + length]
        if magic == CSMAGIC_XML:
            xml = payload
        elif magic == CSMAGIC_DER:
            der = payload
    return xml, der


def check(data, expected, label, require_der):
    ok = True
    for base, arch in slices(data):
        xml, der = entitlements(data, base)
        actual = plistlib.loads(xml) if xml else {}
        if actual != expected:
            ok = False
            print("[verify] FAIL %s (%s): entitlement 与源 plist 不一致" % (label, arch))
            print("         期望: %s" % sorted(expected.keys()))
            print("         实际: %s" % sorted(actual.keys()))
            continue
        if require_der and expected and der is None:
            ok = False
            print("[verify] FAIL %s (%s): 缺少 DER entitlement 槽 (slot 7)" % (label, arch))
            continue
        if expected:
            print("[verify] OK   %s (%s): %d 个 entitlement, XML %dB, DER %dB"
                  % (label, arch, len(actual), len(xml or b""), len(der or b"")))
        else:
            print("[verify] OK   %s (%s): 无 entitlement（符合预期）" % (label, arch))
    return ok


def ar_members(path):
    with open(path, "rb") as handle:
        data = handle.read()
    if data[:8] != b"!<arch>\n":
        raise SystemExit("[verify] 不是 Debian ar 包: %s" % path)
    offset = 8
    members = {}
    while offset + 60 <= len(data):
        header = data[offset:offset + 60]
        name = header[:16].decode("ascii", "replace").strip().rstrip("/")
        size = int(header[48:58].decode("ascii").strip())
        members[name] = data[offset + 60: offset + 60 + size]
        offset += 60 + size + (size % 2)
    return members


def decompress(blob, name):
    if name.endswith(".gz"):
        return gzip.decompress(blob)
    if name.endswith(".xz"):
        return lzma.decompress(blob)
    return blob


def main(argv):
    mode = argv[0]
    if mode == "file":
        path = argv[1]
        plist = argv[2] if len(argv) > 2 and argv[2] else None
        expected = plistlib.load(open(plist, "rb")) if plist else {}
        with open(path, "rb") as handle:
            return 0 if check(handle.read(), expected, path, bool(plist)) else 1
    if mode == "deb":
        deb = argv[1]
        checks = []
        for spec in argv[2:]:
            member, _, plist = spec.partition(":")
            expected = plistlib.load(open(plist, "rb")) if plist else {}
            checks.append((member, expected, plist or "<无>"))
        members = ar_members(deb)
        data_name = next(name for name in members if name.startswith("data.tar"))
        tar = tarfile.open(fileobj=io.BytesIO(decompress(members[data_name], data_name)))
        files = [member for member in tar.getmembers() if member.isfile()]
        rc = 0
        for member, expected, plist in checks:
            hits = [item for item in files if item.name.lstrip("./").endswith(member)]
            if not hits:
                print("[verify] FAIL %s: 包内找不到该文件" % member)
                rc = 1
                continue
            payload = tar.extractfile(hits[0]).read()
            label = "%s [%s]" % (member, plist)
            if not check(payload, expected, label, True):
                rc = 1
        control_name = next((name for name in members if name.startswith("control.tar")), None)
        if control_name:
            control_tar = tarfile.open(fileobj=io.BytesIO(decompress(members[control_name], control_name)))
            for member in control_tar.getmembers():
                if member.name.lstrip("./") == "control":
                    text = control_tar.extractfile(member).read().decode("utf-8", "replace")
                    for line in text.splitlines():
                        if line.startswith(("Package:", "Version:", "Architecture:")):
                            print("[verify] %s" % line)
        return rc
    raise SystemExit("用法: verify_ents.py file <binary> [plist] | deb <deb> <member:plist> ...")


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
PYEOF
chmod +x "$VERIFY_PY"

echo "[2/5] 校验 singboxd 的签名与 entitlement..."
python3 "$VERIFY_PY" file "$BUILD_DIR/layout/usr/libexec/singboxjb/singboxd" "$BUILD_DIR/entitlements/singboxd.plist"

echo "[3/5] 构建 Control Center 模块 (INCLUDE_CC=$INCLUDE_CC)..."
if [ "$INCLUDE_CC" = "1" ]; then
  if [ "$HOST_OS" = "Darwin" ]; then
    # Xcode clang 原生支持 arm64e ABI v2；这里显式写死双架构
    (
      cd "$BUILD_DIR/cc"
      THEOS="$THEOS" make clean >/dev/null 2>&1 || true
      THEOS="$THEOS" make FINALPACKAGE=1 ARCHS="arm64 arm64e" TARGET="${SBJB_TARGET:-iphone:clang:16.5:15.0}"
    )
  else
    # 参数解析处已硬拦截，这里兜底，防止以后有人改坏判断
    echo "错误: Linux 工具链不支持 arm64e ObjC ptrauth，请在 macOS 上构建 CC 模块" >&2
    exit 1
  fi
  CC_BUNDLE_SRC="$BUILD_DIR/cc/.theos/obj/SingBoxJBCCModule.bundle"
  if [ ! -x "$CC_BUNDLE_SRC/SingBoxJBCCModule" ]; then
    echo "找不到构建出的 Control Center bundle: $CC_BUNDLE_SRC" >&2
    exit 1
  fi
  if [ "$HOST_OS" = "Darwin" ]; then
    CC_ARCHS="$(lipo -archs "$CC_BUNDLE_SRC/SingBoxJBCCModule" 2>/dev/null || true)"
    case "$CC_ARCHS" in
      *arm64e*) echo "  CC bundle 架构: $CC_ARCHS" ;;
      *) echo "Control Center bundle 缺少 arm64e: ${CC_ARCHS:-<空>}" >&2; exit 1 ;;
    esac
  fi
  CC_BUNDLE_DST="$BUILD_DIR/layout/Library/ControlCenter/Bundles"
  rm -rf "$CC_BUNDLE_DST/SingBoxJBCCModule.bundle"
  mkdir -p "$CC_BUNDLE_DST"
  cp -a "$CC_BUNDLE_SRC" "$CC_BUNDLE_DST/"
  chmod -R a+rX,go-w "$CC_BUNDLE_DST"
  find "$CC_BUNDLE_DST/SingBoxJBCCModule.bundle" -type f ! -name SingBoxJBCCModule -exec chmod 0644 {} +
  find "$CC_BUNDLE_DST/SingBoxJBCCModule.bundle" -type d -exec chmod 0755 {} +
  chmod 0755 "$CC_BUNDLE_DST/SingBoxJBCCModule.bundle/SingBoxJBCCModule"
else
  echo "  已跳过（需要打包请传 --with-cc）"
fi

echo "[4/5] 用 Theos 构建 SingBoxJB.app 与 Rootless deb..."
cd "$BUILD_DIR"
rm -rf "$BUILD_DIR/packages"
if [ "$HOST_OS" = "Darwin" ]; then
  make TARGET="${SBJB_TARGET:-iphone:clang:16.5:15.0}" package FINALPACKAGE=1
else
  make package FINALPACKAGE=1
fi

echo "[4/5] 校验包内三个二进制（app / appex / daemon）的签名..."
DEB_FILE="$(ls -1t "$BUILD_DIR"/packages/*.deb | head -n 1)"
python3 "$VERIFY_PY" deb "$DEB_FILE" \
  "var/jb/usr/libexec/singboxjb/singboxd:entitlements/singboxd.plist" \
  "var/jb/Applications/SingBoxJB.app/SingBoxJB:entitlements/app.plist" \
  "var/jb/Applications/SingBoxJB.app/PlugIns/SingBoxJBWidget.appex/SingBoxJBWidget:"

# 仅在整包构建与 entitlement 校验都通过后记录本次权限哈希；失败则保留旧值，下次仍会重新清理缓存。
printf '%s\n' "$CURRENT_ENTS_HASH" > "$ENT_HASH_FILE"

echo "[5/5] 复制安装包回 $PROJECT_DIR/packages/..."
mkdir -p "$PROJECT_DIR/packages"
cp -f "$BUILD_DIR"/packages/*.deb "$PROJECT_DIR/packages/"

DEB_FILE="$(ls -1t "$PROJECT_DIR"/packages/*.deb | head -n 1)"
echo "构建完成: $DEB_FILE"
echo "  体积: $(wc -c < "$DEB_FILE") 字节  INCLUDE_CC=$INCLUDE_CC"
if command -v dpkg-deb >/dev/null 2>&1; then
  dpkg-deb -I "$DEB_FILE"
else
  echo "  （当前宿主没有 dpkg-deb，包信息已由校验器打印）"
fi
