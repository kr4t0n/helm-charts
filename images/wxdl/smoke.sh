#!/bin/sh
# Smoke test for a locally loaded image: smoke.sh <image> <upstream version>
# Needs docker and curl, and no cookie: a share link then gets upstream's own
# error back, which shows the request went through the gateway to upstream.
set -eu

image=$1
version=$2
name="wxdl-smoke-$$"
ro_name="wxdl-smoke-ro-$$"
volume="wxdl-smoke-$$"
port=18080
ro_port=18081
link='https%3A%2F%2Fweixin.qq.com%2Fsph%2Fsmoke'

cleanup() {
  docker rm -f "$name" "$ro_name" >/dev/null 2>&1 || true
  docker volume rm -f "$volume" >/dev/null 2>&1 || true
}
trap cleanup EXIT

fail() {
  echo "FAIL: $*" >&2
  for c in "$name" "$ro_name"; do
    docker logs "$c" 2>&1 | tail -n 40 >&2 || true
  done
  exit 1
}

wait_healthy() {
  i=0
  until curl -fsS -o /dev/null "http://127.0.0.1:$1/healthz" 2>/dev/null; do
    i=$((i + 1))
    [ "$i" -lt 60 ] || fail "not healthy on port $1 after 60s"
    sleep 1
  done
}

# Prints the body, then the status code on a line of its own.
request() {
  curl -sS -w '\n%{http_code}' "$@"
}

echo "== upstream binary version"
got=$(docker run --rm --entrypoint /app/wx_video_download "$image" version)
[ "$got" = "$version" ] || fail "upstream reports '$got', want '$version'"

echo "== image user"
user=$(docker image inspect -f '{{.Config.User}}' "$image")
[ "$user" = "65532:65532" ] || fail "the image runs as '$user'"

echo "== start on a volume"
docker run -d --name "$name" --cap-drop ALL --security-opt no-new-privileges \
  --tmpfs /tmp -v "$volume:/data" -p "127.0.0.1:$port:8080" "$image" >/dev/null
wait_healthy "$port"

echo "== a share link reaches upstream"
out=$(request "http://127.0.0.1:$port/v1/stream?url=$link")
echo "$out"
[ "$(echo "$out" | tail -n 1)" = 502 ] || fail "share link: want 502 without a cookie"
echo "$out" | grep -q '^resolve: upstream: ' || fail "share link: no answer from upstream"

echo "== other links are refused"
out=$(request "http://127.0.0.1:$port/v1/stream?url=https%3A%2F%2Fexample.com%2Fsph%2Fsmoke")
[ "$(echo "$out" | tail -n 1)" = 400 ] || fail "other link: want 400"

echo "== only the gateway's port answers on the container's address"
ip=$(docker inspect -f '{{range .NetworkSettings.Networks}}{{.IPAddress}}{{end}}' "$name")
curl -fsS -m 5 -o /dev/null "http://$ip:8080/healthz" || fail "the gateway does not answer on $ip:8080"
if curl -sS -m 5 -o /dev/null "http://$ip:2022/api/status" 2>/dev/null; then
  fail "upstream's API answers on $ip:2022"
fi

echo "== nothing written outside /data and /tmp"
changes=$(docker diff "$name")
[ -z "$changes" ] || fail "the container changed: $changes"

echo "== restarts after a SIGKILL on the same volume"
docker kill -s KILL "$name" >/dev/null
docker start "$name" >/dev/null
wait_healthy "$port"

echo "== stops cleanly on SIGTERM"
docker stop -t 20 "$name" >/dev/null
code=$(docker inspect -f '{{.State.ExitCode}}' "$name")
[ "$code" = 0 ] || fail "exit code $code after docker stop"

echo "== runs on a read-only root filesystem"
docker run -d --name "$ro_name" --read-only --cap-drop ALL --security-opt no-new-privileges \
  --tmpfs /tmp --tmpfs /data:uid=65532,gid=65532,mode=0700 \
  -p "127.0.0.1:$ro_port:8080" "$image" >/dev/null
wait_healthy "$ro_port"
out=$(request "http://127.0.0.1:$ro_port/v1/stream?url=$link")
echo "$out" | grep -q '^resolve: upstream: ' || fail "read-only: no answer from upstream"

echo "PASS"
