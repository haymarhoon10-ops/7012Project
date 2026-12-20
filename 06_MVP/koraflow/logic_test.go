package main

import (
	"math/rand/v2"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

var t0 = time.Date(2026, 12, 1, 18, 0, 0, 0, bahrain)

func newTestGame(needed int) *Game {
	g := &Game{ID: "g1", Title: "Test", Venue: "Isa Town", CostFils: 20000, Needed: needed, OrigNeeded: needed,
		Kickoff: t0.Add(48 * time.Hour), Deadline: t0.Add(44 * time.Hour), PayLock: true, Organizer: "Org"}
	return g
}

// join adds a player and gives them a fake saved ID.
func join(t *testing.T, g *Game, name, intent string) *Player {
	t.Helper()
	p, _, err := g.Join(name, "dev-"+name, 3, intent, t0)
	if err != nil {
		t.Fatalf("join %s: %v", name, err)
	}
	if p.ID == 0 {
		p.ID = int64(len(g.Players))
	}
	return p
}

func TestShareRoundsUp(t *testing.T) {
	g := newTestGame(14)
	g.CostFils = 25000
	if got := g.Share(); got != 1786 {
		t.Fatalf("share = %d, want 1786", got)
	}
}

func TestWaitlistPromotionAndRefund(t *testing.T) {
	g := newTestGame(2)
	a := join(t, g, "A", StIn)
	b := join(t, g, "B", StIn)
	c := join(t, g, "C", StIn)
	if c.Status != StWait {
		t.Fatalf("C should be waitlisted, got %s", c.Status)
	}
	if err := g.ConfirmPaid(a, t0); err != nil {
		t.Fatal(err)
	}
	if _, err := g.SetStatus(a, StOut, t0); err != nil {
		t.Fatal(err)
	}
	if c.Status != StIn {
		t.Fatalf("C should be promoted, got %s", c.Status)
	}
	if a.RefundState != RefundPending || a.RefundFils != 10000 {
		t.Fatalf("A refund = %q %d", a.RefundState, a.RefundFils)
	}
	g.ConfirmPaid(c, t0)
	if a.RefundState != RefundOwed {
		t.Fatalf("A should be owed a refund once C pays, got %q", a.RefundState)
	}
	g.ConfirmPaid(b, t0)
	if g.PrepaidAt == nil {
		t.Fatal("game should be prepaid")
	}
	if err := g.MarkRefunded(a, t0); err != nil || a.RefundState != RefundDone {
		t.Fatalf("refund: %v %q", err, a.RefundState)
	}
	if g.Refills != 1 {
		t.Fatalf("refills = %d", g.Refills)
	}
}

func TestMaybeReleasedAtDeadline(t *testing.T) {
	g := newTestGame(4)
	join(t, g, "A", StIn)
	m := join(t, g, "M", StMaybe)
	if g.Tick(t0) {
		t.Fatal("tick before deadline changed the game")
	}
	if !g.Tick(g.Deadline) || m.Status != StOut || !g.Closed {
		t.Fatalf("maybe should be released at deadline: %s closed=%v", m.Status, g.Closed)
	}
	if _, err := g.SetStatus(m, StMaybe, g.Deadline); err == nil {
		t.Fatal("maybe after the deadline should be refused")
	}
}

func TestReplanMovesExtrasAndTopUps(t *testing.T) {
	g := newTestGame(10)
	var ps []*Player
	for _, n := range []string{"A", "B", "C", "D", "E", "F", "G", "H", "I"} {
		ps = append(ps, join(t, g, n, StIn))
	}
	g.ConfirmPaid(ps[0], t0)
	g.CloseReplies(t0)
	opts := g.ReplanOptions()
	if len(opts) != 1 || opts[0].N != 8 {
		t.Fatalf("options = %+v", opts)
	}
	if err := g.Replan(8, t0); err != nil {
		t.Fatal(err)
	}
	if len(g.Committed()) != 8 || ps[8].Status != StWait {
		t.Fatalf("committed=%d, I=%s", len(g.Committed()), ps[8].Status)
	}
	if !g.Locked(ps[0]) || g.FullyPaid(ps[0]) {
		t.Fatal("A should owe a top-up")
	}
	g.ConfirmPaid(ps[0], t0)
	if ps[0].PaidFils != 2500 {
		t.Fatalf("A paid %d, want 2500", ps[0].PaidFils)
	}
}

func TestTeamsBalanced(t *testing.T) {
	g := newTestGame(10)
	for i, s := range []int{5, 5, 4, 3, 3, 2, 2, 1, 1, 4} {
		p := join(t, g, string(rune('A'+i)), StIn)
		p.Skill = s
	}
	if err := g.MakeTeams(rand.New(rand.NewPCG(1, 2)), t0); err != nil {
		t.Fatal(err)
	}
	if len(g.Teams.A) != 5 || len(g.Teams.B) != 5 || abs(g.Teams.SA-g.Teams.SB) > 0 {
		t.Fatalf("teams %+v", g.Teams)
	}
}

func TestCancelOwesRefunds(t *testing.T) {
	g := newTestGame(4)
	a := join(t, g, "A", StIn)
	g.ConfirmPaid(a, t0)
	g.Cancel(t0)
	if a.RefundState != RefundOwed || a.RefundFils != 5000 || a.PaidFils != 0 {
		t.Fatalf("%+v", a)
	}
	if _, err := g.SetStatus(a, StIn, t0); err == nil {
		t.Fatal("joining a cancelled game should fail")
	}
}

func TestClaimManualPlayer(t *testing.T) {
	g := newTestGame(4)
	m, _, _ := g.Join("Hamad", "", 3, StIn, t0)
	p, _, err := g.Join("hamad", "dev-x", 4, StIn, t0)
	if err != nil || p != m || m.Device != "dev-x" {
		t.Fatalf("claim failed: %v", err)
	}
}

// TestHTTPFlow runs the real server: create a game, a second phone joins, the organizer confirms payment.
func TestHTTPFlow(t *testing.T) {
	db, err := openDB(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() }) // Windows can't delete the temp folder while the database is open.
	app, err := newApp(db, "")
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(app.routes())
	defer srv.Close()
	client := func() *http.Client {
		jar, _ := cookiejar.New(nil)
		return &http.Client{Jar: jar}
	}
	org, player := client(), client()
	k := time.Now().In(bahrain).Add(72 * time.Hour)
	res, err := org.PostForm(srv.URL+"/games", url.Values{"title": {"Thursday 5-a-side"}, "venue": {"Isa Town pitch"},
		"cost": {"20"}, "needed": {"10"}, "kickoff": {k.Format(dtLocal)}, "deadline": {k.Add(-3 * time.Hour).Format(dtLocal)},
		"organizer": {"Hasan"}, "skill": {"3"}, "pay_lock": {"1"}, "pay_to": {"3600 0000"}})
	if err != nil {
		t.Fatal(err)
	}
	body := readAll(res)
	if !strings.Contains(body, "Game created") || !strings.Contains(body, "Organizer") {
		t.Fatalf("create: status %d\n%s", res.StatusCode, body)
	}
	gameURL := res.Request.URL.Scheme + "://" + res.Request.URL.Host + res.Request.URL.Path
	if !strings.Contains(body, `property="og:title" content="Thursday 5-a-side · 1/10 in"`) {
		t.Fatal("missing og:title")
	}
	// Player phone: sees join form, not organizer tools.
	body = readAll(must(player.Get(gameURL)))
	if strings.Contains(body, "More organizer tools") || !strings.Contains(body, "Are you playing?") {
		t.Fatal("player should see the join form only")
	}
	body = readAll(must(player.PostForm(gameURL+"/join", url.Values{"name": {"Ali"}, "skill": {"4"}, "intent": {"in"}})))
	if !strings.Contains(body, "Pay BHD 2.000 to lock your spot") || !strings.Contains(body, "3600 0000") {
		t.Fatalf("player should see payment instructions\n%s", body)
	}
	body = readAll(must(player.PostForm(gameURL+"/me", url.Values{"action": {"sent"}})))
	if !strings.Contains(body, "Waiting for Hasan to confirm") {
		t.Fatal("claim not shown")
	}
	// Player can't use organizer actions.
	body = readAll(must(player.PostForm(gameURL+"/org", url.Values{"action": {"cancel"}})))
	if !strings.Contains(body, "Only the organizer") {
		t.Fatal("player was allowed an organizer action")
	}
	// Organizer confirms.
	body = readAll(must(org.Get(gameURL)))
	m := regexp.MustCompile(`name="pid" value="(\d+)">\s*<div class="grow"><b dir="auto">Ali</b> says they sent`).FindStringSubmatch(body)
	if m == nil {
		t.Fatalf("organizer should see Ali's claim\n%s", body)
	}
	body = readAll(must(org.PostForm(gameURL+"/org", url.Values{"action": {"confirm"}, "pid": {m[1]}})))
	if !strings.Contains(body, "Ali&#39;s payment confirmed") {
		t.Fatal("confirm failed")
	}
	body = readAll(must(player.Get(gameURL)))
	if !strings.Contains(body, "Your spot is paid and locked") {
		t.Fatal("player should be locked")
	}
	// Preview image renders.
	res = must(player.Get(gameURL + "/og.jpg"))
	if res.Header.Get("Content-Type") != "image/jpeg" || len(readAll(res)) < 5000 {
		t.Fatal("og image")
	}
	for _, p := range []string{"/", "/venues", "/venues/isa-town-pitch", "/about"} {
		if r := must(org.Get(srv.URL + p)); r.StatusCode != 200 {
			t.Fatalf("%s: %d", p, r.StatusCode)
		}
	}
}

func must(r *http.Response, err error) *http.Response {
	if err != nil {
		panic(err)
	}
	return r
}

func readAll(r *http.Response) string {
	defer r.Body.Close()
	var b strings.Builder
	buf := make([]byte, 32<<10)
	for {
		n, err := r.Body.Read(buf)
		b.Write(buf[:n])
		if err != nil {
			return b.String()
		}
	}
}

func TestTeamsSpreadUnverified(t *testing.T) {
	for seed := uint64(0); seed < 20; seed++ {
		g := newTestGame(10)
		for i := 0; i < 10; i++ {
			p := join(t, g, string(rune('A'+i)), StIn)
			p.Skill = 5 // everyone claims 5
			if i < 6 {
				g.SetLevel(p, 1+i%3, t0) // 6 verified players at their real level
			}
		}
		if err := g.MakeTeams(rand.New(rand.NewPCG(seed, 9)), t0); err != nil {
			t.Fatal(err)
		}
		ua := 0
		for _, id := range g.Teams.A {
			if !g.Player(id).Verified() {
				ua++
			}
		}
		if ua != 2 || len(g.Teams.A) != 5 {
			t.Fatalf("seed %d: team A has %d unverified (want 2): %+v", seed, ua, g.Teams)
		}
	}
}
