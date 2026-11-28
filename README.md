# Purchase Order Management Tool

Creators upload PO PDFs, details are extracted and validated, and approvers review them.

Go 1.22 (chi, pgx/v5, slog) · React + Vite · Supabase Postgres & Storage · one Docker container on Render.

## Layout

```
cmd/server/            entrypoint: config → db → router → graceful HTTP server
internal/config/       env config; fails fast on missing/invalid values
internal/httpapi/      router.go (routes + middleware order)
  httpx/               API error type, central error writer, JSON helpers, request context
  middleware/          request ID, JSON access log, panic recovery, security headers
  handlers/            HTTP handlers (health so far)
internal/store/        pgx pool and all SQL
internal/web/          embedded frontend + SPA fallback handler
web/                   React + Vite app
```

Planned packages (`auth`, `authz`, `po`, `pdf`, `blob`, `domain`) and `migrations/` arrive with their features.

## Configuration

| Variable | Required | Notes |
|---|---|---|
| `DATABASE_URL` | yes | Supabase **Session pooler** string (IPv4, port 5432). Not the direct connection, which is IPv6-only. |
| `JWT_SECRET` | yes | ≥ 32 chars |
| `SUPABASE_URL` | yes | `https://<ref>.supabase.co` |
| `SUPABASE_SERVICE_KEY` | yes | service role key, server-side only |
| `PORT` | no | default 8080; Render sets it |
| `LOG_LEVEL` | no | `debug`/`info`/`warn`/`error` |

The server exits at startup with a list of every missing/invalid variable. A database that is merely unreachable does **not** stop startup; `/health` reports 503 until it recovers.

## Run locally

```sh
cd web && npm ci && npm run build:embed && cd ..   # build frontend into internal/web/dist
# set env vars (see .env.example), then:
go run ./cmd/server
```

Frontend dev with hot reload: run the Go server, then `cd web && npm run dev` (Vite on :5173 proxies `/api` and `/health` to :8080).

Tests: `go test ./...`

## Docker

```sh
docker build -t po-tool .
docker run -p 8080:8080 --env-file .env po-tool
```

Multi-stage: Node builds the frontend → Go compiles a static binary with it embedded → `debian:bookworm-slim` with `poppler-utils` and `ca-certificates`, running as uid 10001.

## Commands

The binary has two subcommands:

- `server` / `server serve`: run the HTTP server. Applies pending migrations at startup. If the DB is unreachable it starts anyway and retries in the background.
- `server migrate`: apply pending migrations and exit.

## Database

Migrations live in [internal/store/migrations](internal/store/migrations) and are embedded in the binary. Tables are in the private `app` schema (not exposed by Supabase's Data API), with RLS enabled and no policies.

- `users`: `roles text[]` restricted to `creator`/`approver`
- `purchase_orders`: one `document_total_paise` (BIGINT paise), DATE for `po_date`/`delivery_date`, unique `po_number`. Any approver reviews any SUBMITTED PO (no assignment). `reviewed_by`/`reviewed_at`/`review_comment` are set only while APPROVED/REJECTED and must be cleared on resubmit; a reviewer can never be the creator. The rule that line totals sum to the document total within ₹1 is checked in Go on validate and submit, not in SQL.
- `po_line_items`
- `po_actions`: append-only audit log; a trigger rejects UPDATE, DELETE and TRUNCATE

Integration tests (they drop the `app` schema, so use a throwaway database):

```sh
docker run -d --name pg -p 55432:5432 -e POSTGRES_PASSWORD=pw postgres:16-alpine
TEST_DATABASE_URL='postgres://postgres:pw@localhost:55432/postgres?sslmode=disable' go test ./...
```

## Endpoints

- `GET /health`: runs `SELECT 1` with a 2 s timeout. `200 {"status":"ok"}` or `503`.
- `/api/*`: JSON API; unknown routes return JSON 404.
- everything else: static files, falling back to `index.html` for client-side routes.

Error responses are always `{"error":{"code","message","request_id"}}`. Internal errors, SQL errors and panics are logged with full detail and returned to the client only as a generic 500 with the request ID.

## Deploy (Render)

`render.yaml` is a Blueprint: Render dashboard → **New → Blueprint** → select this repo → enter `DATABASE_URL`, `SUPABASE_URL`, `SUPABASE_SERVICE_KEY` (`JWT_SECRET` is generated). Health check path is `/health`.
