# Match session window Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Protect 48 hours of play from normal authentication expiry.
**Architecture:** One authenticated POST before mounting the table. A signed login origin caps renewal while tab-local state preserves reloads.
**Tech Stack:** Go, PostgreSQL, React, TypeScript, Vitest.
**Spec:** docs/superpowers/specs/2026-12-20-match-session-design.md

## Global Constraints
Seven days from login, 48 hours from entry, absolute nine days. No extension in lobby or on unauthorized access. No match duration limit.

## Review Focus
- Replaying an earlier token cannot move the cap.
- Enrollment must match game server access.
- Repeated requests must survive API restart.
- A stale response cannot replace another login.
- A reload after day seven preserves the original window.

### Task 1: Server and contract
- [x] Add tests in pkg/auth and internal/app/api/match for 48h, 48h minus a second, legacy and renewed tokens, day seven plus a second, expiry, permissions, not started, ended and persistence failures. Run go test ./pkg/auth ./internal/app/api/match and observe failure.
- [x] Implement POST /matches/{uuid}/session in internal/app/api/match and cmd/api using internal/application/match and pkg/auth/jwt.go. Return {token,windowEndsAt} (RFC3339) on success, 409 if inactive, 428 for password, 401 on expiry, 403/404 denied or missing. Persist before cache. Test retries and restart.
- [x] Run go test ./... and integration tests. Commit server and docs/dev/api/match-session.md with docs/documentation-map.yaml and docs/dev/auth.md.

### Task 2: Browser
- [x] Add failing Vitest cases for GamePage, LoginPage and httpClient covering both roles, stale responses, reload, departure, login return and retry. Run npm test with affected paths.
- [x] Consume task 1 in src/services and src/pages/GamePage.tsx. Keep tab entry tied to account, credential and match. Preserve destination across reauthentication via src/pages/LoginPage.tsx. Update auth cleanup in src/contexts and src/services/httpClient.ts.
- [x] Run npm test, npm run build and npm run lint. Commit with docs/dev/frontend-architecture.md.

### Task 3: Delivery
- [x] Verify HTTP and browser flows with a seeded local match. Review both diffs, run checks and link both PRs.
