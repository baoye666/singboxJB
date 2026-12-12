#!/usr/bin/env bash
# 控制中心模块专用工具链准备脚本。
#
# 背景：SpringBoard 是 arm64e 进程，bundle 里必须有 arm64e(ABI v2,
# cpusubtype 0x80000002) 分片；而 ABI v2 目标文件只有 clang>=12 才能生成
# （Theos 自带的 clang 11 只能产出 ABI v1 目标文件，链接后被标记为 v1）。
# 这里准备一份 clang 19 (apple/llvm-project fork) 工具链，并生成一个
# 「除 toolchain 外全部软链到真实 Theos」的影子 Theos，供 cc/Makefile 使用。
#
# 用法：CC_TOOLCHAIN=$(bash scripts/setup_cc_toolchain.sh)
# 产物路径会作为最后一行打印到 stdout；过程信息走 stderr。
set -euo pipefail

TC_RELEASE="main-update_3-eabca92"
TC_URL="https://github.com/L1ghtmann/llvm-project/releases/download/${TC_RELEASE}/iOSToolchain-x86_64.tar.xz"
BASE="${CC_TOOLCHAIN_HOME:-$HOME/.cache/singboxjb-cc-toolchain}"
REAL_THEOS="${THEOS:-$HOME/theos}"
STAGE="$BASE/iphone"
MIRROR="$BASE/theos"

log() { echo "[cc-toolchain] $*" >&2; }

if [ ! -d "$REAL_THEOS/makefiles" ]; then
  log "missing Theos at $REAL_THEOS"
  exit 1
fi

if [ ! -x "$STAGE/bin/clang" ]; then
  mkdir -p "$BASE"
  if [ ! -f "$BASE/toolchain.tar.xz" ]; then
    log "downloading clang toolchain ($TC_RELEASE) ..."
    curl -fL --retry 3 --connect-timeout 20 -o "$BASE/toolchain.tar.xz" "$TC_URL"
  fi
  log "extracting toolchain ..."
  rm -rf "$BASE/unpacked"
  mkdir -p "$BASE/unpacked"
  tar -xJf "$BASE/toolchain.tar.xz" -C "$BASE/unpacked" --strip-components=1
  rm -rf "$STAGE"
  mv "$BASE/unpacked/iphone" "$STAGE"
  rmdir "$BASE/unpacked" 2>/dev/null || true
fi

if [ ! -e "$MIRROR/toolchain/linux/iphone/bin/clang" ]; then
  log "creating shadow Theos at $MIRROR ..."
  rm -rf "$MIRROR"
  mkdir -p "$MIRROR/toolchain/linux"
  for entry in "$REAL_THEOS"/* "$REAL_THEOS"/.[!.]*; do
    [ -e "$entry" ] || continue
    name="$(basename "$entry")"
    [ "$name" = "toolchain" ] && continue
    ln -s "$entry" "$MIRROR/$name"
  done
  ln -s "$STAGE" "$MIRROR/toolchain/linux/iphone"
fi

"$MIRROR/toolchain/linux/iphone/bin/clang" --version 2>&1 | head -n 1 >&2
echo "$MIRROR"
