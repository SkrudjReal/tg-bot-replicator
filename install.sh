#!/usr/bin/env bash
# Linux/WSL: build/start the Go MCP and register a native Codex/AGY client.
set +x
set -Eeuo pipefail
umask 077
project_dir=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd -P)
client=auto
profile=current
env_file="${HOME}/.config/tg-bot-replicator/mcp.env"
service_name=tg-bot-replicator-mcp
reuse=false
login=false
usage() {
    cat <<'HELP'
Usage: ./install.sh [--client codex|agy|auto] [--profile current|isolated]
                    [--env-file FILE] [--reuse] [--login] [--service-name NAME]

Builds tg-mcp and tg-agent. Default: manages a systemd user service, then adds
only tg-replicator to the selected native client profile. --reuse connects to
an already running server without changing services or starting another session.
--login runs the native interactive Telegram user login when needed.
Existing AI authorization and unrelated client settings are preserved.
After success, restart Codex/VS Code or AGY and call the MCP tools directly.
HELP
}
fail() { printf 'Error: %s\n' "$*" >&2; exit 1; }
need_value() { [[ $# -ge 2 && -n $2 ]] || fail "Missing value for $1"; }
while (($#)); do
    case "$1" in
        --client) need_value "$@"; client=$2; shift 2 ;;
        --profile) need_value "$@"; profile=$2; shift 2 ;;
        --env-file) need_value "$@"; env_file=$2; shift 2 ;;
        --service-name) need_value "$@"; service_name=$2; shift 2 ;;
        --reuse) reuse=true; shift ;;
        --login) login=true; shift ;;
        -h|--help) usage; exit 0 ;;
        *) fail "Unknown option: $1" ;;
    esac
done
[[ $(uname -s) == Linux ]] || fail 'This installer supports Linux/WSL.'
[[ $client == auto || $client == codex || $client == agy ]] || fail 'Choose --client codex or agy.'
[[ $profile == current || $profile == isolated ]] || fail 'Choose --profile current or isolated.'
[[ $service_name =~ ^[A-Za-z0-9_.-]+$ ]] || fail 'Invalid service name.'
for tool in go python3 curl flock; do command -v "$tool" >/dev/null || fail "Missing prerequisite: $tool"; done
python3 -c 'import tomllib' 2>/dev/null || fail 'Python 3.11+ is required for safe TOML configuration.'
if [[ $client == auto ]]; then
    if [[ -n ${CODEX_THREAD_ID:-} ]]; then client=codex
    elif command -v codex >/dev/null && ! command -v agy >/dev/null; then client=codex
    elif command -v agy >/dev/null && ! command -v codex >/dev/null; then client=agy
    else fail 'Client is ambiguous. The agent must pass --client codex or --client agy explicitly.'; fi
fi
command -v "$client" >/dev/null || fail "$client CLI is unavailable on PATH."
metadata_args=()
$reuse && metadata_args+=(--connection-only)
metadata=$(python3 "$project_dir/scripts/install_config.py" metadata --env-file "$env_file" "${metadata_args[@]}")
ready_url=$(python3 -c 'import json,sys; print(json.loads(sys.argv[1])["ready"])' "$metadata")
session_file=$(python3 -c 'import json,sys; print(json.loads(sys.argv[1])["session"])' "$metadata")
printf 'Building Go MCP and isolated AI launcher...\n'
mkdir -p "$project_dir/bin"
build_dir=$(mktemp -d "$project_dir/bin/.install-XXXXXX")
trap 'rm -rf -- "$build_dir"' EXIT
(
    cd "$project_dir"
    # Share the lock with manual builds across both checkouts on constrained WSL.
    exec 9>/tmp/tg-bot-replicator-go.lock
    flock 9
    env GOMAXPROCS=2 GOMEMLIMIT=2GiB go build -p=1 -o "$build_dir/tg-mcp" ./cmd/mcp
    env GOMAXPROCS=2 GOMEMLIMIT=2GiB go build -p=1 -o "$build_dir/tg-agent" ./cmd/agent
)
mv -- "$build_dir/tg-mcp" "$project_dir/bin/tg-mcp"
mv -- "$build_dir/tg-agent" "$project_dir/bin/tg-agent"
if $reuse; then
    $login && fail '--reuse and --login cannot be combined.'
    curl --noproxy '*' --fail --silent --max-time 5 "$ready_url" >/dev/null || fail 'Existing MCP is not ready; no client configuration was changed.'
else
    command -v systemctl >/dev/null || fail 'systemd user services are required; alternatively start MCP manually and use --reuse.'
    systemctl --user show-environment >/dev/null 2>&1 || fail 'No systemd user manager. Start MCP manually and use --reuse.'
    if $login; then
        [[ -t 0 ]] || fail 'Telegram login needs an interactive terminal; run the installer with --login yourself.'
        python3 "$project_dir/scripts/install_config.py" login --env-file "$env_file" --project "$project_dir"
    fi
    [[ -f $session_file ]] || fail 'Telegram user session is missing. Configure the private env file and rerun with --login in a terminal.'
    if curl --noproxy '*' --fail --silent --max-time 2 "$ready_url" >/dev/null; then
        fail 'A server already uses this address. Use --reuse instead of replacing it.'
    fi
    unit_file="${HOME}/.config/systemd/user/${service_name}.service"
    python3 "$project_dir/scripts/install_config.py" unit --env-file "$env_file" --project "$project_dir" --unit-file "$unit_file"
    systemctl --user daemon-reload
    systemctl --user enable --now "${service_name}.service"
    ready=false
    for ((attempt=0; attempt<30; attempt++)); do
        if curl --noproxy '*' --fail --silent --max-time 1 "$ready_url" >/dev/null; then ready=true; break; fi
        sleep 1
    done
    $ready || fail "MCP did not become ready. Inspect systemctl --user status ${service_name}.service; client configuration was not changed."
fi
if [[ $profile == isolated ]]; then
    "$project_dir/bin/tg-agent" --workspace "$project_dir" --mcp-env "$env_file" --prepare "$client"
    printf 'Isolated profile prepared. Start/restart this client through bin/tg-agent.\n'
else
    python3 "$project_dir/scripts/install_config.py" register --env-file "$env_file" --client "$client"
fi
printf 'Installation complete. Restart %s (or its VS Code client) to load MCP tools.\n' "$client"
printf 'After restart, invoke native tg-replicator get_me and resolve_username; do not use a scripted MCP client.\n'
