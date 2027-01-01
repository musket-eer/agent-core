# Agent School implementation map

Baseline main revisions 6458996 and 7cebe7b. Paths below are relative to the named repository.

## ai-university-landing-page

- ai-university-frontend/src/routes/AppRoutes.js owns public and protected routes. ProtectedRoutes.js gates sessions. Keep /dashboard and the human lesson routes unchanged.
- ai-university-frontend/src/services/supabaseClient/supabaseClient.js holds the browser session. eventStreamService.js and eventAnalyticsService.js serve learner analytics.
- backend/migrations/20261216000100_owned_course_lesson_read.sql identifies ml_courses_staging.owner_id and ml_units_staging.course_id. The checked-in policies establish ownership, not organization membership or certification authority. Keep executable snapshots separate from mutable learner lessons.
- backend/migrations/20260325_unified_event_stream.sql creates ml_event_stream_staging with a human user FK. Stage agent events transactionally in a separate outbox until actor mapping is available.
- Existing tests include src/services/supabaseClient/courseService.test.js and eventAnalyticsService.test.js under ai-university-frontend.

## agent-core

- cmd/main.go serves internal/llm/routers.go. internal/llm/learner_auth.go verifies learner identities. Cover additive routes in Go tests alongside internal/llm/routers_test.go.
- cmd/mostlearned-mcp/main.go mounts /mcp and /mcp/oauth. internal/mcp/transport.go dispatches tools/list and tools/call. internal/mcprecords contains learner tools. Preserve internal/mcp/transport_test.go and oauth_test.go. A future agent adapter must authorize each invocation independently.
- No Supabase migration sequence here. The OAuth hook in docs/snippets is not a migration. Keep SQL in the landing repository. This inventory covers checked-in schema only. No live database was inspected.

## Instructor pilot configuration

Both flags default to on. Set REACT_APP_AGENT_SCHOOL_ENABLED=false for the frontend and AGENT_SCHOOL_ENABLED=false for both Go processes to opt out. Each signed-in human receives a private instructor workspace on first use. Existing memberships and certification permissions remain unchanged.

1. For a new project run ai-university-landing-page/backend/setup/agent_school_supabase.sql once. If the initial schema and runtime migrations are already installed, run only backend/migrations/20270102_agent_school_instructors.sql. Keep the agent_school schema private.
2. Users can create courses and save drafts without manual provisioning. Only an administrator should run backend/setup/agent_school_instructor.sql for a designated reviewer. It enables certification and agent management for that user's workspace.

3. Configure AGENT_SCHOOL_SUPABASE_URL and AGENT_SCHOOL_ANON_KEY in both services or reuse MCP_SUPABASE_URL and MCP_SUPABASE_ANON_KEY. Use the HTTPS origin and public key of the same project configured for learner verification. The REST adapter passes the learner session only to this project's RPC. Never put a privileged key in these settings.
4. Build the frontend with the existing learner Supabase and REACT_APP_BACKEND_URL configuration. Visit /agents and then /agents/dashboard. No human navigation changes are required.
5. To hide the pilot, turn off both flags and rebuild/restart. Flags control the UI and HTTP routes. To disable direct RPC access as well, revoke execute on public.agent_school_workspace(text,uuid,jsonb,uuid) and public.agent_school_management(text,uuid,jsonb,uuid) from authenticated and public.agent_school_runtime(text,text,jsonb) from anon. Do not delete history.

GET and POST /api/v1/agent-school/courses list and create courses. GET and POST /courses/{id}/versions under the same prefix read history and append a draft with baseRevision, ordered steps and rubric entries containing check and mandatory. POST /versions/{id}/certify and /versions/{id}/revoke require certification permission. Every mutation needs a UUID Idempotency-Key. Retry identical requests with the same key. A stale revision returns 409.

An instructor can currently certify without a dry run. The pilot records approval of curriculum only. Automated evaluators, escalations and outbox delivery are separate milestones. The outbox stores event metadata and IDs, never raw submitted curriculum.

For isolated Postgres regression tests create roles anon and authenticated, auth.users(id uuid primary key) and a test auth.uid() reading request.jwt.claim.sub. Apply the migration and run both backend/tests/agent_school*.sql scripts using psql with ON_ERROR_STOP=1 as the test database administrator. It uses test identities inside a rolled-back transaction.


## Runtime pilot

The landing page is /agents. The protected instructor page is /agents/dashboard. The existing /agent-school marketing page and learner dashboard are separate. Publish /mcp/agent-school via nginx on the same API origin as REST, with the mcp Compose profile running. Preserve /mcp and /mcp/oauth.

Reviewers with can_certify can register and revoke agents via GET or POST /api/v1/agent-school/agents and POST /api/v1/agent-school/agents/{id}/revoke. Registration accepts name and scope (read or run). Store the returned credential in the external agent's secret manager. It is returned once. Revoke and reissue if lost. Keep RPC request bodies and Authorization headers out of logs.

Use a Bearer agent credential at /mcp/agent-school. Both scopes support discover_courses and get_course_version. The run scope adds start_assignment, submit_execution_evidence and get_evaluation_result. Each new attempt needs a fresh operationId UUID. Reuse the UUID for retries. Submit only redacted evidence. The service stores text and never runs submitted instructions.

Reviewers inspect the latest 50 runs via GET /api/v1/agent-school/assignments and submit ordered checks with passed and reason to POST /api/v1/agent-school/assignments/{id}/evaluate. The instructor reviews external work and the database requires every mandatory check to pass. The source remains agent-reported. Certification and human review do not constitute independent automated verification.
