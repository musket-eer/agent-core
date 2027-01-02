#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
backend=${1:-../ai-university-landing-page/backend}
docker compose -f docker-compose.yml -f docker-compose.nginx.yml --profile mcp config --format json |
python3 -c '
import json, sys
service = json.load(sys.stdin)["services"]["mostlearned-mcp"]
cert = service["environment"]["PGSSLROOTCERT"]
mount, = [v for v in service["volumes"] if v["target"] == cert]
assert mount["type"] == "bind" and mount["read_only"]
assert mount["source"].endswith("/supabase-ca.crt")
assert not mount.get("bind", {}).get("create_host_path", False)
assert "/healthz" in str(service["healthcheck"]["test"])
'
password=$(openssl rand -hex 24)
export POSTGRES_PASSWORD="$password"
pg=$(docker run --rm -d -p 127.0.0.1::5432 -e POSTGRES_PASSWORD postgres:17-alpine)
trap 'docker stop "$pg" >/dev/null' EXIT
for i in {1..30}; do
  if docker exec "$pg" pg_isready -h 127.0.0.1 -U postgres >/dev/null; then break; fi
  sleep 1
done
cat "$backend/local/agent_school_bootstrap.sql" "$backend"/migrations/20261231*sql "$backend"/migrations/2027010{1,2,3,4,6,7,8,9}_*.sql "$backend"/migrations/20270110_chatgpt_task_ids.sql "$backend"/migrations/20270111_chatgpt_workspace.sql "$backend"/migrations/20270112_chatgpt_sources.sql "$backend"/migrations/20270113_source_verification.sql |
  docker exec -i "$pg" psql -q -U postgres -v ON_ERROR_STOP=1
port=$(docker port "$pg" 5432/tcp | cut -d: -f2)
export MCP_TEST_DSN="postgres://postgres:$password@127.0.0.1:$port/postgres?sslmode=disable"
go test -count=1 -v ./internal/chatgpt ./internal/mcp ./cmd/mostlearned-mcp

# Optional image-level smoke test using an ephemeral self-signed PostgreSQL
# endpoint. No production URL, token or certificate is used.
if [[ -n "${MCP_TEST_IMAGE:-}" ]]; then
  tmp=$(mktemp -d)
  cleanup() {
    if [[ -n "${probe:-}" ]]; then docker rm -f "$probe" >/dev/null; fi
    docker stop "$pg" >/dev/null
    rm -f "$tmp/server.key" "$tmp/server.crt"
    rmdir "$tmp"
  }
  trap cleanup EXIT
  openssl req -x509 -newkey rsa:2048 -nodes -days 1 -subj /CN=localhost \
    -addext 'subjectAltName=IP:127.0.0.1' -keyout "$tmp/server.key" -out "$tmp/server.crt" 2>/dev/null
  docker cp "$tmp/server.key" "$pg:/tmp/server.key"
  docker cp "$tmp/server.crt" "$pg:/tmp/server.crt"
  docker exec "$pg" sh -c 'chown postgres /tmp/server.key && chmod 600 /tmp/server.key'
  docker exec -i "$pg" psql -U postgres -v ON_ERROR_STOP=1 <<SQL
alter role mostlearned_mcp login password '$password';
alter system set ssl_cert_file='/tmp/server.crt';
alter system set ssl_key_file='/tmp/server.key';
alter system set ssl=on;
select pg_reload_conf();
SQL
  export MCP_DATABASE_URL="postgres://mostlearned_mcp:$password@127.0.0.1:5432/postgres?sslmode=verify-full"
  export LEARNER_JWT_JWKS
  LEARNER_JWT_JWKS=$(openssl genrsa 2048 2>/dev/null | openssl rsa -noout -modulus 2>/dev/null | python3 -c '
import base64,json
n=bytes.fromhex(input().split("=")[1])
print(json.dumps({"keys":[dict(kid="test",alg="RS256",kty="RSA",e="AQAB",n=base64.urlsafe_b64encode(n).decode().rstrip("="))]}))')
  probe=$(docker run -d --network "container:$pg" \
    -v "$tmp/server.crt:/certs/supabase-ca.crt:ro" -e PGSSLROOTCERT=/certs/supabase-ca.crt \
    -e MCP_DATABASE_URL -e LEARNER_JWT_JWKS -e LEARNER_JWT_ISSUER=https://issuer.example/auth/v1 \
    -e MCP_OAUTH_RESOURCE=https://api.example/mcp/oauth -e MCP_OAUTH_CLIENT_ID=test \
    -e MCP_SUPABASE_URL=https://issuer.example -e MCP_SUPABASE_ANON_KEY=sb_publishable_test "$MCP_TEST_IMAGE")
  sleep 1
  docker exec "$probe" wget -qO- http://127.0.0.1:8090/healthz || { docker logs "$probe"; exit 1; }
  echo 'Container verified the PostgreSQL certificate and MCP privileges.'
fi
