// Tests for the fixes from the 20 Dec 2026 pre-test (5 walkthroughs on the live app).
package main

import (
	"bytes"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func fixGame(now time.Time) *Game {
	g := &Game{ID: "t1", AdminToken: "tok", Title: "T", Venue: "V", VenueSlug: "v", CostFils: 20000, Needed: 10, OrigNeeded: 10,
		Kickoff: now.Add(48 * time.Hour), Deadline: now.Add(44 * time.Hour), PayLock: true, PayTo: "3000 0000", Organizer: "Org", CreatedAt: now}
	g.Players = append(g.Players, &Player{ID: 1, Device: "dorg", Name: "Org", Status: StIn, Skill: 3, Organizer: true, JoinedAt: now})
	return g
}

func ids(g *Game) {
	for i, p := range g.Players {
		p.ID = int64(i + 1)
	}
}

func TestFixes(t *testing.T) {
	now := time.Now()
	g := fixGame(now)
	for i := 0; i < 9; i++ {
		if _, _, err := g.Join("P"+string(rune('A'+i)), "d"+string(rune('a'+i)), 3, StIn, now); err != nil {
			t.Fatal(err)
		}
	}
	// duplicate name is refused, case-insensitive
	if _, _, err := g.Join("pa", "dnew", 3, StIn, now); err == nil || !strings.Contains(err.Error(), "already replied") {
		t.Fatalf("dup name not blocked: %v", err)
	}
	// same device re-reply still works
	if _, _, err := g.Join("PA", "da", 3, StIn, now); err != nil {
		t.Fatalf("own reply blocked: %v", err)
	}
	g.Join("W1", "dw1", 3, StIn, now)
	ids(g)
	for _, p := range g.Committed() {
		if err := g.ConfirmPaid(p, now); err != nil {
			t.Fatal(err)
		}
	}
	if g.PrepaidAt == nil || !g.AllPaidNow() {
		t.Fatal("should be prepaid")
	}
	a := &App{now: func() time.Time { return now }}
	pages, err := parseTemplates()
	if err != nil {
		t.Fatal(err)
	}
	a.pages = pages
	r := httptest.NewRequest("GET", "/g/t1", nil)
	v := a.buildView(r, g)
	if !strings.HasPrefix(v.Status, "Fully paid") {
		t.Fatal(v.Status)
	}
	// paid player drops out
	pb := g.Players[2]
	if _, err := g.SetStatus(pb, StOut, now); err != nil {
		t.Fatal(err)
	}
	v = a.buildView(r, g)
	if v.AllPaid || v.Status != "Booked · 1 spot waiting for payment" || v.Unpaid != 1 {
		t.Fatalf("status after drop-out: %q allpaid=%v unpaid=%d", v.Status, v.AllPaid, v.Unpaid)
	}
	var buf bytes.Buffer
	if err := a.pages["game"].Execute(&buf, v); err != nil {
		t.Fatal(err)
	}
	html := buf.String()
	if strings.Contains(html, "Every spot is paid") || !strings.Contains(html, "1 spot is waiting for payment") {
		t.Fatal("banner wrong after drop-out")
	}
	// replacement pays -> fully paid again
	for _, p := range g.Committed() {
		if p.PaidFils == 0 {
			g.ConfirmPaid(p, now)
		}
	}
	if v = a.buildView(r, g); !strings.HasPrefix(v.Status, "Fully paid") {
		t.Fatal("not fully paid after replacement:", v.Status)
	}
	// cancel: organizer not refunded to self; share buttons hidden
	g.Cancel(now)
	for _, p := range g.Players {
		if p.Organizer && (p.RefundState != "" || p.RefundFils != 0) {
			t.Fatal("organizer owed refund to self")
		}
	}
	v = a.buildView(r, g)
	if len(v.Refunds) == 0 {
		t.Fatal("no refunds listed")
	}
	for _, rf := range v.Refunds {
		if rf.P.Organizer {
			t.Fatal("organizer in refund list")
		}
	}
	buf.Reset()
	if err := a.pages["game"].Execute(&buf, v); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(buf.String(), "Share to WhatsApp") {
		t.Fatal("share button still shown on cancelled game")
	}
}

func TestOrganizerPanelRenders(t *testing.T) {
	now := time.Now()
	g := fixGame(now)
	g.Join("Maybe", "dm", 3, StMaybe, now)
	ids(g)
	a := &App{now: func() time.Time { return now }}
	a.pages, _ = parseTemplates()
	r := httptest.NewRequest("GET", "/g/t1", nil)
	r.Header.Set("Cookie", "kfa_t1=tok")
	v := a.buildView(r, g)
	if !v.Admin {
		t.Fatal("not admin")
	}
	var buf bytes.Buffer
	if err := a.pages["game"].Execute(&buf, v); err != nil {
		t.Fatal(err)
	}
	h := buf.String()
	if strings.Count(h, `value="close"`) != 1 {
		t.Fatalf("close button count = %d", strings.Count(h, `value="close"`))
	}
	i := strings.Index(h, `value="close"`)
	j := strings.Index(h, "More organizer tools")
	if i < 0 || j < 0 || i > j {
		t.Fatal("close button should be visible above the folded tools")
	}
	// home form label
	buf.Reset()
	if err := a.pages["home"].Execute(&buf, map[string]any{"Form": a.defaultForm(), "Formats": Formats, "Now": now}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(buf.String(), "BenefitPay number players send money to") {
		t.Fatal("home label")
	}
	// venue page read-only vs editable
	for _, edit := range []bool{false, true} {
		buf.Reset()
		err := a.pages["venue"].Execute(&buf, map[string]any{"V": Venue{Slug: "v", Name: "V", RateBP: 400, Trial: true},
			"Rows": []VenueRow{}, "Prepaid": 0, "Value": "0.000", "Refills": 0, "Commission": "BHD 0.000", "Rates": []int{300, 400, 500}, "CanEdit": edit})
		if err != nil {
			t.Fatal(err)
		}
		if got := strings.Contains(buf.String(), "Save terms"); got != edit {
			t.Fatalf("venue CanEdit=%v but Save terms shown=%v", edit, got)
		}
	}
}
