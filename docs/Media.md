# Media: open the accounts and promote BookMySerial

What to open, what to write in it, what to post, and how to turn it into customers. "Customers" here are **business owners** (barbers, doctors, turfs, coaching centers). Their own customers come later, through them.

Platform menus and rules change. Where a step looks different, follow the platform's own help page. To test the product itself, use [TESTING.md](TESTING.md).

---

## 1. Before you promote anything

Do these first. Sending people to a site that isn't ready wastes your best contacts.

- [ ] **Buy the domain** and set `BASE_URL` ([OPERATIONS.md](OPERATIONS.md) §9). QR codes hold the full address, so printed ones break if it changes later.
- [ ] The live site opens over HTTPS, and `/readyz` says `ready`.
- [ ] Emails arrive in a normal inbox. New owners can't open their page without the confirmation email.
- [ ] Walk through "The 15-minute test" in [TESTING.md](TESTING.md) on the live site.
- [ ] **Decide the price.** The site promises 3 free months. Don't publish a price after that until you have chosen one.
- [ ] Have `/privacy` and `/terms` read by a lawyer.
- [ ] Pick one phone number for the business. Don't use your private one: it will be public.

In this file, replace `YOUR-SITE` with your real address and `YOUR-NUMBER` with the business number.

---

## 2. Your brand kit (make it once, use it everywhere)

| Item | Use |
|---|---|
| Name | BookMySerial |
| Username | `bookmyserial`. If taken: `bookmyserialbd`, then `getbookmyserial`. Use the **same one everywhere** |
| Short line (English) | Online booking for small businesses |
| Short line (Bangla) | ছোট ব্যবসার জন্য অনলাইন বুকিং |
| Main message (English) | Never answer "Is 5pm free?" again. |
| Main message (Bangla) | বারবার "৫টায় খালি আছে?" আর শুনতে হবে না। |
| Offer | Free for 3 months. Ready in about 5 minutes. / ৩ মাস ফ্রি। প্রায় ৫ মিনিটেই তৈরি। |
| Profile picture | `web/static/icon-512.png` |
| Link | `https://YOUR-SITE` |

**Bio, English (short):**
> Online booking for barbers, clinics, turfs and classes. Customers pick a time and get their serial. No app. Free for 3 months.

**Bio, Bangla (short):**
> সেলুন, চেম্বার, টার্ফ ও ক্লাসের জন্য অনলাইন বুকিং। কাস্টমার নিজেই সিরিয়াল নেবেন। অ্যাপ লাগবে না। ৩ মাস ফ্রি।

**About, longer:**
> BookMySerial gives your business its own booking page. Customers open your link, pick a free time, and type their name and phone number. No app and no account. You see the whole day on one screen, and the same time can't be booked twice. Works in Bangla and English. Free for 3 months.

**Pictures to prepare**

| Picture | Size (pixels) |
|---|---|
| Profile | 512 × 512 |
| Facebook cover | 1640 × 624, important parts in the middle |
| Square post | 1080 × 1080 |
| Tall post | 1080 × 1350 |
| Story, Reel, TikTok, Short | 1080 × 1920 |
| YouTube banner | 2560 × 1440, text in the middle |

Canva's free plan is enough. Take screenshots on a phone from a **test business** with invented names. Never show a real customer's name or number.

---

## 3. Open the accounts

### Order
| # | Account | Why | When |
|---|---|---|---|
| 1 | Business email (Google) | Every other account hangs on it | Day 1 |
| 2 | Facebook Page | Where small business owners in Bangladesh are easiest to reach | Day 1 |
| 3 | WhatsApp Business | Where they will talk to you | Day 1 |
| 4 | Instagram | Salons, beauty, photo studios. Shares posts with Facebook | Day 2 |
| 5 | YouTube | The "how to" videos you send to owners | Day 3 |
| 6 | TikTok | Free reach for short videos | Day 3 |
| 7 | LinkedIn Page | Consultants, clinics, partners | Week 2 |
| 8 | Google Search Console | Be found in Google search | Week 2 |
| 9 | Meta ads account | Only after free posts have shown what works | Week 4 |

You don't need all of them to start. **1, 2 and 3 are enough for the first 10 owners.**

### Safety for every account
- A different long password for each, kept in a password manager.
- Two-step login on, with the backup codes stored somewhere safe.
- Give helpers their own role. Never share your password.
- Your real name where the platform asks for a person. Fake profiles get closed, and the Page goes with them.
- Write the recovery email and phone number in the list at the end of this file. **Never write passwords there.**

### 3.1 Business email
1. Go to `accounts.google.com` → **Create account** → for work or business.
2. Use an address such as `bookmyserial.bd@gmail.com`.
3. Add a recovery phone and email. Turn on 2-Step Verification.
4. Later, when you own the domain, add `hello@YOUR-SITE`. It looks more trustworthy.
5. Put the public address in `CONTACT_EMAIL`, so it shows on the site.

### 3.2 Facebook Page
1. Log in with your real personal profile. Visitors to the Page don't see who runs it.
2. Menu → **Pages** → **Create new Page**.
3. Name `BookMySerial`, category *Software company* or *Internet company*, bio from §2.
4. Add the profile picture, cover, phone, email and website.
5. Set the username, so the address is `facebook.com/bookmyserial`.
6. Set the Page's button to **Sign up** → `https://YOUR-SITE/signup`.
7. In Messenger settings, add a greeting and the ready answers from §6.
8. Add a second trusted person with full access, so a locked profile doesn't lose the Page.
9. Publish 3 posts **before** you invite anyone.

### 3.3 WhatsApp Business
1. Install **WhatsApp Business** (not the normal app) with the business number.
2. Fill in the profile: name, category, description, hours, email, website.
3. **Greeting message:**
   > আসসালামু আলাইকুম! BookMySerial-এ স্বাগতম। আপনার ব্যবসার ধরন লিখুন (সেলুন, চেম্বার, টার্ফ, কোচিং…), আমরা পেজ খুলতে সাহায্য করব।
4. **Quick replies:** `/link` (sign-up link), `/how` (3 steps), `/free` (the offer), `/demo` (a demo page).
5. **Labels:** New · Demo given · Signed up · Active · Not now.
6. Link it to the Facebook Page.

**Don't send mass messages to strangers.** People report them and the number can be banned. Broadcast lists hold up to 256 people, reach only those who saved your number, and WhatsApp has been testing monthly limits on them. Message people who asked, or one person at a time with a personal text.

### 3.4 Instagram
1. Create an account with the business email, then Settings → switch to a **professional account** → Business.
2. Connect it to the Facebook Page.
3. Add the bio and the link. Make 3 highlights: *How it works*, *Business types*, *Questions*.
4. Post at least 6 pictures before following anyone.

### 3.5 YouTube
1. Log in with the business email → **Create a channel**, name and username from §2.
2. Verify the phone number, which allows longer videos and your own thumbnails.
3. Add the banner, description and website link.
4. First video: "Open your booking page in 5 minutes" in Bangla (script in §5).

### 3.6 TikTok
1. Sign up with the business email, then Settings → Account → **switch to Business account**.
2. Add the bio and link. A clickable link may need a business account, a registration paper or 1,000 followers, depending on the country. If you can't add one, write the address in the bio.
3. Business accounts can only use TikTok's commercial music.

### 3.7 LinkedIn
1. Complete your personal profile first. A Page needs a person behind it.
2. For Business → **Create a Company Page** → fill in the name, website, industry (*Software Development*) and logo.
3. Post the story of building the product. Your personal posts will reach more people than the Page.

### 3.8 Google
- **Search Console:** `search.google.com/search-console` → add your domain → verify with the DNS record → ask Google to index the homepage.
- **Google Business Profile: not for BookMySerial.** Google only accepts businesses that meet customers in person, so an online-only service isn't eligible. **Your owners' shops usually are.** Help each owner put their booking link on their own profile: a very useful favor, and it brings them bookings.

### 3.9 Meta ads account (later)
1. Open Meta Business Suite → Settings → add the Page, Instagram and WhatsApp.
2. Create an ad account. Choose the country, currency and time zone carefully: they are hard to change.
3. Add a payment method. Meta has added **bKash** in Bangladesh. An international card also works if your bank has enabled foreign payments.
4. Set an account **spending limit** before the first ad.

---

## 4. Who to approach first

Pick **one type and one area**. Ten barbers in one area talk to each other; ten different businesses in ten cities don't.

| Type | Their daily problem | Say this |
|---|---|---|
| Barber, beauty parlour | Phone rings while working | "Customers take a time themselves. You keep cutting." |
| Doctor, dentist, physio | Serials on paper, full waiting room | "Each patient gets a time and a code." |
| Football or cricket turf, badminton | "Is 8pm free?" all day, and two teams at once | "The same hour can't be booked twice." |
| Yoga, gym, dance, coaching | Who is coming, and is there space? | "Set 20 places. It stops at 20." |
| Tutor, music teacher | Moving lessons back and forth | "Students move their own lesson, until the limit you set." |
| Workshop, event | Counting names in a chat | "People book tickets and show a code at the door." |

**Good first choice: turfs or barbers.** They get many calls and feel the problem every day.

**Don't promise what it doesn't do:** no online payment by customers, no automatic SMS or WhatsApp, no separate staff logins, no hotel nights, no numbered seats. The owner sends reminders from their own WhatsApp with one tap.

### The first 10 owners
1. List 30 businesses you or your friends already know.
2. Visit at a quiet hour. Show it on your phone in 2 minutes.
3. Set the page up **together**, on their phone. Let them press the buttons.
4. Print their poster (**More → Share your page → Print a poster**) and hang it before you leave.
5. Make one real booking with them.
6. Call after 2 days and after 7 days. Ask: "What was annoying?"
7. When they are happy: "Which two shop owners should I show this to?"

**What to say (30 seconds):**
> ভাই, দিনে কতবার ফোন আসে "এখন আসলে হবে?" জানতে? এই লিংকটা কাস্টমারকে দিলে ওঁরা নিজেরাই খালি সময় দেখে সিরিয়াল নেবেন। একই সময় দুজন পাবেন না। অ্যাপ লাগে না। ৩ মাস ফ্রি। ৫ মিনিট দিলে এখনই খুলে দিই?

**A first message, one person at a time:**
> আসসালামু আলাইকুম [নাম] ভাই/আপা। আমি [আপনার নাম], BookMySerial থেকে। [দোকানের নাম]-এর জন্য একটা বুকিং পেজ ফ্রি খুলে দিতে পারি, যাতে কাস্টমার নিজেই সময় নিতে পারেন। ২ মিনিটে দেখাব?

If they say no or don't answer twice, stop.

---

## 5. What to post

**Every week:** 3 posts, 2 short videos, and a story on most days. One good video can go to Facebook, Instagram, TikTok and YouTube.

| Day | Post |
|---|---|
| Saturday | A problem owners know ("Phone rings, scissors in hand") |
| Monday | Short video: one feature in 20 seconds |
| Wednesday | One business type and how it uses the page |
| Thursday | Short video: a real owner, or how to do something |
| Friday | A question to the audience |

### First 14 days
| Day | Post |
|---|---|
| 1 | Who we are (post A) |
| 2 | Video: customer books in under a minute |
| 3 | The phone problem (post B) |
| 4 | For barbers and salons |
| 5 | Video: open your page in 5 minutes |
| 6 | Question: "How many calls a day only ask for a free time?" |
| 7 | For turfs (post C) |
| 8 | Sick day: cancel the whole day at once (post D) |
| 9 | Video: Print the poster, scan it, book |
| 10 | For doctors and clinics |
| 11 | "Do my customers need an app?" (post E) |
| 12 | For coaching and classes |
| 13 | Video: reminder on WhatsApp with one tap |
| 14 | What we learned from our first owners, with their permission |

### Ready posts

**A. Who we are**
> বারবার "৫টায় খালি আছে?" আর শুনতে হবে না।
>
> BookMySerial দিয়ে আপনার দোকান, চেম্বার, মাঠ বা ক্লাসের নিজের বুকিং পেজ খুলুন। কাস্টমার খালি সময় বেছে নিজেই সিরিয়াল নেবেন। অ্যাপ বা অ্যাকাউন্ট লাগবে না।
>
> ৩ মাস ফ্রি। প্রায় ৫ মিনিটেই তৈরি।
> 👉 YOUR-SITE

**B. The phone problem (salon)**
> হাতে কাঁচি, পকেটে ফোন বাজছে। 📞
> লিংকটা দিয়ে রাখুন। কাস্টমার নিজেই সময় বেছে নেবেন, আপনি কাজে মন দিন।
> 👉 YOUR-SITE

**C. Turf**
> রাত ৮টার মাঠ, দুই দলই বলছে "আমাদের বুকিং"? ⚽
> BookMySerial-এ একই মাঠ একই সময়ে দুবার বুক হয় না। দল লিংক খুলে খালি সময় দেখে নেবে।
> 👉 YOUR-SITE

**D. Sick day**
> হঠাৎ অসুস্থ? একবারে পুরো দিন বাতিল করুন। কাকে কাকে জানাতে হবে, তার তালিকা পাবেন, WhatsApp মেসেজও লেখা থাকবে।
> 👉 YOUR-SITE

**E. Do they need an app?**
> "কাস্টমারের কি অ্যাপ লাগবে?" না।
> লিংক খুলে সময় বেছে নাম আর ফোন নম্বর দিলেই বুকিং শেষ।
> 👉 YOUR-SITE

**F. English**
> Never answer "Is 5pm free?" again.
> Give your customers one link. They see your free times and book in under a minute. No app, no account. Free for 3 months.
> 👉 YOUR-SITE

**Hashtags:** 3 to 5 are enough, such as `#BookMySerial #অনলাইনবুকিং #ছোটব্যবসা #SmallBusinessBD`, plus one for the type (`#turfbooking`, `#salonbd`).

### Video scripts

**1. The customer books (20 seconds, tall)**
| Seconds | Picture | Text on screen |
|---|---|---|
| 0–3 | Barber working, phone ringing | "৫টায় খালি আছে?" 😩 |
| 3–8 | Scan the poster | স্ক্যান করুন |
| 8–14 | Pick a time, type a name | সময় বেছে নিন |
| 14–17 | "You're booked!" with the code | সিরিয়াল পেয়ে গেছেন |
| 17–20 | Logo and address | ৩ মাস ফ্রি |

**2. Open your page (60 to 90 seconds)**
Record the phone screen: Sign up → choose the business type → name and phone → first service → open hours → share. Speak slowly, in Bangla. Hide notifications and use a test business.

**3. The reminder (15 seconds)**
Today page → **Reminders** → **Remind** → WhatsApp opens with the text ready → send.

Put text on every video: many people watch without sound.

### Facebook groups
- Join groups of salon owners, turf players, coaching teachers and local areas. Read the rules.
- Help first: answer questions for a week before you post your own link.
- Say openly that you made the product.
- Don't paste the same post in ten groups in one day. It looks like spam.

---

## 6. Ready answers

| Question | Answer |
|---|---|
| দাম কত? | প্রথম ব্যবসা ৩ মাস ফ্রি। *(Add the price once you've decided it.)* |
| কাস্টমারের অ্যাপ লাগবে? | না। লিংক খুলে সময় বেছে নাম ও ফোন নম্বর দিলেই হবে। |
| SMS যায়? | না। আপনি নিজের WhatsApp থেকে এক চাপে রিমাইন্ডার পাঠাবেন, মেসেজ লেখাই থাকে। |
| টাকা কীভাবে পাব? | কাস্টমার সরাসরি আপনাকে দেবেন। আমরা কাস্টমারের টাকা ধরি না। |
| ফোনে যাঁরা বুক করেন? | আপনি নিজে যোগ করবেন। তখন ওই সময় অনলাইনেও আর খালি দেখাবে না। |
| কয়েকজন কাজ করলে? | সবার নাম যোগ করুন। কাস্টমার নাম বেছে নেবেন, বা যিনি ফাঁকা আছেন। |
| কম্পিউটার লাগবে? | না, ফোনেই সব হয়। |

**An angry comment:** answer once, politely, in public. Say you'll fix it, then move to a private message. Delete only spam and abuse, not criticism.

---

## 7. Paid ads

Wait until **5 owners use it every week** and one free post has clearly done better than the others. Ads make a working message louder. They don't repair a weak one.

1. Take the best free post or video.
2. Goal: **messages** (WhatsApp or Messenger). Owners want to ask before they sign up.
3. People: one city, one business type, 22 to 50 years old.
4. Start with a small daily amount you can afford to lose completely, for 5 to 7 days.
5. Run 2 versions with only **one** difference, such as the first line.
6. Stop the weaker one. Don't change anything in the first 3 days.
7. Compare **cost per owner who opened a page**, not likes.

---

## 8. Measure every week

Use a simple sheet and fill it every Thursday:

| Number | Where it comes from |
|---|---|
| Businesses talked to | Your own list |
| New sign-ups | `app accounts` |
| Pages open and shared | Ask, or visit their page |
| Owners with a booking this week | Ask in the weekly call |
| Where they heard of you | **Ask every new owner** |
| Cost per open page | Ad cost ÷ pages opened from ads |

The site has no visitor statistics, so asking "where did you hear about us?" is the way to know what works.

**Goal for the first 90 days** (from the pilot in PLAN.md): 5 to 10 real businesses, and 60% or more still using it after 4 weeks. If people sign up and stop, fix the product before you promote more.

| Days | Focus |
|---|---|
| 1–14 | Accounts open, first posts, 3 owners set up in person |
| 15–45 | 10 owners, weekly calls, fix the top 3 complaints |
| 46–90 | Owners bring owners, first small ads, second business type |

---

## 9. Rules that protect you
- No bought followers, likes or reviews. No invented owners or quotes.
- Ask in writing before showing a shop's name, face or numbers.
- Never publish customers' names or phone numbers, and never use them for your own advertising.
- Don't say "the best" or "number 1". Say what it does.
- Use only music and pictures you are allowed to use.

---

## 10. Your account list

Fill this in. **No passwords here:** this file is in git.

| Account | Address or username | Owner | Two-step login | Done |
|---|---|---|---|---|
| Domain | | | ☐ | ☐ |
| Business email | | | ☐ | ☐ |
| Facebook Page | | | ☐ | ☐ |
| WhatsApp Business | | | ☐ | ☐ |
| Instagram | | | ☐ | ☐ |
| YouTube | | | ☐ | ☐ |
| TikTok | | | ☐ | ☐ |
| LinkedIn | | | ☐ | ☐ |
| Google Search Console | | | ☐ | ☐ |
| Meta ads | | | ☐ | ☐ |

---

## Sources for the platform rules
Checked 2026-12-25. The rest of the steps come from general knowledge of the platforms.
- Google Business Profile: [who is eligible](https://support.google.com/business/answer/13763036)
- WhatsApp: [broadcast lists](https://chatmaxima.com/blog/whatsapp-broadcast-list/), [limits being tested](https://techcrunch.com/2025/03/18/whatsapp-will-soon-limit-number-of-broadcast-messages-users-and-businesses-can-send/)
- TikTok: [link in the bio](https://buffer.com/library/how-to-put-a-link-in-tiktok-bio/), [business accounts](https://blog.hootsuite.com/tiktok-for-business/)
- Meta ads: [paying with bKash](https://thefinancialexpress.com.bd/trade/small-businesses-in-bangladesh-can-now-pay-for-meta-ads-with-bkash)
