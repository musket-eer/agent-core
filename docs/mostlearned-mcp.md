# Deploy the MostLearned MCP service

MostLearned MCP runs on the existing Docker `web` network with Agent Core and Nginx. Clients connect to `/mcp` on the existing HTTPS API host. The MCP container uses port `8090` inside Docker and needs no host port. Before starting the MCP profile, provision the read-only Supabase root certificate described in [the deployment guide](chatgpt-learning.md#database-certificate). It reads the learner’s records through Supabase using the learner’s access token.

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

## ChatGPT OAuth connection check

The optional OAuth connection check lives at `/mcp/oauth`. It leaves the token-based learning tools at `/mcp` available for existing clients. Without MCP_DATABASE_URL the OAuth route exposes only `connection_status`. See the [ChatGPT learning setup](chatgpt-learning.md) for the optional learning catalog.

Before enabling the route, deploy the MostLearned `/oauth/consent` page and register a dedicated Supabase OAuth client using the exact redirect URI shown by ChatGPT. Add these settings to MCP:

| Environment variable | Value |
| --- | --- |
| `MCP_OAUTH_RESOURCE` | `https://api.mostlearned.xyz/mcp/oauth` |
| `MCP_OAUTH_CLIENT_ID` | The ID of the dedicated registered OAuth client |

The shared learner issuer and signing keys must match the Supabase authorization server. Configure Supabase to issue a signed token with a single audience equal to `MCP_OAUTH_RESOURCE`, the registered `client_id`, and a custom `mcp_scope` claim equal to `mcp:connect`. If the issuer does not mint a resource-specific audience itself, use the Supabase Custom Access Token Hook to set the audience and permission for this client only. Preserve the existing claims and behavior for ordinary app sign-in and other clients. See the [token hook example](snippets/mostlearned-mcp-oauth-token-hook.sql). The OAuth client requests the Supabase `openid` scope.

The updated Nginx include exposes protected resource metadata at `/.well-known/oauth-protected-resource/mcp/oauth`. An unauthenticated POST to the OAuth route should return `401` with a `WWW-Authenticate` header pointing to that metadata URL. After linking, `connection_status` should report a successful connection.

Learning tools use the mcp_bridge database function and the authenticated subject. The service does not forward the incoming OAuth token to Supabase REST or Agent Core.

### ChatGPT deployment order

1. Deploy the consent frontend and the MCP service with the public resource configured. When the client ID is absent the service advertises discovery and refuses all bearer tokens. Include both nginx locations. Rebuild only the MCP service with `docker compose --profile mcp up -d --build --no-deps mostlearned-mcp`. Check the existing nginx configuration and reload it after applying the include.
2. Run `python3 scripts/check_chatgpt_mcp.py` from Agent Core. Use `--local` for the loopback listener. A 404 means discovery is unavailable. A successful discovery check alone does not verify user authentication.
3. Add the HTTPS resource as a custom MCP server in ChatGPT with OAuth and a predefined client. Register the exact callback shown by ChatGPT in the Supabase OAuth application. If the form needs an ID first, create the dedicated app with a controlled placeholder redirect and replace it with the displayed callback before testing. Never use wildcard redirects.
4. Put the public client ID in MCP_OAUTH_CLIENT_ID and the same ID in the SQL hook template. Configure credentials for the registered client directly in ChatGPT. Do not give the MCP server a client secret. Enable the hook in Supabase Auth or merge it with the existing hook. Recreate the MCP container to apply the ID.
5. Connect in ChatGPT, approve the consent prompt and invoke connection_status. For an optional command-line check, supply a resource-specific access token through MCP_CHATGPT_TOKEN in a private shell. The script does not need any secret for public discovery.
