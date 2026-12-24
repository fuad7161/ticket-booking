package maintenance

import (
	"bytes"
	"log/slog"
	"strings"
	"testing"
	"time"

	"bookingapp/internal/booking"
	"bookingapp/internal/booking/bookingtest"
	"bookingapp/internal/platform/clock"
	"bookingapp/internal/platform/db/dbtest"
)

func TestNightly(t *testing.T) {
	t.Parallel()
	db, now := dbtest.New(t), time.Now()
	clk := clock.NewFake(now)
	eng, err := booking.New(booking.Config{DB: db, Clock: clk, TokenKey: bookingtest.TokenKey})
	if err != nil {
		t.Fatal(err)
	}
	p := bookingtest.NewProvider(t, db)
	svc := p.Service(t, bookingtest.Appointment("Haircut", 30*time.Minute))
	slot := p.Slot(t, svc, now.Add(48*time.Hour))
	c, err := eng.Create(t.Context(), booking.CreateInput{ProviderID: p.Provider.ID, SlotID: slot.ID, Quantity: 1, Via: booking.ViaOnline,
		IdempotencyKey: strings.Repeat("k", 20), Customer: booking.CustomerInput{Name: "Rahim", Phone: "+8801711000001"}})
	if err != nil {
		t.Fatal(err)
	}
	log := &bytes.Buffer{}
	w := &Worker{DB: db, Clock: clk, Log: slog.New(slog.NewTextHandler(log, nil)), Engine: eng, RetentionMonths: 24}
	run := func() string {
		t.Helper()
		log.Reset()
		if err := w.Run(t.Context()); err != nil {
			t.Fatal(err)
		}
		return log.String()
	}
	name := func() string {
		b, _ := eng.Get(t.Context(), c.Booking.ProviderID, c.Booking.ID)
		return b.CustomerName
	}
	if out := run(); strings.Contains(out, "ERROR") || name() != "Rahim" {
		t.Errorf("a healthy database: %s", out)
	}
	clk.Set(now.AddDate(3, 0, 0))
	w.RetentionMonths = 0
	if run(); name() != "Rahim" {
		t.Error("removed although keeping is on")
	}
	w.RetentionMonths = 24
	if run(); name() == "Rahim" {
		t.Error("an old customer is still there")
	}
	if _, err := db.Exec(t.Context(), `UPDATE slots SET booked_count = 0`); err != nil {
		t.Fatal(err)
	}
	if out := run(); !strings.Contains(out, "level=ERROR") || !strings.Contains(out, "booked_count") {
		t.Errorf("a broken database raised no alert: %s", out)
	}
}
