# Most Learned AI backend

The Go service generates courses and lessons, answers learner questions, finds resources, helps plan projects and tasks, and runs exams and reflections.

Run it from the repository root with `go run ./cmd`. The server reads configuration from the environment and loads local defaults from the ignored `.env` file.

[Deploy the MostLearned MCP service](docs/mostlearned-mcp.md) alongside Agent Core and Nginx to connect a client to a learner’s records.

## Redis configuration

- `UPSTASH_REDIS_REST_URL` and `UPSTASH_REDIS_REST_TOKEN` configure shared response caching. V2 requests that include learner context use the process-local cache.
- `EXAM_REDIS_REST_URL` and `EXAM_REDIS_REST_TOKEN` configure the exam store. Set both together. For existing installations, an unset exam pair uses the response Redis instance.
- Before moving the response cache for a running deployment, point the exam pair at its current exam database. The service reads legacy exam keys in place. To move the exam database itself, preserve its keys and TTLs before changing the exam connection.
- Exam submission retries with the same session, exam, user, answers, and optional `Idempotency-Key` replay the saved result during the session lifetime. To intentionally submit identical answers as a new attempt, send a different key.

## Course and agent APIs

Structured course creation uses `/generate-course`. Prompt-based course creation uses `/course-creation/generate`. Both validate the generated outline and retain their response formats. The older `/course-creation/chat` path accepts existing dialogue and one-shot requests.

The Professor, Tasks, and Reflection V2 endpoints return `success`, `data`, and `metadata`. Existing rollout settings control the Professor routes and task suggestions. When enabling those routes through the environment, set `V2_ENABLED=true` and set `V2_ROLLOUT_PERCENTAGE` to the desired percentage.

`V2_ENABLED_AGENTS` accepts a comma-separated allowlist of agent IDs. Feature flag reads (`GET /v2/feature-flags` and `/stats`) are public so the frontend can choose a rollout, but every mutation and simulation requires `FEATURE_FLAGS_ADMIN_TOKEN` in the environment and an `X-Admin-Token` header (or bearer token) with the same value. Mutations fail closed when the token is unset.

Run the Go checks with `go test ./...`. Set `RUN_REDIS_TESTS=1` to exercise the exam journey against a temporary local `redis-server` process.

## Learner-owned AI connections

Configure local verification with `LEARNER_JWT_ISSUER` (the exact HTTPS issuer, such as `https://PROJECT_REF.supabase.co/auth/v1`) and `LEARNER_JWT_JWKS` (one-line JSON containing the trusted public signing keys). Supply these at deployment. Every learning request uses the bearer token from the active Supabase session. Agent Core verifies the token locally against the configured keys and requires an unexpired authenticated learner token. The verifier supports ES256 and RS256 signatures. Exam launch binds the session to that learner, and exam submission, results, and progress enforce the binding. Existing exam sessions with an owner remain readable by that owner. Unowned legacy sessions require a trusted ownership backfill before they can be reopened.

For an existing Supabase project using the legacy symmetric signing key, provision an asymmetric signing key and ensure its public JWK is available before activating it. Configure Agent Core with the trusted public JWK or JWKS, then activate the asymmetric signer and refresh learner sessions. Tokens issued under the legacy symmetric key need to be refreshed before using Agent Core. For subsequent asymmetric rotations, deploy both the current and next public keys before activating the next signer. Remove the previous key after its last valid token expires.

Use a dedicated Redis database for `PROVIDER_REDIS_REST_URL` and `PROVIDER_REDIS_REST_TOKEN`. Supply `PROVIDER_ENCRYPTION_KEY` through your secret manager as a base64-encoded 32-byte AES key. All replicas must share that key and database. Rotating the key requires re-encrypting stored connections or reconnecting learners. Provider credentials are write-only, encrypted with learner-bound associated data, and opened only for outbound requests. The container image excludes local environment files.

Enable server-held credentials only for provider flows approved for your deployment. A provider stays disabled until its configured model is set in `LEARNER_OPENAI_MODEL` or `LEARNER_ANTHROPIC_MODEL`. Enable the frontend's credential form with `REACT_APP_ENABLE_AI_PROVIDER_CONNECTION=true` after configuring approved staging or production connections.

| Interface | Behavior |
| --- | --- |
| `GET /ai/provider` | Returns connected provider, model, verification time and connection version, or disconnected status. |
| `PUT /ai/provider` | Accepts JSON with `provider` and `apiKey`. Verifies a small generation request before replacing the active connection. Verification may incur provider usage. |
| `DELETE /ai/provider` | Disconnects the active credential. Later outbound work fails closed. An already-sent request may still finish. |
| `X-Learning-Operation-ID` and `X-Provider-Connection-Version` | Carry the logical operation and starting connection through visual lesson stages. The server rechecks the active version immediately before each model call. |
| `X-Learning-Receipt` | Returned on successful teaching responses when receipt encryption is configured. An authenticated learner can post the receipt to `/learning/effects` with optional clarity, confidence, and sense-of-control ratings from 1 to 5. The Explain → Practice pilot can link a practice receipt and submit a selected option for deterministic scoring. Records expire after 30 days. |

The teaching catalog lives in `internal/llm/teaching_contracts.go`. Route aliases share the canonical job. For staging, run representative text, scene, and exam journeys through each approved provider. Compare the current teaching baseline and pilot on eligible learners, with separate measures for reported clarity and correct answers on fresh practice. Also track time to first successful generation, recovery without lost work, and provider calls per completed operation. Use a defined study before making comparative claims about human teachers.

The classroom prepares the current activity first, then prepares remaining notes, resources, and practice questions in the background using the same learner connection. Completed material stays available if preparation pauses. When evaluating the teaching jobs, compare time to usable material, learner actions needed to start or recover, and whether learners can identify their next step. Use scored practice and learner-reported clarity to check that reducing effort or waiting preserves learning quality.
