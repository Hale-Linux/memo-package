#!/bin/bash
# install-proxy.sh PREFIX   the program for subscriptions, where Memo looks for it.
set -euo pipefail
prefix=${1:?install-proxy.sh PREFIX} memo=$1/lib/memo
cd "$(dirname "$0")/.."
for proxy in build/binaries/linux/cliproxy*; do
  install -Dm755 -t "$memo/binaries/linux/${proxy##*/}" "$proxy/cli-proxy-api"
  install -m644 -t "$memo/binaries/linux/${proxy##*/}" "$proxy/SHA256" "$proxy/VERSION"
  install -Dm644 "$proxy/LICENSE" "$prefix/share/licenses/memo/CLIProxyAPI"
done
