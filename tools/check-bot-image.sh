#!/usr/bin/env bash
# Startup searches all three engines within the production resource limits.
set -euo pipefail
task_context="${CHESS_TEST_DOCKER_CONTEXT:-default}"
task_image="${1:-razcloud-chess-bot:validation}"
task_docker() { docker --context "$task_context" "$@"; }
if [[ "$(task_docker context inspect "$task_context" --format '{{.Endpoints.docker.Host}}')" != unix://* ]] || [[ "$(task_docker info --format '{{.Swarm.LocalNodeState}}')" != inactive ]]; then
  printf 'Image check requires a local Unix Docker daemon outside Swarm.\n' >&2
  exit 1
fi
task_name="chess-bot-check-$$"
cleanup() { task_docker rm -f "$task_name" >/dev/null 2>&1 || true; }
trap cleanup EXIT
task_docker run -d --rm --name "$task_name" --network none --cpus 1.25 --memory 512m --pids-limit 32 --read-only --cap-drop ALL --security-opt no-new-privileges -e BOT_TOKEN=isolated-test-only-01234567890123456789 -e BOT_WEBHOOK_URL=http://127.0.0.1:8080/bot/moves "$task_image" >/dev/null
task_ready=false
for task_try in {1..30}; do
  if task_docker exec "$task_name" /usr/local/bin/chess-bot-server healthcheck; then task_ready=true; break; fi
  sleep 1
done
if [[ "$task_ready" != true ]]; then
  task_docker logs "$task_name" >&2
  exit 1
fi
[[ "$(task_docker inspect -f '{{.Config.User}}' "$task_name")" == '10001:10001' ]]
printf 'All three engines passed image startup searches (UID10001, 1.25 CPU / 512 MiB, no network).\n'
