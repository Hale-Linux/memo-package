#!/bin/bash
# install-medium.sh PREFIX   what the installation medium needs to sign in to a subscription and to fetch the engine.
set -euo pipefail
prefix=${1:?install-medium.sh PREFIX}
[[ $prefix == /* ]] || prefix=$PWD/$prefix
cd "$(dirname "$0")/.."
umask 022
install -Dm755 build/medium-setup "$prefix/lib/memo/setup"
install -Dm644 -t "$prefix/lib/memo" data/setup.json
scripts/install-proxy.sh "$prefix"
