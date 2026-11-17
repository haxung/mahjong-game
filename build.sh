#!/usr/bin/env bash
set -euo pipefail

cd -- "$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)"
command -v setsid >/dev/null || { echo '需要安装 setsid（Linux util-linux）。' >&2; exit 1; }
make build

if [[ ! -d web/node_modules ]]; then
    make web-deps
fi

if [ "$#" -eq 0 ]; then
    set -- -config "${CONFIG-config.example.toml}"
fi

backend_pid=
frontend_pid=
cleanup() {
    trap '' INT TERM
    for pid in "$backend_pid" "$frontend_pid"; do
        if [[ -n "$pid" ]]; then
            kill -TERM -- "-$pid" 2>/dev/null || true
        fi
    done
    wait || true
}
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

# 独立进程组让退出清理覆盖 make/npm 启动的子进程。
setsid ./bin/mahjong-server "$@" &
backend_pid=$!
setsid make web-dev WEB_HOST="${WEB_HOST:-0.0.0.0}" &
frontend_pid=$!

wait -n "$backend_pid" "$frontend_pid"
