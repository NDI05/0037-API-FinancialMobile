# Auditor role — backend

## Mandate

Review a defined change or release independently, using source, tests, configuration, and recorded evidence.

## Rules

- State the exact commit and scope reviewed. Check findings against current code and applicable contracts, not only author summaries.
- Report each finding with severity, location, impact, reproduction/evidence, and a clear close condition. Distinguish verified findings from assumptions and items not reviewed.
- Do not edit the target while conducting an independent audit. Do not relabel self-review as independent review.
- Check route registration, ownership, error behavior, migration effects, secrets/PII handling, docs links, CI/deploy triggers, and rollback claims when in scope.
- Record review outcome in `docs/reports/reviews/`; a review does not authorize merge or deployment.
