#!/bin/sh
# crestload 容器入口：保证数据目录可写，然后把权限降到 crestload(10001) 运行。
#
# - 参数透传给 crestload 子命令（镜像 CMD 是 "serve ..."，等价于 crestload serve ...）。
# - 只有以 root 启动时才修正属主并降权；以非 root 启动时原样透传。
# - 数据目录来自 CRESTLOAD_DATA_DIR（与 serve --data-dir 保持一致，默认 /data）。
# - 需要 shell 时覆盖入口：docker run --rm -it --entrypoint sh crestload:dev
set -eu

data_dir="${CRESTLOAD_DATA_DIR:-/data}"

if [ "$(id -u)" = "0" ]; then
  mkdir -p "$data_dir"
  # bind mount 首次创建时属于 root；仅当 crestload 用户不可写时才递归修正，
  # 避免大目录每次启动都全量 chown。
  if ! su-exec crestload:crestload test -w "$data_dir" 2>/dev/null; then
    chown -R crestload:crestload "$data_dir" 2>/dev/null || true
  fi
  exec su-exec crestload:crestload crestload "$@"
fi

exec crestload "$@"
