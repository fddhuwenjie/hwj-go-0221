#!/usr/bin/env bash
set -euo pipefail

if [[ $# -lt 1 || $# -gt 2 ]]; then
  echo "用法: $0 <镜像名> [linux/amd64|linux/arm64]" >&2
  exit 2
fi

IMAGE_NAME=$1
PLATFORM=${2:-linux/amd64}
BUILDER=${BUILDER:-default}

case "$PLATFORM" in
  linux/amd64|linux/arm64) ;;
  *) echo "不支持的平台: $PLATFORM" >&2; exit 2 ;;
esac

docker buildx build \
  --builder "$BUILDER" \
  --platform "$PLATFORM" \
  --network none \
  --load \
  --tag "$IMAGE_NAME" \
  .
