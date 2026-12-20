package main

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"image/png"
	"math"
	"net/http"
	"strings"
	"sync"

	xdraw "golang.org/x/image/draw"
	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/gobold"
	"golang.org/x/image/font/gofont/goregular"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/font/sfnt"
	"golang.org/x/image/math/fixed"
)

// ogRenderer draws the 1200x630 link preview image that WhatsApp shows for a game link.
type ogRenderer struct {
	bold, reg *opentype.Font
	logo      image.Image
	photo     image.Image
	mu        sync.Mutex
	faces     map[string]font.Face
	cache     map[string][]byte
}

func newOGRenderer() (*ogRenderer, error) {
	b, err := opentype.Parse(gobold.TTF)
	if err != nil {
		return nil, err
	}
	r, err := opentype.Parse(goregular.TTF)
	if err != nil {
		return nil, err
	}
	o := &ogRenderer{bold: b, reg: r, faces: map[string]font.Face{}, cache: map[string][]byte{}}
	if f, err := staticFS.Open("static/logo-96.png"); err == nil {
		o.logo, _ = png.Decode(f)
		f.Close()
	}
	if f, err := staticFS.Open("static/hero.jpg"); err == nil {
		o.photo, _ = jpeg.Decode(f)
		f.Close()
	}
	return o, nil
}

func (o *ogRenderer) face(bold bool, size float64) font.Face {
	key := fmt.Sprint(bold, size)
	if f, ok := o.faces[key]; ok {
		return f
	}
	src := o.reg
	if bold {
		src = o.bold
	}
	f, _ := opentype.NewFace(src, &opentype.FaceOptions{Size: size, DPI: 72, Hinting: font.HintingFull})
	o.faces[key] = f
	return f
}

// renderable reports whether the font has a glyph for every letter (Arabic names fall back to plain text).
func (o *ogRenderer) renderable(s string) bool {
	var buf sfnt.Buffer
	for _, r := range s {
		if i, err := o.bold.GlyphIndex(&buf, r); err != nil || (i == 0 && r != ' ') {
			return false
		}
	}
	return true
}

var (
	ogGreen  = color.RGBA{0x0b, 0x5e, 0x37, 0xff}
	ogGreen2 = color.RGBA{0x0f, 0x7a, 0x47, 0xff}
	ogLine   = color.RGBA{0xff, 0xff, 0xff, 0x22}
	ogWhite  = color.RGBA{0xff, 0xff, 0xff, 0xff}
	ogSoft   = color.RGBA{0xd8, 0xf0, 0xe2, 0xff}
	ogInk    = color.RGBA{0x0b, 0x1a, 0x02, 0xff}
	ogLime   = color.RGBA{0xc4, 0xf5, 0x40, 0xff}
)

type ogCard struct {
	Title, Line1, Line2 string
	Big, BigSub         string
	Badge               string
	Progress            float64 // 0..1, or -1 for none
}

func (o *ogRenderer) render(c ogCard) []byte {
	key := fmt.Sprintf("%#v", c)
	o.mu.Lock()
	defer o.mu.Unlock()
	if b, ok := o.cache[key]; ok {
		return b
	}
	const W, H = 1200, 630
	img := image.NewRGBA(image.Rect(0, 0, W, H))
	draw.Draw(img, img.Bounds(), &image.Uniform{color.RGBA{6, 13, 9, 255}}, image.Point{}, draw.Src)
	if o.photo != nil {
		b := o.photo.Bounds()
		// Cover-fit the photo, anchored right so the players stay in view.
		sh := H
		sw := b.Dx() * H / b.Dy()
		if sw < W {
			sw, sh = W, b.Dy()*W/b.Dx()
		}
		xdraw.ApproxBiLinear.Scale(img, image.Rect(W-sw, (H-sh)/2, W, (H-sh)/2+sh), o.photo, b, xdraw.Src, nil)
	}
	// Dark gradient from the left so the text reads.
	for x := 0; x < W; x++ {
		a := 245 - x*200/W
		if a < 70 {
			a = 70
		}
		fillRect(img, x, 0, x+1, H, color.RGBA{6, 13, 9, uint8(a)})
	}

	x := 72
	o.text(img, "Kora", true, 36, x+64, 94, ogWhite)
	o.text(img, "Flow", true, 36, x+64+font.MeasureString(o.face(true, 36), "Kora").Round(), 94, ogLime)
	if o.logo != nil {
		xdraw.CatmullRom.Scale(img, image.Rect(x, 50, x+52, 102), o.logo, o.logo.Bounds(), xdraw.Over, nil)
	}
	if c.Badge != "" {
		f := o.face(true, 26)
		w := font.MeasureString(f, c.Badge).Round()
		bx := W - 72 - w - 40
		roundRect(img, bx, 52, bx+w+40, 102, 25, ogLime)
		o.text(img, c.Badge, true, 26, bx+20, 87, ogInk)
	}
	o.text(img, fit(o.face(true, 72), c.Title, 1000), true, 72, x, 232, ogWhite)
	o.text(img, fit(o.face(false, 38), c.Line1, 1000), false, 38, x, 302, ogSoft)
	o.text(img, fit(o.face(false, 38), c.Line2, 1000), false, 38, x, 354, ogSoft)

	// Bottom panel.
	roundRectBlend(img, x, 420, W-72, 570, 28, color.RGBA{0, 0, 0, 150})
	o.text(img, c.Big, true, 68, x+36, 520, ogLime)
	bw := font.MeasureString(o.face(true, 68), c.Big).Round()
	o.text(img, c.BigSub, false, 34, x+36+bw+20, 516, ogSoft)
	if c.Progress >= 0 {
		px0, px1 := 760, W-108
		roundRect(img, px0, 486, px1, 506, 10, color.RGBA{0x2a, 0x3a, 0x30, 0xff})
		if c.Progress > 0 {
			roundRect(img, px0, 486, px0+max(20, int(float64(px1-px0)*math.Min(1, c.Progress))), 506, 10, ogLime)
		}
	}
	var buf bytes.Buffer
	jpeg.Encode(&buf, img, &jpeg.Options{Quality: 84})
	if len(o.cache) > 300 {
		o.cache = map[string][]byte{}
	}
	o.cache[key] = buf.Bytes()
	return buf.Bytes()
}

func (o *ogRenderer) text(img *image.RGBA, s string, bold bool, size float64, x, y int, c color.Color) {
	d := &font.Drawer{Dst: img, Src: image.NewUniform(c), Face: o.face(bold, size), Dot: fixed.P(x, y)}
	d.DrawString(s)
}

func fit(f font.Face, s string, maxW int) string {
	if font.MeasureString(f, s).Round() <= maxW {
		return s
	}
	r := []rune(s)
	for len(r) > 1 {
		r = r[:len(r)-1]
		t := strings.TrimSpace(string(r)) + "…"
		if font.MeasureString(f, t).Round() <= maxW {
			return t
		}
	}
	return s
}

func fillRect(img *image.RGBA, x0, y0, x1, y1 int, c color.RGBA) {
	draw.Draw(img, image.Rect(x0, y0, x1, y1), &image.Uniform{c}, image.Point{}, draw.Over)
}

func roundRect(img *image.RGBA, x0, y0, x1, y1, r int, c color.RGBA) {
	for y := y0; y < y1; y++ {
		for x := x0; x < x1; x++ {
			dx, dy := 0, 0
			if x < x0+r {
				dx = x0 + r - x
			} else if x >= x1-r {
				dx = x - (x1 - r - 1)
			}
			if y < y0+r {
				dy = y0 + r - y
			} else if y >= y1-r {
				dy = y - (y1 - r - 1)
			}
			if dx*dx+dy*dy <= r*r {
				img.SetRGBA(x, y, c)
			}
		}
	}
}

func roundRectBlend(img *image.RGBA, x0, y0, x1, y1, r int, c color.RGBA) {
	mask := image.NewAlpha(img.Bounds())
	for y := y0; y < y1; y++ {
		for x := x0; x < x1; x++ {
			dx, dy := 0, 0
			if x < x0+r {
				dx = x0 + r - x
			} else if x >= x1-r {
				dx = x - (x1 - r - 1)
			}
			if y < y0+r {
				dy = y0 + r - y
			} else if y >= y1-r {
				dy = y - (y1 - r - 1)
			}
			if dx*dx+dy*dy <= r*r {
				mask.SetAlpha(x, y, color.Alpha{255})
			}
		}
	}
	draw.DrawMask(img, img.Bounds(), &image.Uniform{c}, image.Point{}, mask, img.Bounds().Min, draw.Over)
}

func ring(img *image.RGBA, cx, cy, r, w int, c color.RGBA) {
	src := &image.Uniform{c}
	for y := cy - r - w; y <= cy+r+w; y++ {
		for x := cx - r - w; x <= cx+r+w; x++ {
			d := math.Hypot(float64(x-cx), float64(y-cy))
			if d >= float64(r) && d <= float64(r+w) {
				draw.Draw(img, image.Rect(x, y, x+1, y+1), src, image.Point{}, draw.Over)
			}
		}
	}
}

func ball(img *image.RGBA, cx, cy, r int) {
	for y := cy - r; y <= cy+r; y++ {
		for x := cx - r; x <= cx+r; x++ {
			if math.Hypot(float64(x-cx), float64(y-cy)) <= float64(r) {
				img.SetRGBA(x, y, ogWhite)
			}
		}
	}
	// Centre pentagon.
	pr := float64(r) * 0.42
	var pts [5][2]float64
	for i := range pts {
		a := -math.Pi/2 + float64(i)*2*math.Pi/5
		pts[i] = [2]float64{float64(cx) + pr*math.Cos(a), float64(cy) + pr*math.Sin(a)}
	}
	for y := cy - r; y <= cy+r; y++ {
		for x := cx - r; x <= cx+r; x++ {
			if inPoly(float64(x), float64(y), pts[:]) {
				img.SetRGBA(x, y, ogInk)
			}
		}
	}
}

func inPoly(x, y float64, p [][2]float64) bool {
	in := false
	for i, j := 0, len(p)-1; i < len(p); j, i = i, i+1 {
		if (p[i][1] > y) != (p[j][1] > y) && x < (p[j][0]-p[i][0])*(y-p[i][1])/(p[j][1]-p[i][1])+p[i][0] {
			in = !in
		}
	}
	return in
}

func (a *App) gameOG(w http.ResponseWriter, r *http.Request) {
	g, err := loadGame(a.db, r.PathValue("id"))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	now := a.now()
	g.Tick(now) // read-only: reflects the deadline without saving
	in := len(g.Committed())
	c := ogCard{
		Title:    g.Title,
		Line1:    g.Venue,
		Line2:    fmtWhen(g.Kickoff) + " · " + formatLabel(g.Needed),
		Big:      fmt.Sprintf("%d/%d in", in, g.Needed),
		BigSub:   bhd(g.Share()) + " each",
		Progress: float64(in) / float64(g.Needed),
	}
	switch {
	case g.Cancelled:
		c.Badge, c.Progress = "CANCELLED", -1
	case g.PrepaidAt != nil && g.AllPaidNow():
		c.Badge = "FULLY PAID"
	case g.PrepaidAt != nil:
		c.Badge = "BOOKED"
	case g.Started(now):
		c.Badge = "KICKED OFF"
	case g.Short() == 0:
		c.Badge = "FULL · WAITLIST OPEN"
	case g.Short() <= 3:
		c.Badge = fmt.Sprintf("%d SPOT%s LEFT", g.Short(), map[bool]string{true: "", false: "S"}[g.Short() == 1])
	}
	if !a.og.renderable(c.Title) {
		c.Title = "Football game"
	}
	if !a.og.renderable(c.Line1) {
		c.Line1 = "Casual football · Bahrain"
	}
	w.Header().Set("Content-Type", "image/jpeg")
	w.Header().Set("Cache-Control", "public, max-age=300")
	w.Write(a.og.render(c))
}

func (a *App) siteOG(w http.ResponseWriter, r *http.Request) {
	c := ogCard{
		Title: "Turn maybe into confirmed players",
		Line1: "Organize casual football from your WhatsApp group.",
		Line2: "I'm in · pay to lock · waitlist · balanced teams",
		Big:   "One link.", BigSub: "No app, no sign-up.", Progress: -1,
	}
	w.Header().Set("Content-Type", "image/jpeg")
	w.Header().Set("Cache-Control", "public, max-age=86400")
	w.Write(a.og.render(c))
}
