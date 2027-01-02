# Testing manual: every feature, step by step

Create the accounts, then try each feature by hand. Every test has steps and what you should see. Tick the box when it works. If it doesn't, write it down with the form in part 13.

- **Only 15 minutes?** Do part 3.
- **Everything?** Parts 1 to 12 in order. Some need a second day, because reminders are for tomorrow.

| Part | Tests |
|---|---|
| 1–2 | Preparing, and the accounts to create |
| 3 | The 15-minute test |
| 4 | Sign up, log in, email, password |
| 5 | Setting up a business: services, hours, people, time off |
| 6 | The customer's side |
| 7 | The owner's day |
| 8 | Sharing: link, QR code, poster |
| 9 | Subscription and several businesses |
| 10 | Notifications, language, phone |
| 11 | Safety and limits |
| 12 | Operator commands |
| 13 | Reporting a problem, cleaning up |

---

## 1. Prepare

### Start the site
```sh
make dev
```
Open http://localhost:7331.

### ⚠️ Look at `.env` first
| Setting | What it means for testing |
|---|---|
| `DATABASE_URL` | Everything you create goes into **this** database. If it is the one real customers use, don't test there. There is no "delete business" button |
| `MAIL_DRIVER=brevo` | **Sends real emails** and uses the 300 a day. Sign up only with inboxes you own. Invented addresses bounce and hurt your sender name |
| `MAIL_DRIVER=console` | Prints emails in the terminal. **Best for testing:** open the link from there |
| `MAIL_DRIVER=off` | No emails. Pages open without confirming, and "Forgot your password?" can't send a link |
| `SUBSCRIPTION_PAY_TO` | Empty: no subscriptions, and "Your businesses" is hidden. Needed for part 9 |
| `VAPID_PUBLIC_KEY`, `VAPID_PRIVATE_KEY` | Empty: no notification button. Needed for part 10 |

Restart `make dev` after changing `.env`.

### Two browsers
You play two people, so keep them apart:
- **Owner:** your normal browser window.
- **Customer:** a private window, or your phone.

To see the phone layout on a computer: F12 → phone icon → width **360**.

### Phone numbers
Use numbers you own. The Call and WhatsApp buttons are real, and an invented number may belong to someone. If you must invent one, **don't press Call, WhatsApp or Remind and send**.

One phone number can have only 3 upcoming bookings per business. Raise that under **More → Business details** if it gets in your way.

---

## 2. Accounts to create

There are three kinds of people. Only owners have an account.

| Who | Account? | How they get in |
|---|---|---|
| **Owner** | Yes | `/signup` with email and password |
| **Customer** | **No** | Opens the business's link. Finds a booking again with phone number + code |
| **Operator** (you) | No login page | Commands in the terminal, part 12 |

### Test owners
One owner for each way the product works. With Gmail, `you+barber@gmail.com` and `you+yoga@gmail.com` both arrive in `you@gmail.com`, and the site treats them as different accounts.

| # | Email | Type to choose | Business name | Tests |
|---|---|---|---|---|
| A | `you+barber@gmail.com` | Barber shop | Test Barber | One customer at a time, two people working |
| B | `you+yoga@gmail.com` | Yoga | Test Yoga | Many people in one class |
| C | `you+turf@gmail.com` | Football turf | Test Turf | Several places |
| D | `you+event@gmail.com` | Event | Test Event | One-time dates, tickets |
| E | `you+other@gmail.com` | Something else | Test Other | The "What do you offer?" question |

A and B cover most of the product. Use a password of 8 letters or more that you use nowhere else.

### All 24 business types
A type only changes the words and starting values. To check them all, open `/setup` with a new account, try the group buttons, tap each type, look at the words, and go back **without** pressing Continue.

| One customer at a time | Places to book | Many people together |
|---|---|---|
| Barber shop · Beauty parlour · Spa and massage | Football turf | Swimming · Yoga · Gym |
| Doctor or clinic · Dentist · Physiotherapy · Pet care | Cricket ground · Badminton court | Dance · Coaching center |
| Music · Private tutor | Photo studio | Event · Workshop |
| Repair service · Lawyer or consultant · Something else | Meeting room | |

- [ ] **2.1** The words fit the type: a doctor has "Visits" and "Doctors", a turf has "Games" and "Grounds".

### Demo businesses
`make seed` adds four: `/karims-barber`, `/sunrise-yoga`, `/two-chairs`, `/goal-box`. They are good for the **customer's side only**: they have **no owner login**. It writes to the database in `.env`.

---

## 3. The 15-minute test

Run this before every release.

- [ ] **3.1** Owner: sign up as owner A → choose **Barber shop** → fill in the business → add "Haircut", 30 minutes, 300 → keep the hours → **Continue**.
- [ ] **3.2** Confirm the email, if email is on. The page says **You're live!**
- [ ] **3.3** Customer: open the link in the private window → Haircut → pick a time **at least 2 days ahead** → name and phone → **Book this time**. You see **You're booked!** and a code.
- [ ] **3.4** Owner: the bell shows 1 within 30 seconds. The booking is under **Week**.
- [ ] **3.5** Customer: **Move to another time** works. The owner gets news about it.
- [ ] **3.6** Owner: write a message on the booking. The customer sees it after a refresh.
- [ ] **3.7** Customer: **Cancel booking** → **Yes, cancel it**. The time is free again.
- [ ] **3.8** Owner: **Add booking** for a time later today → open it → cancel it with a reason.
- [ ] **3.9** Everything reads well at 360 wide, in English and Bangla.

---

## 4. Owner account

### Sign up
| ✓ | Test | Steps | You should see |
|---|---|---|---|
| ☐ | 4.1 New account | `/signup`, email, password, **Create account** | "What do you run?" |
| ☐ | 4.2 Bad email | Type `abc` | "Enter your email address, like name@example.com." |
| ☐ | 4.3 Short password | 5 letters | A message under the password field |
| ☐ | 4.4 Same email again | Sign up twice | "This email already has an account. Log in instead." |
| ☐ | 4.5 Leave and come back | Close the browser in the middle, log in | You are at the step that was open |

### Confirm the email *(needs `console` or `brevo`)*
| ✓ | Test | Steps | You should see |
|---|---|---|---|
| ☐ | 4.6 Closed before confirming | Open your link as a customer | "This page isn't open yet" |
| ☐ | 4.7 Confirm | Open the link in the email → **Confirm my email** | The waiting page moves on by itself in a few seconds, also if you used another device |
| ☐ | 4.8 Send again | **Send it again** at once | Asks you to wait: one email in 10 minutes, 5 a day |
| ☐ | 4.9 Old link | Use the same link twice | A message that it doesn't work any more |

### Log in and out
| ✓ | Test | Steps | You should see |
|---|---|---|---|
| ☐ | 4.10 Log in | `/login` | Today's page |
| ☐ | 4.11 Wrong password | Any wrong one | "Wrong email or password." It doesn't say which |
| ☐ | 4.12 Log out | **More → Log out**, then open `/dashboard` | The login page |
| ☐ | 4.13 Straight to a page | Logged out, open `/time-off`, then log in | You land on Time off |

### Password and email
| ✓ | Test | Steps | You should see |
|---|---|---|---|
| ☐ | 4.14 Change password | **More → Account → Change password** | "Password changed. Other devices were logged out." |
| ☐ | 4.15 Other devices | Be logged in twice, change it in one | The other one has to log in |
| ☐ | 4.16 Forgot password | `/login` → **Forgot your password?** → open the emailed link | A new password works. The link works once, for 1 hour |
| ☐ | 4.17 Unknown email | Ask for a reset with an email that has no account | The **same** answer as for a real one |
| ☐ | 4.18 Change email | **Account → Change email** | The new email counts only after you open its link. The old address gets a notice |
| ☐ | 4.19 About you | **Account**: your name and phone number | Saved. Customers never see them; `app accounts` lists them |
| ☐ | 4.20 Other devices | Log in on a second browser, then **Account → Log out the others** | The second browser has to log in again |

---

## 5. Set up a business

### About your business
| ✓ | Test | Steps | You should see |
|---|---|---|---|
| ☐ | 5.1 Suggested link | Type the name "Test Barber" | The link becomes `test-barber` |
| ☐ | 5.2 Link taken | Type a link that exists | "Someone already uses that link." with free ones to tap |
| ☐ | 5.3 Link not allowed | `admin`, then `ab` | It says that the site uses it, and that 3 to 50 letters are needed |
| ☐ | 5.4 Several people | Owner A: `Rahim, Sumon` | Both are under **More → Barbers** |
| ☐ | 5.5 Same name twice | `Rahim, Rahim` | "You wrote Rahim twice." |
| ☐ | 5.6 Country | Choose another country | The currency on the next page changes |
| ☐ | 5.7 Bad phone | `123` | An example of a correct number |
| ☐ | 5.7a Logo | **Business details → Add your logo**: a big photo, a see-through PNG, then a PDF | The menu changes at once, and what you typed below stays. The PDF is refused |
| ☐ | 5.7b Logo everywhere | View as customer, Share, the poster | The logo is on each. After **Remove** it is gone |
| ☐ | 5.7c Details | Fill in every field, then view as customer and book | About, address with a map, note and links are on the page. The address and note are on the booking too |
| ☐ | 5.7d Bad links | Website `hello`, Facebook `a b` | The tab with the problem opens with a red dot and a message, and nothing you typed is lost |
| ☐ | 5.7e Exact spot | **Location → Choose on the map**, on a phone at the shop: **Use my location**, move the map to the door, **Use this spot**, Save. View as customer → Get directions | Far out, **Use this spot** can't be tapped. Google Maps leads to that door |
| ☐ | 5.7f No location | Refuse when the browser asks for your location | A message says so, and moving the map still works |

### Services
| ✓ | Test | Steps | You should see |
|---|---|---|---|
| ☐ | 5.8 Add | **Services → Add a service** | Customers can book it once it has times |
| ☐ | 5.9 Free | Leave the price empty | "Free" on the customer's page |
| ☐ | 5.10 Bad price | `abc` | "Enter a number, like 500." |
| ☐ | 5.11 Edit | Change price and description | New bookings use the new price. **Old bookings keep the old one** |
| ☐ | 5.12 Hide | **Hide from customers** | Gone from the public page. Upcoming bookings stay |
| ☐ | 5.13 Show again | **Show to customers again** | It's back |
| ☐ | 5.14 Who does it | Owner A: add "Beard trim", tick only Rahim | Customers can't choose Sumon for it |
| ☐ | 5.15 Class | Owner B: 20 people can join, 5 for one customer | "20 spots left" and the button **Get tickets** |
| ☐ | 5.16 Wrong numbers | 3 can join, 5 for one customer | It is refused with a message |
| ☐ | 5.17 The other kind | On a new service: **Use this form instead** | The other form opens |
| ☐ | 5.18 Ask the kind | Owner E: first service | "What do you offer?" with two cards |

### Advanced settings
Open a service → **Advanced settings**. The usual values are: no break, 2 hours before, 30 days ahead, 24 hours to cancel or move.

| ✓ | Test | Steps | You should see |
|---|---|---|---|
| ☐ | 5.19 Break after each booking | Set 15 minutes, book 10:00 to 10:30 | 10:30 is no longer offered to that person |
| ☐ | 5.20 Book this long before | Keep 2 hours | Times in the next 2 hours are not offered online |
| ☐ | 5.21 How far ahead | Choose the shortest | Later dates have no times |
| ☐ | 5.22 Cancel limit | Keep 24 hours, book for sooner than that | The customer can't change it online and is told to contact you |

### Hours and sessions
| ✓ | Test | Steps | You should see |
|---|---|---|---|
| ☐ | 5.23 Usual hours | New barber in Bangladesh | Saturday to Thursday 10:00 to 20:00, Friday closed |
| ☐ | 5.24 Close a day | Untick a day | No times that day |
| ☐ | 5.25 Lunch break | **Break in the day?** 10:00–13:00 and 14:00–20:00 | Nothing between 13:00 and 14:00 |
| ☐ | 5.26 Copy | **Copy the first open day to all open days** | All open days are the same |
| ☐ | 5.27 One person's hours | Tap a name at the top, change, save | Only that person changes. **Use everyone's times again** undoes it |
| ☐ | 5.28 All services | **Use these hours for all my appointment services** | The other services change too |
| ☐ | 5.29 With bookings | Book 18:00, then close at 17:00 | The booking **stays** and Today lists it under "Bookings outside your open hours" |
| ☐ | 5.30 Weekly class | Owner B: Sunday and Tuesday 18:00 | Exactly those sessions |
| ☐ | 5.31 One-time session | Owner D: **One-time sessions** → date and time | Only that date |
| ☐ | 5.32 Remove a session | Remove one that is booked, then an empty one | Booked: refused. Empty: gone |

### People and places
| ✓ | Test | Steps | You should see |
|---|---|---|---|
| ☐ | 5.33 Add | **More → Barbers → Add** | One more customer can book the same time |
| ☐ | 5.34 Rename | Change a name | The new name on the customer's page |
| ☐ | 5.35 Stop | **Stop bookings**, then **Bring back** | Not offered while stopped. Bookings stay |
| ☐ | 5.36 Two grounds | Owner C: Football with 2 grounds | Two teams can book 20:00, a third can't |
| ☐ | 5.37 Same ground, two games | Add Cricket → **Grounds I already have** → ground 1 (they are chosen and ticked from the start) | Football on ground 1 at 20:00 blocks Cricket there |
| ☐ | 5.37a Same place, two names | Add Badminton with **New grounds**: 2. Then **Calendar** → **Join them** → "The same as…" → **Join them** | One name for each real ground, and the bookings are still there. If one ground already had two bookings at the same time, both stay, and Today lists the second one so you can contact the customer |

### Time off
| ✓ | Test | Steps | You should see |
|---|---|---|---|
| ☐ | 5.38 Whole day | **More → Time off**, a day without bookings | No times that day |
| ☐ | 5.39 Part of a day | **Only part of the day?** 14:00 to 16:00 | Only those hours are gone |
| ☐ | 5.40 One person | Choose Sumon | Rahim can still be booked |
| ☐ | 5.41 With bookings | A day that has bookings | Refused, with the list of customers to contact |
| ☐ | 5.42 Remove | **Remove** | The times are back |

---

## 6. The customer's side

Private window, `/your-link`.

### Booking
| ✓ | Test | Steps | You should see |
|---|---|---|---|
| ☐ | 6.1 Page | Open the link | Name, services, prices, Call and WhatsApp. No login |
| ☐ | 6.2 Pick a time | Tap a service | Days with free times, then morning, afternoon, evening |
| ☐ | 6.3 Another date | **Another date** | The times of that day, or a link to the next free day |
| ☐ | 6.4 Choose a person | Tap Rahim, then **Any available** | The times change with the choice |
| ☐ | 6.5 Book | Name, phone, **Book this time** | "You're booked!" with a code |
| ☐ | 6.6 Missing details | Leave the name empty, phone `123` | A message at each field. What you typed is still there |
| ☐ | 6.7 Several tickets | Owner B: 3 people | The total is 3 × the price, and 3 fewer spots |
| ☐ | 6.8 Too few spots | A class for 5. In one window choose 5 people, but don't send. Book 3 in another window, then send the first | "Only 2 spots left. Want to book 2?" |

### Nobody is booked twice
| ✓ | Test | Steps | You should see |
|---|---|---|---|
| ☐ | 6.9 Same time, two people | Use a business with **one** person. Open the same time in two windows, fill in both, press both | One wins. The other reads "that time was just taken", with near times. Name and phone are kept |
| ☐ | 6.10 Overlapping services | Same person: Haircut 10:00 to 10:30, then look at Beard trim | 10:00 and 10:15 are gone |
| ☐ | 6.11 Double tap | Press the button twice quickly | One booking |

### Keeping the booking
| ✓ | Test | Steps | You should see |
|---|---|---|---|
| ☐ | 6.12 Calendar | **Add to calendar**, and **Google Calendar** under "More ways to keep it" | The right day and time |
| ☐ | 6.13 WhatsApp | **Send to my WhatsApp** | A ready message with code and link |
| ☐ | 6.14 My bookings | Go back to the business's page | "My bookings" lists it on this device |
| ☐ | 6.15 Find it again | On another device: **Find my booking**, phone + code | The booking opens. A wrong code gives a clear message |
| ☐ | 6.16 QR code | Book a class | A QR code next to the code |

### Changing it
| ✓ | Test | Steps | You should see |
|---|---|---|---|
| ☐ | 6.17 Move | More than 24 hours before: **Move to another time** | The new time. The old one is free |
| ☐ | 6.18 Cancel | **Cancel booking → Yes, cancel it** | Cancelled, with **Book another time** |
| ☐ | 6.19 Too late | Less than 24 hours before | No button, and the shop's number |

---

## 7. The owner's day

Bookings you add yourself may start very soon, or have started already. That makes check-in easy to test today.

### Today and Week
| ✓ | Test | Steps | You should see |
|---|---|---|---|
| ☐ | 7.1 Today | **Today** | Bookings in time order. Arrows go to other days |
| ☐ | 7.2 Week | **Week** | 7 days, and arrows to other weeks |
| ☐ | 7.3 Search | Part of a name, the last digits of a phone, a code | The booking |
| ☐ | 7.4 Excel | **Download all bookings (for Excel)** | A file with all bookings, readable in Bangla too |

### Calendar: what is open on each day
Use owner C with Football and Cricket on the same 3 grounds.

| ✓ | Test | Steps | You should see |
|---|---|---|---|
| ☐ | 7.4a Month | **Calendar** | Every day shows how many grounds are open for each game. Arrows go to other months |
| ☐ | 7.4b Some off | Tap a day. Switch off 2 grounds under Cricket and 1 under Football | That day says Football 2/3 and Cricket 1/3, in yellow. The other days don't change |
| ☐ | 7.4c The customer | Open that day on the customer's page | "2 free" at each time for football, "1 free" for cricket |
| ☐ | 7.4d One time | Tap a ground's name, then a time | Only that time is off. Tap again: it is back |
| ☐ | 7.4e With a booking | Switch off a ground that is booked that day | The booking **stays**. Nobody else can book it |
| ☐ | 7.4f By ground | **Grounds** above the list | Each ground with its games |
| ☐ | 7.4g Other hours | **Other hours on this day**: 15:00 to 17:00 | Only that date changes |
| ☐ | 7.4h More days | **Do the same on more days** → every such weekday this month | Those days look the same |
| ☐ | 7.4i Next month | Go to a day more than 30 days ahead | "Customers can book this day from…". You can already switch things off |

### Phone and walk-in bookings
| ✓ | Test | Steps | You should see |
|---|---|---|---|
| ☐ | 7.5 Add | **+** → service, day, time, name, phone | "Booking added." Customers can't take that time any more |
| ☐ | 7.6 Very soon | Add one that starts within an hour | Allowed for you, not for customers |
| ☐ | 7.7 Move | Booking → **Move to another time** | The customer's page says you moved it |

### Check in and no-show
| ✓ | Test | Steps | You should see |
|---|---|---|---|
| ☐ | 7.8 Check in | Within 1 hour of the start: **Check in** | Attended |
| ☐ | 7.9 With the code | Today → **Check in with a booking code** | The same. A wrong code gives a message |
| ☐ | 7.10 Camera | **Scan** the customer's QR code | Checked in. The button appears only in browsers that can do it. Typing always works |
| ☐ | 7.11 Too early | The code of a booking for tomorrow | "Check-in opens 1 hour before the start." |
| ☐ | 7.12 No-show | After the start: **No-show** | Marked. You can still correct it for 7 days |

### Talking to customers
| ✓ | Test | Steps | You should see |
|---|---|---|---|
| ☐ | 7.13 Message | Booking → **Write on their booking page** | On the customer's page after a refresh. It is not sent as an SMS |
| ☐ | 7.14 Reminders | Have a booking tomorrow. Today → **Reminders** → **Remind** | WhatsApp opens with the text ready, and the booking says "Reminded" |
| ☐ | 7.15 News | Book, move and cancel as a customer | Three entries at the bell. **Mark all as read** clears the number |

### Cancelling
| ✓ | Test | Steps | You should see |
|---|---|---|---|
| ☐ | 7.16 One booking | Cancel with a reason | The customer sees the reason. You get Call and WhatsApp buttons |
| ☐ | 7.17 A class | **Cancel all** at the class | Everyone is cancelled, and you get a list to call |
| ☐ | 7.18 The day | **Can't work?** → Cancel the day | All bookings that haven't started are cancelled, no new ones, and a list to call |
| ☐ | 7.19 One person's day | The same, choose Sumon | Rahim's bookings stay |

### Difficult customers and privacy
| ✓ | Test | Steps | You should see |
|---|---|---|---|
| ☐ | 7.20 Block | Booking → **More about this customer → Stop online bookings from this number** | The number can't book online. You can still add them. **Let them book online again** undoes it |
| ☐ | 7.21 Delete data | On a past or cancelled booking: **Delete this customer's data** | Name and phone are gone from all their bookings. **Can't be undone** |
| ☐ | 7.22 Not while booked | Try it for a customer with an upcoming booking | Not possible until you cancel that one |

---

## 8. Share

**More → Share your page**

| ✓ | Test | Steps | You should see |
|---|---|---|---|
| ☐ | 8.1 Copy | **Copy link**, paste it | The right address. The button needs HTTPS or `localhost` |
| ☐ | 8.2 WhatsApp | **Share on WhatsApp** | A ready message with the link |
| ☐ | 8.3 QR code | **Download the QR code**, then **Big picture for printing** | A small and a big picture: the code with your logo in the middle, and below it the name, "Scan to book online" and the link |
| ☐ | 8.4 Poster | **Print a poster → Print** | One page: name, services, QR code, address |
| ☐ | 8.5 Scan | Scan the **live** site's code with a phone | The booking page. A `localhost` code doesn't open on another phone. Try the printed poster and the downloaded picture too, with a logo |
| ☐ | 8.6 View as customer | Tap it | The public page |

### Google and shared links
Works only on the site's own domain, after `BASE_URL` is set (`docs/OPERATIONS.md` §9).

| ✓ | Test | Steps | You should see |
|---|---|---|---|
| ☐ | 8.20 Old address | Open the `onrender.com` address, and `www.` | You land on the same page of the new domain |
| ☐ | 8.21 Sitemap | Open `/sitemap.xml` | The homepage, the blog and its articles, in two languages, and no business |
| ☐ | 8.22 Bangla address | A private window: add `?lang=bn` to a business's address | The page is in Bangla, and so are the next ones |
| ☐ | 8.23 Preview | Send the homepage link to yourself on WhatsApp | A picture, a title and a line of text |
| ☐ | 8.24 Businesses stay out | Open a business's page → view the page source → search for `noindex` | It is there |
| ☐ | 8.25 Blog | Homepage → **From our blog** → an article, then change the language | The same article in the other language, with the other article under "Read next" |

---

## 9. Subscription and several businesses

Turn it on in `.env` and restart. Keep the quotes:
```sh
SUBSCRIPTION_PAY_TO="YOUR-NUMBER (bKash, Nagad: Send Money)"
SUBSCRIPTION_PRICE=200
```
**You don't need to send real money.** Use invented transaction IDs such as `TEST000001`.

| ✓ | Test | Steps | You should see |
|---|---|---|---|
| ☐ | 9.1 Free months | **More → Subscription** | "Free until …", 3 months after sign-up |
| ☐ | 9.2 Bad ID | Type `abc` → **I've paid** | An explanation of what the ID looks like |
| ☐ | 9.3 Pay | 3 months, `TEST000001` | "We're checking your payment" |
| ☐ | 9.4 Refuse | `app reject-payment N` (part 12) | "We couldn't find the payment" and the form again |
| ☐ | 9.5 Confirm | Send `TEST000002`, then `app confirm-payment N` | "Paid until …". The free months are **not** lost |
| ☐ | 9.6 Same ID again | Send `TEST000002` once more | "That transaction ID was used already." |
| ☐ | 9.7 Second business | **More → Your businesses → Add another business** | Set it up. Its page is closed until paid |
| ☐ | 9.8 Closed page | Open its link as a customer | "Online booking is closed right now." |
| ☐ | 9.9 A third one | Try before paying for the second | Not possible, and it says which to pay first |
| ☐ | 9.10 Open it | Pay `TEST000003`, confirm it | The page is open |
| ☐ | 9.11 Switch | **Your businesses** → tap the other | Its own bookings, services and settings |
| ☐ | 9.12 One QR code | Both open. Share → **One QR code for all my businesses** | Each page lists the other's services |
| ☐ | 9.13 Keep apart | Turn that off on one | Neither page lists the other |

**Can't be tested by hand:** the reminder 14 days before the end, and closing 7 days after it. They depend on the date. The automatic tests cover both (`go test ./internal/billing`).

---

## 10. Notifications, language and phone

| ✓ | Test | Steps | You should see |
|---|---|---|---|
| ☐ | 10.1 Language | Tap the language switch on every main page | Everything changes: dates, digits and messages too |
| ☐ | 10.2 It is remembered | Switch, then reload | The same language |
| ☐ | 10.3 Owner's notifications | Bell → **Get these on this phone** → allow. Book as a customer | A notification |
| ☐ | 10.4 Customer's notifications | Booking page → **Get updates on this phone**. The owner moves it | A notification |
| ☐ | 10.5 Reminder | Leave 10.4 on, with a booking later that day | A notification about 2 hours before |
| ☐ | 10.6 iPhone | Share → Add to Home Screen → open it from there → 10.3 | The same |
| ☐ | 10.7 Real phones | Do part 3 on an Android phone and an iPhone | Nothing is cut off, and the buttons are easy to tap |

For 10.3 to 10.6: make the keys once with `go run ./cmd/app vapid-keys`, put both in `.env`, restart. On a phone it needs the live HTTPS site. **These and the camera scan haven't been tried on real phones yet, so test them carefully.**

---

## 11. Safety and limits

| ✓ | Test | Steps | You should see |
|---|---|---|---|
| ☐ | 11.1 Too many bookings | Book 4 with one phone number | The 4th is refused. The limit is 3, set in **Business details** |
| ☐ | 11.2 Other owners' data | As owner A, open a booking and copy the address. Open it as owner B | Not found |
| ☐ | 11.3 Without login | Private window: `/dashboard`, `/bookings`, `/people` | The login page |
| ☐ | 11.4 Wrong password many times | More than 10 wrong tries for one email | "Too many tries. Please wait 15 minutes and try again." |
| ☐ | 11.5 Guessing codes | More than 10 wrong codes in **Find my booking** | "Too many tries" |
| ☐ | 11.6 Unknown page | `/this-does-not-exist` | A friendly page |
| ☐ | 11.7 Code in a name | Book as `<b>Test</b>` | Shown as plain text |
| ☐ | 11.8 Legal pages | `/privacy` and `/terms` | They open in both languages, with your contact email |

Do 11.4 and 11.5 last: you have to wait 15 minutes afterwards. Restarting the site also clears it.

---

## 12. Operator commands

These act on the database in `.env`. Load it once in each terminal:
```sh
set -a; . ./.env; set +a
```

| ✓ | Command | You should see |
|---|---|---|
| ☐ | `go run ./cmd/app accounts` | All owners and their businesses |
| ☐ | `go run ./cmd/app payments` | Payments waiting, with their number |
| ☐ | `go run ./cmd/app confirm-payment N` | "Payment N confirmed" |
| ☐ | `go run ./cmd/app reject-payment N` | "Payment N refused" |
| ☐ | `go run ./cmd/app disable EMAIL` | That test owner can't log in, and the page is off |
| ☐ | `go run ./cmd/app enable EMAIL` | Both work again |
| ☐ | `go run ./cmd/app reset-password EMAIL` | A new password, shown once |
| ☐ | `go run ./cmd/app email-usage` | Emails today and this month |
| ☐ | `go run ./cmd/app check` | "All bookings are consistent." **Run it after a long test** |

Also open `/healthz` and `/readyz`: both should answer that all is well.

### Automatic tests
| Command | Does |
|---|---|
| `make test` | Tests the rules, on the test database |
| `make e2e` | Plays the main paths in a browser. It creates businesses, so never on the live site. Set `MAIL_DRIVER=off` and restart first: it signs up with invented email addresses |

---

## 13. Report a problem, clean up

Copy this for each problem:
```
Test number:   6.9
Link:          /test-barber/…
Who:           owner / customer
Device:        Android, Chrome, 360 wide, Bangla
Steps:         1. … 2. … 3. …
Should happen:
Happened:
How bad:       blocks everything / annoying / looks wrong
Picture:
```
Don't put real customers' names or numbers in it.

**Fix first:** two people with the same time, a lost booking, someone else's data visible, or an owner who can't log in.

**Clean up:** cancel open test bookings, then `disable EMAIL` for each test owner. That turns the page off, but the link stays taken. So don't use a link you want for a real business.

### Result
| Date | Version (`git log -1 --oneline`) | Tested by | Passed | Failed | Ready for release? |
|---|---|---|---|---|---|
| | | | | | |
