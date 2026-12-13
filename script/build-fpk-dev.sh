#!/usr/bin/env bash
#
# 本地调试打包：一次完成前端构建、后端编译和 fpk 打包。
#
# 使用 fnpack 已导入的开发者证书签名，不传 --nosign；证书未导入时会直接报错。
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT_DIR"

ARCH="$(uname -m)"
VERSION=""

die() {
    printf '错误: %s\n' "$*" >&2
    exit 1
}

usage() {
    cat <<'EOF'
用法: bash script/build-fpk-dev.sh [选项]

选项:
  --arch <x64|arm64>  目标架构，默认按本机架构推断
  --version <X.Y.Z>   包版本，默认取 script/version.sh 的主版本号
  -h, --help          显示本帮助

流程:
  1. 依赖缺失时执行 npm ci
  2. 构建前端并编译对应架构的二进制
  3. 使用 fnpack 已导入的证书签名，生成 dist/cleaner-<版本>-debug-<架构>.fpk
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
    x64 | x86_64 | amd64 | x86)
        FPK_ARCH="x64"
        GOARCH="amd64"
        ;;
    arm64 | aarch64)
        FPK_ARCH="arm64"
        GOARCH="arm64"
        ;;
    *)
        die "无法识别的架构: $ARCH（请用 --arch x64 或 --arch arm64 指定）"
        ;;
esac

if [ -z "$VERSION" ]; then
    VERSION="$(bash script/version.sh)"
    VERSION="${VERSION%-dev}"
fi
[[ "$VERSION" =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]] || die "版本必须是 X.Y.Z，当前为 ${VERSION}"

# 飞牛等环境常把 Go 装在 /usr/local/go，但登录 shell 未必带上它的 bin 目录。
if ! command -v go >/dev/null 2>&1; then
    for candidate in /usr/local/go/bin/go /usr/lib/go/bin/go /opt/go/bin/go "$HOME/go/bin/go"; do
        if [ -x "$candidate" ]; then
            PATH="$(dirname "$candidate"):$PATH"
            export PATH
            break
        fi
    done
fi
command -v go >/dev/null 2>&1 || die "未找到 go，请安装 Go 或把 go 加入 PATH"

if [ ! -d web/node_modules ]; then
    printf '安装前端依赖...\n'
    (cd web && npm ci)
fi

printf '构建前端并编译 linux/%s...\n' "$GOARCH"
GOOS=linux GOARCH="$GOARCH" make build VERSION="$VERSION"

printf '打包并签名 fpk...\n'
bash script/package-fpk.sh \
    --arch "$FPK_ARCH" \
    --version "$VERSION" \
    --payload build/cleaner \
    --out dist

RELEASE_FPK="dist/cleaner-${VERSION}-fnos-${FPK_ARCH}.fpk"
DEBUG_FPK="dist/cleaner-${VERSION}-debug-${FPK_ARCH}.fpk"
mv -f "$RELEASE_FPK" "$DEBUG_FPK"

printf '\n完成: %s\n' "$DEBUG_FPK"
printf '安装: appcenter-cli install-fpk %s（或通过飞牛应用中心手动安装）\n' "$DEBUG_FPK"
