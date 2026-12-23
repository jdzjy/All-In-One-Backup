#!/usr/bin/env bash
set -euo pipefail

cd "$(dirname "$0")/.."

version="1.0"
staging="$(mktemp -d)"
trap 'rm -rf "$staging"' EXIT

build_plugin() {
  local goos="$1" goarch="$2" platform="$3" name="$4"
  local out="$staging/bin/$platform/$name"
  mkdir -p "$(dirname "$out")"
  GOOS="$goos" GOARCH="$goarch" CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" \
    -o "$out" ./plugins/playback-diagnosis
}

build_plugin darwin arm64 darwin-arm64 playback-diagnosis
build_plugin linux amd64 linux-amd64 playback-diagnosis
build_plugin linux arm64 linux-arm64 playback-diagnosis
build_plugin windows amd64 windows-amd64 playback-diagnosis.exe

cp ./plugins/playback-diagnosis/manifest.json "$staging/manifest.json"
cp ./plugins/playback-diagnosis/style.css "$staging/style.css"
cp ./plugins/playback-diagnosis/logo.png "$staging/logo.png"
cp ./plugins/playback-diagnosis/README.md "$staging/README.md"

mkdir -p dist
mkdir -p dist/plugin-source
cp ./plugins/playback-diagnosis/main.go ./plugins/playback-diagnosis/manifest.json \
  ./plugins/playback-diagnosis/README.md ./plugins/playback-diagnosis/style.css ./plugins/playback-diagnosis/logo.png dist/plugin-source/

python3 - "$staging" "dist/playback-diagnosis-$version.lpp" <<'PY'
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
        info.external_attr = (0o100755 if relative.startswith("bin/") else 0o100644) << 16
        archive.writestr(info, path.read_bytes())
print(output)
PY

echo "built dist/playback-diagnosis-$version.lpp"
