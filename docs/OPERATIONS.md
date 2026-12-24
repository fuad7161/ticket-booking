# Running the site

Everything here is optional except step 1. With none of it set there are no emails, push or alerts.

**What the 2026-12-24 release changes by itself:** one phone number can have 3 upcoming online bookings per business (owners change it under Business details), and customers' names and phone numbers are **removed for good** 24 months after their last visit, starting the first time it runs. Set `RETENTION_MONTHS=0` before releasing to keep them.

## 1. Release
Pending migrations run at startup on Render (`MIGRATE_ON_START=true`), so a push to `main` is a release.
1. `make lint test-race`, and `make test-stress` if the engine changed.
2. Take a backup (below).
3. Push. Check `/readyz` answers `ready`, then open one booking page.

Going back: redeploy the previous version in Render. Don't run `migrate down` on real data: going below migration 7 deletes blocked numbers, email history and push subscriptions. Migration 7 only adds things.

## 2. Email (Brevo, free plan)
1. Create the account, verify a sender (best: an address on your own domain, with the DNS records Brevo shows), and make an **API key**. It starts with `xkeysib-`; an SMTP key does not work.
2. Set `MAIL_DRIVER=brevo`, `BREVO_API_KEY`, `EMAIL_FROM` (the verified sender) and `CONTACT_EMAIL`.
3. If Brevo blocks unknown IP addresses (Security → Authorized IPs), allow your server's or turn that off: Render's address can change.

Emails go over HTTPS, so blocked mail ports don't matter. A refused email is in the log with Brevo's reason.

What changes: **new** owners must confirm their email before their page opens. Accounts that existed before migration 7 count as confirmed. Owners who signed up while email was off also do.
Check the quota with `app email-usage`. An alert is logged at 80% and whenever an email is skipped.

## 3. Push notifications
1. `go run ./cmd/app vapid-keys` prints both keys. Set them **once**: changing them disconnects everyone.
2. Needs HTTPS. On iPhone people must first add the page to their Home Screen.

## 4. Alerts and uptime
- `ALERT_WEBHOOK_URL`: a Slack or Discord (`…/slack`) webhook. Errors, crashes and a failed nightly check are posted there, the same problem at most once every 10 minutes.
- Point an uptime service (UptimeRobot, Better Stack) at `/healthz` every 5 minutes. On Render's free plan this also keeps the app awake. **Reminders and the nightly check only run while it is awake.**

## 5. Backups
```sh
PG_IMAGE=postgres:17-alpine DATABASE_URL="..." scripts/backup.sh ~/booking-backups
```
Use the image of your server's major version or newer. Run it daily from a computer or server you trust (cron). The files hold customers' names and phone numbers: keep them private, never in git or CI artifacts, and copy them somewhere else too.

**Restore** (practise it every few months, always into a new, empty database):
```sh
PG_IMAGE=postgres:17-alpine RESTORE_URL="..." scripts/restore.sh ~/booking-backups/booking-….dump
DATABASE_URL="..." go run ./cmd/app check      # "All bookings are consistent."
```
The script refuses a database that already has tables. To switch over, point `DATABASE_URL` at the restored one. Keep the same `SESSION_SECRET`, or customers' booking links stop working.

## 6. Staging
A second Render service from the same repo with **its own database and its own `SESSION_SECRET`**, and `MAIL_DRIVER=off`. Then, before a release:
```sh
E2E_BASE_URL=https://your-staging make e2e
```
It signs up test businesses, so never point it at production.

## 7. Admin commands
| Command | Does |
|---|---|
| `app accounts` | Lists businesses and their state |
| `app disable EMAIL` / `enable EMAIL` | Stops an abusive account / lets it back |
| `app reset-password EMAIL` | New random password |
| `app email-usage` | Emails today and this month |
| `app check` | Checks that all bookings add up |

## 8. Customer data
A customer's name and phone number are removed 24 months after their last visit (`RETENTION_MONTHS`, 0 = never), or at once with "Delete this customer's data" on a booking. Backups keep them until the backup file is deleted. Have a lawyer read `/privacy` and `/terms` before you rely on them.
