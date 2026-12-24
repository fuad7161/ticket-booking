package landing

import (
	"context"

	"bookingapp/internal/i18n"
)

// say translates a text, sayf one with values in it.
func say(ctx context.Context, text string) string { return i18n.From(ctx).T(text) }

func sayf(ctx context.Context, format string, args ...any) string {
	return i18n.From(ctx).F(format, args...)
}
