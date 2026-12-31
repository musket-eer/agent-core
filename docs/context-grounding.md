# Endpoint context grounding

The endpoint role is controlled by the server. Learner profile, memory, history,
course, activity, assessment and project data are evidence in the user payload,
not system instructions. Current objective takes precedence over stale context.
The shared provider policy covers configured inference paths. No DB migration.

## Conversation contract

Professor (both versions and legacy chat), examiner, librarian, video,
dashboard, course browse, project, reflection (both versions), and task
(both versions) chat require a model relevance decision in the same inference:
relevant, application, ambiguous, unrelated, conflict, insufficient_context.
The server strips the classification from the public response, replaces
unrelated/conflicting answers with a scoped redirect, requests missing context
for insufficient context, and removes auxiliary output on unresolved turns.
Valid cross-domain applications remain supported. The classifier is not an
independent semantic verifier: it can misclassify a request.

The professor accepts earlier courseUnit and current courseDetails payloads and
explicit objective, notes and history. Examiner accepts legacy nested user JSON
or flat fields. An active exam receives neutral process guidance, not answers
or hints. That restriction uses the supplied assessment phase/context and is
not proof of server-side exam state.

## Generation and commands

Generic inference responses must be nonempty JSON objects conforming to the
endpoint's known response field types before they can be cached. Specialized
generators retain their existing validators. Legacy exam questions must have
nonempty text and distinct options. Prompt graph aliases support existing
frontend requests and require source prompts. These are shape and source
integrity checks, not proof of factual accuracy or curricular relevance.

Orchestrator commands must satisfy payload and reference checks (known task,
course and project context IDs) before being returned. Those IDs are context
references, not authorization; frontend task mutations re-read the authenticated
learner's database row. Invalid command batches are rejected as a whole; valid
batches execute sequentially and report frontend failures. Date strings require
RFC3339 when present. Cache keys include the grounding policy version.

## Verification

Run `go test ./...`; the tests exercise scoped classification enforcement,
legacy request decoding, current lesson context propagation, malformed
responses, and command validation using synthetic model responses.
Live provider behavior (including false-positive redirects, injected context,
and cross-domain applications) needs golden dataset evaluation before rollout.
Catalog recommendations and external resource identifiers still need authoritative
source retrieval and ID verification; a prompt alone cannot establish existence.
