#!/usr/bin/env bash
# Crestload 直接部署（systemd）安装脚本。
#
# 用法（在服务器上以 root 执行，二进制先上传到任意路径）：
#   sudo bash deploy/install-linux.sh /tmp/crestload-linux-amd64
#
# 完成：创建 crestload 系统用户、/var/lib/crestload 数据目录、安装二进制、
# systemd 单元与内核参数，启动服务并做一次健康检查。重复执行是幂等的。
set -euo pipefail

BIN="${1:-./dist/crestload-linux-amd64}"
SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
UNIT_SRC="${SCRIPT_DIR}/crestload.service"
SYSCTL_SRC="${SCRIPT_DIR}/sysctl-99-crestload.conf"
DATA_DIR=/var/lib/crestload
BIN_DST=/usr/local/bin/crestload
UNIT_DST=/etc/systemd/system/crestload.service

if [[ "$(id -u)" -ne 0 ]]; then
  echo "请用 root 执行：sudo bash $0 $BIN" >&2
  exit 1
fi
if [[ ! -f "$BIN" ]]; then
  echo "找不到二进制：$BIN" >&2
  echo "先在开发机交叉编译：make cross（GOOS=linux GOARCH=amd64 go build ...）" >&2
  exit 1
fi
if [[ ! -f "$UNIT_SRC" ]]; then
  echo "缺少 systemd 单元：$UNIT_SRC" >&2
  exit 1
fi

install -d -m 0755 "$DATA_DIR" "$DATA_DIR/data"
if ! id -u crestload >/dev/null 2>&1; then
  useradd --system --home "$DATA_DIR" --shell /usr/sbin/nologin crestload
fi
chown -R crestload:crestload "$DATA_DIR"

install -m 0755 "$BIN" "$BIN_DST"
install -m 0644 "$UNIT_SRC" "$UNIT_DST"
if [[ -f "$SYSCTL_SRC" ]]; then
  install -m 0644 "$SYSCTL_SRC" /etc/sysctl.d/99-crestload.conf
  sysctl --system >/dev/null
fi

systemctl daemon-reload
systemctl enable --now crestload

for _ in $(seq 1 20); do
  if curl -fsS http://127.0.0.1:8089/api/v1/healthz >/dev/null 2>&1; then
    echo "Crestload 已启动：http://127.0.0.1:8089"
    echo "数据目录：$DATA_DIR/data"
    echo "查看日志：journalctl -u crestload -f"
    exit 0
  fi
  sleep 0.5
done

echo "服务已安装但健康检查未通过，请查看：journalctl -u crestload -n 50" >&2
exit 1
