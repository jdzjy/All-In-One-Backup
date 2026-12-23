#!/usr/bin/env bash
set -euo pipefail

cd "$(dirname "$0")/.."

version="1.0"
ffmpeg_cache="${FFMPEG_CACHE_DIR:-${TMPDIR:-/tmp}/litepan-ffmpeg-cache}"
mkdir -p "$ffmpeg_cache" dist

(cd web && npm run build:cover-extract-ui)

platform_vars() {
  case "$1" in
    linux-amd64) GOOS=linux; GOARCH=amd64; FFMPEG_NAME=ffmpeg-linux-x64.gz; FFMPEG_SHA=bfe8a8fc511530457b528c48d77b5737527b504a3797a9bc4866aeca69c2dffa ;;
    linux-arm64) GOOS=linux; GOARCH=arm64; FFMPEG_NAME=ffmpeg-linux-arm64.gz; FFMPEG_SHA=754a678672298bc68156adff58aa7385a592c2b30b1d0ae8750c45c915c4bac0 ;;
    darwin-arm64) GOOS=darwin; GOARCH=arm64; FFMPEG_NAME=ffmpeg-darwin-arm64.gz; FFMPEG_SHA=8923876afa8db5585022d7860ec7e589af192f441c56793971276d450ed3bbfa ;;
    darwin-amd64) GOOS=darwin; GOARCH=amd64; FFMPEG_NAME=ffmpeg-darwin-x64.gz; FFMPEG_SHA=929b375c1182d956c51f7ac25e0b2b0411fb01f6f407aa15c9758efeb4242106 ;;
    *) echo "unknown platform: $1" >&2; exit 1 ;;
  esac
}

build_into_staging() {
  local platform="$1" staging="$2"
  platform_vars "$platform"
  mkdir -p "$staging/bin/$platform" "$staging/ffmpeg"
  GOOS="$GOOS" GOARCH="$GOARCH" CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" \
    -o "$staging/bin/$platform/cover-extract" ./plugins/cover-extract

  local cached="$ffmpeg_cache/$FFMPEG_NAME"
  if [ ! -f "$cached" ]; then
    curl -fsSL --retry 3 -o "$cached.part" \
      "https://github.com/eugeneware/ffmpeg-static/releases/download/b6.1.1/$FFMPEG_NAME"
    mv "$cached.part" "$cached"
  fi
  python3 - "$cached" "$FFMPEG_SHA" <<'PY'
import hashlib
import sys
from pathlib import Path

path = Path(sys.argv[1])
actual = hashlib.sha256(path.read_bytes()).hexdigest()
if actual != sys.argv[2]:
    raise SystemExit(f"ffmpeg checksum mismatch: {actual}")
PY
  cp "$cached" "$staging/ffmpeg/$platform.gz"
}

finish_staging() {
  local staging="$1" output="$2"
  shift 2
  python3 - "$staging/manifest.json" "$@" <<'PY'
import json
import sys
from pathlib import Path

target, platforms = sys.argv[1], sys.argv[2:]
manifest = json.loads(Path("plugins/cover-extract/manifest.json").read_text())
manifest["executables"] = {platform: f"bin/{platform}/cover-extract" for platform in platforms}
Path(target).write_text(json.dumps(manifest, ensure_ascii=False, indent=2) + "\n")
PY
  mkdir -p "$staging/ui" "$(dirname "$output")"
  cp -R ./plugins/cover-extract/ui/dist/. "$staging/ui/"
  cp ./plugins/cover-extract/logo.png "$staging/logo.png"
  cp ./plugins/cover-extract/README.md "$staging/README.md"
  python3 - "$staging" "$output" <<'PY'
import pathlib
import sys
import zipfile

staging = pathlib.Path(sys.argv[1])
output = pathlib.Path(sys.argv[2])
with zipfile.ZipFile(output, "w", compression=zipfile.ZIP_DEFLATED, compresslevel=9) as archive:
    for path in sorted(staging.rglob("*")):
        if not path.is_file():
            continue
        relative = path.relative_to(staging).as_posix()
        info = zipfile.ZipInfo(relative, date_time=(2026, 12, 23, 0, 0, 0))
        info.compress_type = zipfile.ZIP_DEFLATED
        executable = relative.startswith("bin/") or relative.startswith("ffmpeg/")
        info.external_attr = (0o100755 if executable else 0o100644) << 16
        archive.writestr(info, path.read_bytes())
if output.stat().st_size > 64 << 20:
    raise SystemExit(f"package exceeds 64 MiB: {output.stat().st_size}")
print(f"built {output} ({output.stat().st_size / 1048576:.1f} MiB)")
PY
  rm -rf "$staging"
}

if [ "$#" -gt 0 ]; then
  # 仅用于当前开发机本地验证，不随正式版发布；正式发布包始终不包含 macOS。
  case "$1" in
    darwin-arm64|darwin-amd64|linux-amd64|linux-arm64) ;;
    *) echo "unknown platform: $1" >&2; exit 1 ;;
  esac
  dev_platform="$1"
  staging="$(mktemp -d)"
  build_into_staging "$dev_platform" "$staging"
  finish_staging "$staging" "dist/dev/cover-extract-$version-$dev_platform.lpp" "$dev_platform"
else
  staging="$(mktemp -d)"
  build_into_staging linux-amd64 "$staging"
  build_into_staging linux-arm64 "$staging"
  finish_staging "$staging" "dist/cover-extract-$version.lpp" linux-amd64 linux-arm64
fi
