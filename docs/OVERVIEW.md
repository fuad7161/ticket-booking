# Booking App: Project Overview & Feature List

> Snapshot: **2026-12-24** · Status: **M1 to M5 ✅ · M6 code ✅ · open: accounts and servers ([OPERATIONS.md](OPERATIONS.md)), then the pilot**
> Source of truth for rules and decisions: [`PLAN.md`](../PLAN.md). This file is a quick overview and checklist.

**Legend:** ✅ done · ⬜ to do · 🔒 enforced by the database

---

## 1. What it is

A booking page for small businesses (barbers, tutors, therapists, yoga teachers, small event hosts).

- **Provider promise:** a working booking page in under 5 minutes.
- **Customer promise:** a confirmed booking in under 60 seconds, with no account (name + phone only).
- **System promise:** nobody is ever double-booked.
- **One engine, two presets:** *Appointments* (1 person at a time) and *Classes/events* (many per session). The provider never sees the word "mode".
- **Zero messaging cost in v1:** no SMS and no customer emails. Updates appear in the site, through optional web push, and through Call/WhatsApp links. Email is used only for provider account mail (Brevo free plan, budget-guarded).

### Not in v1
Online payments, separate staff logins, customer accounts, marketplace, SMS/WhatsApp API, customer emails, native apps.

### Success metrics
| Metric | Target |
|---|---|
| Sign-up → link shared | < 5 min |
| Open page → confirmed booking | < 60 s |
| Double bookings | **0** |
| 5xx errors | < 0.1% |
| Pilot providers active after 4 weeks | ≥ 60% |
| Messaging cost per booking | 0 |

---

## 2. Tech stack

| Layer | Choice |
|---|---|
| Language | Go 1.25 (tools pinned in `tools/go.mod`) |
| HTTP | `net/http` router, `http.CrossOriginProtection` for CSRF |
| UI | `templ` + HTMX + Tailwind (standalone CLI, no Node) |
| Database | PostgreSQL 16 (`btree_gist` exclusion constraints) |
| DB access | `pgx` + `sqlc` (no ORM), `goose` migrations embedded in the binary |
| Jobs | `river` v0.44.0 (jobs inserted in the booking transaction) |
| Auth | own `sessions` table in Postgres + bcrypt |
| Email (M4) | Brevo web API, `MAIL_DRIVER=console` in dev, `EmailBudget` guard |
| Push (M5) | Web Push (VAPID, `webpush-go`) |
| Time | `clock.Clock` interface (fake clock in tests) |
| Deploy (M6) | Single binary + Docker + managed Postgres |

---

## 3. Project layout

```
cmd/app/                 entry point: serve (+ job queue), migrate, seed
internal/booking/        THE engine: only code that writes bookings, booked_count, busy_blocks
internal/booking/bookingtest/  fixtures + AssertInvariants
internal/schedule/       rules → slots (DST-safe, idempotent), daily roll-forward job
internal/auth/           accounts, sessions, passwords
internal/business/       owner settings: services, hours, people
internal/notify/         inbox, web push, budgeted email (M4/M5, stub)
internal/server/         HTTP handlers + middleware (thin)
internal/store/          sqlc output; queries in store/queries/*.sql
internal/platform/       config, clock, phone (E.164), db (+ dbtest for isolated test schemas)
web/                     templ components, static assets (embedded), Tailwind source
migrations/              00001_init, 00002_core_schema, 00003_river, 00004_people_and_places, 00005_accounts, 00006_business_type
.github/workflows/ci.yml CI pipeline
```

Rule: `booking` and `schedule` never import `server`.

---

## 4. Data model

```
Provider ── Resource (one or more: a person or a place)
   │            └── BusyBlock (booked slots, sessions, time off)
   ├── Service ── AvailabilityRule (recurring open hours)
   │      └── Slot ── Booking ── Customer (per provider, by phone)
   └── AuditLog, Notification, PushSubscription, (EmailLog in M4)
```

| Table | Key points | Status |
|---|---|---|
| `providers` | unique slug, timezone, currency, contact phone | ✅ |
| `resources` | people or places that get booked, one or more | ✅ |
| `service_resources` | who or what does each service | ✅ |
| `services` | duration, buffer, capacity, max per booking, booking window, cancel cut-off, price, preset, archived_at | ✅ |
| `availability_rules` | weekday + local start/end + interval + valid from/until | ✅ |
| `slots` | 🔒 `0 ≤ booked_count ≤ capacity`, unique (service, start), settings snapshot | ✅ |
| `busy_blocks` | 🔒 exclusion constraint: no overlaps per resource | ✅ |
| `customers` | unique per provider + phone (E.164) | ✅ |
| `bookings` | status enum, unique code + idempotency key per provider, token hash, price/name snapshots | ✅ |
| `audit_log` | actor, action, entity, before/after JSON | ✅ |
| `notifications` | in-site inbox | ✅ (table) |
| `push_subscriptions` | web push endpoints | ✅ (table) |
| river tables | job queue | ✅ |
| `accounts`, `sessions` | business owners; only password and token hashes | ✅ |
| `email_log` | daily/monthly send count | ✅ |

### Booking status
```
confirmed ──► cancelled   (customer before cut-off / provider before start)
confirmed ──► attended    (check-in from 1h before start)
confirmed ──► no_show     (only after start)
attended ◄──► no_show     (correction within 7 days, audited)
```
Reschedule is not a status: it moves the booking to another slot of the same service, in one transaction.

---

## 5. Non-negotiable rules (quick reference)

1. Every booking change goes through `internal/booking`, in one transaction: lock resource → slots (ascending ID) → bookings.
2. The DB enforces invariants too (capacity CHECK, busy-block exclusion). Never remove them.
3. Every query is scoped by `provider_id`.
4. Use `clock.Clock`, never `time.Now()` in domain code. Store UTC, show provider time.
5. Never hard-delete services, slots or bookings. Anonymize customer PII.
6. Every state change writes an audit log entry.
7. Email: Brevo free plan only. No email per booking or per customer. Tests never use `brevo`.
8. Users never see internal words (mode, slot, capacity, idempotency).
9. Error messages are short, human and actionable.
10. Frontend: strict CSP (no inline JS/CSS, no `hx-on`), 422 for form errors, mobile-first (360px).

---

## 6. Feature checklist by milestone

### M0: Decisions (partly open)
- ✅ Guest booking, phone required, no email asked
- ✅ No SMS / no booking emails; in-site bell + web push + Call/WhatsApp
- ✅ Email = Brevo free plan, provider account mail only, budget 280/day (P2 stops at 224)
- ✅ UI: templ + Tailwind standalone
- ✅ v1 scope: one or more people or places per provider
- ⬜ Create Brevo account + API key; optional dev account
- ⬜ Authenticate sending domain (SPF/DKIM/DMARC)
- ✅ Max upcoming bookings per phone per provider: 3, the owner can change it
- ⬜ Payments: none, pay at venue
- ✅ Owners pay a monthly subscription per business; the first is free for 3 months (PLAN.md M6.5)
- ⬜ Confirm presets: Appointment (cap 1, max 1) / Ticket (cap 20, max 5)
- ⬜ Defaults: min notice 2h, max advance 60 days, cancel cut-off 24h, buffer 0
- ⬜ Group tickets: one code per booking
- ⬜ Confirm the state machine
- ⬜ Sketch the 8 key screens
- ⬜ Product name and domain

### M1: Foundation ✅ (2026-12-15)
- ✅ Repo, Go module, folder layout
- ✅ Env config with validation (all problems reported at once)
- ✅ Docker Compose Postgres (port 5433) + separate test DB
- ✅ goose migrations embedded (`app migrate up|down|status|reset`), sqlc, templ, Tailwind
- ✅ Base layout with HTMX, global error toast, 422 swaps
- ✅ `slog` logs, request IDs, panic recovery, timeouts, graceful shutdown
- ✅ CSRF (CrossOriginProtection), secure headers, strict CSP
- ✅ `Clock` interface + fake clock
- ✅ `dbtest.New(t)` isolated schema per test
- ✅ Makefile (setup, dev, build, test, test-race, test-stress, lint, generate, migrate, seed…)
- ✅ CI: generated-code check, lint, migrations up/reset/up, race tests, build
- ✅ `/healthz` and `/readyz`
- ⬜ CI green on a pull request (needs the repo pushed to GitHub)

### M2: Schema + booking engine ✅ (2026-12-16)
**Schema:** ✅ all tables in §4 (except `email_log`) · ✅ seed data: Karim's Barber (appointments), Sunrise Yoga Studio (classes + one-off workshop)

**Slot generator (`internal/schedule`)**
- ✅ Rules → slots for the next N days (idempotent)
- ✅ One-off manual slots (`AddSlot`)
- ✅ Rule change regenerates only empty future slots and reports conflicts
- ✅ Daily roll-forward job (river, 00:15 UTC + on start)
- ✅ Tests: DST forward/back, timezone offsets, overlapping rules, rule end dates

**Engine (`internal/booking`)**
- ✅ `Create`: idempotency, lock order, booking window, max per booking, capacity, busy-block check
- ✅ `Cancel`: customer cut-off vs provider, frees capacity and busy block
- ✅ `Reschedule`: atomic, deadlock-safe, same service only
- ✅ `CheckIn`, `MarkAttended`, `MarkNoShow`, audited corrections
- ✅ `CancelSlot` (sick day, returns affected bookings)
- ✅ `AddTimeOff`
- ✅ `Get`, `FindByCode`, `FindByManageToken`
- ✅ Booking codes (8 chars, no 0/O/1/I) + manage token (HMAC, only the hash stored)
- ✅ Typed errors mapped to friendly messages
- ✅ `CheckInvariants` + `bookingtest.AssertInvariants` in every engine test
- ✅ Concurrency: 100 goroutines on the last spot → exactly 1 wins
- ✅ Concurrency: Haircut 10:00 vs Beard trim 10:15 at once → exactly 1 wins
- ✅ Stress: 50/50 runs with `-race`

### M3: Walking skeleton ✅
- ✅ Public provider page `/{slug}` listing services
- ✅ Service page: next available days first, HTMX loads times per date
- ✅ "Spots left" + quantity picker (only if max per booking > 1)
- ✅ Wording: "Book this time" / "Get tickets"
- ✅ Call / WhatsApp buttons for the provider
- ✅ Customer form: name + phone, idempotency key, button disabled while submitting
- ✅ Confirmation: big code (QR for tickets), .ics with alarm + Google Calendar, copy link, "Send to myself on WhatsApp", screenshot hint
- ✅ "Save to this phone" → "My bookings" on the provider page
- ✅ "Find my booking" (phone + code, rate-limited)
- ✅ Manage page: status, provider messages, reschedule, cancel
- ✅ "Just taken" flow with nearest alternatives, form input kept
- ✅ Mobile-first, accessible forms

### M4: Provider self-serve ✅ (email postponed)
- ✅ Sign up / log in / log out (bcrypt, sessions, rate limits)
- ✅ `Mailer` (brevo + console), `EmailBudget` with P1 reserve, `email_log`
- ✅ Email verification (page goes live after verify, resend with cooldown)
- ✅ Password reset (single-use hashed token, 1h, neutral wording)
- ✅ Change password · ✅ change email + security notice
- ✅ Admin-assisted reset fallback
- ✅ Onboarding wizard: business → "What do you offer?" → first service → hours → "You're live!"
- ✅ Share tools: copy link, WhatsApp share, QR poster
- ✅ Dashboard setup checklist
- ✅ Services: create, edit, archive/unarchive
- ✅ Advanced settings (collapsed), preset switching
- ✅ Validation: capacity ≥ 1, max ≤ capacity, capacity ≥ booked
- ✅ Open hours editor (copy Monday to all)
- ✅ Session/event editor (recurring + one-off)
- ✅ Time off editor showing conflicting bookings
- ✅ "Future times only" warning + conflict list
- ✅ "View as customer"

### M5: Running the day ✅
- ✅ Today view with status chips · Week view
- ✅ Check in (tap / code / scan), no-show, corrections
- ✅ + Add booking (phone/walk-in)
- ✅ Provider cancel (booking / slot / day) + call list with Call/WhatsApp
- ✅ Search bookings by name or phone
- ✅ Call / WhatsApp on every booking row
- ✅ "Remind" button (pre-filled WhatsApp/SMS) + "Reminded ✓"
- ✅ "Tomorrow's reminders" list
- ✅ `Notifier` interface (InApp + WebPush)
- ✅ Bell icon with unread count, list, mark as read
- ✅ Events: new / cancelled / rescheduled booking
- ✅ Customer booking timeline
- ✅ Web push for providers and customers, service worker
- ✅ PWA manifest (needed for iPhone push)

### M6: Production-ready ✅ code · ⬜ accounts and servers
- ✅ Rate limits (booking, login, reset, manage, find-my-booking)
- ✅ Honeypot on forms, per-phone booking limit, block a phone number
- ✅ Email abuse protection (cooldowns, per-IP limits)
- ✅ Cross-provider authorization tests
- ✅ Input validation with HTMX error partials
- ✅ Privacy policy + terms, PII anonymization, CSV export
- ✅ Nightly invariant check with alert
- ✅ Admin tools (list providers, disable account, reset password, email usage)
- ✅ Backup and restore scripts, tested · ⬜ schedule them
- ✅ Errors to a webhook, logs on Render · ⬜ uptime check
- ✅ Multi-stage non-root Dockerfile, secrets in Render · ⬜ HTTPS + domain
- ✅ Playwright golden paths (`make e2e`) · ⬜ staging environment

### M7: Pilot ⬜
- ⬜ Onboard 5–10 real providers (mix of appointments and classes)
- ⬜ Watch 2–3 set up in person; note hesitations
- ⬜ Track setup time, bookings/week, no-shows, cancellations, errors
- ⬜ Weekly feedback → fix top 3 issues
- ⬜ Decide v2 priorities; ask about paying for automatic reminders

### Later (v2+)
Customer emails (opt-in) · provider daily summary · paid SMS/WhatsApp add-on · OTP phone verification · payments & deposits · waitlist · per-ticket codes · walk-in queue · customer accounts · recurring bookings · calendar sync · embeddable widget · reports · multi-language · marketplace

---

## 7. Engine API (built)

```go
// internal/booking — every call scoped by ProviderID
Create(ctx, CreateInput{ProviderID, SlotID, Customer, Quantity, IdempotencyKey, Via}) (Created, error)
Reschedule(ctx, RescheduleInput{ProviderID, BookingID, NewSlotID, Actor}) (Booking, error)
Cancel(ctx, CancelInput{ProviderID, BookingID, Actor, Reason}) (Booking, error)
CheckIn(ctx, providerID, code, actor) (Booking, error)
MarkAttended / MarkNoShow(ctx, providerID, bookingID, actor) (Booking, error)
CancelSlot(ctx, CancelSlotInput{ProviderID, SlotID, Actor, Reason}) ([]Booking, error)
AddTimeOff(ctx, providerID, start, end, note, actor) (int64, error)
Get / FindByCode / FindByManageToken
CheckInvariants(ctx, db) ([]string, error)

// internal/schedule
SyncService(ctx, providerID, serviceID, actor) (Result, error)
AddSlot(ctx, providerID, serviceID, start, actor) (Slot, error)
SyncAll(ctx, log)   // daily river job
```

### Errors → what the customer sees
| Error | Message |
|---|---|
| `ErrSlotFull` / `ErrTimeTaken` | "Sorry, that time was just taken. Here are the nearest free times." |
| `ErrTooFewSpots` | "Only 3 spots left. Want to book 3?" |
| `ErrTooLate` / `ErrTooEarly` | "Bookings for this time closed 2 hours before start." / "Booking opens 60 days ahead." |
| `ErrCancelClosed` | "Online cancellation closed 24h before. Please call {phone}." |
| `ErrTooMany` | "You can book up to 5 at a time." |
| `ErrSlotUnavailable` | "This time is no longer offered. Here are the nearest free times." |
| `ErrInvalidTransition` | (provider) "This booking is already cancelled." |
| `ErrCheckInNotOpen` / `ErrNotStarted` / `ErrCorrectionClosed` | (provider) "Check-in opens 1 hour before." / "…once it has started." / "…within 7 days." |

---

## 8. HTTP routes (current)

| Route | Purpose |
|---|---|
| `GET /` | Home page |
| `GET /healthz` | Process is up |
| `GET /readyz` | DB answers a query |
| `GET /static/…` | Embedded static assets |
| `GET /{slug}` | A business's page: services, "My bookings" |
| `GET /{slug}/services/{id}?date=` | Pick a time (HTMX: only the picker) |
| `GET, POST /{slug}/services/{id}/book` | Your details → book |
| `GET, POST /{slug}/find` | "Find my booking" (phone + code, rate-limited) |
| `POST /{slug}/my-bookings` | Current state of the bookings saved on this phone |
| `GET /b/{token}` | One booking: confirmation, status, updates |
| `GET /b/{token}/calendar.ics` | Calendar file with a 2h alarm |
| `GET, POST /b/{token}/move` | Move to another time |
| `POST /b/{token}/cancel` | Cancel |

---

## 9. Commands

| Command | What it does |
|---|---|
| `make setup` | First-time setup: tools, Docker Postgres, codegen, migrations |
| `make dev` | Live reload at http://localhost:7331 (app on :8082) |
| `make seed` | Demo data (two barber shops, a yoga studio, a turf); safe to re-run |
| `make generate` | templ + sqlc + Tailwind (commit the output) |
| `make test` / `make test-race` / `make lint` | Tests and linting |
| `make test-stress` | Engine + generator, `-race -count=50` (~35 min, before closing a milestone) |
| `make migration name=add_x` → `make migrate` | New migration |

DB tests need `TEST_DATABASE_URL` in `.env`, for example `postgres://booking:booking@localhost:5433/booking_test?sslmode=disable` (the local Docker database, never a real one). Without it they are skipped.

---

## 10. Definition of Done (every change)

- [ ] `make test` passes; `go vet` and `staticcheck` clean
- [ ] Every query scoped by `provider_id`
- [ ] Every state change writes an audit entry
- [ ] Happy, error and empty states exist; error messages are human
- [ ] Works at 360px width
- [ ] No new setting without a sensible default

---

## 11. Top risks

| Risk | Mitigation |
|---|---|
| No automatic reminders → more no-shows | .ics alarm, push reminder, one-tap "Remind" via WhatsApp |
| Customer loses booking link | "My bookings" in browser, "Find my booking", provider lookup by phone |
| Fake bookings | Phone validation, per-phone limits, rate limits, honeypot, block numbers |
| Email quota used up | Account mail only, budget guard with P1 reserve, cooldowns, 80% alert |
| Push not available (iPhone without install) | Push is only an extra; core flow never depends on it |
| Timezone/DST bugs | Wall-clock generation, fake clock, DST tests |
