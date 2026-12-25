# Booking app

A booking page for small businesses: appointments (one person at a time) and classes/events (many people per session), powered by one booking engine. Built with Go, HTMX, templ, Tailwind and PostgreSQL.

See [PLAN.md](PLAN.md) for the vision, rules and milestones.

## Requirements
- Go 1.25+
- Docker (for Postgres)
- make, curl

## Quick start
```sh
make setup   # builds tools, starts Postgres, generates code, runs migrations
make seed    # optional: demo barbers, yoga studio and turf with generated times
make dev     # http://localhost:7331 (live reload)
```

Other useful commands: `make help`.

## Deploy (Render + Supabase)
The repo is set up for [Render](https://render.com) through `render.yaml` (a Blueprint) and the `Dockerfile`.

1. Render → **New → Blueprint** → pick this repo. It creates the `booking-app` web service (Docker, free plan, Singapore).
2. When asked, set `DATABASE_URL` to the Supabase **Session pooler** URL (port 5432, ending in `?sslmode=require`). Don't use the direct `db.<ref>.supabase.co` host (IPv6 only) or the Transaction pooler on 6543 (breaks prepared statements and the job queue).
3. Deploy. Every push to `main` deploys again.

You don't need to set `PORT`, `BASE_URL` or `SESSION_SECRET`: the app reads Render's `PORT` and `RENDER_EXTERNAL_URL`, and the Blueprint generates the secret. Pending migrations run at startup (`MIGRATE_ON_START=true`). Set `BASE_URL` only when you add a custom domain.

In Supabase, turn off **Project Settings → Data API**, so tables in `public` are not exposed through its REST API.

Email, push notifications, alerts, backups and staging: see [docs/OPERATIONS.md](docs/OPERATIONS.md). Testing every feature by hand: [docs/TESTING.md](docs/TESTING.md). Social media accounts and promotion: [docs/Media.md](docs/Media.md). In development, emails are printed to the terminal.

| Service | URL |
|---|---|
| App (live reload) | http://localhost:7331 |
| App (direct) | http://localhost:8082 |
| Health / readiness | `/healthz`, `/readyz` |
| Postgres | `localhost:5433` (user/pass `booking`) |
