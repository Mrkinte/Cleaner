#!/usr/bin/env bash
#
# 生成 fnOS fpk 安装包。
#
# 版本默认取 script/version.sh，只接受纯 X.Y.Z；开发版请勿打包，避免覆盖正式版本。
# 二进制默认复用 build/cleaner，可按架构先执行：
#   GOOS=linux GOARCH=amd64 make build-go VERSION=1.0.0
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT_DIR"

ARCH="x64"
VERSION=""
PAYLOAD="$ROOT_DIR/build/cleaner"
OUT_DIR="$ROOT_DIR/dist"
KEY=""
CERT=""

die() {
    printf '错误: %s\n' "$*" >&2
    exit 1
}

usage() {
    cat <<'EOF'
用法: bash script/package-fpk.sh [选项]

选项:
  --arch <x64|arm64>  目标架构，默认 x64
  --version <X.Y.Z>   包版本，默认取 script/version.sh，必须是正式版本
  --payload <FILE>    二进制路径，默认 build/cleaner
  --out <DIR>         输出目录，默认 dist
  --key <FILE>        签名私钥，需与 --cert 同时提供
  --cert <FILE>       签名证书，需与 --key 同时提供

未指定 --key/--cert 时使用 fnpack 已导入的开发者证书签名。
EOF
}

while [ $# -gt 0 ]; do
    case "$1" in
        --arch)
            [ $# -ge 2 ] || die "选项 $1 需要指定架构"
            ARCH="$2"
            shift
            ;;
        --version)
            [ $# -ge 2 ] || die "选项 $1 需要指定版本"
            VERSION="$2"
            shift
            ;;
        --payload)
            [ $# -ge 2 ] || die "选项 $1 需要指定文件"
            PAYLOAD="$2"
            shift
            ;;
        --out)
            [ $# -ge 2 ] || die "选项 $1 需要指定目录"
            OUT_DIR="$2"
            shift
            ;;
        --key)
            [ $# -ge 2 ] || die "选项 $1 需要指定文件"
            KEY="$2"
            shift
            ;;
        --cert)
            [ $# -ge 2 ] || die "选项 $1 需要指定文件"
            CERT="$2"
            shift
            ;;
        -h | --help)
            usage
            exit 0
            ;;
        *)
            die "未知参数: $1（使用 --help 查看用法）"
            ;;
    esac
    shift
done

case "$ARCH" in
    x64) FPK_PLATFORM="x86" ;;
    arm64) FPK_PLATFORM="arm" ;;
    *) die "--arch 只支持 x64 或 arm64" ;;
esac

VERSION="${VERSION:-$(bash script/version.sh)}"
[[ "$VERSION" =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]] || die "fpk 只接受正式版本 X.Y.Z，当前为 ${VERSION}"

if [ -n "$KEY" ] || [ -n "$CERT" ]; then
    [ -n "$KEY" ] && [ -n "$CERT" ] || die "--key 与 --cert 必须同时指定"
    [ -f "$KEY" ] || die "私钥不存在: $KEY"
    [ -f "$CERT" ] || die "证书不存在: $CERT"
    KEY="$(cd "$(dirname "$KEY")" && pwd)/$(basename "$KEY")"
    CERT="$(cd "$(dirname "$CERT")" && pwd)/$(basename "$CERT")"
fi

[ -f "$PAYLOAD" ] || die "二进制不存在: $PAYLOAD（请先构建对应架构的 build/cleaner）"
chmod 755 "$PAYLOAD"
command -v fnpack >/dev/null 2>&1 || die "未找到 fnpack，请先安装飞牛打包工具"

BUILD_DIR="$ROOT_DIR/.build/fpk-$ARCH"
rm -rf "$BUILD_DIR"
mkdir -p "$BUILD_DIR" "$OUT_DIR"
cp -a fpk "$BUILD_DIR/fpk"
install -m 755 "$PAYLOAD" "$BUILD_DIR/fpk/app/cleaner"

sed -i \
    -e "s/^version[[:space:]]*=.*/version                    = ${VERSION}/" \
    -e "s/^platform[[:space:]]*=.*/platform                   = ${FPK_PLATFORM}/" \
    "$BUILD_DIR/fpk/manifest"

# 更新说明来自 script/UPDATE.md，去掉注释和首尾空行后写入 manifest 多行值。
CHANGELOG="$(
    sed '/<!--/,/-->/d' script/UPDATE.md \
        | sed -e 's/[[:space:]]*$//' \
        | awk '
            NF { started = 1 }
            started { lines[++n] = $0; if (NF) last = n }
            END { for (i = 1; i <= last; i++) print lines[i] }
        '
)"
if [ -n "$CHANGELOG" ]; then
    printf 'changelog                  = """%s"""\n' "$CHANGELOG" >> "$BUILD_DIR/fpk/manifest"
fi

if [ -n "$KEY" ]; then
    (cd "$BUILD_DIR/fpk" && fnpack build --key "$KEY" --cert "$CERT")
else
    (cd "$BUILD_DIR/fpk" && fnpack build)
fi

mv "$BUILD_DIR/fpk"/*.fpk "$OUT_DIR/cleaner-${VERSION}-fnos-${ARCH}.fpk"
printf '完成: %s\n' "$OUT_DIR/cleaner-${VERSION}-fnos-${ARCH}.fpk"
