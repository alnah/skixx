#!/bin/sh
set -eu

bind_host="${SKIXX_CONTAINER_CDP_HOST:-}"
if [ -z "$bind_host" ]; then
  bind_host="$(hostname -i 2>/dev/null | awk '{print $1}')"
fi
if [ -z "$bind_host" ]; then
  bind_host="$(hostname -I 2>/dev/null | awk '{print $1}')"
fi
if [ -z "$bind_host" ]; then
  echo "skixx-moli: container IP is unavailable" >&2
  exit 1
fi

moli "$@" &
moli_pid=$!

socat "TCP-LISTEN:9222,bind=${bind_host},fork,reuseaddr" TCP:127.0.0.1:9222 &
socat_pid=$!

cleanup() {
  kill "$socat_pid" "$moli_pid" 2>/dev/null || true
  wait "$socat_pid" "$moli_pid" 2>/dev/null || true
}
trap cleanup INT TERM EXIT

wait "$moli_pid"
