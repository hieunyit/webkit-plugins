#!/usr/bin/env bash
# LAB ONLY: a real Webkit + CronHub (the plugin of this tree, Webkit at the go.mod pin) as host processes, for the runner labs.
# PostgreSQL, Redis and Mailpit run in containers. No image build: the server binary runs directly, without the web UI.
#   backend.sh up      stage + build (kept in $BE_WORK), certificates, migrate, serve, two operators, scope; prints the env file
#   backend.sh down    stop the server and remove the three containers ($BE_WORK is kept)
# Env: BE_WORK (required, scratch dir), BE_PORT (28443). A QEMU guest reaches the server at https://10.0.2.2:$BE_PORT (user network), a
# container with --network host at https://127.0.0.1:$BE_PORT; both addresses are in the certificate.
# Afterwards: . $BE_WORK/env.sh; op <command> (lab/realcenter/main.go); pq "<sql>"
set -euo pipefail
HERE=$(cd "$(dirname "$0")" && pwd); PLUGIN=$(cd "$HERE/../.." && pwd); REPO=$(cd "$PLUGIN/../.." && pwd)
: "${BE_WORK:?}"; W=$BE_WORK; PORT=${BE_PORT:-28443}; C=cronhub-realcenter
down() {
  [ ! -s "$W/server.pid" ] || kill "$(cat "$W/server.pid")" 2>/dev/null || true; rm -f "$W/server.pid"
  docker rm -f $C-db $C-redis $C-mail >/dev/null 2>&1 || true
}
case ${1:-} in
down) down; exit 0;;
up) ;;
*) sed -n 2,9p "$0"; exit 2;;
esac
mkdir -p "$W"; down
if [ ! -x "$W/server" ]; then
  . "$REPO/scripts/lib/webkit-ref.sh"; . "$REPO/scripts/lib/stage-webkit.sh"
  webkit_resolve_ref "$PLUGIN"; rm -rf "$W/webkit"
  stage_webkit_host "$PLUGIN" "${WEBKIT_REPO_URL:-https://github.com/hieunyit/webkit.git}" "$WEBKIT_RESOLVED_REF" "$W/webkit"
  (cd "$W/webkit" && GOWORK=off CGO_ENABLED=0 go build -trimpath -o "$W/server" ./cmd/server)
fi
(cd "$PLUGIN" && GOWORK=off go build -o "$W/op" ./lab/realcenter)
. "$REPO/scripts/lib/e2e-certs.sh"; e2e_make_certs "$W/certs"
(cd "$W/certs"   # the server certificate again, with the address a QEMU guest uses
  openssl ecparam -name prime256v1 -genkey -noout -out server-ca.key; openssl req -x509 -new -key server-ca.key -sha256 -days 2 -subj '/CN=lab server CA' -addext 'basicConstraints=critical,CA:TRUE' -addext 'keyUsage=critical,keyCertSign,cRLSign' -out server-ca.crt
  openssl req -new -key server.key -subj /CN=webkit -out s.csr; printf 'subjectAltName=DNS:localhost,IP:127.0.0.1,IP:10.0.2.2\nbasicConstraints=CA:FALSE\nkeyUsage=digitalSignature\nextendedKeyUsage=serverAuth\n' > s.ext
  openssl x509 -req -in s.csr -CA server-ca.crt -CAkey server-ca.key -CAcreateserial -days 2 -sha256 -extfile s.ext -out server.crt; rm -f s.csr s.ext server-ca.srl server-ca.key) 2>/dev/null
docker run -d --name $C-db -p 127.0.0.1:28432:5432 -e POSTGRES_USER=webkit -e POSTGRES_PASSWORD=webkit -e POSTGRES_DB=webkit postgres:16 >/dev/null
docker run -d --name $C-redis -p 127.0.0.1:28379:6379 redis:7.2-alpine redis-server --save "" --appendonly no >/dev/null
docker run -d --name $C-mail -p 127.0.0.1:28025:1025 axllent/mailpit:v1.21 >/dev/null
cat > "$W/server.env" <<EOF
WEBKIT_CONFIG=$W/webkit/deploy/webkit.image.yaml
WEBKIT_APP_NAME=CronHubLab
WEBKIT_APP_DEPLOY_ENV=dev
WEBKIT_APP_BASE_URL=https://localhost:$PORT
WEBKIT_HTTP_ADDR=127.0.0.1:$PORT
WEBKIT_SERVER_OPS_ADDR=127.0.0.1:$((PORT + 1))
WEBKIT_MIGRATE_ON_START=false
WEBKIT_DB_URL=postgres://webkit:webkit@127.0.0.1:28432/webkit?sslmode=disable
WEBKIT_REDIS_URL=redis://127.0.0.1:28379/0
WEBKIT_SMTP_URL=smtp://127.0.0.1:28025?tls=none
WEBKIT_SMTP_FROM=noreply@webkit.local
$(grep -E '^ +WEBKIT_KEYS_' "$PLUGIN/docs/lab/results/mixed-versions/harness/compose.yml" | sed -E 's/^ +([A-Z_]+): /\1=/')
WEBKIT_PLUGINS_APPROVAL_DEV_AUTO_APPROVE=true
WEBKIT_TLS_CERT_FILE=$W/certs/server.crt
WEBKIT_TLS_KEY_FILE=$W/certs/server.key
WEBKIT_MACHINE_CA_FILE=$W/certs/machine-ca.crt
WEBKIT_MACHINE_CA_KEY_FILE=$W/certs/machine-ca.key
WEBKIT_LIMITS_API_PER_MINUTE=100000
EOF
srv() { env $(cat "$W/server.env") "$W/server" "$@"; }
for _ in $(seq 1 60); do docker exec $C-db pg_isready -h 127.0.0.1 -U webkit -d webkit >/dev/null 2>&1 && break; sleep 1; done
srv migrate > "$W/migrate.log" 2>&1
env $(cat "$W/server.env") nohup "$W/server" serve > "$W/server.log" 2>&1 & echo $! > "$W/server.pid"
for _ in $(seq 1 60); do curl -fsS --cacert "$W/certs/server-ca.crt" "https://localhost:$PORT/healthz" >/dev/null 2>&1 && break; sleep 1; done
curl -fsS --cacert "$W/certs/server-ca.crt" "https://localhost:$PORT/healthz" >/dev/null || { tail -20 "$W/server.log" >&2; exit 1; }
cat > "$W/env.sh" <<EOF
export BE_WORK=$W BE_PORT=$PORT MIX_STATE=$W/state.json MIX_CA=$W/certs/server-ca.crt MIX_OPLOG=$W/operator-requests.log
op() { flock "$W/op.lock" "$W/op" -base "https://localhost:$PORT" "\$@"; }
pq() { docker exec $C-db psql -U webkit -d webkit -At -F '|' -c "\$1"; }
EOF
rm -f "$W/state.json"; . "$W/env.sh"
op init "$(srv create-admin lab-admin@example.test "Lab admin" | tail -1)" "$(srv create-admin lab-reviewer@example.test "Lab reviewer" | tail -1)"
echo "backend up: . $W/env.sh"
