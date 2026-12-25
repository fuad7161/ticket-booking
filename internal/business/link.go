package business

import (
	"context"
	"slices"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"

	"bookingapp/internal/booking"
	"bookingapp/internal/i18n"
	"bookingapp/internal/store"
)

// A business's link is its unique name on the whole site: two owners may both
// be called D-Box, but only one of them has /dbox. It is printed on QR codes,
// so it never changes. (Not the owner's email: that would publish it, and it
// can change.)

// linkProblem says what is wrong with a link before looking for its owner.
func linkProblem(slug string) i18n.Text {
	switch {
	case !slugFormat.MatchString(slug):
		return i18n.Say("Use 3 to 50 English letters, numbers or dashes.")
	case slices.Contains(reserved, slug):
		return i18n.Say("That link is used by this site. Try another one.")
	}
	return i18n.Text{}
}

const linkTaken = "Someone already uses that link. Choose another one."

// CheckLink says whether a new business can have a link: an empty problem
// means yes. When it can't, free has up to three similar ones that it can.
func (s *Service) CheckLink(ctx context.Context, link, zone, kind string) (problem i18n.Text, free []string, err error) {
	link = strings.ToLower(strings.TrimSpace(link))
	if !slugFormat.MatchString(link) {
		return linkProblem(link), nil, nil
	}
	ideas := linkIdeas(link, zone, kind)
	taken, err := store.New(s.db).ListTakenSlugs(ctx, append([]string{link}, ideas...))
	if err != nil {
		return problem, nil, err
	}
	if problem = linkProblem(link); problem.Empty() {
		if !slices.Contains(taken, link) {
			return problem, nil, nil
		}
		problem = i18n.Say(linkTaken)
	}
	for _, idea := range ideas {
		if len(free) < 3 && !slices.Contains(taken, idea) && linkProblem(idea).Empty() {
			free = append(free, idea)
		}
	}
	return problem, free, nil
}

// linkIdeas adds what tells two businesses with one name apart: what they do,
// the city and the country. Then numbers.
func linkIdeas(link, zone, kind string) []string {
	var ends []string
	if t := FindType(kind); t.ID != "other" {
		ends = append(ends, t.ID)
	}
	if p, ok := findPlace(zone); ok {
		city := strings.ToLower(strings.ReplaceAll(p.Zone[strings.LastIndexByte(p.Zone, '/')+1:], "_", "-"))
		ends = append(ends, city, strings.ToLower(p.Region))
	}
	for n := 2; n <= 20; n++ {
		ends = append(ends, strconv.Itoa(n))
	}
	var out []string
	for _, end := range ends {
		if idea := trimTo(link, 49-len(end)) + "-" + end; !strings.HasSuffix(link, "-"+end) && !slices.Contains(out, idea) {
			out = append(out, idea)
		}
	}
	return out
}

// ShowTogether sets whether a business's page and the pages of the owner's
// other businesses list each other.
func (s *Service) ShowTogether(ctx context.Context, providerID int64, on bool) error {
	return pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		q := store.New(tx)
		p, err := q.LockProvider(ctx, providerID)
		if err != nil {
			return notFound(err)
		}
		if p.ShownTogether == on {
			return nil
		}
		if err := q.SetShownTogether(ctx, store.SetShownTogetherParams{ID: p.ID, ShownTogether: on}); err != nil {
			return err
		}
		return booking.AuditTx(ctx, q, p.ID, booking.Provider, "provider.together", "provider", p.ID,
			map[string]any{"shown_together": p.ShownTogether}, map[string]any{"shown_together": on})
	})
}
