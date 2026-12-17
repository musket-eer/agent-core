# Deploy the MostLearned MCP service

MostLearned MCP runs on the existing Docker `web` network with Agent Core and Nginx. Clients connect to `/mcp` on the existing HTTPS API host. The MCP container uses port `8090` inside Docker and needs no host port or volume. It reads the learner’s records through Supabase using the learner’s access token.

## Configure and start

Use the existing Agent Core configuration and set these values for the MCP service before starting it.

| Environment variable | Value |
| --- | --- |
| `LEARNER_JWT_ISSUER` | The same exact Supabase HTTPS token issuer configured in Agent Core |
| `LEARNER_JWT_JWKS` | The same public signing keys configured in Agent Core, as one-line JSON |
| `MCP_SUPABASE_URL` | The HTTPS project URL for the Supabase instance that stores the learning records |
| `MCP_SUPABASE_ANON_KEY` | The project’s public publishable or anon API key |
| `MCP_ALLOWED_ORIGINS` | Optional comma-separated origins for approved browser-based clients |

Compose connects the MCP service to Agent Core at `http://agent-core:8080`. Use the existing `web` network or create it for a fresh installation with `docker network create web`.

Add this line to the HTTPS API `server` block in the deployment’s existing `nginx/nginx.conf`. Keep the API’s other routes and certificate configuration in that file.

```nginx
include /etc/nginx/mostlearned-mcp.location.conf;
```

Start the two application services and validate the mounted Nginx configuration before applying it.

```sh
docker compose --profile mcp up -d --build agent-core mostlearned-mcp
docker compose -f docker-compose.nginx.yml run --rm --no-deps nginx nginx -t
docker compose -f docker-compose.nginx.yml up -d nginx
docker compose -f docker-compose.nginx.yml exec -T nginx nginx -s reload
```

The `mcp` profile keeps existing Compose invocations that start only Agent Core working with their current configuration.

## Verify a client connection

Check the internal health endpoint first.

```sh
docker compose --profile mcp exec -T mostlearned-mcp wget -qO- http://127.0.0.1:8090/healthz
```

Configure a Streamable HTTP client with `https://api.mostlearned.xyz/mcp` or your deployment’s API host and an `Authorization: Bearer` header containing a current Supabase learner access token. Clients that require OAuth discovery and an interactive authorization flow need an OAuth integration before they can connect.

For a smoke test, set `MCP_URL` to the endpoint and `MCP_LEARNER_TOKEN` to a current learner access token in your shell. Check that a request with no token receives `401`, then initialize and list tools using the token. Use the protocol version returned by `initialize` on subsequent calls.

```sh
curl -sS -o /dev/null -w '%{http_code}\n' "$MCP_URL" \
  -H 'Content-Type: application/json' -H 'Accept: application/json, text/event-stream' \
  --data '{"jsonrpc":"2.0","id":1,"method":"tools/list"}'

mcp_post() {
  printf 'Authorization: Bearer %s\n' "${MCP_LEARNER_TOKEN:?}" |
    curl -fsS "$MCP_URL" -H @- \
      -H 'Content-Type: application/json' -H 'Accept: application/json, text/event-stream' \
      -H 'MCP-Protocol-Version: 2025-11-25' --data "$1"
}

mcp_post '{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-11-25","capabilities":{},"clientInfo":{"name":"mostlearned-smoke-test","version":"1"}}}'
mcp_post '{"jsonrpc":"2.0","method":"notifications/initialized"}'
mcp_post '{"jsonrpc":"2.0","id":2,"method":"tools/list"}'
```
