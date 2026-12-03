#!/usr/bin/env bash
#
# 崩溃恢复测试（Linux / macOS）
#
# write 每落盘一条就打印 "OK i"；随机时刻 kill -9，
# 重启后校验所有"被确认过"的 key 是否还在。
#
# 用法：
#   ./crash_test.sh                # 10 轮，每轮最多 20000 条
#   ./crash_test.sh 30             # 30 轮
#   ./crash_test.sh 30 50000       # 30 轮，每轮 50000 条

set -uo pipefail

ITERATIONS=${1:-10}
RECORDS=${2:-20000}

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
cd "$ROOT" || exit 1

echo "== build =="
if ! go build -o kv ./cmd/kv; then
    echo "build failed" >&2
    exit 1
fi

pass=0

for ((i = 1; i <= ITERATIONS; i++)); do
    work=$(mktemp -d)
    data="$work/data"
    out="$work/stdout.txt"

    ./kv write -dir "$data" -n "$RECORDS" >"$out" 2>"$work/stderr.txt" &
    pid=$!

    # 随机等待 0.2 ~ 0.7 秒
    sleep "0.$((RANDOM % 6 + 2))"

    if kill -0 "$pid" 2>/dev/null; then
        kill -9 "$pid" 2>/dev/null
    fi
    wait "$pid" 2>/dev/null

    # 最后一条被确认的写（SIGKILL 前已经打印 OK 的最大编号）
    last_ok=$(awk '/^OK [0-9]+$/ { n = $2 } END { print n + 0 }' "$out")

    if [ "$last_ok" -eq 0 ]; then
        echo "iteration $i: no acked write before kill, skipped"
        rm -rf "$work"
        continue
    fi

    if ! ./kv verify -dir "$data" -upto "$last_ok" >/dev/null; then
        echo "iteration $i: FAILED (acked=$last_ok, workdir=$work)" >&2
        echo "  inspect with: ./kv info -dir $data" >&2
        exit 1
    fi

    pass=$((pass + 1))
    printf 'iteration %d: ok  (acked %d writes survived)\n' "$i" "$last_ok"
    rm -rf "$work"
done

echo "== $pass/$ITERATIONS iterations passed =="

if [ "$pass" -ne "$ITERATIONS" ]; then
    exit 1
fi
