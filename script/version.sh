#!/usr/bin/env bash
#
# 解析当前版本号，唯一来源是 git tag。
#
#   HEAD 正好在正式标签 vX.Y.Z 上 -> X.Y.Z
#   否则取最近的 v* 标签          -> X.Y.Z-dev
#   非 git 环境或没有任何 v* 标签 -> 0.0.0-dev
#
# Makefile 与 CI 都调用本脚本，避免版本规则散落在多处。
set -euo pipefail

if ! git rev-parse --git-dir >/dev/null 2>&1; then
    printf '0.0.0-dev\n'
    exit 0
fi

exact="$(git describe --tags --exact-match --match 'v*' HEAD 2>/dev/null || true)"
if [[ "$exact" =~ ^v([0-9]+\.[0-9]+\.[0-9]+)$ ]]; then
    printf '%s\n' "${BASH_REMATCH[1]}"
    exit 0
fi

base="$(git describe --tags --match 'v*' --abbrev=0 2>/dev/null || true)"
if [[ "$base" =~ ^v([0-9]+\.[0-9]+\.[0-9]+) ]]; then
    printf '%s\n' "${BASH_REMATCH[1]}-dev"
    exit 0
fi

printf '0.0.0-dev\n'
