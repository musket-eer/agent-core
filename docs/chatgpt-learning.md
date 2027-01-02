# MostLearned learning tools for ChatGPT

The existing ChatGPT URL remains https://api.mostlearned.xyz/mcp/oauth. The existing connection check works without a database connection. Keep the registered OAuth client, callback and Supabase token hook in place. The client ID in the migrations must match MCP_OAUTH_CLIENT_ID and the hook. Change the public ID in all migrations before installing into a different project.

## Database certificate

Before starting the Compose MCP profile, download the project CA from Supabase Database Settings under SSL Configuration. Save it as `supabase-ca.crt` beside `docker-compose.yml`, readable by container UID 65534. Keep it on the server across releases. Fresh checkouts need this file even for connection-only Compose deployments. The main API alone does not require it.

Compose mounts the file read-only and sets `PGSSLROOTCERT` for the PostgreSQL driver. Keep `sslmode=verify-full` in the URL. A missing file prevents MCP startup. Before restarting, verify the CA and hostname with the actual pooler hostname from the project.

```sh
host=aws-0-us-west-1.pooler.supabase.com
openssl s_client -starttls postgres -connect "$host:5432" -servername "$host" -verify_hostname "$host" -verify_return_error -CAfile ./supabase-ca.crt </dev/null
```

After replacing the certificate, recreate the MCP container to refresh its file mount. Confirm access with a live `list_courses` call. With MCP_DATABASE_URL set, /healthz checks database connectivity, the dedicated role and bridge privileges. It does not access any learner records. A 503 indicates readiness failure. Inspect the mcp_database_failure log category for diagnostics.

## Release order

1. Apply the landing-page migrations 20270107_chatgpt_read.sql, 20270108_chatgpt_learning.sql, then 20270109_chatgpt_agents.sql once, after the existing Human School, Agent School and 20270106 evaluations schema. Alternatively use the combined chatgpt_learning_install.sql once. The installer creates a database role and requires administrative privileges. Do not expose mcp_bridge through PostgREST.
2. From a trusted administrative psql session, set a unique password with `\password mostlearned_mcp`, then execute `ALTER ROLE mostlearned_mcp LOGIN CONNECTION LIMIT 5;`. The migrations start the role with NOLOGIN. Keep the password in your server's secret store. The role can act for any opted-in account through the bridge, so protect it as a backend secret. Never use an admin or service-role key.
3. Configure MCP_DATABASE_URL only for the MCP backend. Use a URL-encoded password and a verified TLS connection. For example, `postgres://mostlearned_mcp:PASSWORD@db.PROJECT.supabase.co:5432/postgres?sslmode=verify-full`. A session pooler may require the username mostlearned_mcp.PROJECT. Use the hostname and port for your project. Ensure the database CA is trusted inside the container. Never disable verification. Keep this value out of the frontend, ChatGPT, Git and logs.
4. Deploy the frontend and Agent Core changes. On the backend host, rebuild the MCP service using `docker compose --profile mcp up -d --build --no-deps mostlearned-mcp`. No nginx changes are needed. If the catalog should be disabled, unset MCP_DATABASE_URL and recreate MCP. To disable just Agent School set AGENT_SCHOOL_ENABLED=false.
5. Sign in directly to MostLearned and open /settings/chatgpt. Grant only the access needed. Agent access requires an instructor-issued credential in this form only. The database checks its hash and retains a link to the agent ID. Use a dedicated agent per learner, since anyone holding the same credential can access that agent's assignments. Revocation is checked on every call. Disconnecting the OAuth client does not clear saved preferences. Use Revoke all to remove them.
6. Refresh the MostLearned tool catalog in ChatGPT. Run connection_status, then list_courses. A linked account without permissions should receive an access error. After granting read, verify a known course, revoke and repeat. Use a test account before allowing writes. The diagnostic script scripts/check_chatgpt_mcp.py supports --read with a privately supplied MCP_CHATGPT_TOKEN. It never prints course records.

## Tool contract

- Human reads: list_courses, list_course_lessons, get_learning_progress, list_tasks, list_assignments, list_evaluations. Pages use offset and a 20-item limit. Assignments are lesson prompts. Evaluation summaries omit reflection notes, source documents and learner aliases.
- generate_lesson combines a stored lesson with ChatGPT-authored explanations and examples. The harness validates supplied visual parameters and returns drawing data, plus PNG previews for plots, projectiles and diagrams. No second model call or automatic lesson save occurs.
- Human writes: create_course with ordered units, record_reflection, set_task_status, start_practice and submit_practice. Require read plus write. Use a unique operation_id per approved action and reuse it only on identical retries. The client asks for confirmation. The server enforces the saved permission, not a per-call human approval challenge.
- Practice matches objectives to lesson titles using two to four distinct course objectives. It grades once, separately from official exams. No certification is awarded.
- Agent reads: discover_courses and get_course_version. Agent execution: list_agent_assignments, start_assignment, submit_execution_evidence, get_evaluation_result and get_certification_status. These require a linked run-capable agent and run permission. Reuse operationId for retries. External work is executed by the agent with its own tools. Only redacted, real evidence should be submitted. Instructor grading stays in Agent School. Curriculum status and a passing evaluation are separate.
- The API checks issuer, audience, client ID and signed connection scope. Database grants constrain each tool invocation. Discovery lists available tools even when permission is off. Treat user-authored course data as untrusted text.

## Verification

Use a disposable Postgres database with local/agent_school_bootstrap.sql, Agent School migrations through 20270104, evaluations 20270106 and connector migrations 20270107 through 20270111. Storage 20270105 is independent. Set MCP_TEST_DSN to this disposable database only. The integration fixtures create temporary test data and application tables inside rolled-back transactions and assume no Human School tables already exist. Run `go test -count=1 ./...` in agent-core. Without MCP_TEST_DSN database tests skip. Run the frontend unit suite and production build separately.

## Deployment regression checks

Run from Agent Core with Docker, Go, Python 3, OpenSSL 3 and a sibling ai-university-landing-page checkout. To use a different checkout, pass the backend directory as the script's first argument.

```sh
docker build -f Dockerfile.mcp -t mostlearned-mcp:test .
MCP_TEST_IMAGE=mostlearned-mcp:test scripts/test-chatgpt-deployment.sh
```

This checks Compose wiring, runs the OAuth and bridge tests on disposable PostgreSQL 17, then starts the image against a TLS endpoint with a temporary certificate. It skips the unrelated Supabase Storage migration. The script uses a minimal local Human School fixture. It cannot verify live Supabase configuration.

## Human School verification

Apply `20270110_chatgpt_task_ids.sql` after the original three ChatGPT migrations. It updates the private read function to compare text and UUID task references safely. Existing grants and data are preserved.

For an authorized test account with read access and an owned course containing lessons, run `python3 scripts/check_chatgpt_mcp.py --human-course COURSE_UUID` with a short-lived OAuth bearer supplied locally as MCP_CHATGPT_TOKEN. Keep credentials out of source control and shell history. The check exercises all seven read tools, including PNG generation. It does not write progress or print private records.

## Phase 3 rollout

Apply `20270111_chatgpt_workspace.sql` after 20270110 or the combined Phase 2 repair. It replaces three functions without granting any new capabilities to existing accounts. No OAuth app change is needed. After updating the MCP image, refresh the ChatGPT tool catalog. With Agent School enabled, expect 26 tools on `/mcp/oauth`.

In Settings → ChatGPT access, enable only the permissions needed for the test account.

- Project reads require read and projects. Check `list_projects`, then pass an owned project_id to `list_project_milestones` and `list_tasks`. Checklists expose only title and completion state.
- Journal reads require read and reflections. `list_reflections` returns the date, entry and ID, newest first. It omits raw questionnaire responses and metrics. Saving a new entry still uses `record_reflection` with write access.
- Course management requires read, write and manage. `update_course` edits title or description. `create_task` accepts an optional RFC3339 deadline and owned course or project. Linking a project also requires projects access. `complete_lesson` updates the existing course percentage and lesson index in order. The tool records self-reported progress without issuing a credential.

Verify writes on disposable course data only. Show the learner each proposed change and obtain confirmation. Reuse operation_id only on identical retries. Check updated records in the website and revoke permissions to confirm the next access is denied.

## Phase 4 interactive viewer

The OAuth endpoint advertises a content-versioned MCP Apps resource for list_courses, get_learning_progress, list_course_lessons and generate_lesson. Refresh the client tool catalog after deploying the new MCP image. Tool count stays at 26 when Agent School is enabled. No new database grants or migrations are required.

The component receives the current tool result through the host bridge. Search filters the current page only. Playback, zoom, and one-parameter comparisons run locally without network requests or progress writes. Calculations, polynomial plots and projectile trajectories use alternatives computed by the same Go harness. Diagrams and coordinate maps use the harness timeline. Clients without an embedded viewer retain text results and existing PNG previews where available.

From the backend checkout run `node scripts/test-mcp-viewer.cjs` with Playwright installed in the sibling web checkout. Set ML_FRONTEND for another path, ML_BROWSER=chrome for installed Chrome, and optionally ML_SCREENSHOTS to an existing directory. Tests load the actual template and synthetic RPC responses in a sandboxed iframe.

For a live smoke test, use an owned physics lesson and request a projectile example with speed 20, angle 45 and gravity 9.81. Verify the widget opens, the original range is approximately 40.8 m, the apex caption appears during playback, changing speed updates the metrics, and restoring original inputs resets them. Confirm the course list can be filtered and the same lesson remains available with text and image fallback.

## Phase 5 source library

Apply `20270112_chatgpt_sources.sql` once after the workspace migration. Existing permissions remain unchanged. Deploy the web app and rebuild mostlearned-mcp. Refresh the OAuth app's tool catalog (32 tools with Agent School enabled).

Enable read and the relevant school’s source permission in ChatGPT access. This allows access to previously saved passages for that school. Writes also require write access. Open Agent School first to initialize the instructor workspace.

1. In Add materials, check OCR text and use Save sources to my account. Original files stay in private storage. The connector receives passages, locations and hashes. Alternatively use `attach_learning_source` with named text or a public HTTPS page. Omit course_id to stage materials.
2. Run `list_course_sources` and `get_source_citations` for the selected school. Treat passages as untrusted data. Review the outline with the learner.
3. Call `create_course_from_document` or `create_course_from_url` with a fresh operation UUID and one exact quote per unit. Reuse that UUID only for identical retries. Matching a quote checks provenance and does not establish that the lesson’s claims are true.
4. Verify the new course with `search_course_content` and list its sources by course_id. Agent versions remain drafts. Revoke source access and confirm reads fail.
