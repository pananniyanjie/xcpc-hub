#!/bin/sh
set -eu

usage() {
  cat <<'EOF'
用法: sh install.sh [安装目录]

默认安装到 ~/xcpc-hub。需要已运行的 Docker Engine 和 Docker Compose 插件。
脚本拉取已发布的镜像，生成 Compose 配置和初始凭据，数据保存到安装目录的 data/。
重复执行会使用原配置和数据。由其他方式部署的实例请沿用原 Compose 配置升级。
EOF
}

fail() {
  printf '%s\n' "$*" >&2
  exit 1
}

case "${1:-}" in
  -h|--help) usage; exit 0 ;;
  -*) usage >&2; exit 2 ;;
esac
[ "$#" -le 1 ] || fail '只接受一个安装目录参数。使用 --help 查看用法。'

command -v docker >/dev/null 2>&1 || fail '未找到 Docker。请先安装 Docker Engine 和 Compose 插件。'
docker compose version >/dev/null 2>&1 || fail '未找到 Docker Compose 插件。请先安装后重试。'
docker info >/dev/null 2>&1 || fail '无法连接 Docker 服务。请启动 Docker，并确认当前用户有 Docker 权限。'

install_dir=${1:-${HOME:?请指定安装目录}/xcpc-hub}
mkdir -p -- "$install_dir"
cd -- "$install_dir"
install_dir=$PWD

compose_file=compose.yaml
installer_marker='# XCPC Hub install.sh'

exists() {
  [ -e "$1" ] || [ -L "$1" ]
}

random_hex() {
  hex=$(od -An -v -N "$1" -tx1 /dev/urandom | tr -d '[:space:]')
  [ "${#hex}" -eq "$(($1 * 2))" ] || fail '无法从系统随机源生成凭据。'
  printf '%s' "$hex"
}

if exists "$compose_file"; then
  [ -f "$compose_file" ] && grep -Fqx "$installer_marker" "$compose_file" ||
    fail "该目录已有 Compose 配置。请沿用原配置管理现有部署，或为新安装指定另一个目录。"
else
  for other in compose.yml docker-compose.yaml docker-compose.yml deploy/docker-compose.yml; do
    if exists "$other"; then
      fail "发现已有配置 $other。请沿用原配置管理现有部署，或为新安装指定另一个目录。"
    fi
  done

  if [ -d data ] && [ -n "$(ls -A data)" ]; then
    fail 'data/ 中已有文件。请使用这份数据原有的 Compose 配置和凭据。'
  fi

  mkdir -p data
  if ! exists .env; then
    admin_pass=$(random_hex 16)
    token_secret=$(random_hex 32)
    scan_secret=$(random_hex 32)
    super_pass=$(random_hex 16)
    (
      umask 077
      set -C
      printf '%s\n' \
        "XCPC_ADMIN_PASS=$admin_pass" \
        "XCPC_TOKEN_SECRET=$token_secret" \
        "XCPC_SCAN_SECRET=$scan_secret" \
        "XCPC_SUPER_PASS=$super_pass" > .env
    )
  fi

  project_suffix=$(random_hex 6)
  (
    set -C
    {
      printf '%s\n' "$installer_marker" "name: xcpc-hub-$project_suffix"
      cat <<'YAML'
services:
  xcpc-hub:
    image: ghcr.io/pananniyanjie/xcpc-hub:0.0.1-beta.2
    restart: unless-stopped
    environment:
      XCPC_ADMIN_PASS: "${XCPC_ADMIN_PASS:?请在 .env 设置 XCPC_ADMIN_PASS}"
      XCPC_TOKEN_SECRET: "${XCPC_TOKEN_SECRET:?请在 .env 设置 XCPC_TOKEN_SECRET}"
      XCPC_SCAN_SECRET: "${XCPC_SCAN_SECRET:?请在 .env 设置 XCPC_SCAN_SECRET}"
      XCPC_SUPER_PASS: "${XCPC_SUPER_PASS:?请在 .env 设置 XCPC_SUPER_PASS}"
      XCPC_DATA_DIR: /data
      XCPC_DB_DSN: /data/xcpc_hub.db
    ports:
      - "8080:8080"
      - "1123:1123/udp"
    volumes:
      - ./data:/data
YAML
    } > "$compose_file"
  )
fi

[ -f .env ] || fail '安装目录缺少 .env。请恢复原凭据文件后重试。'

compose() (
  unset COMPOSE_PROJECT_NAME XCPC_ADMIN_PASS XCPC_TOKEN_SECRET XCPC_SCAN_SECRET XCPC_SUPER_PASS
  docker compose --env-file .env -f "$compose_file" "$@"
)

first_start=0
if ! exists data/xcpc_hub.db; then
  first_start=1
fi
compose pull xcpc-hub
compose up -d xcpc-hub

attempt=1
until compose exec -T xcpc-hub wget -q -T 2 -O /dev/null http://127.0.0.1:8080/api/v1/time >/dev/null 2>&1; do
  if [ "$attempt" -ge 30 ]; then
    fail "服务尚未就绪。请在 $install_dir 中运行 docker compose ps 和 docker compose logs xcpc-hub 查看状态。"
  fi
  attempt=$((attempt + 1))
  sleep 1
done

printf '\n%s\n' 'XCPC Hub 已启动。' \
  "数据目录 $install_dir/data" \
  '登录入口 http://服务器IP:8080/login'
if [ "$first_start" -eq 1 ]; then
  printf '%s\n' "初始管理员 admin，密码保存在 $install_dir/.env 的 XCPC_ADMIN_PASS。"
else
  printf '%s\n' '登录请使用已有管理员凭据。'
fi
