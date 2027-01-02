# Booking App: Plan, Workflow and TODOs

**Stack:** Go + HTMX + PostgreSQL · **Status:** M1 to M5 done, M6 code done · next: accounts and servers (docs/OPERATIONS.md), then M7 (pilot) · **Last review:** 2026-12-24

---

## 0. At a glance

> **A small business gets a booking page in under 5 minutes. Their customers book in under 60 seconds. Nobody is ever double-booked.**

- One booking engine handles both **appointments** (haircut, consultation) and **tickets** (yoga class, workshop, small event).
- The provider never has to pick a "mode". They answer plain questions such as *"How many people can book the same time?"*, and the system sets itself up from the answers.
- Customers don't need an account. They pick a time, enter their name and phone number, and they're done.
- **Zero messaging cost in v1.** There's no SMS. Updates appear inside the website, and provider and customer can always tap to **call or WhatsApp** each other directly.
- **Email is used carefully.** A free-tier email service sends only a few important **provider account emails** (verify email, reset password), and a budget guard keeps it under the free limit. Customers get no emails in v1.

---

## 1. Vision

### The problem
Small service businesses (barbers, tutors, therapists, yoga teachers, small event hosts) take bookings over phone calls, WhatsApp and paper notebooks. That leads to double bookings, forgotten appointments, no-shows, and hours spent replying to "is 5pm free?".

### Who it's for
| User | What they want | What they hate |
|---|---|---|
| **Provider** (business owner, usually on a phone) | A link to share, a clear list of today's bookings, fewer no-shows | Long setup, confusing settings, double bookings |
| **Customer** (the end user) | See free times, book fast, get a confirmation, cancel easily | Creating accounts, long forms, uncertainty ("did it go through?") |

### Our promise (product principles)
1. **Ready in 5 minutes.** Sign up → add a service → set hours → share the link.
2. **Three steps for customers.** Pick a time → enter details → done.
3. **Never wrong.** No double bookings and no lost bookings, even when two people click at the same moment.
4. **Plain language.** Users never see words like *mode*, *slot*, *capacity* or *idempotency*.
5. **Smart defaults.** Every setting has a sensible default. "Advanced" is optional.
6. **Mobile first.** Both providers and customers mostly use phones.

### Non-goals for v1
Online payments, separate staff logins, customer accounts, marketplace or search, **SMS/WhatsApp messages and booking emails to customers (cost or free-tier limits)**, and native apps. *(Billing owners for the site was on this list until 2026-12-25; see M6.5.)*

### How we'll know it works (success metrics)
| Metric | Target |
|---|---|
| Provider time from sign-up to sharing the link | < 5 minutes |
| Customer time from opening the page to a confirmed booking | < 60 seconds |
| Double bookings | **0**, always |
| Booking page errors (5xx) | < 0.1% of requests |
| Pilot providers still active after 4 weeks | ≥ 60% |
| No-show rate for pilot providers | lower than their baseline |
| Messaging cost per booking | **0** |

---

## 2. How it works (plain language)

### What users see vs. what the system calls it
| Users see | Internal name | Meaning |
|---|---|---|
| Business page | Provider | The business and its public page `/{slug}` |
| Service | Service | Something bookable: "Haircut", "Saturday Yoga" |
| Open hours | AvailabilityRule | Repeating times you are bookable |
| Time off | AvailabilityException / busy block | Holidays, breaks, blocked times |
| Time / session | Slot | One bookable start time |
| Spots per time | `capacity` | How many people can book the same time |
| Max per booking | `max_per_booking` | How many tickets one person can take |
| Booking / ticket | Booking | One customer's reservation (can be several tickets) |
| Booking code | `code` | Short code shown at the venue, as a QR in ticket style |

### Two presets, one engine
The **mode** is only a preset that fills in settings. The engine never checks the mode. It only reads the settings.

| Setting (plain label) | Appointment preset (default) | Ticket preset |
|---|---|---|
| Spots per time (`capacity`) | 1 | 20 |
| Max per booking (`max_per_booking`) | 1 | 5 |
| Start times | Every *duration* within open hours (for example 9:00, 9:30, 10:00) | Fixed session times (for example "every Tue 18:00") or one-off dates |
| Blocks your calendar (`reserves_time`) | Only once someone books | As soon as the session is created |
| Customer button | "Book this time" | "Get tickets" |

**Change from the first draft:** the separate `slot_source` setting is gone. Both presets use the **same generator**: recurring rules plus optional one-off times. A weekly yoga class is a rule ("Tue 18:00–19:00, one session"). A haircut is a rule ("Mon–Fri 9:00–17:00, every 30 min"). One-off events are manual slots. So providers can repeat a class instead of creating it by hand every week.

### The "one person can't be in two places" rule (important)
Whatever gets booked is a **resource**: a barber, a doctor, a chair, a room, a turf. A business has one or more. A barber offering *Haircut (30 min)* and *Beard trim (15 min)* must not get a haircut at 10:00 **and** a beard trim at 10:15. Per-slot capacity alone does **not** prevent this, so the first draft had a hidden double-booking bug.

**The rule:** a slot occupies its resource for `[start, end + buffer)`. A resource can only be busy with **one slot at a time**, and that slot can hold up to `capacity` people.

- Group class: one slot with 20 spots, and the teacher is busy for that hour.
- Haircut: one slot with 1 spot. Overlapping start times (10:00, 10:15) disappear once one of them is booked.
- Time off and breaks go into the **same busy table**, so they block bookings automatically.
- This is enforced **in the database** with an exclusion constraint (see §6), not only in Go code.
- Several barbers or turfs are several resources, each with its own times. Two barbers can work at once; neither can do two things at once.

### Several people or places *(built 2026-12-23, moved up from v2)*
Three plain questions cover every business we support:

| Question | Internal name |
|---|---|
| **Who or what gets booked?** (Karim, Rahim · Turf A) | `resources` |
| **Which of them do this service?** | `service_resources` |
| **How many customers at the same time, for each one?** | `capacity` |

- Customers see one list of times and pick **"Any available"** (default) or a name. With one person or place, they see no choice.
- "Any available" takes whoever is free and has the fewest bookings that day. A group always stays with one person or place.
- Hours belong to a service and apply to everyone who does it. One person can have their own hours instead (`availability_rules.resource_id`). Time off is per person or place.
- **Never raise `capacity` to stand for more staff.** One busy barber would then block the whole shop.

| Business | How it is set up |
|---|---|
| Barber with N chairs | N people, spots 1 |
| Doctor, by appointment | 1 person, spots 1 |
| Doctor's evening session | 1 person, one session, spots 30 (no serial numbers yet) |
| Turf (football, cricket…) | each turf is a place; each game and length is a service |
| Yoga class, workshop | 1 person, spots 20 |

**Doesn't fit, on purpose:** hotels and multi-day rentals (nights, not times), numbered seats, bookings that need two things at once (doctor + operating room, a full field that also splits in halves), restaurants (matching group size to tables).

---

## 3. User journeys (the story we're building)

### A. Provider: first 5 minutes
1. **Sign up** with email and password → one **verification email** ("Confirm your email" link). They can continue setting up straight away; the public page goes live once the email is confirmed (this stops fake accounts). If they forget the password later, they get a **reset email**.
2. **"About your business"**: name, **business phone number (required, shown on the public page with Call / WhatsApp buttons)**, link (`yourapp.com/karims-barber`, auto-suggested from the name), timezone (auto-detected from the browser), currency.
3. **"What do you offer?"** shows two big cards:
   - **"Appointments: one person at a time"** (selected by default)
   - **"Classes or events: many people per session"**

   The choice only selects the preset. The provider never sees the word "mode".
4. **First service**: name, duration, price (optional, "Free" if empty).
5. **Open hours**: pre-filled Mon–Fri 9:00–17:00, adjustable with simple toggles. For a class, the provider enters session times instead.
6. **Confirm the email**, if that isn't done yet: the page waits and moves on by itself. Then the **"You're live!"** screen: share on WhatsApp · copy link · print a poster · "View as customer".
7. Someone who stops halfway comes back to the step that is open. The dashboard shows only that one next step, until customers can book.

### B. Customer: booking in 60 seconds
1. Opens the link, sees the business and its services, then taps one.
2. Sees the **next available days** right away (no empty calendar) and taps a time.
   *Tickets:* sees "12 spots left" and picks a quantity (shown only if max per booking > 1).
3. Enters name and **phone number** (required) and taps **Confirm**.
4. **Confirmation page**: booking code (QR for tickets) and the provider's **Call / WhatsApp** buttons. Because no email or SMS is sent, this page helps the customer keep the booking:
   - **"Add to calendar"** (.ics with a built-in alarm 2h before, or a Google Calendar link). The phone's own calendar reminds them for free.
   - **"Save to this phone"**: the booking is remembered in the browser and appears under **"My bookings"** on the provider's page next time.
   - **"Get updates on this phone"** (optional): browser push notifications, which are free.
   - Big code + "Take a screenshot" hint + copy manage link + "Send to myself on WhatsApp" (opens WhatsApp with the link pre-filled, free).
5. If the time was taken while they were typing: *"Sorry, someone just booked that time. Here are the nearest free times:"* followed by alternatives. Nothing they typed is lost.

### C. Customer: change of plans
- Opens the booking from **"My bookings"** on the provider's page, from the saved link, or with **"Find my booking"** (phone number + booking code) → **Reschedule** (pick a new time, done in one step) or **Cancel**.
- The booking page shows the latest status and any message from the provider ("Cancelled by Karim: sorry, I'm sick today").
- Can't do it online, or wants to talk? Tap **Call** or **WhatsApp** to reach the provider.
- After the cancellation cut-off the page says: *"Online cancellation closed 24h before. Please contact {business} at {phone}."*

### D. Provider: a normal day
- **Today** screen: bookings by time, with name, service, tickets and status.
- At the visit: **Check in** (or scan or type the code for tickets) → status **Attended**. Afterwards, unmarked visits can be marked **No-show**.
- Phone call or walk-in: **+ Add booking** uses the same engine and the same rules.
- New booking arrives → the **bell icon** on the dashboard shows a count (+ a browser push notification if they turned it on).
- Before a visit: tap **"Remind"** next to a booking. WhatsApp (or the SMS app) opens with a ready-made message: *"Hi Rahim, reminder: Haircut tomorrow at 10:00. Reply if you can't come."* It's sent from the provider's own phone, so the platform pays nothing.
- Sick day: **Cancel this day / session** with a reason. Each customer's booking page shows the cancellation, push subscribers get notified, and the provider gets a **call list** with Call / WhatsApp buttons (pre-filled message + rebook link) to inform everyone.

---

## 4. Tech stack (decisions made)

| Layer | Choice | Why |
|---|---|---|
| Language | Go 1.25 (tools pinned in `tools/go.mod` to versions that support 1.25) | Usual stack |
| Router | Standard `net/http` (Go 1.22+ routing) | Enough for this app, no dependency |
| CSRF | Go 1.25 `http.CrossOriginProtection` (Sec-Fetch-Site / Origin headers) | No tokens in forms, built into the standard library |
| Templates | **`templ`** | Type-safe components, good fit for HTMX partials |
| Frontend | HTMX + a little Alpine.js only where needed (date picker, quantity) | No SPA |
| CSS | **Tailwind (standalone CLI, no Node)** | Full control over mobile UI. Pico is the fallback if speed matters more |
| Database | PostgreSQL 16 | Transactions, row locks, exclusion constraints (`btree_gist`) |
| DB access | `pgx` + `sqlc` | Type-safe SQL, no ORM |
| Migrations | `goose` (SQL files, embedded in the binary) | Simple |
| Auth | Own `sessions` table in Postgres + bcrypt | Fits server-rendered HTMX, no extra library |
| Background jobs | `river` | **Jobs are inserted in the same transaction as the booking** (`InsertTx`), so a notification is never lost or sent for a rolled-back booking |
| Notifications (v1) | **In-site only, zero cost:** a `notifications` table + bell icon (HTMX polling every 30s), optional browser **Web Push** (`webpush-go`, VAPID keys, free) | No per-message cost |
| Contact | `tel:` and `wa.me` click-to-chat links with pre-filled text | Free; uses the user's own phone |
| Phone numbers | `nyaruka/phonenumbers`, stored in E.164, default country from the provider | Reliable matching and links |
| Email | **Brevo** free plan (300 emails/day) over its web API (`BREVO_API_KEY`), behind a `Mailer` interface. In dev, `MAIL_DRIVER=console` prints emails to the terminal (no quota used); `MAIL_DRIVER=brevo` sends through the free tier. **Every send goes through an `EmailBudget` guard** (see §6) | Account emails only, kept under the free limit |
| Paid channels (later) | A `Notifier` interface (in-app and push now; customer email/SMS/WhatsApp API later) | Add channels without touching the engine |
| Time | A `Clock` interface injected everywhere | Testable booking windows, cut-offs, reminders |
| Deploy | Single binary + Docker + managed Postgres | Easy to run |

These are recommendations; change them in the Phase 0 decisions if needed.

---

## 5. Main entities

```
Provider ── Resource (one or more: a person or a place)
   │            │
   │            └── BusyBlock (time a resource is occupied: booked slots, events, time off)
   │
   ├── Service ── AvailabilityRule (recurring)
   │      │
   │      └── Slot ── Booking ── Customer (scoped to the provider)
   │
   └── AuditLog, Notification, PushSubscription
```

- **Provider**: account, business name, slug, timezone, currency, contact phone (shown on cancel-closed pages)
- **Resource**: provider_id, name, archived_at. A person or place that gets booked; at least one per provider
- **ServiceResource**: which resources do which service
- **Service**: name, description, price_minor (integer, for example cents), duration, buffer_after, capacity, max_per_booking, reserves_time, min_notice, max_advance, cancel_cutoff, preset (only for UI display), archived_at
- **AvailabilityRule**: service_id, resource_id (empty: everyone who does the service), weekday, start/end local time, interval, valid_from/valid_until
- **Slot**: service_id, resource_id, start/end (UTC), capacity, booked_count, status (`open | closed | cancelled`), origin (`rule | manual`)
- **BusyBlock**: resource_id, `during tstzrange`, kind (`slot | time_off`), slot_id nullable. Has an **exclusion constraint**: no two blocks on the same resource may overlap
- **Booking**: slot_id, customer_id, quantity, status, code, manage_token_hash, idempotency_key, **price snapshot + service name snapshot**, cancelled_by, cancel_reason, created_via (`online | provider`)
- **Customer**: provider_id, name, **phone (E.164, required)**, email (optional, unused in v1). Deduplicated per provider by phone
- **AuditLog**: actor, action, entity, before/after JSON, timestamp
- **Notification** (in-site inbox): recipient (provider, or a booking for the customer), kind (`new_booking | cancelled | rescheduled | reminder…`), booking_id, message, read_at, created_at
- **PushSubscription**: provider_id or booking_id, endpoint, keys, created_at (deleted when the browser rejects it)
- **Provider** also has a logo and optional details for customers (M6.7), account_id (an owner can have several), plan (`none | unpaid | trial | paid`) and open_until
- **SubscriptionPayment**: provider_id, months, amount, reference (the bKash/Nagad transaction ID), status (`pending | confirmed | rejected`). Money an owner says they sent; the operator decides
- **EmailLog**: to (hashed), kind (`verify | reset | …`), priority, status (`sent | failed | skipped_budget`), sent_at. Used to count today's and this month's sends

---

## 6. Rules that keep the system stable

### Correctness
1. **No overbooking.** Every booking change runs in one transaction that locks the resource row and then the slot (`SELECT ... FOR UPDATE`), always in that order, so reschedules can't deadlock. The DB also has `CHECK (booked_count <= capacity)` and `CHECK (booked_count >= 0)`.
2. **No double-booking the person.** `busy_blocks` has `EXCLUDE USING gist (resource_id WITH =, during WITH &&)`. If Go code ever gets it wrong, the database still refuses.
3. **Idempotency.** Every booking form carries a key generated when the form renders. `UNIQUE (idempotency_key)` on bookings. A retry returns the **existing** booking instead of an error.
4. **One way in.** Every booking, whether online, by the provider, or a walk-in, goes through `booking.Create`. No handler writes the booking tables directly.
5. **booked_count is checked.** The engine is the only code that changes it. A nightly job (and every test) checks `booked_count == SUM(quantity of active bookings)` and alerts on any mismatch.

### Time
6. **Store UTC and display in the provider's timezone**, always labelled ("10:00 Dhaka time") when the customer's timezone differs.
7. **Generate slots from local wall-clock times.** On DST days, skip times that don't exist and use the first occurrence of repeated times. This is covered by tests.
8. **Slot generation horizon ≥ the longest `max_advance`**, rolled forward daily by a job.

### Change safety
9. **Settings changes apply to future slots only.** Booked slots are never changed or deleted by regeneration. Slots that conflict after a change are listed for the provider to resolve.
10. **Capacity can never go below what's already booked.** The UI explains why.
11. **Never hard-delete** services, slots or bookings; archive them. *Exception:* personal data is **anonymized** on a deletion request (privacy law), and booking rows stay for history.
12. **Prices and service names are copied onto the booking**, so later edits don't rewrite history.

### Status state machine
```mermaid
stateDiagram-v2
    [*] --> confirmed
    confirmed --> cancelled : customer (before cut-off) / provider (any time before start)
    confirmed --> attended : provider check-in (from 1h before start)
    confirmed --> no_show : provider (only after start)
    attended --> no_show : correction (within 7 days, audited)
    no_show --> attended : correction (within 7 days, audited)
    cancelled --> [*]
```
- `used` from the first draft is renamed to **`attended`** because the word fits both appointments and tickets.
- Corrections between attended and no-show are allowed because real people mis-tap. Every correction is written to the audit log.
- Reschedule is **not** a status. It moves the booking to a new slot inside one transaction (lock the resource, then both slots in ID order). It respects the same rules as Create.

### Security & privacy
13. Every table carries `provider_id`, and every query is scoped by it. Tests try to read another provider's data and must fail.
14. Booking code: short and human-friendly (8 chars, no `0/O/1/I`), unique per provider. Manage link: a separate 32-byte random token, **only its hash is stored**.
15. CSRF on all forms, rate limits on public and login endpoints, and a honeypot on the booking form.

### Email budget (free tier, use carefully)
16. **Only these emails exist in v1**, and all of them go to providers:

    | Email | Priority | When | Expected volume |
    |---|---|---|---|
    | Password reset | **P1, critical** | User asks for it | Rare |
    | Verify email | P2 *(anyone can cause these, so they may not use what resets need)* | Once at sign-up (+ resend) | 1 per new provider |
    | Account/security notice (email or password changed) | P2 | On change | Rare |

    Customer booking emails, provider booking alerts and reminders are **not** emailed; they use the in-site bell and push instead.
17. **Budget guard:** `EmailBudget` counts today's and this month's sends from `email_log` and compares them to `EMAIL_DAILY_LIMIT` / `EMAIL_MONTHLY_LIMIT` (set these just below your plan's real limits).
    - The last **20% of the limit is reserved for P1**: P2 emails stop at 80%.
    - When the limit is reached, nothing is sent and the send is logged as `skipped_budget`. The user sees *"We couldn't send the email right now. Please try again later."* and the admin gets an alert.
18. **Nobody can burn the quota.** Each reset or verify email has a cooldown per account (1 per 10 min, max 5/day), a limit per IP, and the honeypot. The reset form always says "If this email exists, we sent a link", so it can't be used to discover accounts, and an unknown email sends nothing.
19. **Sent through the job queue** (river) with limited retries, so a slow email service never slows a page down and a failed send doesn't retry forever.

---

## 7. Booking engine spec (the core)

```go
// internal/booking (as built in M2). Every call is scoped by ProviderID.
Create(ctx, CreateInput{ProviderID, SlotID, AnyResource, Customer, Quantity, IdempotencyKey, Via}) (Created{Booking, ManageToken, Replayed}, error)
Reschedule(ctx, RescheduleInput{ProviderID, BookingID, NewSlotID, AnyResource, Actor}) (Booking, error)
Cancel(ctx, CancelInput{ProviderID, BookingID, Actor, Reason}) (Booking, error) // customer via token, or provider
CheckIn(ctx, providerID, code, actor) (Booking, error)                          // → attended
MarkAttended / MarkNoShow(ctx, providerID, bookingID, actor) (Booking, error)  // incl. corrections
CancelSlot(ctx, CancelSlotInput{ProviderID, SlotID, Actor, Reason}) (affected []Booking, error) // sick day
AddTimeOff(ctx, providerID, resourceID, start, end, note, actor) (id, error)
Get / FindByCode / FindByManageToken                                            // lookups
OpenTimes(ctx, svc) / MoveTimes(ctx, svc, booking) ([]OpenTime, error)          // free times to show (M3); no locks, Create decides
ManageToken(ctx, providerID, bookingID) (token, error)                          // the link again, after phone + code (M3)
CheckInvariants(ctx, db) ([]string, error)                                      // tests + nightly job (M6)

// internal/schedule
SyncService(ctx, providerID, serviceID, actor) (Result{Created, Reopened, Updated, Closed, Blocked, Conflicts}, error)
AddSlot(ctx, providerID, serviceID, resourceID, start, actor) (Slot, error)                 // one-off time
SyncAll(ctx, log)                                                               // daily roll-forward (river job)
```

**Create transaction:**
1. If the idempotency key already exists, return that booking.
2. Lock the resource, then the slot.
3. Check: slot open · inside the booking window (min_notice / max_advance) · `quantity ≤ max_per_booking` · `booked_count + quantity ≤ capacity`.
4. If this is the slot's first booking and it doesn't reserve time yet, insert its BusyBlock. The exclusion constraint rejects overlaps.
5. Upsert the customer, insert the booking (code, token hash, snapshots), and increment `booked_count`.
6. Insert the provider's in-site notification, enqueue push and reminder jobs **in the same transaction** (river `InsertTx`), and write the audit log entry.
7. Commit.

**Implementation notes (M2):**
- **One lock order everywhere:** resource row → slots (ascending ID) → booking rows. Cancel, Reschedule, attendance, CancelSlot and the slot generator all use it, so nothing can deadlock (tested with concurrent swap-reschedules).
- **Online vs provider bookings:** the booking window and max per booking apply to customers (online). The provider (phone call, walk-in) may book until the slot *ends*. Capacity and the busy-block rule apply to everyone.
- **Reschedule** moves to a time of the **same service** only. Leaving the old time follows the cancel rules (customer cut-off); taking the new one follows the Create rules. The old time is freed before the new one is reserved, so 10:00 → 10:15 works.
- **Manage token** = HMAC(server key, provider + idempotency key). Only its SHA-256 hash is stored; a retried submit gets the same link back.
- **Slots snapshot their settings** (`end_time`, `busy_until` = end + buffer, `capacity`, `reserves_time`), so service edits only reach future *empty* slots (the generator refreshes those).
- **Step 6:** the in-site notification rows are written now. Push/reminder jobs plug in through `booking.Hooks` (runs inside the transaction) in M5.
- **Busy blocks** are written only by `internal/booking`; the generator uses its exported `*Tx` helpers under the same lock.

**Implementation notes (people and places):**
- Every person or place has its own slot at a start time: unique (service, resource, start). The exclusion constraint did not change.
- `AnyResource` tries the people at that time one by one, **each in its own transaction**, so only one resource is locked at a time and nothing can deadlock.
- The generator locks all of the provider's resources in ID order.

**Implementation notes (M3):**
- **Links:** `/{slug}`, `/{slug}/services/{id}`, `/{slug}/services/{id}/book`, `/{slug}/find`; the secret link is `/b/{token}`. Its token is hidden in the access log, and its pages are never cached or indexed.
- **Default country** for phone numbers comes from the provider's own number, so there is no country setting.
- **The QR holds only the booking code** (what check-in needs), never the secret link.
- **If `SESSION_SECRET` changes,** old links keep working, but "Find my booking" gives older bookings a new link and the old one stops.
- First path parts the app uses (`static`, `signup`, `services`…) are reserved in `internal/business`. **Add new ones there** so no business can take them as its link.

**Errors are typed and map to friendly messages:**
| Error | Customer sees |
|---|---|
| `ErrSlotFull` / `ErrTimeTaken` | "Sorry, that time was just taken. Here are the nearest free times." |
| `ErrTooFewSpots` | "Only 3 spots left. Want to book 3?" |
| `ErrTooLate` / `ErrTooEarly` | "Bookings for this time closed 2 hours before start." / "Booking opens 30 days ahead." |
| `ErrCancelClosed` | "Online cancellation closed 24h before. Please call {phone}." |
| `ErrInvalidTransition` | (provider) "This booking is already cancelled." |
| `ErrTooMany` | "You can book up to 5 at a time." |
| `ErrSlotUnavailable` | "This time is no longer offered. Here are the nearest free times." |
| `ErrCheckInNotOpen` / `ErrNotStarted` / `ErrCorrectionClosed` | (provider) "Check-in opens 1 hour before." / "You can mark a no-show once it has started." / "This can only be changed within 7 days." |

Full list with comments: `internal/booking/errors.go`.

---

## 8. Development workflow (how we build)

### 8.1 Strategy: core first, then thin vertical slices
1. **Decide**, and write the decisions in this file.
2. **Build the engine with tests before any UI.** It is the part that must never be wrong.
3. **Build one end-to-end "walking skeleton"** with seeded data: public page → book → confirm → cancel. After that the product always works end-to-end, and every later step adds to something that runs.
4. **Add features in thin slices** (DB → engine → handler → screen → test), one per pull request.
5. **Run a pilot with real providers early** and let feedback choose priorities.

### 8.2 Folder layout
```
cmd/app/                 main.go (wires everything)
internal/platform/       config, clock, db pool + migrations, db/dbtest (isolated test schemas)
internal/booking/        engine: Create, Cancel, Reschedule… (no HTTP, no HTML)
internal/schedule/       slot generator, availability, DST handling
internal/auth/           sessions, passwords, reset
internal/notify/         Notifier interface, in-site inbox, web push, message templates, river workers
internal/store/          sqlc-generated code + queries/*.sql
internal/server/         handlers, middleware, routes (not `http`, to avoid clashing with net/http)
web/                     components/*.templ, static/ (embedded), styles/input.css (Tailwind source)
tools/                   go.mod pinning templ, sqlc, goose, staticcheck (built into bin/)
migrations/              goose SQL files
```
Rule: `booking` and `schedule` don't import `server`. Handlers stay thin and the logic lives in the domain packages.

### 8.3 Per-feature loop
1. Write the migration (if needed) → `make migrate`
2. Write the SQL query → `make sqlc`
3. Write the domain function **and its tests first** (use a fake `Clock` for anything time-based)
4. Write the handler and templ component, including the **loading, empty and error states**
5. Add an integration test for the flow
6. Check it on a phone-width screen
7. Tick the box in this file

### 8.4 Definition of Done (every pull request)
- [ ] Tests pass (`make test`), `go vet` and `staticcheck` are clean
- [ ] Every query is scoped by `provider_id`
- [ ] Every state change writes an audit log entry
- [ ] Happy, error and empty states exist, and error messages are human
- [ ] Works on a 360px-wide screen
- [ ] No new setting without a sensible default

### 8.5 Testing strategy
| Level | What | How |
|---|---|---|
| Unit | Generator, policies (window, cut-off, state machine) | Pure functions + fake clock, table-driven |
| DB integration | Engine against real Postgres | Docker Postgres, fresh schema per test package |
| Concurrency | 100 goroutines on the last spot → exactly 1 wins; overlapping services → no double-booked person | `errgroup` + invariant check after each test |
| Invariants | `booked_count` matches bookings, no overlapping busy blocks | Shared `assertInvariants(t, db)` helper |
| HTTP | Handlers, authz, CSRF, HTMX partials | `httptest` |
| End-to-end | 3 golden paths: onboard, book, cancel/reschedule | Playwright, run in CI before deploy |

### 8.6 Git & CI
- `git init`, protect `main`, short-lived branches, one slice per pull request.
- CI runs `go vet`, `staticcheck`, tests with Postgres, a `templ generate` / `sqlc` diff check (generated code must be committed), and a build.
- Migrations are forward-only. Every migration must be safe to run while the old binary is still serving.

---

# TODOs (by milestone)

Each milestone ends with something you can **demo**. Don't start the next one until its exit check passes.

## M0: Decisions *(1–2 days)*
Recommended answers are filled in. Change any you disagree with, then tick it.
- [x] v1 scope: **one or more people or places per provider** *(changed 2026-12-23: several barbers or turfs are too common to leave for v2)*
- [x] Customer accounts: **no**, guest booking. **Phone number required**, email not asked
- [x] Notifications: **no SMS, no booking emails in v1.** In-site bell + optional free web push + Call/WhatsApp links. *(decided 2026-12-15)*
- [x] Email: **free-tier service, provider account emails only** (verify + password reset), protected by the email budget guard (§6). *(decided 2026-12-15)*
- [x] Email service: **Brevo free plan**, **300 emails/day** for the whole account (resets daily, no rollover). Budget guard set to **280/day** (P2 stops at 224, the rest is reserved for password resets). No separate monthly cap (`EMAIL_MONTHLY_LIMIT=0`). *(decided 2026-12-15)*
- [ ] Create the Brevo account, generate an **API key** (`xkeysib-…`)
- [ ] Optional: a **second Brevo account for development**, so testing real delivery can never use production's 300/day
- [ ] Authenticate the sending domain in Brevo (SPF/DKIM records + DMARC) and use an address on it as `EMAIL_FROM`
- [x] Limit active bookings per phone number per provider: **3 upcoming**, the owner can change it
- [ ] Payments: **no**, pay at the venue. Price shown for information only
- [ ] Appointment preset: capacity 1, max 1, start every *duration*, reserves time when booked
- [ ] Ticket preset: capacity 20, max 5, fixed session times, reserves time on creation
- [ ] Default booking window: min notice **2h**, max advance **30 days** (was 60 until 2027-01-01)
- [ ] Default cancel cut-off: **24h** before start (provider can change it, 0 = any time)
- [ ] Default buffer between appointments: **0 min** (editable)
- [ ] Group tickets: **one code per booking** (admits the whole group); per-ticket codes in v2
- [ ] State machine as in §6
- [x] UI: `templ` + Tailwind standalone *(used in M1 setup)*
- [ ] Sketch the 8 key screens on paper: onboarding (3), public service page, booking form, confirmation, manage booking, Today
- [x] Pick a product name and domain: **BookMySerial**. Use the free `onrender.com` address for now; buy `bookmyserial.com` before businesses share links widely

**Exit check:** every decision above is ticked or changed, and the screen sketches exist.

## M1: Foundation ✅ *(done 2026-12-15)*
- [x] `git init`, `go mod init`, folder layout (§8.2)
- [x] Config from env with validation at startup (all problems reported at once). *Email and VAPID settings are added in M4/M5 when they're used; see `.env.example`*
- [x] Docker Compose: Postgres (port 5433) with a separate `booking_test` database. *(No Mailpit: email goes only through the free-tier service; dev prints emails to the terminal.)*
- [x] goose migrations embedded in the binary (`app migrate up|down|status|reset`), sqlc setup, `templ` + Tailwind build
- [x] Base layout with HTMX, global HTMX error handling (toast on 4xx/5xx, 422 swaps for form errors)
- [x] `slog` structured logs, request IDs, panic recovery, request timeouts, server timeouts, graceful shutdown
- [x] CSRF (CrossOriginProtection), secure headers + strict CSP
- [x] `Clock` interface (+ `clock.NewFake` for tests)
- [x] `dbtest.New(t)`: isolated, migrated schema per test (needed for M2 engine tests)
- [x] Makefile: `setup`, `run`, `dev` (live reload), `build`, `test`, `test-race`, `lint`, `generate`, `migrate*`, `migration`, `db-*`, `psql`. *`seed` moves to M2, once there are tables to seed*
- [x] CI pipeline (§8.6): generated-code check, lint, migrations up/reset/up, race tests, build
- [x] `/healthz` (process up) and `/readyz` (DB answers a query)

**Exit check:** `make dev` serves a page ✅ (verified locally). CI green on a pull request: ⏳ once the repo is pushed to GitHub.

## M2: Database schema + booking engine ✅ *(done 2026-12-16)*
Schema:
- [x] `providers` (unique slug, timezone, currency), `resources`
- [x] `services` (all fields in §5, `CHECK max_per_booking <= capacity`, `capacity >= 1`)
- [x] `availability_rules`, `slots` (`CHECK 0 <= booked_count <= capacity`, unique (service_id, start_time), index (service_id, start_time))
- [x] `busy_blocks` with `btree_gist` exclusion constraint
- [x] `customers` (unique per provider + phone in E.164)
- [x] `bookings` (quantity > 0, status enum, unique code per provider, idempotency_key unique per provider, token hash, snapshots)
- [x] `audit_log`, `notifications`, `push_subscriptions`, river tables (river v0.44.0, the newest that supports Go 1.25)
- [x] Seed script (`make seed`): one barber (appointments), one yoga studio (classes + one-off workshop)

Slot generator:
- [x] Rules → slots for the next N days (idempotent: running it twice creates nothing new)
- [x] One-off manual slots
- [x] Rule change → regenerate **only empty future slots**, and report the booked slots that now conflict
- [x] Daily roll-forward job (river periodic job, 00:15 UTC + on every start)
- [x] Tests: DST forward and back, timezone offsets, overlapping rules, rule end dates

Engine (§7):
- [x] `Create` with idempotency, locking order, window, max, capacity, busy-block check
- [x] `Cancel` (customer cut-off vs provider), frees capacity, removes the busy block when the slot empties (and it isn't `reserves_time`)
- [x] `Reschedule` (atomic, deadlock-safe ordering)
- [x] `CheckIn`, `MarkNoShow`, corrections with audit
- [x] `CancelSlot` (bulk, returns affected bookings)
- [x] Booking code + manage token generation
- [x] Typed errors (§7 table)
- [x] **Concurrency test:** 100 goroutines on the last spot → exactly 1 succeeds
- [x] **Concurrency test:** Haircut 10:00 and Beard trim 10:15 booked at the same moment → exactly 1 succeeds
- [x] Unit tests for every rule and every invalid transition
- [x] `assertInvariants` helper used by every engine test (`bookingtest.AssertInvariants`, wraps `booking.CheckInvariants`)

**Exit check:** `make test` passes 50 runs in a row (`-count=50 -race`) with no flaky failures. Run it with `make test-stress`. ✅ 50/50 with `-race` (2026-12-16).

## M3: Walking skeleton ✅ *(first real booking end-to-end, done 2026-12-23)*
Uses seeded providers; there's no provider UI yet.
- [x] Public provider page `/{slug}` listing services
- [x] Service page: next available days shown first, HTMX loads times for a chosen date
- [x] "Spots left" + quantity picker only when max_per_booking > 1
- [x] Wording adapts: "Book this time" / "Get tickets"
- [x] Provider's Call / WhatsApp buttons on the public and booking pages
- [x] Customer form: name + phone (validated, country default from provider) → confirm (idempotency key in the form, button disabled while submitting)
- [x] Confirmation page: big code (QR for tickets), add-to-calendar (.ics **with alarm** + Google link), copy link, "Send to myself on WhatsApp", screenshot hint
- [x] "Save to this phone": manage tokens kept in the browser → **"My bookings"** list on the provider's page
- [x] **"Find my booking"**: phone + booking code → manage page (rate-limited)
- [x] Manage page via secret link: view status + provider messages, reschedule, cancel
- [x] Friendly "just taken" flow with nearest alternatives, keeping the form input
- [x] Mobile-first layout, accessible forms (labels, focus, contrast)

**Exit check:** on a phone, book → close the browser → find the booking again → reschedule → cancel, with no help needed.

## M3.5: Several people or places ✅ *(done 2026-12-23)*
- [x] Migration: `service_resources`, own hours per person, slots per person; existing services linked automatically
- [x] Generator makes times for everyone who does the service; closes empty times when someone stops
- [x] "Any available" for booking and moving, sharing work fairly
- [x] Customer pages: choose a name or "Any available"; hidden for a business with one
- [x] Demo data: Two Chairs Salon (two barbers), Goal Box Turf (two turfs, three services)
- [x] Tests: two barbers overlap but a third booking can't, 40 customers for 3 barbers, retries, turfs, groups

---

## M4: Provider self-serve ✅ *(done 2026-12-24)*
**Email is built but off in production** until `MAIL_DRIVER=brevo` is set (docs/OPERATIONS.md). While it is off, a page is live as soon as it is set up, and a lost password is reset with `app reset-password EMAIL`.

- [x] **People and places:** add, rename, archive; tick who does each service; own hours and time off for each. Customers and forms show no choice until there is more than one
- [x] Sign up, log in, log out (bcrypt, sessions, rate-limited)
- [x] `Mailer` with two drivers: `brevo` (free tier, web API since 2026-12-24) and `console` (dev/tests, prints the email). `EmailBudget` counts every real send, including from dev, `EmailBudget` guard with P1 reserve, `email_log`, tests for the limits
- [x] Email verification (public page goes live after verifying; "Resend" button with cooldown)
- [x] Password reset by email (single-use token, expires in 1h, stored hashed; neutral wording)
- [x] Change password (logs out other devices)
- [x] Change email (+ security notice email, P2)
- [x] Admin-assisted reset as a last resort (if the quota is used up or email bounces): `app reset-password EMAIL`
- [x] Onboarding wizard (journey A): business → "What do you offer?" cards → first service → hours → "You're live!"
- [x] Share tools: copy link, WhatsApp share, printable QR poster
- [x] Dashboard setup checklist
- [x] Services: create (name, duration, price), edit, archive/unarchive (warns when future bookings exist)
- [x] "Advanced settings" (collapsed): buffer, booking window, cancel cut-off. Spots and max per booking show for classes only
- [x] Switching between "one at a time" and "group" applies preset values, which stay editable
- [x] Validation: capacity ≥ 1, max ≤ capacity, capacity ≥ booked (with an explanation)
- [x] Open hours editor (weekday × time ranges, HTMX partials, "copy Monday to all weekdays")
- [x] Session/event editor for the group preset (recurring + one-off)
- [x] Time off editor (holidays, breaks), which shows the existing bookings it conflicts with
- [x] "Changes affect future times only" warning + list of conflicts to resolve
- [x] "View as customer" button

**Exit check:** a friend who has never seen the app sets up a business and shares the link in under 5 minutes, without help.

- [x] **Type of business** first at setup (barber, doctor, turf, yoga, tutor, event, room, something else): every owner page then uses that type's words, usual length and usual hours *(2026-12-23)*

- [x] **How many places** on the service form: "2 football grounds, 5 badminton courts" from one number each *(2026-12-23)*

**Implementation notes (M4):**
- Places made from a number are ordinary resources named "Badminton 1", "Badminton 2". Turfs and rooms are asked for every service (new ones, or ones already there: a ground shared by two games is **one** resource, so it can't be booked twice). Barbers, doctors and teachers are asked once, on the first service.
- The type only picks words and starting values. The engine never reads it, and it can be changed any time under Business details. To add one: `internal/business/types.go` + `web/components/owner/words.go` (a test checks they match).
- `internal/auth`: bcrypt passwords; sessions in our own `sessions` table (only token hashes are stored, 30 days, extended while used). No `scs`: the table is all we need.
- `internal/business`: owner settings. One transaction per change with the provider row locked, an audit entry, then the generator updates the times.
- The business always comes from the session, never from the URL. `TestOwnersAreSeparate` tries every action on another business.
- A person's own hours **replace** the shared ones (they used to add to them).
- The generator writes in bulk: the database can be a long round trip away.
- Time off is all or nothing, never cancels bookings, and lists the ones in the way. Empty classes give way and come back when it is removed.
- A new class starts with one person ticked, and new people don't join classes: two would double the sessions.
- Links in emails open a page with a button: mail programs open links by themselves. Only hashes of the secrets are stored, and logs hide them.

## M5: Running the day ✅ *(done 2026-12-24)*
- [x] **Today** view (default dashboard screen): bookings by time, with status chips
- [x] Week view
- [x] Check in (tap or enter/scan code) → attended. Mark no-show. Corrections
- [x] + Add booking (phone/walk-in) through the same engine
- [x] Provider cancel with reason (single booking, whole slot, whole day) → status shown on each customer's booking page + a **call list** with Call / WhatsApp buttons (pre-filled message + rebook link)
- [x] Search bookings by name or phone
- [x] Call / WhatsApp buttons on every booking row
- [x] **"Remind" button**: opens WhatsApp / SMS app with a pre-filled reminder (sent from the provider's own phone); "Reminded ✓" mark so they know who's done
- [x] "Tomorrow's reminders" list: everyone booked for tomorrow, one tap each

In-site notifications:
- [x] `booking.Hooks`: the engine writes the in-site news, `notify.Hooks` adds web push; paid channels plug in there later
- [x] Provider **bell icon** with unread count (HTMX polling), notification list, mark as read
- [x] Events: new booking, cancelled by customer, rescheduled by customer
- [x] Customer booking page shows a timeline of updates from the provider (cancelled, moved, message)
- [x] Optional **web push** for providers (new bookings) and customers (changes + reminder 2h before): service worker, subscribe/unsubscribe, remove dead subscriptions
- [x] Make the site installable (PWA manifest) so push also works on iPhone (iOS needs "Add to Home Screen")

**Exit check:** run a full simulated day for both seeded providers, including a sick-day cancellation where every affected customer is reached by call list or push.

**Implementation notes (M5):**
- "Cancel day" is one transaction: it cancels, then blocks what is left as time off called "Day cancelled". A session where someone already checked in is only closed.
- A day's time can be cancelled per person or for everyone. The call list is worked out from the bookings, so it can be opened again.
- Push says what happened, never what a message says: it shows on a locked screen.
- The bell asks every 30 seconds. Opening a booking marks its news as read.
- Not tried on real phones yet: push delivery through Google/Apple, and scanning with the camera (typing the code always works).

## M6: Production-ready *(code done 2026-12-24; accounts and servers open)*
Security & abuse:
- [x] Rate limiting: public booking, login, reset, manage-link pages
- [x] Honeypot on the booking form (captcha such as Turnstile only if bots appear)
- [x] Limits: max upcoming bookings per phone number per provider (configurable)
- [x] Provider can **block a phone number** (fake or abusive bookings)
- [x] Rate-limit "Find my booking" (phone + code) against guessing *(done in M3: 10 failed tries per phone number, 30 per visitor, each 15 min)*
- [x] Email abuse protection: per-account cooldowns, per-IP limits, honeypot on sign-up and reset forms (§6 rule 18)
- [x] Authorization tests: provider A can never read or change provider B's data
- [x] Input validation everywhere, with HTMX error partials

Privacy & legal:
- [x] Privacy policy + terms pages
- [x] Data retention: anonymize customer personal data on request and after N months of inactivity
- [x] Provider can export bookings (CSV)

Operations:
- [x] Graceful shutdown, DB pool limits, timeouts on everything
- [x] Nightly invariant check job (`booked_count`, overlaps) with an alert on failure
- [x] Minimal admin tools (CLI or protected page): list providers, disable an abusive account, reset a provider's password
- [ ] Automated Postgres backups + **a tested restore**: `scripts/backup.sh` and `restore.sh` work and were tested on a throwaway database. **Open:** schedule the backup, practise on the real one
- [x] Error monitoring: errors go to a Slack/Discord webhook (`ALERT_WEBHOOK_URL`); logs are collected by Render
- [ ] Uptime check on `/healthz` *(needs an account at an uptime service)*
- [x] Email usage on the admin page (today / this month vs. limit) + an alert at 80% and when emails are skipped

Deploy:
- [x] Multi-stage Dockerfile (small, non-root image) *(distroless, `render.yaml` Blueprint for Render)*
- [x] Production config and secrets management
- [ ] HTTPS + domain (also required for web push and service workers)
- [ ] Staging environment matching production. Migrations run on staging first
- [ ] Playwright golden paths run against staging before each release: `make e2e` passes locally. **Open:** needs the staging site

**Exit check:** restore yesterday's backup into staging and everything works. A release can go out with zero downtime.

## M6.5: Subscriptions *(code done 2026-12-25; price and number open)*
**What an owner pays for:** one business = one type (yoga, turf…) = one page = one subscription. Services, people and bookings inside it are unlimited.

| | Rule |
|---|---|
| First business | Free for 3 months, then the monthly price |
| Every other business | The monthly price from the start. Its page opens after the first payment; it can be set up meanwhile |
| Price | The same for each, `SUBSCRIPTION_PRICE` (default BDT 200). Pay for 1, 3, 6 or 12 months |
| Reminder | A card on Today from 14 days before the end |
| Not paid | The page stays open 7 more days, then closes: no new bookings, online or by hand. Old bookings can still be seen, moved and cancelled, by the owner and by customers |
| Paying early or in the 7 days | The new time starts at the old end. After closing it starts when the payment is confirmed |

**How they pay, at no cost to us:** the owner sends bKash/Nagad money and types in the transaction ID. We get an alert, check the money arrived, and run `app confirm-payment`. No gateway, contract or fee. Replace it with a gateway when checking by hand takes too long.

- [x] Several businesses per owner, each browser has its own one open; a form from another tab is refused
- [x] Plans, free months, 7 extra days, closing and opening again (`internal/billing`, tested)
- [x] Subscription page, payment list, "Your businesses", price on the homepage and in the terms
- [x] Operator commands: `payments`, `confirm-payment`, `reject-payment`
- [ ] Decide the price and set `SUBSCRIPTION_PAY_TO` (until then nobody pays and nothing closes)
- [ ] Ask pilot owners whether the price is right
- [ ] Later: automatic payments (bKash merchant or SSLCommerz), a reminder when the owner doesn't open the site

**Known limits:** someone can sign up with a second email for another 3 free months, or offer two kinds of service in one business. Not worth fighting at this size.

## M6.6: One QR code *(done 2026-12-25)*
- [x] The QR code is on the Share page: on screen, as a picture and on the poster, which lists the services. The logo is in the middle (a light copy, `/share/logo`; the code then has level H). The picture to download says what it is for and is drawn in the browser (`qr.js`), small for sending or big for printing; without scripts `/share/qr.png` gives the plain code
- [x] It opens `/{link}`, which shows the business's services **and the owner's other open businesses**. A switch on the Share page keeps a business apart (`providers.shown_together`, both sides must have it on)
- [x] The link is the unique name: checked while typing, with free ones to tap when it is taken (`dbox-turf`, `dbox-dhaka`, `dbox-bd`)
- [ ] **Buy the domain before owners print QR codes.** A code holds the whole address, so printed ones stop working if the address changes

**Why not the owner's email in the link:** it would publish the address, it can change, and its first part isn't unique either.

## M6.7: Logo and business details *(done 2027-01-01)*
- [x] A logo (`internal/business/logo.go`): drawn again at 512px at most, kept in Postgres (`provider_logos`), served at `/{link}/logo?v=…`. It is in the owner's menu, on the public pages, the Share page and the poster, and in the preview when a link is shared
- [x] Optional details (`details.go`): about, WhatsApp number, email, address, how to find it, map link, what to know before coming, website, Facebook, Instagram. The address and the note are also on every upcoming booking, and the address is in the calendar file
- [x] Account: the owner's own name and phone number (only the operator sees them, in `app accounts`), devices logged in, and logging out the others

## M6.8: The exact spot on a map *(done 2027-01-01)*
- [x] Business details → Location: the owner moves a map under a pin, or uses their phone's location (`map.js`, Leaflet). Only the position is kept (`providers.map_lat`, `map_lng`), so another map can replace this one
- [x] Customers get "Get directions" to that spot. A pin and a pasted map link replace each other; without both, the address is searched as before
- [x] The pictures are OpenStreetMap's: free, for light use, with their name shown. Only the owner's page loads them, and only when the map is opened. Move to a paid map if use grows
- [ ] Later: search for an address on the map

## M6.9: A calendar to switch days on and off *(done 2027-01-01)*
- [x] `/calendar`: a month where each day shows what is open ("Football 2/3"), and one day with switches for the whole day, a service, a person or place, or one start time. By service or by person/place, in each business type's own words
- [x] A switch changes **that date only** (`day_offs`); the weekly hours stay as they are. A date can also have its own hours (`day_hours`), and a day can be copied to more days of its month
- [x] Switching off never cancels: bookings stay, nobody new can book. The engine still writes every booking; the generator (`internal/schedule/plan.go`, `switch.go`) only opens and closes times
- [x] "Same place, two names?" (`/people/join`): joins "Football 1" and "Cricket 1" into one real ground, so 3 grounds are never offered as 6. A second game starts with the grounds that are there already
- [x] Customers can book 30 days ahead instead of 60. Migration `00012` also moves services that still had the old 60. Owners can plan later days before they open
- [x] Customers see how many are free at each time, and which names have nothing free that day

## M6.10: Found on Google *(code done 2027-01-02; Search Console open)*
- [x] `internal/server/seo.go`: `/robots.txt`, `/sitemap.xml`, and for the homepage a title, a description, one canonical address and structured data (schema.org)
- [x] Bangla has an address of its own, `?lang=bn`, because search engines only ever see English without it. What the visitor chose before is stronger than the address
- [x] Only on the site's own domain (`BASE_URL`, not `onrender.com`). Old addresses and `www.` are sent there, so links and QR codes keep working
- [x] **Only our own pages are for search engines.** The pages of businesses say `noindex` and aren't in the sitemap (decided 2027-01-02). They keep a title, a line of text and the logo for shared links
- [x] A picture for shared homepage links (`web/static/share.png`)
- [x] `bookmyserial.site` connected and `BASE_URL` set
- [ ] Release, then add the site to Google Search Console (`docs/OPERATIONS.md` §9)
- [x] A blog (`/blog`, a section on the homepage) with two articles in both languages: how to take bookings online, and turfs without double booking
- [ ] Later: more articles (doctors' chambers, salons), with real examples

## M7: Pilot
- [ ] Onboard 5–10 real providers (a mix of appointment and class/ticket style)
- [ ] Watch 2–3 of them set up in person (or over a call) and note every hesitation
- [ ] Track setup time, bookings per week, no-show rate, cancellation rate, booking errors
- [ ] Weekly feedback call → fix the top 3 issues each week
- [ ] Decide v2 priorities from real usage (likely candidates: paid automatic reminders, payments/deposits)
- [ ] Ask providers: did the free "Remind" button + push reduce no-shows enough, or would they **pay** for automatic SMS/WhatsApp reminders?

**Exit check:** ≥ 60% of pilot providers are still using it after 4 weeks.

## Later (v2+, not in the MVP)
- [ ] Customer emails (optional email field → "Email me my booking", P3, only while well under budget), then a paid plan when volume grows
- [ ] Provider daily summary email (opt-in, one per provider per day)
- [ ] Paid automatic messages (SMS, WhatsApp Business API): could be a **paid add-on** for providers so the platform doesn't carry the cost
- [ ] Phone verification with an OTP code (needs SMS, so it also costs money)
- [ ] Online payments and deposits (this brings back **temporary holds** during checkout)
- [ ] Waitlist when a slot is full (auto-offer the spot freed by a cancellation)
- [ ] Per-ticket codes for group bookings and partial check-in
- [ ] Live walk-in queue mode (third preset)
- [ ] Customer accounts and booking history
- [ ] Recurring bookings and repeat-visit reminders
- [ ] Calendar sync (Google/Outlook busy times → BusyBlocks; iCal feed for providers)
- [ ] Embeddable booking widget for providers' own websites
- [ ] Reports: revenue, peak hours, no-show rate
- [x] Multi-language UI: English and Bangla (2026-12-24, see `internal/i18n`)
- [x] Subscription billing for providers (business model): M6.5
- [ ] Marketplace / "find providers near me"

---

## Risks & open questions
| Risk / question | Mitigation |
|---|---|
| No automatic reminders → more no-shows | Calendar file with alarm, optional push reminder, one-tap "Remind" via the provider's WhatsApp, "Tomorrow's reminders" list. Measure in the pilot |
| Customer loses their booking link (nothing is emailed) | "My bookings" saved in the browser, "Find my booking" by phone + code, the provider can look them up by phone, and they can call the provider |
| Provider cancels but the customer never sees it | Booking page status, push if subscribed, and a call list that walks the provider through contacting each customer |
| Fake bookings with made-up phone numbers (no verification) | Phone format validation, per-phone limits, rate limits, honeypot, provider can block numbers and call to confirm. OTP or deposits later |
| Web push doesn't work everywhere (iPhone needs the site installed, and users can refuse permission) | Push is only an extra; the core flow never depends on it |
| Email free-tier limit reached (growth, or someone spamming the reset form) | Only account emails exist, budget guard with P1 reserve, cooldowns + IP limits, alert at 80%, admin reset as fallback. Upgrade the plan when providers grow |
| Account emails land in spam | Own sending domain with SPF/DKIM/DMARC, plain text-like templates, "check your spam folder" hint |
| Providers find settings confusing | Plain language, presets, Advanced collapsed. Watch real users set up in M7 |
| Many generated slots (services × days × intervals) | Fine at this scale (~10k rows per provider for 60 days, half of that for 30). Index on (service_id, start_time). Revisit if needed |
| Timezone/DST bugs | Wall-clock generation, fake clock, dedicated DST tests |

---

## Review notes (what changed from the first draft, and why)
1. **Added a vision, principles, metrics and non-goals.** The first draft described *what* to build but not *for whom* or *how to judge success*.
2. **Fixed a hidden double-booking bug.** Per-service slots let a provider be booked for two services at the same time. Added Resource + BusyBlock with a DB exclusion constraint.
3. **Merged `slot_source`.** Both presets use rules + one-off slots, so classes can repeat weekly.
4. **Removed "expiring holds" from v1.** Booking is instant without payments, so holds come back with payments in v2.
5. **Added reschedule, provider bulk cancel (sick day), buffers, price snapshots, add-to-calendar and share/QR tools.** Real providers and customers need all of these on day one.
6. **State machine:** `used` → `attended`, provider vs customer cancel rules, audited corrections.
7. **Transactional outbox:** notification jobs are enqueued inside the booking transaction.
8. **Security/privacy:** hashed manage tokens, tenant scoping tests, data anonymization, legal pages, admin tools.
9. **Build order → milestones with exit checks.** Auth now comes before the service UI, so tenant scoping exists from the start. The engine and a walking skeleton still come first.
10. **Decisions pre-filled** with recommended defaults, so Phase 0 takes hours, not days.
11. **(2026-12-15) No paid messaging in v1.** Email and SMS are replaced by in-site notifications, optional free web push, and Call/WhatsApp links. Phone number is required and identifies customers. Added "My bookings", "Find my booking", the "Remind" button, the cancellation call list.
12. **(2026-12-15) Email kept, on a budget.** A free-tier service sends only provider account emails (verify, password reset, security notices). An `EmailBudget` guard enforces daily/monthly limits, keeps 20% for critical emails, and stops abuse. Customer emails moved to "Later".
13. **(2026-12-16) M2 built.** See the implementation notes under §7. Two M1 test-infrastructure bugs surfaced and were fixed: goose's global settings raced when tests migrated schemas in parallel (now serialized), and `dbtest` put `public` on the test `search_path`, so once CI's migration check left `public` migrated, test schemas silently skipped their migrations (the search path is now the test schema only).
14. **(2026-12-24) Redesign and Bangla.** Every screen is drawn as a serial slip: a stub with the time, a tear line, one green and one marigold. Owners get a menu at the thumb on a phone and at the side on a computer. The homepage shows Log in and Sign up on every screen size. GSAP, ScrollTrigger and Lenis are gone: the homepage needs one small script. All pages, account emails and notifications are in English and Bangla. Setup starts with 24 cards, one for each type of business (Yoga, Gym and Dance are separate); no migration, the type is free text.
15. **(2026-12-24) One flow per journey.** `internal/server/flow.go` answers "what is left before customers can book?" for every page; no page decides for itself.
    - **Setup** is 5 steps without a menu: type, business, first service, times, page open. Leaving and coming back leads to the open step. Only the very first service is a step; later ones are ordinary pages.
    - **Confirming the email is the last step**, not a banner. "You're live!" shows only when customers can really book. The waiting page moves on by itself when the link is tapped on another device.
    - **Back in:** logging in continues to the page that was asked for (own paths only). Log out, confirm and reset all end on the log in page with one line that says what happened. After a reset people log in themselves, on purpose.
    - **Log out** is one component: in the setup header, under "You" in More, and in the side menu. It also turns off notifications on that phone, from every page.
    - **More** is grouped: your booking page, your business, you. Today keeps only what the day needs. Notifications are switched on in News only.
16. **(2026-12-25) Subscriptions.** The unit is the business, not the service: a second type of business is a second provider with its own page, so the engine didn't change at all. `accounts.provider_id` stays the first business; `sessions.provider_id` is the one open in a browser, so the tablet at the turf and the phone at the studio don't disturb each other. See M6.5.
17. **(2026-12-29) Choosing the type of business.** The homepage and setup share one list of all 24 types with six group buttons (Health, Beauty, Sports, Classes, Events, Services). Drawings, photos and picture cards were tried and dropped.
18. **(2026-12-29) Every page redesigned** on one system (`docs/design.md`, `frames.css`): a top bar, a page header with the main action, two columns on a computer, one sheet per list, the week as columns, and a setup with named steps and a live preview of the customer's page. No behavior, address or form field changed.
