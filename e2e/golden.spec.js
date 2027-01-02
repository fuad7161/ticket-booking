const { test, expect } = require("@playwright/test");

// Set E2E_SHOTS to a folder to keep a picture of every screen.
const shots = process.env.E2E_SHOTS;

// check looks at every screen the same way: nothing wider than the phone, no
// script errors, no blocked content.
function watch(page) {
  const problems = [];
  page.on("pageerror", (e) => problems.push(String(e)));
  page.on("console", (m) => {
    // A 422 is a form with a message, not a broken page.
    if (m.type() === "error" && !/status of 4(22|29)/.test(m.text())) problems.push(m.text());
  });
  return async (name) => {
    const extra = await page.evaluate(() => document.documentElement.scrollWidth - window.innerWidth);
    expect(extra, `${name} is wider than the screen`).toBeLessThanOrEqual(0);
    expect(problems, name).toEqual([]);
    if (shots) await page.screenshot({ path: `${shots}/${name}.png`, fullPage: true });
  };
}

async function openShop(page, look, group) {
  const id = Date.now().toString(36) + Math.random().toString(36).slice(2, 6);
  await page.goto("/signup");
  await look("signup");
  await page.fill("#email", `e2e-${id}@example.com`);
  await page.fill("#password", "a long password");
  await page.click("main button[type=submit]");
  await page.waitForURL("**/setup");
  await page.goto("/setup?type=other");
  await page.fill("#name", `Test Shop ${id}`);
  await page.fill("#phone", "01711000009");
  await look("setup");
  await page.click("main button[type=submit]");
  await page.waitForURL("**/services/new");
  await page.goto(`/services/new?kind=${group ? "group" : "one"}`);
  await page.fill("#name", group ? "Yoga" : "Haircut");
  await look(`service-${group ? "group" : "one"}`);
  await page.locator('main form button[type="submit"]').last().click();
  await page.waitForURL("**/hours?first=1");
  const service = new URL(page.url()).pathname.replace("/hours", "");
  await look(`hours-${group ? "group" : "one"}`);
  // Open every day, whatever the page suggests.
  if (group) {
    const days = page.locator('select[name="day"]');
    const times = page.locator('input[name="time"]');
    for (let i = 0; i < Math.min(await days.count(), 7); i++) {
      await days.nth(i).selectOption(String(i));
      await times.nth(i).fill("18:00");
    }
  } else {
    for (let d = 0; d < 7; d++) {
      const open = page.locator(`input[name="open-${d}"]`);
      if (!(await open.isChecked())) await open.check({ force: true });
      await page.fill(`input[name="from-${d}"]`, "09:00");
      await page.fill(`input[name="to-${d}"]`, "20:00");
    }
  }
  await page.getByRole("button", { name: "Continue" }).click();
  await page.waitForURL("**/share?new");
  await look("share");
  const link = await page.evaluate(() => document.body.innerText.match(/\/(test-shop-[a-z0-9-]+)/)[1]);
  return { link: "/" + link, service };
}

async function book(page, look, shop, name, tel) {
  await page.goto(shop.link + shop.service);
  // Four days ahead: customers can still change it.
  await page.locator(".day-strip a").nth(3).click();
  await expect(page.locator(".day-strip a").nth(3)).toHaveAttribute("aria-current", "date");
  await look("times");
  await page.locator(".time-grid a").first().click();
  await page.waitForSelector("#phone");
  await page.fill("#name", name);
  await page.fill("#phone", tel);
  await look("details");
  await page.locator("main form button[type=submit]").last().click();
  await page.waitForURL("**/b/**");
  await look("booked");
  return page.url().split("?")[0];
}

test("a business opens, a customer books, moves and cancels, the owner runs the day", async ({ page, browser }) => {
  const look = watch(page);
  const shop = await openShop(page, look, false);

  const customer = await (await browser.newContext({ viewport: { width: 360, height: 740 }, isMobile: true, hasTouch: true })).newPage();
  const see = watch(customer);
  const manage = await book(customer, see, shop, "Rahim Uddin", "01711000001");

  // The bell tells the owner.
  await page.goto("/dashboard");
  await expect(page.locator(".bell-count")).toHaveText("1");
  await look("today");
  await page.click(".bell");
  await expect(page.locator("main")).toContainText("New booking from Rahim Uddin");
  await look("news");
  await page.click("main .card-link");
  await expect(page.locator("main")).toContainText("Booking code");
  await look("booking");
  const own = page.url();

  // Move, by the customer.
  await customer.goto(manage);
  await customer.locator('main a[href$="/move"]').click();
  await see("move");
  await customer.locator(".time").nth(2).click();
  await customer.getByRole("button", { name: "Move my booking" }).click();
  await customer.waitForURL((u) => !u.pathname.endsWith("/move"));
  await see("moved");

  // A message and a reminder, by the owner.
  await page.goto(own);
  await page.fill("#message", "Please come 5 minutes early");
  await page.getByRole("button", { name: "Send" }).click();
  await expect(page.locator("main")).toContainText("on their booking page now");
  await customer.goto(manage);
  await expect(customer.locator("main")).toContainText("Please come 5 minutes early");
  await see("message");
  await page.context().route("https://wa.me/**", (r) => r.fulfill({ body: "whatsapp" }));
  await page.locator("[data-remind]").click();
  await expect(page.locator("[data-remind]")).toContainText("Reminded");

  // A phone booking, added by the owner, tomorrow.
  await page.goto("/bookings/new");
  const day = new Date(Date.now() + 2 * 86400e3).toISOString().slice(0, 10);
  await page.fill("#date", day);
  await page.locator("#date").dispatchEvent("change");
  await expect(page.locator('#times input[name="date"]')).toHaveValue(day);
  await page.locator(".time").first().click();
  await page.fill("#name", "Karim");
  await page.fill("#phone", "01711000002");
  await look("add-booking");
  await page.getByRole("button", { name: "Add booking" }).click();
  await expect(page.locator("main")).toContainText("Booking added.");
  await page.getByRole("link", { name: "Back to the day" }).click();
  await expect(page.locator("main")).toContainText("Karim");
  await look("day");
  await page.goto("/bookings");
  await look("week");

  // The month: switch that day off for customers, then on again.
  await page.goto("/calendar?date=" + day);
  await look("calendar");
  const whole = page.locator("#day-plan .switch").first();
  await whole.click();
  await expect(page.locator("#day-" + day)).toContainText("Off");
  await look("calendar-off");
  await whole.click();
  await expect(page.locator("#day-" + day)).not.toContainText("Off");
  await page.goto("/bookings");
  await page.fill("#q", "karim");
  await page.press("#q", "Enter");
  await expect(page.locator("main")).toContainText("Karim");
  await look("search");

  // The customer cancels.
  await customer.goto(manage);
  await customer.getByText("Cancel booking").first().click();
  await customer.locator("main form[action$='/cancel'] button").click();
  await expect(customer.locator("main")).toContainText(/cancelled/i);
  await see("cancelled");

  // Sick day.
  await page.goto("/bookings/cancel-day?date=" + day);
  await look("cancel-day");
  await page.fill("#reason", "Sorry, I'm sick");
  await page.getByRole("button", { name: "Cancel the day" }).click();
  await expect(page.locator("main")).toContainText("Karim");
  await look("calls");
  await page.goto("/account");
  await look("account");
  await page.goto("/business");
  await look("business");

  // A logo and an address, for customers too.
  await page.locator("label[for=tab-location]").first().click();
  await page.fill("#address", "House 12, Road 7");
  await page.setInputFiles("#logo", "../web/static/icon-512.png");
  await expect(page.locator("#logo-form img")).toBeVisible();
  await expect(page.locator("#top-brand img")).toBeVisible();
  await expect(page.locator("#address")).toHaveValue("House 12, Road 7");
  await page.getByRole("button", { name: "Save changes" }).click();
  await page.waitForURL("**/business?saved&tab=location");
  await look("business-logo");

  // The exact spot, on a stand-in for the map: tests never load the real one.
  await page.route("https://tile.openstreetmap.org/**", (r) => r.fulfill({ path: "../web/static/icon-180.png" }));
  await page.context().grantPermissions(["geolocation"]);
  await page.context().setGeolocation({ latitude: 23.780573, longitude: 90.419312, accuracy: 10 });
  await page.getByRole("button", { name: "Choose on the map" }).click();
  await expect(page.locator("[data-map-note]")).toContainText("Zoom in"); // too far out for a door
  await expect(page.getByRole("button", { name: "Use this spot" })).toBeDisabled();
  await page.getByRole("button", { name: "Use my location" }).click();
  await expect(page.getByRole("button", { name: "Use this spot" })).toBeEnabled();
  await look("map");
  await page.getByRole("button", { name: "Use this spot" }).click();
  await expect(page.locator("#map_pin")).toHaveValue(/^23\.7805\d*,90\.4193\d*$/);
  await page.getByRole("button", { name: "Save changes" }).click();
  await expect(page.getByText("Chosen. Customers get directions")).toBeVisible();
  await page.goto("/share");
  await expect(page.locator("[data-qr] image")).toHaveAttribute("href", /share\/logo/);
  for (const [name, file] of [["Download the QR code", /-qr\.png$/], ["Big picture for printing", /-qr-print\.png$/]]) {
    const saved = page.waitForEvent("download");
    await page.getByRole("link", { name }).click();
    expect((await saved).suggestedFilename()).toMatch(file);
    expect((await saved).url()).toMatch(/^blob:/); // drawn here, not the plain code
  }
  await look("qr");
  await customer.goto(shop.link);
  await expect(customer.locator("main img")).toBeVisible();
  await expect(customer.locator("main")).toContainText("House 12, Road 7");
  await expect(customer.getByRole("link", { name: "Get directions" })).toHaveAttribute("href", /destination=23\.7805\d*%2C90\.4193/);
  await see("shop-logo");
});

test("a class with several spots", async ({ page, browser }) => {
  const look = watch(page);
  const shop = await openShop(page, look, true);
  const customer = await (await browser.newContext({ viewport: { width: 360, height: 740 }, isMobile: true, hasTouch: true })).newPage();
  const see = watch(customer);
  await customer.goto(shop.link + shop.service);
  await customer.locator(".time-grid a").first().click();
  await customer.fill("#name", "Mina");
  await customer.fill("#phone", "01711000003");
  await see("class-details");
  await customer.locator("main form button[type=submit]").last().click();
  await customer.waitForURL("**/b/**");
  await see("ticket");
  await page.goto("/dashboard/news");
  await page.click("main .card-link");
  await page.getByRole("link", { name: "Back to the day" }).click();
  await expect(page.locator("main")).toContainText("1 person");
  await look("class-day");
  await page.getByRole("link", { name: "Cancel all" }).click();
  await look("cancel-class");
});

test("plain pages", async ({ page }) => {
  const look = watch(page);
  for (const path of ["/login", "/reset", "/privacy", "/terms", "/blog", "/blog/turf-booking", "/"]) {
    await page.goto(path);
    await look("page" + path.replaceAll("/", "-"));
  }
});

test("the service worker starts", async ({ page }) => {
  await page.goto("/privacy");
  const state = await page.evaluate(async () => {
    await navigator.serviceWorker.register("/sw.js");
    return (await navigator.serviceWorker.ready).active !== null;
  });
  expect(state).toBe(true);
});

test("the homepage leads to log in and sign up, in both languages", async ({ page }) => {
  const look = watch(page);
  await page.goto("/");
  await expect(page.getByRole("banner").getByRole("link", { name: "Log in" })).toBeVisible();
  await page.getByRole("button", { name: "7:30 PM" }).click();
  await expect(page.locator("[data-slip-time]")).toHaveText("7:30 PM");
  await page.getByRole("banner").getByRole("link", { name: "Sign up" }).click();
  await page.waitForURL("**/signup");

  // The language stays on the same page, and on the next ones.
  await page.getByRole("button", { name: "বাংলা" }).click();
  await expect(page).toHaveURL(/\/signup$/);
  await expect(page.locator("html")).toHaveAttribute("lang", "bn");
  await look("bn-signup");
  await page.goto("/");
  await look("bn-home");
  await page.getByRole("banner").getByRole("link", { name: "লগ ইন" }).click();
  await page.fill("#email", "nobody@example.com");
  await page.fill("#password", "a wrong password");
  await page.click("main button[type=submit]");
  await expect(page.locator("main")).toContainText("আবার চেষ্টা করুন");
  await page.getByRole("button", { name: "English" }).click();
  await expect(page.locator("html")).toHaveAttribute("lang", "en");
});

test("a customer books in Bangla", async ({ page, browser }) => {
  const shop = await openShop(page, watch(page), false);
  const phone = await browser.newContext({ viewport: { width: 360, height: 740 }, locale: "bn-BD" });
  const customer = await phone.newPage();
  const see = watch(customer);
  await customer.goto(shop.link);
  await expect(customer.locator("main")).toContainText("কী বুক করতে চান?");
  await see("bn-shop");
  await customer.goto(shop.link + shop.service);
  await customer.locator(".day-strip a").nth(3).click();
  await expect(customer.locator(".day-strip a").nth(3)).toHaveAttribute("aria-current", "date");
  await see("bn-times");
  await customer.locator(".time-grid a").first().click();
  await customer.locator("main form button[type=submit]").last().click();
  await expect(customer.locator("main")).toContainText("আপনার নাম লিখুন।");
  await customer.fill("#name", "রহিম উদ্দিন");
  await customer.fill("#phone", "01711000005");
  await customer.locator("main form button[type=submit]").last().click();
  await customer.waitForURL("**/b/**");
  await expect(customer.locator("main")).toContainText("বুকিং হয়ে গেছে!");
  await see("bn-booked");
});

test("a break in the day, copied to every open day", async ({ page }) => {
  const look = watch(page);
  const shop = await openShop(page, look, false);
  const hours = shop.service + "/hours";
  const second = page.locator('input[name="from2-1"]');
  await page.goto(hours);
  await expect(second).toBeHidden();
  await page.locator(".break-switch").check();
  const first = await page.locator("[data-day] input[type=checkbox]").first().getAttribute("name");
  const day = first.split("-")[1];
  await page.fill(`input[name="to-${day}"]`, "13:00");
  await page.fill(`input[name="from2-${day}"]`, "15:00");
  await page.fill(`input[name="to2-${day}"]`, "21:00");
  await page.locator("[data-copy-days]").click();
  await expect(second).toHaveValue("15:00");
  await look("hours-break");
  await page.getByRole("button", { name: "Save" }).click();
  await expect(page.locator("main")).toContainText("Saved.");
  await expect(second).toHaveValue("15:00");

  // Without the break the second times are gone.
  await page.locator(".break-switch").uncheck();
  await page.getByRole("button", { name: "Save" }).click();
  await expect(page.locator("main")).toContainText("Saved.");
  await expect(second).toBeHidden();
  await expect(second).toHaveValue("");
});
