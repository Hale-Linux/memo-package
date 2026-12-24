#!/bin/bash
# install.sh PREFIX   copies what build.sh made and the files of this package below PREFIX.
set -euo pipefail
prefix=${1:?install.sh PREFIX} memo=$1/lib/memo
[[ $prefix == /* ]] || { prefix=$PWD/$prefix memo=$PWD/$memo; }
cd "$(dirname "$0")/.."
umask 022

install -Dm755 -t "$memo" build/memo-backend build/window/memo_flutter
install -Dm644 -t "$memo" build/window/icon.png data/setup.json
install -Dm644 -t "$memo/config" config/config.yaml
cp -r --no-preserve=mode,ownership build/window/lib build/window/data "$memo/"
ln -sfn memo-backend "$memo/setup"
# Its presence tells Memo that updates come with the system.
install -m644 /dev/null "$memo/updated-by-system"

mkdir -p "$prefix/bin"
ln -sfn ../lib/memo/memo-backend "$prefix/bin/memo"
install -Dm644 -t "$prefix/lib/systemd/user" systemd/memo.service systemd/memo.timer systemd/memo.slice
install -Dm644 -t "$prefix/share/applications" share/applications/com.memo.memo_flutter.desktop
install -Dm644 -t "$prefix/share/icons/hicolor/scalable/apps" share/icons/hicolor/scalable/apps/memo.svg
install -Dm644 -t "$prefix/share/licenses/memo" build/LICENSE
