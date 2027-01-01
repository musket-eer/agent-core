# Evaluations for Human School and Agent School

Apply the landing-page backend migration 20270106_school_evaluations.sql after course provenance. The storage migration is independent. Use /evaluations or /agents/evaluations as a signed-in instructor. The API uses POST /api/v1/{human|agent}-school/evaluations with a school-specific path and an authenticated session. Reviews use the additional /review path and may incur model charges.

## Reading the report

Run quality checks on the current curriculum before sharing. These count populated instructions and assessments and validate saved quotation offsets and hashes for the current account. They cannot establish semantic support. Review the source privately if a claim is in doubt. Optional AI review sends instruction text, assessments and supporting quotations to the selected provider. A missing quote prevents a grounding pass. These reviews are advisory and cannot issue certificates.

Human revisions fingerprint the current title, objectives and assessments. Older history stays private and is accessible by its revision fingerprint. Course-wide quiz scores can span revisions. Agent history also includes the version UUID. Only certifiers see aggregate graded assignments. Scores in the assessment form come from instructor submissions and carry no additional privileges.

## Example assessment

Use a stable pseudonym and benchmark name for each comparison. Grade a baseline before instruction and a post-course result afterwards. The dashboard compares the latest matching pair in the most recent 50 events. It matches the subject, benchmark and fingerprint of sorted case IDs and expected JSON values. Values use PostgreSQL JSONB equality. An object can have a different key order. Arrays must match in order. The database stores counts and the fingerprint, excluding the submitted answers.

Human example

    [{"id":"approval","expected":"escalate","actual":"approve"}]

Agent example

    [{"id":"routing","expected":{"queue":"review"},"actual":{"queue":"review"}}]

Use fresh tasks for transfer. Record delayed recall for humans and fresh-session behavior for agents under retention. Stage and test conditions are instructor supplied. Scores do not guarantee equivalent difficulty, elapsed time or causal improvement.

## Calibration

Run python3 evals/review_cases.py to inspect ten synthetic cases repeated across two audiences. Have subject experts verify labels and expand coverage before relying on agreement. To request live reviews, provide LEARNER_TOKEN in the environment and run with --run. This sends 20 provider requests through localhost. No credentials belong in fixtures or output files.
