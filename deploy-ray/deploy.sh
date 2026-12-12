#!/usr/bin/env bash
set -Eeuo pipefail

DEPLOY_DIR=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)
REPO_DIR=$(cd -- "$DEPLOY_DIR/.." && pwd)
ENV_FILE="$DEPLOY_DIR/.env"
WAIT_TIMEOUT=${RAY_WAIT_TIMEOUT:-600}

die() { printf 'ERROR: %s\n' "$*" >&2; exit 1; }
need() { command -v "$1" >/dev/null 2>&1 || die "Required command not found: $1"; }

usage() {
  cat <<'USAGE'
Usage: bash deploy.sh COMMAND [TARGET]
  init                      Create .env with random secrets (never overwrite)
  build [master|slave|all]   Build the current checkout; no init needed; default: all
  infra-up                  Start/wait for shared PostgreSQL + Redis
  up [master|slave|all]      Start/update an app; all also starts infrastructure
  stop master|slave|all     Stop apps only; retain infrastructure and volumes
  restart master|slave      Restart only the existing selected app
  logs master|slave|infra   Follow selected logs
  status                    Show containers in the three deployment projects
  check                     Validate all Compose definitions without printing secrets
  backup                    Save a PostgreSQL custom-format dump in backups/

Individual up/restart commands require healthy infrastructure and never modify it.
stop/restart/logs/status use existing container labels; no .env or Compose is required.
build uses optional .env image/build settings; runtime secrets are not required.
RAY_WAIT_TIMEOUT=1200 bash deploy.sh up master  # extend startup wait if necessary
USAGE
}

init_env() {
  if [[ -e "$ENV_FILE" ]]; then
    printf '.env already exists; kept unchanged.\n'
    return
  fi
  need openssl
  umask 077
  local temp postgres_password redis_password jwt_secret totp_key admin_password
  postgres_password=$(openssl rand -hex 32)
  redis_password=$(openssl rand -hex 32)
  jwt_secret=$(openssl rand -hex 32)
  totp_key=$(openssl rand -hex 32)
  admin_password=$(openssl rand -hex 24)
  temp=$(mktemp "$DEPLOY_DIR/.env.tmp.XXXXXX")
  # The hard link below refuses to overwrite a concurrently created .env.
  trap 'rm -f -- "$temp"' EXIT
  sed \
    -e "s/__GENERATE_POSTGRES__/$postgres_password/g" \
    -e "s/__GENERATE_REDIS__/$redis_password/g" \
    -e "s/__GENERATE_JWT__/$jwt_secret/g" \
    -e "s/__GENERATE_TOTP__/$totp_key/g" \
    -e "s/__GENERATE_ADMIN__/$admin_password/g" \
    "$DEPLOY_DIR/.env.example" > "$temp"
  ln -- "$temp" "$ENV_FILE" || die '.env was created by another process; not overwritten'
  rm -f -- "$temp"
  trap - EXIT
  printf 'Created %s (mode 600). Edit ADMIN_EMAIL; ADMIN_PASSWORD is stored there.\n' "$ENV_FILE"
}

infra() {
  docker compose --project-name sub2api-ray-infra --env-file "$ENV_FILE" \
    -f "$DEPLOY_DIR/compose.infra.yml" "$@"
}

app() {
  local role=$1
  shift
  docker compose --project-name "sub2api-ray-$role" --env-file "$ENV_FILE" \
    -f "$DEPLOY_DIR/compose.app.yml" "$@"
}

build_app() {
  local role=$1 env_file=$ENV_FILE
  shift
  # Explicit empty input prevents Compose loading an unrelated working-dir .env.
  [[ -f "$env_file" ]] || env_file=/dev/null
  docker compose --project-name "sub2api-ray-$role" --env-file "$env_file" \
    -f "$DEPLOY_DIR/compose.build.yml" "$@"
}

valid_role() { [[ "$1" == master || "$1" == slave ]] || die "Target must be master or slave: $1"; }
valid_apps() { [[ "$1" == all ]] || valid_role "$1"; }

# Existing-container operations must remain available even when deployment
# secrets are absent or Compose cannot interpolate the installation config.
existing_container_ids() {
  docker ps --all --quiet \
    --filter "label=com.docker.compose.project=$1" \
    --filter "label=com.docker.compose.service=$2" \
    --filter label=com.docker.compose.oneoff=False
}

existing_app_action() {
  local action=$1 role=$2 ids
  local -a containers=()
  ids=$(existing_container_ids "sub2api-ray-$role" "$role")
  if [[ -z $ids ]]; then
    [[ $action == stop ]] || die "No existing $role container to $action"
    printf 'No existing %s containers to stop.\n' "$role"
    return
  fi
  mapfile -t containers <<< "$ids"
  docker "$action" --timeout 60 "${containers[@]}"
}

existing_logs() (
  local target=$1 service ids id pid
  local -a containers=() pids=()
  if [[ $target == infra ]]; then
    for service in ray-postgres ray-redis; do
      ids=$(existing_container_ids sub2api-ray-infra "$service")
      [[ -n $ids ]] || die "No existing $service container for logs"
      while IFS= read -r id; do containers+=("$id"); done <<< "$ids"
    done
  else
    ids=$(existing_container_ids "sub2api-ray-$target" "$target")
    [[ -n $ids ]] || die "No existing $target container for logs"
    mapfile -t containers <<< "$ids"
  fi
  # Follow each container without creating Compose resources. Stop local log
  # followers on exit/signals; the container processes themselves are untouched.
  trap 'for pid in "${pids[@]}"; do kill "$pid" 2>/dev/null || true; done' EXIT
  trap 'exit 130' INT
  trap 'exit 143' TERM
  for id in "${containers[@]}"; do
    docker logs --follow --tail 100 "$id" &
    pids+=("$!")
  done
  for pid in "${pids[@]}"; do wait "$pid"; done
)

require_infra() {
  local service id state
  for service in ray-postgres ray-redis; do
    id=$(existing_container_ids sub2api-ray-infra "$service")
    [[ -n "$id" ]] || die "$service is not running. Run: bash deploy.sh infra-up"
    [[ $id != *$'\n'* ]] || die "Multiple $service containers found; refusing an ambiguous health check"
    state=$(docker inspect --format '{{.State.Running}} {{if .State.Health}}{{.State.Health.Status}}{{end}}' "$id")
    [[ "$state" == 'true healthy' ]] || die "$service is not healthy ($state). Check: bash deploy.sh logs infra"
  done
}

image_for() { app "$1" config --images "$1"; }

# Bind mount target for /app/data/logs; Compose would otherwise create it as
# root, and the image entrypoint only fixes /app/data ownership after that.
ensure_log_dir() {
  mkdir -p -- "$DEPLOY_DIR/data/$1/logs"
}

up_app() {
  local role=$1 image
  valid_role "$role"
  require_infra
  image=$(image_for "$role")
  docker image inspect "$image" >/dev/null 2>&1 || die "Missing image $image. Run: bash deploy.sh build $role"
  ensure_log_dir "$role"
  app "$role" up -d --no-deps --no-build --pull never --wait --wait-timeout "$WAIT_TIMEOUT" "$role"
}

build_apps() {
  local target=$1 master_image slave_image
  valid_apps "$target"
  [[ -f "$REPO_DIR/Dockerfile" ]] || die 'Keep deploy-ray inside the complete source checkout'
  # Older init templates pinned the stock Go builder in .env. Let Compose's
  # :- fallback win for those defaults, without editing .env or overriding the shell.
  if [[ ! -v GOLANG_IMAGE && -f "$ENV_FILE" ]] &&
      grep -Eq '^GOLANG_IMAGE=golang:1\.27\.[34]-alpine[[:space:]]*$' "$ENV_FILE"; then
    export GOLANG_IMAGE=''
  fi
  export RAY_GIT_COMMIT RAY_BUILD_DATE
  RAY_GIT_COMMIT=$(git -C "$REPO_DIR" rev-parse --short HEAD 2>/dev/null || printf 'ray-local')
  RAY_BUILD_DATE=$(date -u +%Y-%m-%dT%H:%M:%SZ)
  if [[ "$target" == all ]]; then
    build_app master build master
    master_image=$(build_app master config --images master)
    slave_image=$(build_app slave config --images slave)
    if [[ "$master_image" != "$slave_image" ]]; then
      docker image tag "$master_image" "$slave_image"
    fi
  else
    build_app "$target" build "$target"
  fi
}

backup_db() {
  require_infra
  umask 077
  mkdir -p -- "$DEPLOY_DIR/backups"
  local temp destination
  temp=$(mktemp "$DEPLOY_DIR/backups/.partial.XXXXXX")
  destination="$DEPLOY_DIR/backups/sub2api-$(date -u +%Y%m%dT%H%M%SZ)-${temp##*.}.dump"
  if infra exec -T ray-postgres sh -c 'exec pg_dump -U "$POSTGRES_USER" -d "$POSTGRES_DB" -Fc' > "$temp"; then
    [[ -s "$temp" ]] || { rm -f -- "$temp"; die 'Empty database backup'; }
    mv -- "$temp" "$destination"
    printf 'Database backup: %s\n' "$destination"
  else
    rm -f -- "$temp"
    die 'Database backup failed'
  fi
}

command=${1:-help}
target=${2:-}
[[ $# -le 2 ]] || die 'Too many arguments'
case "$command" in
  help|-h|--help) usage; exit 0 ;;
  init) [[ -z "$target" ]] || die 'init takes no target'; init_env; exit 0 ;;
  build|up) valid_apps "${target:-all}" ;;
  stop) valid_apps "${target:-invalid}" ;;
  restart) valid_role "${target:-invalid}" ;;
  logs) [[ "$target" == infra ]] || valid_role "${target:-invalid}" ;;
  infra-up|status|check|backup) [[ -z "$target" ]] || die "$command takes no target" ;;
  *) usage >&2; die "Unknown command: $command" ;;
esac

need docker
case "$command" in
  stop)
    if [[ $target == all ]]; then existing_app_action stop master; existing_app_action stop slave
    else existing_app_action stop "$target"; fi
    exit 0 ;;
  restart) require_infra; existing_app_action restart "$target"; exit 0 ;;
  logs) existing_logs "$target"; exit 0 ;;
  status)
    for project in sub2api-ray-infra sub2api-ray-master sub2api-ray-slave; do
      printf '%s\n' "$project"
      docker ps --all --filter "label=com.docker.compose.project=$project" \
        --filter label=com.docker.compose.oneoff=False
    done
    exit 0 ;;
esac

docker compose version >/dev/null 2>&1 || die 'Docker Compose v2.20+ is required'
# Build never loads the runtime Compose model or validates installation secrets.
# Leave .env interpolation to Compose. Never source it as shell code.
if [[ $command == build ]]; then
  build_apps "${target:-all}"
  exit 0
fi

[[ -f "$ENV_FILE" ]] || die 'Missing .env. Run: bash deploy.sh init'
if grep -q '__GENERATE_' "$ENV_FILE"; then die '.env still contains placeholders; generate real secret values first'; fi
[[ "$WAIT_TIMEOUT" =~ ^[1-9][0-9]*$ ]] || die 'RAY_WAIT_TIMEOUT must be a positive integer'
case "$command" in
  check)
    infra config --quiet
    app master config --quiet master
    app slave config --quiet slave
    printf 'Compose configuration is valid.\n'
    ;;
  infra-up) infra up -d --wait --wait-timeout "$WAIT_TIMEOUT" ;;
  up)
    if [[ "${target:-all}" == all ]]; then
      infra up -d --wait --wait-timeout "$WAIT_TIMEOUT"
      up_app master
      up_app slave
    else up_app "$target"; fi
    ;;
  backup) backup_db ;;
esac
