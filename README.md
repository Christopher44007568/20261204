# Compliance Training Confirmation

Go backend for a deterministic compliance-training confirmation flow. It ships seeded mock people,
role-specific checklists, training versions, evidence-backed completion, expiry, reminders, result
reconciliation, cancellation, history and audit.

## Run

```bash
go test ./...
go run ./cmd/server
```

The server listens on `:8080` by default (`PORT` overrides it). All `/api/...` routes also work as
`/api/v1/...` aliases.

The process intentionally uses in-memory state. Every response contains:

```json
{"mock":{"mode":"deterministic","seed":"20261204","stable_identifiers":true}}
```

Seeded confirmation and evidence identifiers are stable SHA-256-derived values, and mock evidence
digests are deterministic. Error responses always include `code`, `message` and `reason`.

## Seed data

| Person | Role | Checklist |
| --- | --- | --- |
| `person-1001` Alice Chen | `employee` | Security, Privacy |
| `person-1002` Bob Li | `manager` | Security, Privacy, Manager duties |
| `person-1003` Carol Wu | `finance` | Security, Anti-bribery |

Training version 1 is seeded for `course-security`, `course-privacy`,
`course-manager-duty` and `course-anti-bribery`. Dates are anchored to
`2026-12-04T09:00:00Z` so mock runs are reproducible.

## Core rules

- Checklists are generated from the active training versions applicable to the person's role.
- Completion requires a verified evidence row matching the same person, course and training version.
  Role membership alone never completes a checklist item.
- Publishing a newer version of one course expires prior confirmations for that course only, then
  creates pending confirmations on the new version for applicable roles.
- Retraining completion changes only the matching course item. Unrelated checklist items retain their
  versions and completion state.
- Deleting or invalidating completion evidence makes the affected item display `evidence_missing`,
  never `completed`.
- Historical views retain the completion timestamp and the completer's name snapshot. The old item
  may be `expired` while still showing who completed it before the version changed.
- Bulk completion requires an explicit, matching evidence ID for every target confirmation. A role
  target or partial evidence map is rejected without changing any item.
- Reminder dispatch is idempotent per confirmation and threshold. Re-running dispatch reports duplicates
  but does not send again.
- Results record their original receipt time. Late results are retained but not applied. Contradictory
  results retain every source and mark the item `contested`.
- After a task is cancelled and the confirmation view is unloaded, arriving results are written to the
  audit trail only and cannot change checklist state.

## Main endpoints

| Method | Path | Purpose |
| --- | --- | --- |
| `GET` | `/health` | Health and mock metadata |
| `GET` | `/api/v1/people` | Seeded people |
| `GET` | `/api/v1/training-versions?active_only=true` | Version history |
| `POST` | `/api/v1/training-versions` | Publish a new course version |
| `GET` | `/api/v1/checklists?role=...` | Role-scoped checklists |
| `GET` | `/api/v1/checklists/{person_id}` | Current role-specific checklist |
| `GET` | `/api/v1/history?person_id=...&version_id=...` | Historical checklist snapshots |
| `GET` | `/api/v1/evidence?person_id=...` | Evidence rows |
| `POST` | `/api/v1/evidence` | Record per-person evidence |
| `DELETE` | `/api/v1/evidence/{id}` | Revoke evidence |
| `GET` | `/api/v1/confirmations/{id}` | Confirmation and result sources |
| `POST` | `/api/v1/confirmations/{id}/complete` | Complete with existing evidence |
| `POST` | `/api/v1/confirmations/{id}/cancel` | Cancel the task |
| `POST` | `/api/v1/confirmations/{id}/unload` | Mark the confirmation view unloaded |
| `POST` | `/api/v1/confirmations/{id}/results` | Record a source result |
| `POST` | `/api/v1/confirmations/bulk-complete` | Evidence-bound batch completion |
| `GET` | `/api/v1/reminders` | Reminder records |
| `POST` | `/api/v1/reminders/dispatch` | Idempotent reminder run |
| `GET` | `/api/v1/audit?confirmation_id=...` | Immutable audit events |

## Example

```bash
# Find the first checklist item
curl -s localhost:8080/api/v1/checklists/person-1001

# Record evidence for the confirmation (use returned IDs)
curl -s -X POST localhost:8080/api/v1/evidence \
  -H 'Content-Type: application/json' \
  -d '{"person_id":"person-1001","course_id":"course-security",
       "training_version_id":"trn_...","kind":"certificate","reference":"SEC-001"}'

# Complete only with that evidence
curl -s -X POST localhost:8080/api/v1/confirmations/cnf_.../complete \
  -H 'Content-Type: application/json' \
  -d '{"evidence_id":"evd_..."}'

# Publish a newer course version; old related confirmations become expired
curl -s -X POST localhost:8080/api/v1/training-versions \
  -H 'Content-Type: application/json' \
  -d '{"course_id":"course-security","title":"Security Fundamentals",
       "version":2,"applicable_roles":["employee","manager","finance"],
       "due_after_days":30,"expires_after_days":365}'

# Re-running dispatch does not duplicate reminders
curl -s -X POST localhost:8080/api/v1/reminders/dispatch \
  -H 'Content-Type: application/json' -d '{}'
```
