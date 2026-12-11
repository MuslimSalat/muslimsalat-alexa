#!/bin/bash
# Deploys the MuslimSalat and Global Quran Alexa skills on the GQ server as their own Traefik service on
# alexa.muslimsalat.com, beside the Discord bot (muslimsalat-discord/deploy/deploy.sh), in the same way.
#
#   deploy.sh IMAGE      starts the new container beside the running one, waits until it is healthy, then stops
#                        the old one (no downtime: Traefik sends requests to both for a few seconds)
#   deploy.sh - off      removes the containers (the data volume is kept)
#
# It touches nothing of muslimsalat.com's own routes: the host rule is exactly alexa.muslimsalat.com, which Alexa
# calls at /salat and /quran. Needs on the server: the globalquran network.
# Environment (from GitHub Actions secrets, or by hand from /root/.config/muslimsalat-alexa.env:
#   set -a; . /root/.config/muslimsalat-alexa.env; set +a; bash deploy.sh muslimsalat-alexa:<sha>):
#   MUSLIMSALAT_ALEXA_API_KEY   the skills' MuslimSalat key (ms_alexa_...), sent as X-API-Key
#   GLOBALQURAN_ALEXA_API_KEY   the skills' Global Quran key (gq_alexa_...), sent as X-API-Key
#   SALAT_SKILL_IDS, QURAN_SKILL_IDS   the skill ids from the Alexa developer console (amzn1.ask.skill....);
#                               requests for any other skill are refused
set -euo pipefail

IMAGE=${1:?image}
MODE=${2:-live}
NAME=muslimsalat-alexa
HOST=${ALEXA_HOST:-alexa.muslimsalat.com}
VOLUME=${NAME}-data
APP_LABEL=com.muslimsalat.app=$NAME
running() { docker ps -aq --filter "label=$APP_LABEL"; }

case "$MODE" in
  off) ids=$(running); [ -n "$ids" ] && docker rm -f $ids >/dev/null; echo "$NAME removed (volume $VOLUME kept)"; exit 0 ;;
  live) ;;
  *) echo "unknown mode: $MODE" >&2; exit 1 ;;
esac
for v in MUSLIMSALAT_ALEXA_API_KEY GLOBALQURAN_ALEXA_API_KEY; do
  [ -n "${!v:-}" ] || { echo "$v is not set: refusing to deploy." >&2; exit 1; }
done
# Each service has its own key with its own prefix, so a wrong or inherited key can never be used by mistake.
case "$MUSLIMSALAT_ALEXA_API_KEY" in ms_alexa_*) ;; *) echo "MUSLIMSALAT_ALEXA_API_KEY does not look like the skills' key (ms_alexa_...); refusing." >&2; exit 1 ;; esac
case "$GLOBALQURAN_ALEXA_API_KEY" in gq_alexa_*) ;; *) echo "GLOBALQURAN_ALEXA_API_KEY does not look like the skills' key (gq_alexa_...); refusing." >&2; exit 1 ;; esac
for v in SALAT_SKILL_IDS QURAN_SKILL_IDS; do
  case "${!v:-}" in ""|amzn1.ask.skill.*) ;; *) echo "$v must be amzn1.ask.skill.... ids; refusing." >&2; exit 1 ;; esac
  [ -n "${!v:-}" ] || echo "warning: $v is empty: that skill's endpoint answers no one until it is set" >&2
done

if [ -n "${REGISTRY_TOKEN:-}" ]; then
  echo "$REGISTRY_TOKEN" | docker login "${REGISTRY:-ghcr.io}" -u "${REGISTRY_USER:-github-actions}" --password-stdin
fi
# an image built on the server itself (docker build <repo url>) is used as it is
docker image inspect "$IMAGE" >/dev/null 2>&1 || docker pull "$IMAGE"
# the CI token is short-lived: do not leave it in the server's docker config
[ -n "${REGISTRY_TOKEN:-}" ] && docker logout "${REGISTRY:-ghcr.io}" >/dev/null 2>&1 || true
docker volume create "$VOLUME" >/dev/null
# the image runs as uid 1001; a new volume belongs to root
docker run --rm -v "$VOLUME:/data" alpine:latest chown 1001:1001 /data

env_file=$(mktemp)
trap 'rm -f "$env_file"' EXIT
chmod 600 "$env_file"
{
  echo "MUSLIMSALAT_API_KEY=$MUSLIMSALAT_ALEXA_API_KEY"
  echo "MUSLIMSALAT_API_URL=https://muslimsalat.com"
  echo "GLOBALQURAN_API_KEY=$GLOBALQURAN_ALEXA_API_KEY"
  echo "GLOBALQURAN_API_URL=https://api.globalquran.com"
  echo "BASE_URL=https://$HOST"
  echo "SALAT_SKILL_IDS=${SALAT_SKILL_IDS:-}"
  echo "QURAN_SKILL_IDS=${QURAN_SKILL_IDS:-}"
} > "$env_file"

rule="Host(\`$HOST\`)"
labels=(--label "$APP_LABEL" --label traefik.enable=true --label "traefik.http.services.$NAME.loadbalancer.server.port=8080")
for ep in web websecure; do
  labels+=(--label "traefik.http.routers.$NAME-$ep.rule=$rule" --label "traefik.http.routers.$NAME-$ep.entrypoints=$ep" --label "traefik.http.routers.$NAME-$ep.service=$NAME")
done
labels+=(--label "traefik.http.routers.$NAME-websecure.tls=true")
health=(--health-cmd "curl -fs http://localhost:8080/health" --health-interval 5s --health-timeout 3s --health-retries 3 --health-start-period 10s --stop-timeout 30)
# logs rotate (the privacy page promises short logs)
logs=(--log-opt max-size=10m --log-opt max-file=3)

old=$(running)
new="$NAME-$(date -u +%Y%m%d%H%M%S)"
docker run -d --name "$new" --restart unless-stopped --network globalquran --env-file "$env_file" -v "$VOLUME:/data" \
  "${labels[@]}" "${health[@]}" "${logs[@]}" "$IMAGE" >/dev/null
ok=
for _ in $(seq 1 30); do
  if [ "$(docker inspect -f '{{.State.Health.Status}}' "$new" 2>/dev/null)" = healthy ]; then ok=1; break; fi
  sleep 2
done
if [ -z "$ok" ]; then
  docker logs --tail 50 "$new" || true
  docker rm -f "$new" >/dev/null
  echo "The new container did not become healthy; it was removed and nothing else changed." >&2
  exit 1
fi
if [ -n "$old" ]; then
  sleep 5 # let Traefik pick up the new container
  docker stop $old >/dev/null
  docker rm $old >/dev/null
fi
echo "$NAME is running as $new on https://$HOST"
docker exec "$new" curl -fs http://localhost:8080/health && echo
