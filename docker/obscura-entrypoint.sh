#!/bin/sh
set -eu

token="${OBSCURA_CDP_TOKEN:-}"
if [ -z "$token" ] || [ "${#token}" -lt 32 ]; then
  echo "skixx-obscura: OBSCURA_CDP_TOKEN must be at least 32 bytes" >&2
  exit 1
fi

exec obscura "$@"
