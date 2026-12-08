#!/bin/sh
set -eu

usage() {
  cat <<'EOF'
用法: sh install.sh [安装目录]

默认安装到 ~/xcpc-hub。需要已运行的 Docker Engine 和 Docker Compose 插件。
脚本使用 curl 测速并选择镜像源，拉取失败时自动切换。
脚本生成 Compose 配置和初始凭据，数据保存到安装目录的 data/。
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
engine_platform=$(docker info --format '{{.OSType}}/{{.Architecture}}' 2>/dev/null) ||
  fail '无法连接 Docker 服务。请启动 Docker，并确认当前用户有 Docker 权限。'

install_dir=${1:-${HOME:?请指定安装目录}/xcpc-hub}
mkdir -p -- "$install_dir"
cd -- "$install_dir"
install_dir=$PWD

compose_file=compose.yaml
installer_marker='# XCPC Hub install.sh'
image_repo=pananniyanjie/xcpc-hub
image_tag=0.0.1-beta.2
fallback_registries='ghcr.io ghcr.1ms.run'
image_registries="$fallback_registries ghcr.nju.edu.cn ghcr.m.daocloud.io"
release_image="ghcr.io/$image_repo:$image_tag"
# The OCI index and the sample layers are from this GHCR release tag.
image_digest=sha256:094eb4369e06b66881304c656bac7a62f43597f937058b79604f92c05268c532
case "${DOCKER_DEFAULT_PLATFORM:-$engine_platform}" in
  linux/amd64|linux/amd64/*|linux/x86_64)
    sample_layer=sha256:055ac16c50c12a666ac5b1d42adb63fad9fa19a9d8434ad3adcdf084328a6ede ;;
  linux/arm64|linux/arm64/*|linux/aarch64)
    sample_layer=sha256:5bd94f5cf530b76f01195d9662d633626eec64946a28a4e0eb1eaa3f1cdeceb8 ;;
  *) sample_layer= ;;
esac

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
      printf 'services:\n  xcpc-hub:\n    image: %s\n' "$release_image"
      cat <<'YAML'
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

registry_request() {
  LC_ALL=C curl -q -sL --proto '=https' --proto-redir '=https' --max-redirs 3 \
    --connect-timeout 4 --max-time 8 "$@"
}

registry_manifest() {
  registry_request -H 'Accept: application/vnd.oci.image.index.v1+json' --max-filesize 65536 \
    --dump-header - --output /dev/null --write-out '%{http_code} %{time_total}\n' "$@"
}

registry_token() (
  registry=$1
  challenge=$(printf '%s\n' "$2" | awk '
    /^HTTP\// { challenge = "" }
    tolower($1) == "www-authenticate:" && tolower($2) == "bearer" { challenge = $0 }
    END { print challenge }
  ')
  token_url=$(printf '%s\n' "$challenge" | sed -nE 's/.*[[:space:],]realm="([^"]+)".*/\1/p')
  case "$token_url" in
    "https://$registry/"*|https://ghcr.io/token|https://m.daocloud.io/auth/token) ;;
    *) return 1 ;;
  esac

  service=$(printf '%s\n' "$challenge" | sed -nE 's/.*[[:space:],]service="([^"]+)".*/\1/p')
  token_response=$(registry_request --fail --max-filesize 65536 --get \
    --data-urlencode "service=${service:-$registry}" --data-urlencode "scope=repository:$image_repo:pull" \
    "$token_url") || return 1
  printf '%s\n' "$token_response" |
    sed -nE 's/.*"(access_token|token)"[[:space:]]*:[[:space:]]*"([A-Za-z0-9._~+\/=,-]+)".*/\2/p' |
    head -n 1
)

probe_registry() (
  registry=$1
  registry_base="https://$registry/v2/$image_repo"
  manifest_url="$registry_base/manifests/$image_digest"
  set --
  manifest_response=$(registry_manifest "$manifest_url") || return 1
  if [ "$(printf '%s\n' "$manifest_response" | awk 'END { print $1 }')" = 401 ]; then
    token=$(registry_token "$registry" "$manifest_response") || return 1
    [ -n "$token" ] || return 1
    set -- -H "Authorization: Bearer $token"
    manifest_response=$(registry_manifest "$@" "$manifest_url") || return 1
  fi

  manifest_time=$(printf '%s\n' "$manifest_response" | awk -v expected="$image_digest" '
    /^HTTP\// { digest = "" }
    tolower($1) == "docker-content-digest:" { digest = $2; sub(/\r$/, "", digest) }
    END { if ($1 == 200 && digest == expected) print $2 }
  ')
  [ -n "$manifest_time" ] || return 1

  if [ -n "$sample_layer" ] && sample_response=$(registry_request "$@" \
      --fail --range 0-524287 --max-filesize 524288 \
      --output /dev/null --write-out '%{http_code} %{size_download} %{time_total}' \
      "$registry_base/blobs/$sample_layer"); then
    sample_time=$(printf '%s\n' "$sample_response" | awk '$1 == 206 && $2 == 524288 { print $3 }')
    if [ -n "$sample_time" ]; then
      printf '%s 下载 512 KiB 耗时 %s 秒。\n' "$registry" "$sample_time" >&2
      printf '0 %s %s\n' "$sample_time" "$registry"
      return
    fi
  fi

  printf '%s 镜像清单响应耗时 %s 秒。\n' "$registry" "$manifest_time" >&2
  printf '1 %s %s\n' "$manifest_time" "$registry"
)

pull_release_image() {
  ranked_registries=
  if command -v curl >/dev/null 2>&1; then
    printf '%s\n' '正在并行测速 XCPC Hub 镜像源。'
    ranked_registries=$(
      for registry in $image_registries; do
        probe_registry "$registry" || printf '%s 未通过镜像清单检测。\n' "$registry" >&2 &
      done
      wait
    )
  fi

  ordered_registries=$(
    {
      printf '%s\n' "$ranked_registries" | LC_ALL=C sort -k1,1n -k2,2n
      for registry in $fallback_registries; do
        printf '2 0 %s\n' "$registry"
      done
    } | awk 'NF == 3 && !seen[$3]++ { print $3 }'
  )

  for registry in $ordered_registries; do
    source_image="$registry/$image_repo@$image_digest"
    printf '从 %s 拉取 XCPC Hub %s。\n' "$registry" "$image_tag"
    if docker image pull "$source_image"; then
      docker image tag "$source_image" "$release_image"
      return
    fi
    printf '%s 拉取失败。\n' "$registry" >&2
  done
  fail '各镜像源均未能完成拉取，请检查 Docker 到镜像源的网络后重试。'
}

first_start=0
if ! exists data/xcpc_hub.db; then
  first_start=1
fi
configured_image=$(compose config --images xcpc-hub)
if [ "$configured_image" = "$release_image" ]; then
  pull_release_image
  compose up -d --pull never xcpc-hub
else
  compose pull xcpc-hub
  compose up -d xcpc-hub
fi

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
