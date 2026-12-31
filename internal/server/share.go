package server

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/png"
	"net/http"

	"rsc.io/qr"

	businesses "bookingapp/internal/business"
	"bookingapp/web/components/owner"
	"bookingapp/web/components/public"
)

// One QR code for everything an owner offers: it opens the business's page,
// which also lists the owner's other businesses.

// together returns the owner's other businesses that a business's page lists:
// the ones customers can book now.
func (s *Server) together(ctx context.Context, b business) ([]public.OtherBusiness, error) {
	if !b.ShownTogether {
		return nil, nil
	}
	a, err := s.Queries.GetAccountByProvider(ctx, b.ID)
	if isNoRows(err) { // demo businesses have no account
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	all, err := s.Queries.ListAccountProviders(ctx, a.ID)
	if err != nil {
		return nil, err
	}
	var out []public.OtherBusiness
	for _, p := range all {
		if p.ID == b.ID || !p.ShownTogether || p.ArchivedAt != nil || !s.open(p) {
			continue
		}
		other, err := newBusiness(b.lang, p)
		if err != nil {
			return nil, err
		}
		services, err := s.offers(ctx, other)
		if err != nil {
			return nil, err
		}
		if len(services) > 0 {
			out = append(out, public.OtherBusiness{Name: p.Name, Logo: other.view.Logo, URL: other.view.URL, Services: services})
		}
	}
	return out, nil
}

// offers is what customers can choose at one business; nothing while closed.
func (s *Server) offers(ctx context.Context, b business) ([]public.ServiceInfo, error) {
	if !s.open(b.Provider) {
		return nil, nil
	}
	services, err := s.Queries.ListActiveServices(ctx, b.ID)
	if err != nil {
		return nil, err
	}
	out := make([]public.ServiceInfo, 0, len(services))
	for _, svc := range services {
		out = append(out, serviceInfo(b, svc))
	}
	return out, nil
}

// shareQR is the code that opens the business's page, with its logo in the
// middle. The logo hides some of the code, so there it gets the most spare
// parts a QR code can have (level H).
func shareQR(o owned, link string) (owner.QR, error) {
	level := qr.M
	if o.Logo != "" {
		level = qr.H
	}
	path, size, err := qrPath(link, level)
	if err != nil {
		return owner.QR{}, err
	}
	code := owner.QR{Path: path, Box: public.QRBox(size), Size: size}
	if o.Logo != "" {
		code.Logo = "/share/logo?v=" + o.Logo
	}
	return code, nil
}

// qrLogo: GET /share/logo?v=1f2e3d, the logo for inside the QR code; with
// &print a big one.
func (s *Server) qrLogo(w http.ResponseWriter, r *http.Request, o owned) {
	l, err := s.Queries.GetLogo(r.Context(), o.Slug)
	if isNoRows(err) {
		s.notFound(w, r)
		return
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	picture, err := businesses.LogoForQR(l.Picture, r.URL.Query().Has("print"))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	cache := "no-cache"
	if r.URL.Query().Get("v") == l.Version {
		cache = "private, max-age=31536000, immutable"
	}
	w.Header().Set("Cache-Control", cache)
	w.Header().Set("Content-Type", "image/png")
	_, _ = w.Write(picture)
}

func (s *Server) posterPage(w http.ResponseWriter, r *http.Request, o owned) {
	link, text := s.publicLink(o)
	code, err := shareQR(o, link)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	services, err := s.offers(r.Context(), o.business)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	others, err := s.together(r.Context(), o.business)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	for _, other := range others {
		services = append(services, other.Services...)
	}
	p := owner.Share{Name: o.Name, Logo: o.view.Logo, LinkText: text, QR: code}
	for _, svc := range services {
		if len(p.Offers) == 10 { // what fits on one page
			break
		}
		p.Offers = append(p.Offers, svc.Name)
	}
	s.render(w, r, http.StatusOK, owner.PosterPage(p))
}

// qrPicture: GET /share/qr.png, the plain code. Browsers with scripts make a
// better picture themselves, with the logo and what it is for (qr.js).
func (s *Server) qrPicture(w http.ResponseWriter, r *http.Request, o owned) {
	link, _ := s.publicLink(o)
	picture, err := qrPNG(link)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Content-Disposition", `attachment; filename="`+o.Slug+`-qr.png"`)
	_, _ = w.Write(picture)
}

// qrPNG draws a QR code about 1000 pixels wide, sharp enough to print.
func qrPNG(text string) ([]byte, error) {
	c, err := qr.Encode(text, qr.M)
	if err != nil {
		return nil, err
	}
	const border = 4 // scanners need this much white around it
	size := c.Size + 2*border
	scale := 1000/size + 1
	img := image.NewPaletted(image.Rect(0, 0, size*scale, size*scale), color.Palette{color.White, color.Black})
	for y := range size * scale {
		for x := range size * scale {
			if c.Black(x/scale-border, y/scale-border) { // false outside the code
				img.SetColorIndex(x, y, 1)
			}
		}
	}
	var buf bytes.Buffer
	err = png.Encode(&buf, img)
	return buf.Bytes(), err
}

// saveTogether: POST /share/together
func (s *Server) saveTogether(w http.ResponseWriter, r *http.Request, o owned) {
	if !s.parseForm(w, r) {
		return
	}
	if err := s.Business.ShowTogether(r.Context(), o.ID, r.PostForm.Get("together") == "1"); err != nil {
		s.ownerError(w, r, err)
		return
	}
	redirect(w, r, "/share?saved")
}

// checkLink: GET /setup/link?link=dbox&zone=Asia/Dhaka&type=turf, asked while
// the link is typed.
func (s *Server) checkLink(w http.ResponseWriter, r *http.Request, _ login) {
	c, err := s.linkCheck(r, r.FormValue("link"), r.FormValue("zone"), r.FormValue("type"))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.render(w, r, http.StatusOK, owner.LinkHelp(c))
}

func (s *Server) linkCheck(r *http.Request, link, zone, kind string) (owner.LinkCheck, error) {
	c := owner.LinkCheck{Host: s.Config.BaseURL.Host + "/", Link: link}
	if link == "" {
		return c, nil
	}
	problem, free, err := s.Business.CheckLink(r.Context(), link, zone, kind)
	c.Free, c.OK = free, problem.Empty()
	if !c.OK {
		c.Problem = problem.In(lang(r))
	}
	return c, err
}
