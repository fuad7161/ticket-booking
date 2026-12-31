package business

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	"image/draw"
	"image/gif"
	"image/jpeg"
	"image/png"
	"strings"
	"testing"
)

func TestLinks(t *testing.T) {
	for in, want := range map[string]string{
		"": "", " example.com ": "https://example.com", "http://example.com/a?b=c": "http://example.com/a?b=c",
		"javascript:alert(1)": "-", "javascript://example.com/%0aalert(1)": "-", "data:text/html,x": "-", "https://": "-", "word": "-",
		"https://me:pw@example.com": "-", "my shop.com": "-", "https://example.com/a\nb": "-", "//example.com": "-",
	} {
		got, ok := webLink(in)
		if (want == "-") == ok || (ok && got != want) {
			t.Errorf("webLink(%q) = %q, %v; want %q", in, got, ok, want)
		}
	}
	for in, want := range map[string]string{
		"": "", "@karims.barber": "https://www.facebook.com/karims.barber", "karimsbarber": "https://www.facebook.com/karimsbarber",
		"facebook.com/karims": "https://facebook.com/karims", "https://m.facebook.com/profile.php?id=7": "https://m.facebook.com/profile.php?id=7",
		"facebook.com": "-", "https://facebook.com/": "-", "https://evil.example/facebook.com": "-", "https://notfacebook.com/x": "-", "Karim Barber": "-",
	} {
		got, ok := profileLink(in, "facebook.com", "fb.com")
		if (want == "-") == ok || (ok && got != want) {
			t.Errorf("profileLink(%q) = %q, %v; want %q", in, got, ok, want)
		}
	}
}

func TestDetails(t *testing.T) {
	e := newEnv(t)
	p := e.business("logo@example.com", "Karim")
	full := Details{
		Name: "Karim's", Phone: "01711-000001", Type: "barber", About: " Since 1998.\r\nWalk in. ", WhatsApp: "01711-000002", Email: "Shop@Example.com",
		Address: "Road 7", Directions: "Upstairs", MapLink: "maps.app.goo.gl/x", VisitNote: "Cash", Website: "karim.example", Facebook: "@karim", Instagram: "karim",
	}
	if err := e.svc.Update(e.ctx, p.ID, full); err != nil {
		t.Fatal(err)
	}
	got, _ := e.q.GetProvider(e.ctx, p.ID)
	if got.About != "Since 1998.\nWalk in." || got.Whatsapp != "+8801711000002" || got.Email != "shop@example.com" || got.Address != "Road 7" ||
		got.Directions != "Upstairs" || got.MapLink != "https://maps.app.goo.gl/x" || got.VisitNote != "Cash" || got.Website != "https://karim.example" ||
		got.Facebook != "https://www.facebook.com/karim" || got.Instagram != "https://www.instagram.com/karim" || got.MaxUpcoming != p.MaxUpcoming {
		t.Errorf("got %+v", got)
	}
	bad := Details{
		Name: "", Phone: "1", WhatsApp: "2", Email: "x", MapLink: "x", MapPin: "x", Website: "x", Facebook: "a b", Instagram: "a b", Upcoming: 101,
		About: strings.Repeat("আ", 601), Address: "a\x00", Directions: strings.Repeat("a", 301), VisitNote: "\xff",
	}
	err := e.svc.Update(e.ctx, p.ID, bad)
	var v Invalid
	if !errors.As(err, &v) || len(v) != 14 {
		t.Errorf("got %v, want 14 problems", err)
	}
	// The limit counts letters, in the database too.
	if err := e.svc.Update(e.ctx, p.ID, Details{Name: "K", Phone: "01711-000001", WhatsApp: "01711000001", About: strings.Repeat("আ", 600)}); err != nil {
		t.Fatal(err)
	}
	if got, _ = e.q.GetProvider(e.ctx, p.ID); got.Whatsapp != "" || got.Address != "" {
		t.Errorf("not emptied: %q %q", got.Whatsapp, got.Address)
	}
}

func TestLogo(t *testing.T) {
	e := newEnv(t)
	p := e.business("logo@example.com", "Karim")
	wide := image.NewNRGBA(image.Rect(0, 0, 1000, 500))
	for y := range 500 {
		for x := range 500 { // left half red, right half see-through
			wide.SetNRGBA(x, y, color.NRGBA{255, 0, 0, 255})
		}
	}
	var asPNG, asGIF bytes.Buffer
	_ = png.Encode(&asPNG, wide)
	_ = gif.Encode(&asGIF, wide, nil)
	if err := e.svc.SetLogo(e.ctx, p.ID, asPNG.Bytes()); err != nil {
		t.Fatal(err)
	}
	l, err := e.q.GetLogo(e.ctx, p.Slug)
	if err != nil {
		t.Fatal(err)
	}
	img, err := png.Decode(bytes.NewReader(l.Picture))
	if err != nil || img.Bounds().Dx() != 512 || img.Bounds().Dy() != 256 || l.Version == "" {
		t.Fatalf("got %v %v %q", err, img.Bounds(), l.Version)
	}
	if r, _, _, a := img.At(10, 10).RGBA(); r != 0xffff || a != 0xffff {
		t.Error("the red half changed")
	}
	if _, _, _, a := img.At(500, 10).RGBA(); a != 0 {
		t.Error("the see-through half changed")
	}

	// A photo stays small, and what else was in the file is gone.
	noise := image.NewRGBA(image.Rect(0, 0, 600, 600))
	for i := range noise.Pix {
		noise.Pix[i] = byte(i * i >> 3)
		if i%4 == 3 {
			noise.Pix[i] = 255
		}
	}
	var photo bytes.Buffer
	_ = jpeg.Encode(&photo, noise, nil)
	photo.WriteString("SECRET PLACE")
	if err := e.svc.SetLogo(e.ctx, p.ID, photo.Bytes()); err != nil {
		t.Fatal(err)
	}
	next, _ := e.q.GetLogo(e.ctx, p.Slug)
	if next.Version == l.Version || next.ContentType != "image/jpeg" || bytes.Contains(next.Picture, []byte("SECRET")) {
		t.Errorf("got %q %q", next.Version, next.ContentType)
	}

	// A tiny file that claims to be huge is refused before it is opened.
	huge := bytes.Clone(asPNG.Bytes())
	copy(huge[16:], []byte{0, 1, 0, 0, 0, 1, 0, 0})
	for name, file := range map[string][]byte{"nothing": nil, "text": []byte("<svg onload=alert(1)>"), "gif": asGIF.Bytes(), "cut": asPNG.Bytes()[:200], "huge": huge} {
		var v Invalid
		if err := e.svc.SetLogo(e.ctx, p.ID, file); !errors.As(err, &v) || v["logo"].Empty() {
			t.Errorf("%s: got %v", name, err)
		}
	}
	if err := e.svc.RemoveLogo(e.ctx, p.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := e.q.GetLogo(e.ctx, p.Slug); err == nil {
		t.Error("the logo is still there")
	}
}

// Empty edges, white or see-through, waste the little room in a QR code.
func TestLogoForQR(t *testing.T) {
	for name, background := range map[string]color.Color{"see-through": color.Transparent, "white": color.White} {
		src := image.NewNRGBA(image.Rect(0, 0, 500, 500))
		draw.Draw(src, src.Bounds(), image.NewUniform(background), image.Point{}, draw.Src)
		draw.Draw(src, image.Rect(50, 100, 450, 300), image.NewUniform(color.NRGBA{200, 0, 0, 255}), image.Point{}, draw.Src)
		var file bytes.Buffer
		if err := png.Encode(&file, src); err != nil {
			t.Fatal(err)
		}
		for print, want := range map[bool]image.Point{false: {192, 96}, true: {400, 200}} {
			got, err := LogoForQR(file.Bytes(), print)
			if err != nil {
				t.Fatal(err)
			}
			img, err := png.Decode(bytes.NewReader(got))
			if err != nil || img.Bounds().Size() != want {
				t.Errorf("%s, print %v: got %v, %v; want %v", name, print, img.Bounds(), err, want)
			}
		}
	}
	blank := image.NewNRGBA(image.Rect(0, 0, 30, 20))
	if got := trim(blank).Bounds(); got != blank.Bounds() {
		t.Errorf("a blank picture became %v", got)
	}
}
