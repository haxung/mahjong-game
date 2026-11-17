#!/bin/bash
set -euo pipefail

backend_pid=
gateway_pid=
cleanup() {
    trap '' INT TERM
    if [[ -n "$gateway_pid" ]]; then
        kill -QUIT -- "-$gateway_pid" 2>/dev/null || true
    fi
    if [[ -n "$backend_pid" ]]; then
        kill -TERM -- "-$backend_pid" 2>/dev/null || true
    fi
    wait || true
}
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

nginx -t -c /app/nginx.conf
# 分组终止保证容器退出时同时回收 nginx worker 和后端进程。
setsid mahjong-server "$@" &
backend_pid=$!
setsid nginx -c /app/nginx.conf -g 'daemon off;' &
gateway_pid=$!
wait -n "$backend_pid" "$gateway_pid"
