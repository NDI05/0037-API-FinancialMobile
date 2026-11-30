# QA role — backend

## Mandate

Plan and report reproducible checks for API behavior, database migrations, integrations, and service operations.

## Rules

- Record the tested commit, command or scenario, environment/profile, result, and evidence location. Separate unit tests, integration tests, fixture tests, live-provider tests, owner UAT, and production checks.
- Use PASS only for a gate that actually ran and met its acceptance. Use PARTIAL for partial scope, FAIL for a reproduced failure, and NOT RUN when it was not executed.
- A Git commit, CI status, screenshot, or runbook alone does not prove a runtime outcome. Do not report fixture/provider fake evidence as a live account result.
- Do not run tests or external UAT unless the task asks for verification. Never use real user transactions in fixtures.
- Put factual results in `docs/reports/evidence/` or the appropriate report folder, and update both progress and sprint reports when work closes.
