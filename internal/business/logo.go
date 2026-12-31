package business

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"sync"

	"bookingapp/internal/booking"
	"bookingapp/internal/i18n"
	"bookingapp/internal/store"
)

const (
	// MaxLogoBytes is the biggest file an owner can send.
	MaxLogoBytes = 5 << 20

	logoSide      = 512        // pixels; enough for a poster
	smallSide     = 192        // inside a QR code on a screen
	maxLogoPixels = 16_000_000 // more would take too much memory to open
	bigLogo       = 150 << 10  // photos above this are kept as JPEG
)

// opening lets one picture at a time use memory: the server is small.
var opening sync.Mutex

// SetLogo saves the business's logo. The picture is always drawn again, so
// nothing else in the file (location, scripts) reaches the public page.
func (s *Service) SetLogo(ctx context.Context, providerID int64, file []byte) error {
	picture, kind, err := drawLogo(file)
	if err != nil {
		return err
	}
	sum := sha256.Sum256(picture)
	version := hex.EncodeToString(sum[:8])
	return s.change(ctx, providerID, func(q *store.Queries, p store.Provider) error {
		if p.Logo == version {
			return nil
		}
		if err := q.SaveLogo(ctx, store.SaveLogoParams{ProviderID: p.ID, ContentType: kind, Picture: picture}); err != nil {
			return err
		}
		return setLogoVersion(ctx, q, p, version)
	})
}

// RemoveLogo goes back to the name only.
func (s *Service) RemoveLogo(ctx context.Context, providerID int64) error {
	return s.change(ctx, providerID, func(q *store.Queries, p store.Provider) error {
		if p.Logo == "" {
			return nil
		}
		if err := q.DeleteLogo(ctx, p.ID); err != nil {
			return err
		}
		return setLogoVersion(ctx, q, p, "")
	})
}

func setLogoVersion(ctx context.Context, q *store.Queries, p store.Provider, version string) error {
	if err := q.SetProviderLogo(ctx, store.SetProviderLogoParams{ID: p.ID, Logo: version}); err != nil {
		return err
	}
	return booking.AuditTx(ctx, q, p.ID, booking.Provider, "provider.logo", "provider", p.ID,
		map[string]any{"logo": p.Logo}, map[string]any{"logo": version})
}

// LogoForQR is a saved logo for the middle of a QR code, as a PNG: without
// empty edges, because there is little room, and light unless it is for print.
func LogoForQR(picture []byte, print bool) ([]byte, error) {
	src, _, err := image.Decode(bytes.NewReader(picture))
	if err != nil {
		return nil, err
	}
	side := smallSide
	if print {
		side = logoSide
	}
	var out bytes.Buffer
	err = png.Encode(&out, shrink(trim(src), side))
	return out.Bytes(), err
}

// trim cuts off edges that are white or see-through.
func trim(src image.Image) image.Image {
	b := src.Bounds()
	var seen image.Rectangle
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			r, g, bl, a := src.At(x, y).RGBA()
			if min(r, g, bl)+0xffff-a < 0xf500 { // on white paper
				seen = seen.Union(image.Rect(x, y, x+1, y+1))
			}
		}
	}
	part, ok := src.(interface {
		SubImage(image.Rectangle) image.Image
	})
	if !ok || seen.Empty() {
		return src
	}
	return part.SubImage(seen)
}

// drawLogo reads a PNG or JPEG and returns it at most logoSide wide and high.
func drawLogo(file []byte) (picture []byte, kind string, err error) {
	if len(file) == 0 {
		return nil, "", Invalid{"logo": i18n.Say("Choose a picture first.")}
	}
	// The size first: a small file can open into a huge picture.
	size, format, err := image.DecodeConfig(bytes.NewReader(file))
	if err != nil || (format != "png" && format != "jpeg") {
		return nil, "", Invalid{"logo": i18n.Say("Use a PNG or JPG picture.")}
	}
	if size.Width < 1 || size.Height < 1 || size.Width > maxLogoPixels/size.Height {
		return nil, "", Invalid{"logo": i18n.Say("That picture is too big. Choose a smaller one.")}
	}
	opening.Lock()
	defer opening.Unlock()
	src, _, err := image.Decode(bytes.NewReader(file))
	if err != nil {
		return nil, "", Invalid{"logo": i18n.Say("Use a PNG or JPG picture.")}
	}
	small := shrink(src, logoSide)
	var out bytes.Buffer
	if err := png.Encode(&out, small); err != nil {
		return nil, "", err
	}
	if out.Len() <= bigLogo || !small.Opaque() {
		return out.Bytes(), "image/png", nil
	}
	out.Reset()
	err = jpeg.Encode(&out, small, &jpeg.Options{Quality: 88})
	return out.Bytes(), "image/jpeg", err
}

// shrink makes a picture fit in a square; each new pixel is the average of
// the ones it replaces. Smaller pictures keep their size.
func shrink(src image.Image, side int) *image.RGBA {
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	if longest := max(w, h); longest > side {
		w, h = max(1, w*side/longest), max(1, h*side/longest)
	}
	out := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		y0, y1 := b.Min.Y+y*b.Dy()/h, b.Min.Y+(y+1)*b.Dy()/h
		for x := range w {
			x0, x1 := b.Min.X+x*b.Dx()/w, b.Min.X+(x+1)*b.Dx()/w
			var red, green, blue, alpha, n uint64
			for sy := y0; sy < y1; sy++ {
				for sx := x0; sx < x1; sx++ {
					r, g, bl, a := src.At(sx, sy).RGBA()
					red, green, blue, alpha, n = red+uint64(r), green+uint64(g), blue+uint64(bl), alpha+uint64(a), n+1
				}
			}
			n *= 257 // 16 bits to 8
			out.SetRGBA(x, y, color.RGBA{uint8(red / n), uint8(green / n), uint8(blue / n), uint8(alpha / n)})
		}
	}
	return out
}
