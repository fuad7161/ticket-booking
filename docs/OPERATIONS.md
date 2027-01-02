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
| `app accounts` | Lists businesses, the owner's name and phone number if given, and their state |
| `app disable EMAIL` / `enable EMAIL` | Stops an abusive account / lets it back |
| `app reset-password EMAIL` | New random password |
| `app email-usage` | Emails today and this month |
| `app check` | Checks that all bookings add up |
| `app payments` | Subscription payments waiting to be checked |
| `app confirm-payment N` / `reject-payment N` | The money arrived / it didn't |

## 8. Subscriptions
Off until you set `SUBSCRIPTION_PAY_TO`, the number shown to owners, such as `01711-000000 (bKash, Nagad: Send Money)`. While it is off nobody pays, nothing closes, and owners can't add a second business. `SUBSCRIPTION_PRICE` is whole taka a month for each business (default 200).

**Set it well before the first owner's 3 free months end.** The months count from sign-up (for owners from before migration 8: from the day it ran), also while it is off. A page whose months and 7 extra days are over closes the moment you turn it on.

When an owner pays, an alert says so (section 4; without a webhook, look at `app payments` every day). Then:
1. Find the transaction in your bKash or Nagad app. **Check the amount too:** owners type only the ID.
2. `app confirm-payment N`, or `reject-payment N` if it isn't there. The owner sees the answer on their Subscription page.

Do it the same day: a new business stays closed until you confirm. Render's free plan has no shell, so run the command on your computer with the production `DATABASE_URL`.

## 9. The address, QR codes and Google
A QR code holds the full address, such as `https://bookmyserial.site/dbox`. Set the final domain (`BASE_URL`) **before** owners print codes.

**Connect a domain**
1. Render: the service → Settings → Custom Domains → add it. Use one service only: two with the same database share Render's free hours, and links from one may not open on the other.
2. At the domain seller: an A record for `@` to `216.24.57.1` and a CNAME for `www` to the service's `onrender.com` address, or what Render shows. Remove the seller's parking records.
3. When `https://` works on the new domain, set `BASE_URL=https://bookmyserial.site` in Render. **Not earlier:** from then on every visitor is sent to that address. If it doesn't open, remove `BASE_URL` again.

Setting `BASE_URL` also lets search engines in. At an `onrender.com` address every page says `noindex`.

**Google Search Console** (free)
1. https://search.google.com/search-console → Add property → **Domain** → `bookmyserial.site`.
2. Add the TXT record it shows at the domain seller, then Verify.
3. Sitemaps → enter `https://bookmyserial.site/sitemap.xml` → Submit.
4. URL inspection → paste an address → Request indexing. Do it for the homepage, `/blog` and each article, and again with `?lang=bn` at the end. It takes days to weeks before pages show up.

Only our own pages are offered. The pages of businesses say `noindex`.

**Change to another domain later:** add it to the same service, change `BASE_URL`, and **keep renewing the old one and leave it connected**. Its visitors are sent on, so printed codes keep working. Then use "Change of address" in Search Console. Everyone has to log in and turn on notifications again.

## 10. Customer data
A customer's name and phone number are removed 24 months after their last visit (`RETENTION_MONTHS`, 0 = never), or at once with "Delete this customer's data" on a booking. Backups keep them until the backup file is deleted. Have a lawyer read `/privacy` and `/terms` before you rely on them.
