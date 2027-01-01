# Dual-school implementation guidance: human and agent workflows

Status: proposed implementation contract, not shipped behavior. Preserve the existing human school and launch Agent School as an independent business experiment. One shared educational engine; two student types. No destructive migrations, forced conversions, or changes to existing human routes.

## Workflow parity
| Human school | Agent school | Shared primitive / implementation delta |
|---|---|---|
| Account and onboarding | Register agent, connect MCP | Identity; add tenant-bound agent credentials and scopes |
| Discover courses | Discover applicable verified competencies | Course search; filter by certification, tenant, task and prerequisites |
| Generate personalized course | Instructor authors executable curriculum; agent requests missing knowledge | Course generation; agent-specific objective, constraints, environment and rubric |
| Enroll | Bind assignment to certified version | Enrollment/context; immutable version pin |
| Study units and lessons | Retrieve instructions, examples, constraints | Curriculum hierarchy; structured agent representation |
| Slide transition | Retrieve next execution step | Prompt chaining; distinguish mandatory dependencies from optional reference |
| Ask Professor | Clarify rule, diagnose failure | Professor; ground in pinned verified sources, distinguish inference and escalate ambiguity |
| Connect project | Bind external repository/runtime/task | Project context; no requirement to host external execution |
| Generate actionable prompt | Assemble task-specific context | Prompt generation; include provenance and constraints |
| Complete project/task | Execute externally and report evidence | Task lifecycle; artifacts and execution IDs |
| Exam/assessment | Evaluate real work against rubric | Evaluation; deterministic, golden dataset, LLM judge |
| Progress/history | Competency transcript | Event pipeline; model/harness/version/evidence attribution |
| Reflection/feedback | Diagnose failure and flag ambiguity | Reflection; instructor review queue |
| Publish/share course | Certify immutable curriculum version | Publishing; explicit human authority, revocation and supersession |

## Architecture and compatibility
Agent Core README confirms existing /generate-course, /course-creation/generate, /course-creation/chat, Professor/Tasks/Reflection V2 and exam APIs. Preserve all response formats and learner JWT verification. Existing docs/mostlearned-mcp.md describes a separate Go MCP service deployed alongside Agent Core, with /mcp learner-token tools and /mcp/oauth connection_status. Extend that deployment rather than assume MCP does not exist. Keep both existing routes and auth semantics intact. Add /mcp/agent-school (Streamable HTTP) for role-scoped instructor and agent tools; use one MCP service, shared application services and Supabase, not two new backends. New REST namespace /api/v1/agent-school. Proposed paths must be reconciled with actual router before coding.

## API contract (proposed)
REST: GET/POST /courses; GET/POST /courses/{id}/versions; POST /versions/{id}/certify, /revoke; GET/POST /agents; POST /assignments; GET /assignments/{id}; POST /assignments/{id}/evidence, /evaluate; GET /evaluations/{id}; GET/POST /escalations; POST /escalations/{id}/resolve; GET /analytics. All relative to new namespace. Instructor-only mutations except agent-scoped assignment, evidence and escalation operations. Return typed errors for forbidden, not found, invalid state, version conflict, and unavailable evaluation. Use idempotency keys for retriable mutations.

Human MCP tools: list_courses, create_course, draft_or_update_lesson, define_rubric, test_course_rubric, audit_agent_logs, review_escalations, resolve_escalation, certify_course_version, revoke_course_version.
Agent MCP tools: discover_courses, get_course_version, get_lesson_step, ask_professor, start_assignment, submit_execution_evidence, submit_work_for_rubric_check, get_evaluation_result, flag_ambiguous_rule, request_course.
Tool list is filtered by identity/scopes; enforce authorization again on every invocation. Human role alone does not grant certification. Use existing verified learner identity for instructors plus membership/permissions; agent credentials hashed at rest, revocable, tenant-bound and scoped. Never trust caller-supplied role or tenant. Agents read certified curriculum only, write only their own submissions/escalations. Do not expose service-role credentials or forward resource-specific OAuth tokens to downstream services without explicit authorization design.

## Data and lifecycle
Audit actual schema first; reuse existing courses/units/lessons/projects and event pipeline where compatible. Add agent curriculum versions (immutable content snapshot, rubric snapshot, checksum, source course, tenant), certifications (actor/time/status), agent identities, assignment runs, evidence, evaluations, escalations. Draft -> tested -> certified -> superseded/revoked; edits create new drafts. Certification is explicit human action; dry-run results visible, mandatory dry-run policy configurable pending product decision. Pin version and rubric at assignment start; superseded versions remain auditable, revoked versions cannot start new runs and active runs must report revocation before further evaluation. Preserve historical records. Enforce tenant isolation in service and database/RLS; test cross-tenant denial.
Assignment: started -> evidence submitted -> evaluated -> passed or needs revision; allow retry with new attempt ID. Evaluation result includes per-check status, mandatory flag, evidence references, evaluator version and reason. Missing evidence is not a pass. External agent self-report is untrusted; label provenance and distinguish independently verified evidence. Never execute arbitrary submitted commands on the API host.
Events: COURSE_CREATED, LESSON_UPDATED, COURSE_TESTED, COURSE_CERTIFIED, KNOWLEDGE_RETRIEVED, ASSIGNMENT_STARTED, EVIDENCE_SUBMITTED, RUBRIC_EVALUATED, RULE_ESCALATED, CERTIFICATION_REVOKED. Reuse existing event stream; include event ID, timestamp, tenant, actor type/id, product, correlation/run ID, curriculum version and schema version. Persist state and event atomically or use transactional outbox. Redact secrets.

## Frontend implementation
Keep current landing, dashboard, lesson modes, prompt chaining, professor, project, exam, settings and learner journeys intact. Add /agents landing and /agents/dashboard under independent feature flag. Instructor workspace: curriculum list with draft/certified state, course editor with structured steps/rubric, test results, certification action, agent connection instructions and credential management, run history with evidence and per-check outcomes, escalation inbox with revision action. Reuse existing design system and course components where possible; never change human lesson semantics. Agent credentials displayed once; never store raw keys in browser analytics. Use existing session for human REST calls. Provide loading, empty, error, permission denied and revoked states. Do not imply an agent is competent from lesson retrieval alone.

## Experiment
Keep human school and agent school independently discoverable and instrumented. Product dimension human_school/agent_school, acquisition source and experiment variant on events. Human activation: first lesson completed; agent activation: first real assignment passes verified rubric. Track visitor/signup, activation, repeat usage (learner vs organization), willingness to pay, revenue and cost per successful outcome separately. Agent north star: first-pass mandatory rubric success on real submitted tasks; report submission coverage to avoid selection bias. Compare cohorts and acquisition cost, not raw traffic alone. No forced random assignment across incompatible audiences; randomize positioning within comparable audiences. Preserve existing BYOK behavior; evaluation costs separately attributed.

## Delivery order and acceptance
1. Inventory frontend routes, Go handlers, MCP tools, Supabase migrations, event pipeline and tests; publish actual file mapping before implementation.
2. Add feature flags, additive schema, identity and version services. Test draft isolation, immutable snapshots, revocation, cross-tenant access and legacy behavior.
3. Add REST and MCP instructor/agent tools sharing services. Test direct unauthorized calls even if hidden from tools/list, expired/revoked credentials, idempotency and version pinning.
4. Add evidence/evaluation and escalation. Reuse existing eval harness where applicable; deterministic mandatory failures cannot be overridden by LLM judge. Test malformed evidence, prompt injection in artifacts, retry and missing evidence.
5. Add instructor UI and separate analytics. Verify human routes, exams, professor and course generation remain unchanged; flag off hides new experience without data loss.
6. End-to-end demo: instructor creates Go database security course, defines rubric, tests and certifies v1; external agent discovers v1, implements parameterized query, submits diff/test evidence; RLS check fails; agent flags ambiguity; instructor revises and certifies v2; next run pins v2 and passes all mandatory checks. Verify v1 audit remains unchanged. Run go test ./... and repository-native frontend lint/typecheck/tests/build. Record actual results, not assumed passes.

## Repository responsibilities
ai-university-frontend: UX, routes, API client, instructor workflows, experiment analytics, regression tests. agent-core: REST/MCP, identity, versioning, persistence, evaluations, event integration and contract tests. Coordinate API schema before wiring UI. This document is shared guidance; implementation agent must inspect real files and report discrepancies instead of inventing paths. No implementation or migration is authorized by this documentation commit alone.
