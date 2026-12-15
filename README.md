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
make seed    # optional: demo barber + yoga studio with generated times
make dev     # http://localhost:7331 (live reload)
```

Other useful commands: `make help`.

Email: in development, emails are printed to the terminal (`MAIL_DRIVER=console`). Set `MAIL_DRIVER=smtp` and the SMTP settings to send through the free-tier service; those sends use the real quota.

| Service | URL |
|---|---|
| App (live reload) | http://localhost:7331 |
| App (direct) | http://localhost:8080 |
| Health / readiness | `/healthz`, `/readyz` |
| Postgres | `localhost:5433` (user/pass `booking`) |
