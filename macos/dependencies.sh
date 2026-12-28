#!/bin/bash
# Sourced by deploy/macos. No changes to system packages.
set -euo pipefail
export MACOSX_DEPLOYMENT_TARGET=14.0
cache="$PWD/.macos-cache"
mkdir -p "$cache"
fetch() {
  local url=$1 digest=$2 path="$cache/${1##*/}"
  if [[ ! -e $path ]]; then
    curl --proto '=https' --proto-redir '=https' --fail --location --retry 3 --silent --show-error "$url" -o "$path.partial"
    verify "$digest" "$path.partial"
    mv "$path.partial" "$path"
  fi
  verify "$digest" "$path"
}
verify() {
  local actual
  actual=$(shasum -a 256 "$2" | cut -d' ' -f1)
  [[ $actual == "$1" ]] || { echo "Checksum mismatch: $2" >&2; exit 1; }
}
toolchain() {
  local version=1.26.12
  fetch "https://go.dev/dl/go$version.darwin-arm64.tar.gz" 8b4ad658d0e26c675a8ea1577dd19720e0abaa71d1b74745fb780e271889674d
  local root="$cache/toolchain-$version"
  if [[ ! -f $root/ready ]]; then
    mkdir -p "$root"
    tar xzf "$cache/go$version.darwin-arm64.tar.gz" -C "$root"
    touch "$root/ready"
  fi
  export PATH="$root/go/bin:$PATH" GOTOOLCHAIN=local GOWORK=off GOENV=off
  export GOMODCACHE="$cache/modules" GOCACHE="$cache/gobuild"
  go mod download
  go mod verify
}

database() {
  fetch https://github.com/unicode-org/icu/releases/download/release-77-1/icu4c-77_1-src.tgz 588e431f77327c39031ffbb8843c0e3bc122c211374485fa87dc5f3faff24061
  fetch https://ftp.postgresql.org/pub/source/v16.16/postgresql-16.16.tar.bz2 9d5cd8633043b75740d5d59749c6b7365e6aeb53c47098b1a5e80bb18f87881a
  local key
  key=$({ cat macos/dependencies.sh; xcrun clang --version; xcrun --show-sdk-version; uname -m; } | shasum -a 256 | cut -c1-16)
  pg="$cache/pg-$key"
  if [[ -f $pg/SHA256 ]]; then
    (cd "$pg"; shasum -a 256 --status -c SHA256)
    return
  fi
  local build
  build=$(mktemp -d /private/tmp/findaso-pg.XXXXXXXX)
  (cd "$build"
   export PATH=/usr/bin:/bin:/usr/sbin:/sbin
   tar xzf "$cache/icu4c-77_1-src.tgz"
   tar xjf "$cache/postgresql-16.16.tar.bz2"
   cd icu/source
   ./configure --prefix="$build/icu-static" --disable-shared --enable-static --with-data-packaging=static --disable-tests --disable-samples
   make -j6
   make install
   cd "$build/postgresql-16.16"
   export ICU_CFLAGS="-I$build/icu-static/include" ICU_LIBS="-L$build/icu-static/lib -licui18n -licuuc -licudata -lc++"
   export LDFLAGS="-Wl,-headerpad_max_install_names"
   ./configure --prefix="$build/pgsql" --bindir="$build/pgsql/MacOS" --libdir="$build/pgsql/Frameworks" --datadir="$build/pgsql/Resources/PostgreSQL" --with-icu --without-readline --disable-rpath
   make -j6
   make install
   cd "$build/pgsql"
   mkdir -p "$pg"/{Frameworks,MacOS,Resources}
   cp MacOS/{initdb,pg_ctl,postgres,pg_dump,pg_restore} "$pg/MacOS/"
   cp -R Resources/. "$pg/Resources/"
   cp -L Frameworks/libpq.5.dylib "$pg/Frameworks/"
   cp Frameworks/{plpgsql,dict_snowball,utf8_and_*}.dylib "$pg/Frameworks/"
   cp "$build/postgresql-16.16/COPYRIGHT" "$pg/PostgreSQL.txt"
   cp "$build/icu/LICENSE" "$pg/ICU.txt"
   cd "$pg"
   install_name_tool -id @loader_path/libpq.5.dylib Frameworks/libpq.5.dylib
   for f in MacOS/*; do
     old=$(otool -L "$f" | awk '/libpq.*dylib / {print $1}')
     if [[ -n $old ]]; then install_name_tool -change "$old" @loader_path/../Frameworks/libpq.5.dylib "$f"; fi
   done
   for f in Frameworks/*.dylib MacOS/*; do codesign --force --sign - "$f"; done
   find . -type f ! -name SHA256 -exec shasum -a 256 {} + >SHA256
  ) >"$cache/database.log" 2>&1
  rm -rf -- "$build"
}
