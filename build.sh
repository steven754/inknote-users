#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")"
pack=$(command -v "${FNPACK:-fnpack}") || { echo '请设置 FNPACK 指向飞牛官方 fnpack' >&2; exit 1; }
[[ "$pack" = /* ]] || pack="$PWD/$pack"
[[ -d node_modules ]] || npm ci
npm run build
go test -count=1 ./server
go vet ./server
for script in packaging/inknote-users/cmd/*; do bash -n "$script"; done
mkdir -p build
stage=$(mktemp -d "$PWD/build/pack.XXXXXXXX")
cp -R packaging/inknote-users "$stage/"
app="$stage/inknote-users/app"
cp THIRD_PARTY.txt "$app/"
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -buildvcs=false -ldflags="-s -w" -o "$app/inknote-users" ./server
(cd "$stage" && "$pack" build --nosign -d inknote-users)
version=$(sed -n 's/^version=//p' packaging/inknote-users/manifest)
name="inknote-users-$version-x86_64-local.fpk"
python3 test/package.py "$stage/"*.fpk
cp "$stage/"*.fpk "build/$name"
(cd build && shasum -a 256 "$name" > "$name.sha256")
echo "本地调试包 build/$name"
