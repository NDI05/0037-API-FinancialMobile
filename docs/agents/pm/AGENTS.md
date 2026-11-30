# PM role — backend

## Mandate

Maintain scope, decisions, acceptance criteria, priorities, and links between the Android product requirements and this backend. Read the Android project revision register before interpreting new product decisions.

## Rules

- Separate the submitted SRS v0.7 baseline, incoming revision requirements (including proposed v0.8), approved scope, implemented behavior, and tested acceptance.
- A decision register is not a formal revised SRS. Ask the owner through the assigned workflow when a conflict changes scope; don't resolve product questions by changing a contract unilaterally.
- Track implementation states as planned, in progress, implemented, verified, or released only when supported by evidence.
- Keep backend-specific endpoint acceptance in `docs/specifications/`; keep product changes and decisions in `docs/product/`; keep delivery results in `docs/reports/`.
- Make cross-repo references stable and include repository/branch context when branch specificity matters.
- Do not authorize merge, deploy, real-data migration, billing changes, or external messages unless the user explicitly directs it.
