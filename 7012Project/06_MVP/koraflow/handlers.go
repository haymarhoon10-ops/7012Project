package main

import (
	"crypto/subtle"
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
)

// ---------- cookies ----------

const deviceCookie = "kf_d"
const flashCookie = "kf_flash"

func isHTTPS(r *http.Request) bool {
	return r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https")
}

func setCookie(w http.ResponseWriter, r *http.Request, name, value string, maxAge int) {
	http.SetCookie(w, &http.Cookie{Name: name, Value: value, Path: "/", MaxAge: maxAge,
		HttpOnly: true, Secure: isHTTPS(r), SameSite: http.SameSiteLaxMode})
}

// device returns this browser's anonymous id, creating it if needed.
func device(w http.ResponseWriter, r *http.Request) string {
	if c, err := r.Cookie(deviceCookie); err == nil && len(c.Value) >= 16 && len(c.Value) <= 40 {
		return c.Value
	}
	id := newToken()
	setCookie(w, r, deviceCookie, id, 2*365*24*3600)
	return id
}

func deviceIfAny(r *http.Request) string {
	if c, err := r.Cookie(deviceCookie); err == nil {
		return c.Value
	}
	return ""
}

func adminCookieName(id string) string { return "kfa_" + id }

func isAdmin(r *http.Request, g *Game) bool {
	c, err := r.Cookie(adminCookieName(g.ID))
	return err == nil && subtle.ConstantTimeCompare([]byte(c.Value), []byte(g.AdminToken)) == 1
}

func flash(w http.ResponseWriter, r *http.Request, msg string) {
	setCookie(w, r, flashCookie, url.QueryEscape(msg), 60)
}

func takeFlash(w http.ResponseWriter, r *http.Request) string {
	c, err := r.Cookie(flashCookie)
	if err != nil {
		return ""
	}
	setCookie(w, r, flashCookie, "", -1)
	s, _ := url.QueryUnescape(c.Value)
	return s
}

func (a *App) base(r *http.Request) string {
	if a.baseURL != "" {
		return a.baseURL
	}
	scheme := "http"
	if isHTTPS(r) {
		scheme = "https"
	}
	return scheme + "://" + r.Host
}

// ---------- errors ----------

func (a *App) fail(w http.ResponseWriter, r *http.Request, err error) {
	if errors.Is(err, errNotFound) {
		w.WriteHeader(http.StatusNotFound)
		a.render(w, "message", map[string]any{"Title": "Game not found",
			"Text": "This link doesn't match any game. Check you copied the whole link from WhatsApp."})
		return
	}
	log.Printf("error: %s %s: %v", r.Method, r.URL.Path, err)
	w.WriteHeader(http.StatusInternalServerError)
	a.render(w, "message", map[string]any{"Title": "Something went wrong", "Text": "Please try again in a moment."})
}

// ---------- home and create ----------

type createForm struct {
	Title, Venue, Cost, Kickoff, Deadline, Organizer, PayTo string
	Needed, Skill                                           int
	PayLock                                                 bool
	Error                                                   string
}

func (a *App) defaultForm() createForm {
	now := a.now().In(bahrain)
	k := time.Date(now.Year(), now.Month(), now.Day(), 21, 0, 0, 0, bahrain).AddDate(0, 0, 2)
	return createForm{Cost: "20", Needed: 10, Skill: 3, PayLock: true,
		Kickoff: k.Format(dtLocal), Deadline: k.Add(-4 * time.Hour).Format(dtLocal)}
}

func (a *App) home(w http.ResponseWriter, r *http.Request) {
	a.renderHome(w, r, a.defaultForm())
}

func (a *App) renderHome(w http.ResponseWriter, r *http.Request, f createForm) {
	var ids []string
	for _, c := range r.Cookies() {
		if strings.HasPrefix(c.Name, "kfa_") {
			ids = append(ids, strings.TrimPrefix(c.Name, "kfa_"))
		}
	}
	dev := deviceIfAny(r)
	where := "g.id IN (SELECT game_id FROM players WHERE device = ? AND device != '')"
	args := []any{dev}
	if len(ids) > 0 {
		where += " OR g.id IN (" + strings.TrimSuffix(strings.Repeat("?,", len(ids)), ",") + ")"
		for _, id := range ids {
			args = append(args, id)
		}
	}
	games, err := listGames(a.db, where, args...)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	admin := map[string]bool{}
	for _, id := range ids {
		admin[id] = true
	}
	now := a.now()
	var upcoming, past []GameSummary
	for _, g := range games {
		g.Admin = admin[g.ID]
		if g.Kickoff.Add(2 * time.Hour).After(now) {
			upcoming = append(upcoming, g)
		} else {
			past = append(past, g)
		}
	}
	sort.Slice(upcoming, func(i, j int) bool { return upcoming[i].Kickoff.Before(upcoming[j].Kickoff) })
	if len(past) > 5 {
		past = past[:5]
	}
	a.render(w, "home", map[string]any{
		"Form": f, "Formats": Formats, "Upcoming": upcoming, "Past": past, "Now": now,
		"Flash": takeFlash(w, r), "OGImage": a.base(r) + "/og.jpg", "URL": a.base(r) + "/",
	})
}

func (a *App) createGame(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad form", http.StatusBadRequest)
		return
	}
	f := createForm{
		Title: trimText(r.FormValue("title"), 60), Venue: trimText(r.FormValue("venue"), 60),
		Cost: r.FormValue("cost"), Kickoff: r.FormValue("kickoff"), Deadline: r.FormValue("deadline"),
		Organizer: r.FormValue("organizer"), PayTo: trimText(r.FormValue("pay_to"), 60),
		PayLock: r.FormValue("pay_lock") != "",
	}
	f.Needed, _ = strconv.Atoi(r.FormValue("needed"))
	f.Skill, _ = strconv.Atoi(r.FormValue("skill"))
	now := a.now()
	bad := func(msg string) {
		f.Error = msg
		w.WriteHeader(http.StatusUnprocessableEntity)
		a.renderHome(w, r, f)
	}
	cost, ok := parseBHD(f.Cost)
	kick, okK := parseLocal(f.Kickoff)
	dl, okD := parseLocal(f.Deadline)
	org, errName := cleanName(f.Organizer)
	switch {
	case f.Title == "":
		bad("Give the game a name, for example \"Thursday 5-a-side\".")
		return
	case f.Venue == "":
		bad("Add the venue or pitch.")
		return
	case !ok:
		bad("Enter the pitch price in BHD, for example 20.")
		return
	case formatLabel(f.Needed) == fmt.Sprintf("%d players", f.Needed):
		bad("Pick a format.")
		return
	case !okK:
		bad("Pick a kick-off date and time.")
		return
	case kick.Before(now.Add(-time.Hour)):
		bad("Kick-off is in the past.")
		return
	case !okD:
		bad("Pick a reply deadline.")
		return
	case !dl.Before(kick):
		bad("The reply deadline must be before kick-off.")
		return
	case errName != nil:
		bad("Add your name so players know who's organizing.")
		return
	case f.PayLock && f.PayTo == "":
		bad("Add the BenefitPay number players should send their share to, or switch off \"Players pay their share to lock a spot\".")
		return
	}
	g := &Game{
		ID: newID(), AdminToken: newToken(), Title: f.Title, Venue: f.Venue, VenueSlug: slugify(f.Venue),
		CostFils: cost, Needed: f.Needed, OrigNeeded: f.Needed, Kickoff: kick, Deadline: dl,
		PayLock: f.PayLock, PayTo: f.PayTo, Organizer: org, CreatedAt: now,
	}
	dev := device(w, r)
	g.Players = append(g.Players, &Player{Device: dev, Name: org, Status: StIn, Skill: clampSkill(f.Skill), Organizer: true, JoinedAt: now})
	g.logf(now, "%s created the game.", org)
	if err := insertGame(a.db, g); err != nil {
		a.fail(w, r, err)
		return
	}
	setCookie(w, r, adminCookieName(g.ID), g.AdminToken, 365*24*3600)
	http.Redirect(w, r, "/g/"+g.ID+"?new=1", http.StatusSeeOther)
}

// ---------- game page ----------

type PlayerRow struct {
	P                              *Player
	Tag, TagClass, Note            string
	IsMe                           bool
	Due                            string
	CanConfirm, CanUndo, CanRefund bool
	CanRemove, Stars               bool
	CanLevel                       bool
}

type Group struct {
	Title string
	Rows  []PlayerRow
}

type ReplanOpt struct {
	N          int
	Label, Per string
}

type GameView struct {
	G                                          *Game
	Now                                        time.Time
	Me                                         *Player
	MeRow                                      *PlayerRow
	Admin                                      bool
	New                                        bool
	Flash                                      string
	URL, AdminURL, OGImage                     string
	WAInvite, WANudge, WATeams, WAShareAdmin   string
	Share, Cost                                string
	In, Paid, Waiting, Pct, PaidPct, SpotsLeft int
	Unpaid                                     int
	DeadlinePassed, Started, Full, AllPaid     bool
	MyDue                                      string
	Rows                                       []PlayerRow
	Groups                                     []Group
	TeamA, TeamB                               []PlayerRow
	Claims, Refunds, TopUps                    []PlayerRow
	Replan                                     []ReplanOpt
	ShowReplan                                 bool
	Events                                     []Event
	Skills                                     []int
	Formats                                    []Format
	Status                                     string
	StatusClass                                string
	OGTitle, OGDesc                            string
}

func (a *App) loadTicked(id string) (*Game, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	g, err := loadGame(a.db, id)
	if err != nil {
		return nil, err
	}
	if g.Tick(a.now()) {
		if err := saveGame(a.db, g); err != nil {
			return nil, err
		}
	}
	return g, nil
}

func (a *App) gamePage(w http.ResponseWriter, r *http.Request) {
	g, err := a.loadTicked(r.PathValue("id"))
	if err != nil {
		a.fail(w, r, err)
		return
	}
	v := a.buildView(r, g)
	v.Flash = takeFlash(w, r)
	v.New = r.URL.Query().Get("new") == "1" && v.Admin
	w.Header().Set("Cache-Control", "no-store")
	a.render(w, "game", v)
}

func (a *App) buildView(r *http.Request, g *Game) *GameView {
	now := a.now()
	base := a.base(r)
	v := &GameView{G: g, Now: now, Admin: isAdmin(r, g), Skills: []int{1, 2, 3, 4, 5}, Formats: Formats}
	v.URL = base + "/g/" + g.ID
	v.AdminURL = v.URL + "/admin?k=" + g.AdminToken
	v.OGImage = fmt.Sprintf("%s/g/%s/og.jpg?v=%d", base, g.ID, g.Version)
	v.Me = g.ByDevice(deviceIfAny(r))
	v.Share, v.Cost = bhd(g.Share()), bhd(g.CostFils)
	v.In, v.Paid, v.Waiting = len(g.Committed()), g.FullyPaidCount(), len(g.Waitlist())
	v.SpotsLeft = g.Short()
	v.Full = v.SpotsLeft == 0
	v.Pct = min(100, v.In*100/g.Needed)
	v.PaidPct = min(100, v.Paid*100/g.Needed)
	v.DeadlinePassed, v.Started = g.DeadlinePassed(now), g.Started(now)
	v.AllPaid, v.Unpaid = g.AllPaidNow(), max(0, g.Needed-v.Paid)

	switch {
	case g.Cancelled:
		v.Status, v.StatusClass = "Cancelled", "bad"
	case g.PrepaidAt != nil && g.AllPaidNow():
		v.Status, v.StatusClass = "Fully paid · booking confirmed", "good"
	case g.PrepaidAt != nil && !v.Started:
		n := g.Needed - v.Paid
		v.Status, v.StatusClass = fmt.Sprintf("Booked · %d spot%s waiting for payment", n, map[bool]string{true: "", false: "s"}[n == 1]), "info"
	case v.Started:
		v.Status, v.StatusClass = "Kicked off", "muted"
	case v.Full && g.PayLock:
		v.Status, v.StatusClass = "Full · waiting for payments", "info"
	case v.Full:
		v.Status, v.StatusClass = "Full · game on", "good"
	case v.DeadlinePassed:
		v.Status, v.StatusClass = fmt.Sprintf("Short by %d", v.SpotsLeft), "warn"
	default:
		v.Status, v.StatusClass = fmt.Sprintf("%d spot%s left", v.SpotsLeft, map[bool]string{true: "", false: "s"}[v.SpotsLeft == 1]), "info"
	}

	order := map[string]int{StIn: 0, StWait: 1, StMaybe: 2, StOut: 3}
	ps := append([]*Player(nil), g.Players...)
	waitPos := map[int64]int{}
	for i, p := range g.Waitlist() {
		waitPos[p.ID] = i + 1
	}
	sort.SliceStable(ps, func(i, j int) bool {
		if order[ps[i].Status] != order[ps[j].Status] {
			return order[ps[i].Status] < order[ps[j].Status]
		}
		if ps[i].Status == StWait {
			return waitPos[ps[i].ID] < waitPos[ps[j].ID]
		}
		if ps[i].Status == StIn && g.Locked(ps[i]) != g.Locked(ps[j]) {
			return g.Locked(ps[i])
		}
		return false
	})
	rows := map[int64]PlayerRow{}
	for _, p := range ps {
		row := a.row(g, p, v, waitPos[p.ID])
		rows[p.ID] = row
		v.Rows = append(v.Rows, row)
		if p == v.Me {
			rr := row
			v.MeRow = &rr
		}
		if p.Claimed && p.Status == StIn {
			v.Claims = append(v.Claims, row)
		}
		if p.RefundState == RefundOwed {
			v.Refunds = append(v.Refunds, row)
		}
		if g.Locked(p) && !g.FullyPaid(p) {
			v.TopUps = append(v.TopUps, row)
		}
	}
	titles := map[string]string{StIn: fmt.Sprintf("In · %d/%d", v.In, g.Needed), StWait: "Waitlist", StMaybe: "Maybe", StOut: "Out"}
	for _, row := range v.Rows {
		t := titles[row.P.Status]
		if n := len(v.Groups); n == 0 || v.Groups[n-1].Title != t {
			v.Groups = append(v.Groups, Group{Title: t})
		}
		v.Groups[len(v.Groups)-1].Rows = append(v.Groups[len(v.Groups)-1].Rows, row)
	}
	if v.Me != nil && v.Me.Status == StIn && g.PayLock && !g.Cancelled {
		if due := g.Share() - v.Me.PaidFils; due > 0 {
			v.MyDue = bhd(due)
		}
	}
	if g.Teams != nil {
		for _, id := range g.Teams.A {
			if row, ok := rows[id]; ok {
				v.TeamA = append(v.TeamA, row)
			}
		}
		for _, id := range g.Teams.B {
			if row, ok := rows[id]; ok {
				v.TeamB = append(v.TeamB, row)
			}
		}
	}
	for _, f := range g.ReplanOptions() {
		v.Replan = append(v.Replan, ReplanOpt{N: f.N, Label: f.Label, Per: bhd((g.CostFils + int64(f.N) - 1) / int64(f.N))})
	}
	v.ShowReplan = !g.Cancelled && !v.Started && v.SpotsLeft > 0 && g.PrepaidAt == nil
	v.Events = g.Events
	if len(v.Events) > 30 {
		v.Events = v.Events[:30]
	}

	when := fmtWhen(g.Kickoff)
	v.OGTitle = fmt.Sprintf("%s · %d/%d in", g.Title, v.In, g.Needed)
	if g.Cancelled {
		v.OGTitle = g.Title + " · cancelled"
	}
	v.OGDesc = fmt.Sprintf("%s · %s · %s each. Tap to say you're in.", g.Venue, when, v.Share)

	lines := []string{"⚽ *" + g.Title + "*", "📍 " + g.Venue, "🕘 " + when,
		fmt.Sprintf("👥 %d/%d in · %s each", v.In, g.Needed, v.Share)}
	if g.PayLock {
		lines = append(lines, "🔒 Pay your share to lock your spot")
	}
	lines = append(lines, "", "Reply before "+fmtWhen(g.Deadline)+" 👇", v.URL)
	v.WAInvite = waLink(strings.Join(lines, "\n"))
	nudge := fmt.Sprintf("⚽ %s, %s: we still need *%d more*! Tap to join 👇\n%s", g.Title, when, v.SpotsLeft, v.URL)
	if v.SpotsLeft == 0 && g.PayLock && v.Paid < g.Needed {
		nudge = fmt.Sprintf("⚽ %s, %s: %d of %d have paid. Please send your %s and tap \"I've sent it\" to lock your spot 👇\n%s",
			g.Title, when, v.Paid, g.Needed, v.Share, v.URL)
	}
	v.WANudge = waLink(nudge)
	if g.Teams != nil {
		var b strings.Builder
		fmt.Fprintf(&b, "⚽ *%s* teams\n\n🟢 *Team A* (%d pts)\n", g.Title, g.Teams.SA)
		for _, r := range v.TeamA {
			b.WriteString("• " + r.P.Name + "\n")
		}
		fmt.Fprintf(&b, "\n⚪ *Team B* (%d pts)\n", g.Teams.SB)
		for _, r := range v.TeamB {
			b.WriteString("• " + r.P.Name + "\n")
		}
		v.WATeams = waLink(b.String())
	}
	v.WAShareAdmin = waLink("KoraFlow organizer link for " + g.Title + " (keep it private):\n" + v.AdminURL)
	return v
}

// waLink builds a WhatsApp share link. Spaces are %20, because WhatsApp shows "+" literally.
func waLink(text string) string {
	return "https://wa.me/?text=" + strings.ReplaceAll(url.QueryEscape(text), "+", "%20")
}

func (a *App) row(g *Game, p *Player, v *GameView, waitPos int) PlayerRow {
	row := PlayerRow{P: p, IsMe: p == v.Me}
	switch p.Status {
	case StIn:
		switch {
		case g.FullyPaid(p):
			row.Tag, row.TagClass = "Paid", "locked"
		case g.Locked(p):
			row.Tag, row.TagClass = "Top-up due", "maybe"
			row.Due = bhd(g.Share() - p.PaidFils)
		case !g.PayLock:
			row.Tag, row.TagClass = "In", "in"
		case p.Claimed:
			row.Tag, row.TagClass = "Says sent", "info"
			row.Due = bhd(g.Share() - p.PaidFils)
		default:
			row.Tag, row.TagClass = "In · not paid", "in"
			row.Due = bhd(g.Share() - p.PaidFils)
		}
	case StMaybe:
		row.Tag, row.TagClass = "Maybe", "maybe"
	case StWait:
		row.Tag, row.TagClass = fmt.Sprintf("Waitlist #%d", waitPos), "wait"
	case StOut:
		row.Tag, row.TagClass = "Out", "out"
	}
	var notes []string
	if p.Organizer {
		notes = append(notes, "organizer")
	}
	switch p.RefundState {
	case RefundPending:
		notes = append(notes, "refund of "+bhd(p.RefundFils)+" once replaced")
	case RefundOwed:
		notes = append(notes, "refund "+bhd(p.RefundFils)+" due")
	case RefundDone:
		notes = append(notes, "refunded")
	}
	if v.Admin && !p.Organizer {
		if p.OrgSkill > 0 {
			notes = append(notes, "✓ verified level")
		} else {
			notes = append(notes, "self-rated")
		}
	}
	if p.Device == "" && !p.Demo && !p.Organizer {
		notes = append(notes, "added by organizer")
	}
	row.Note = strings.Join(notes, " · ")
	if v.Admin {
		row.CanConfirm = p.Status == StIn && p.PaidFils < g.Share() && !g.Cancelled
		row.CanUndo = p.PaidFils > 0
		row.CanRefund = p.RefundState == RefundOwed || p.RefundState == RefundPending
		row.CanRemove = p.Status != StOut && !p.Organizer
		row.CanLevel = p.Status != StOut && !p.Organizer
	}
	return row
}

func (a *App) gameVersion(w http.ResponseWriter, r *http.Request) {
	v, err := gameVersion(a.db, r.PathValue("id"))
	if err != nil {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "text/plain")
	fmt.Fprint(w, v)
}

func (a *App) adminLink(w http.ResponseWriter, r *http.Request) {
	g, err := loadGame(a.db, r.PathValue("id"))
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if subtle.ConstantTimeCompare([]byte(r.URL.Query().Get("k")), []byte(g.AdminToken)) != 1 {
		w.WriteHeader(http.StatusForbidden)
		a.render(w, "message", map[string]any{"Title": "That organizer link isn't valid",
			"Text": "Ask the organizer to send you the private organizer link again.", "Link": "/g/" + g.ID, "LinkText": "Open the game"})
		return
	}
	setCookie(w, r, adminCookieName(g.ID), g.AdminToken, 365*24*3600)
	flash(w, r, "You're now an organizer of this game on this phone.")
	http.Redirect(w, r, "/g/"+g.ID, http.StatusSeeOther)
}

// ---------- actions ----------

// mutate loads a game, runs fn, saves it, and redirects back with a message.
func (a *App) mutate(w http.ResponseWriter, r *http.Request, anchor string, fn func(g *Game, now time.Time) (string, error)) {
	r.Body = http.MaxBytesReader(w, r.Body, 8<<10)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad form", http.StatusBadRequest)
		return
	}
	id := r.PathValue("id")
	a.mu.Lock()
	g, err := loadGame(a.db, id)
	if err != nil {
		a.mu.Unlock()
		a.fail(w, r, err)
		return
	}
	now := a.now()
	g.Tick(now)
	msg, err := fn(g, now)
	var uerr UserErr
	if errors.As(err, &uerr) {
		msg = string(uerr)
		err = nil
	}
	if err == nil {
		err = saveGame(a.db, g)
	}
	a.mu.Unlock()
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if msg != "" {
		flash(w, r, msg)
	}
	http.Redirect(w, r, "/g/"+id+anchor, http.StatusSeeOther)
}

var statusMsg = map[string]string{
	StIn:    "You're in! ✅",
	StMaybe: "Marked as maybe. Decide before the reply deadline.",
	StWait:  "The game is full, so you're on the waitlist. You'll move up automatically if someone drops out.",
	StOut:   "Got it, you're out.",
}

func (a *App) join(w http.ResponseWriter, r *http.Request) {
	dev := device(w, r)
	a.mutate(w, r, "", func(g *Game, now time.Time) (string, error) {
		skill, _ := strconv.Atoi(r.FormValue("skill"))
		intent := r.FormValue("intent")
		if intent != StMaybe && intent != StOut {
			intent = StIn
		}
		_, res, err := g.Join(r.FormValue("name"), dev, skill, intent, now)
		if err != nil {
			return "", err
		}
		msg := statusMsg[res]
		if res == StIn && g.PayLock {
			msg = "You're in! Now send your share to lock your spot."
		}
		return msg, nil
	})
}

func (a *App) me(w http.ResponseWriter, r *http.Request) {
	dev := deviceIfAny(r)
	a.mutate(w, r, "", func(g *Game, now time.Time) (string, error) {
		p := g.ByDevice(dev)
		if p == nil {
			return "", UserErr("Add your name first.")
		}
		switch act := r.FormValue("action"); act {
		case StIn, StMaybe, StOut:
			res, err := g.SetStatus(p, act, now)
			if err != nil {
				return "", err
			}
			if res == StIn && g.PayLock && p.PaidFils < g.Share() {
				return "You're in! Now send your share to lock your spot.", nil
			}
			return statusMsg[res], nil
		case "sent":
			if err := g.ClaimSent(p, now); err != nil {
				return "", err
			}
			return "Thanks! " + g.Organizer + " will confirm when the money arrives, and your spot locks.", nil
		case "skill":
			s, _ := strconv.Atoi(r.FormValue("skill"))
			p.Skill = clampSkill(s)
			return "Skill level saved.", nil
		}
		return "", UserErr("Unknown action.")
	})
}

func (a *App) org(w http.ResponseWriter, r *http.Request) {
	a.mutate(w, r, "", func(g *Game, now time.Time) (string, error) {
		// isAdmin only reads the cookie; it's checked here, under the lock, with the loaded game.
		if !isAdmin(r, g) {
			return "", UserErr("Only the organizer can do that. Open the private organizer link first.")
		}
		pid, _ := strconv.ParseInt(r.FormValue("pid"), 10, 64)
		p := g.Player(pid)
		needP := func() (*Player, error) {
			if p == nil {
				return nil, UserErr("Player not found.")
			}
			return p, nil
		}
		switch r.FormValue("action") {
		case "confirm":
			if _, err := needP(); err != nil {
				return "", err
			}
			if err := g.ConfirmPaid(p, now); err != nil {
				return "", err
			}
			return p.Name + "'s payment confirmed.", nil
		case "undo":
			if _, err := needP(); err != nil {
				return "", err
			}
			return "Payment removed.", g.UndoPaid(p, now)
		case "refunded":
			if _, err := needP(); err != nil {
				return "", err
			}
			return "Refund recorded.", g.MarkRefunded(p, now)
		case "remove":
			if _, err := needP(); err != nil {
				return "", err
			}
			if p.Organizer {
				return "", UserErr("You can't remove the organizer.")
			}
			if p.Status == StIn {
				g.logf(now, "Organizer removed %s.", p.Name)
				p.Status = StOut
				p.Claimed = false
				g.freeSpot(p, now)
			} else {
				p.Status = StOut
				g.logf(now, "Organizer removed %s.", p.Name)
			}
			return p.Name + " removed.", nil
		case "level":
			if _, err := needP(); err != nil {
				return "", err
			}
			lvl, _ := strconv.Atoi(r.FormValue("lvl"))
			if err := g.SetLevel(p, lvl, now); err != nil {
				return "", err
			}
			if lvl == 0 {
				return p.Name + " is back to their own rating.", nil
			}
			return fmt.Sprintf("%s's level set to %d. Teams will use it.", p.Name, lvl), nil
		case "add":
			skill, _ := strconv.Atoi(r.FormValue("skill"))
			np, res, err := g.Join(r.FormValue("name"), "", skill, StIn, now)
			if err != nil {
				return "", err
			}
			if res == StWait {
				return np.Name + " added to the waitlist (game is full).", nil
			}
			return np.Name + " added.", nil
		case "close":
			if g.Closed {
				return "", UserErr("Replies are already closed.")
			}
			g.CloseReplies(now)
			return "Replies closed. Maybes were released.", nil
		case "release":
			n, err := g.ReleaseUnpaid(now)
			if err != nil {
				return "", err
			}
			return fmt.Sprintf("Released %d unpaid player(s).", n), nil
		case "replan":
			n, _ := strconv.Atoi(r.FormValue("n"))
			if err := g.Replan(n, now); err != nil {
				return "", err
			}
			return "Game re-planned to " + formatLabel(n) + ".", nil
		case "cancel":
			if err := g.Cancel(now); err != nil {
				return "", err
			}
			return "Game cancelled. Refund everyone who paid, then mark each refund.", nil
		case "teams":
			if err := g.MakeTeams(a.rng, now); err != nil {
				return "", err
			}
			return "Teams made. Share them to the group.", nil
		case "demo":
			n := g.AddDemo(5, a.rng, now)
			if n == 0 {
				return "", UserErr("No more demo players can be added.")
			}
			return fmt.Sprintf("Added %d demo players.", n), nil
		case "demopay":
			n := 0
			for _, x := range g.Committed() {
				if x.Demo && x.PaidFils < g.Share() {
					if g.ConfirmPaid(x, now) == nil {
						n++
					}
				}
			}
			return fmt.Sprintf("Confirmed %d demo payments.", n), nil
		}
		return "", UserErr("Unknown action.")
	})
}

// ---------- venues ----------

type VenueRow struct {
	GameSummary
	Commission string
	Status     string
	Class      string
}

func (a *App) venues(w http.ResponseWriter, r *http.Request) {
	vs, err := listVenues(a.db)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	a.render(w, "venues", map[string]any{"Venues": vs, "OGImage": a.base(r) + "/og.jpg", "URL": a.base(r) + "/venues"})
}

func (a *App) venue(w http.ResponseWriter, r *http.Request) {
	slug := r.PathValue("slug")
	v, err := loadVenue(a.db, slug)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	games, err := listGames(a.db, "g.venue_slug = ?", slug)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	var rows []VenueRow
	var prepaid, refills int
	var value, commission int64
	for _, g := range games {
		row := VenueRow{GameSummary: g, Commission: "–"}
		switch {
		case g.Cancelled:
			row.Status, row.Class = "Cancelled", "out"
		case g.Prepaid:
			row.Status, row.Class = "Prepaid", "locked"
			prepaid++
			value += g.CostFils
			c := int64(0)
			if !v.Trial {
				c = g.CostFils * int64(v.RateBP) / 10000
			}
			commission += c
			row.Commission = bhd(c)
		default:
			row.Status, row.Class = fmt.Sprintf("%d/%d paid", g.Paid, g.Needed), "in"
		}
		if !g.Cancelled {
			refills += g.Refills
		}
		rows = append(rows, row)
	}
	a.render(w, "venue", map[string]any{
		"V": v, "Rows": rows, "Prepaid": prepaid, "Value": bhdNum(value), "Refills": refills,
		"Commission": bhd(commission), "Rates": []int{300, 400, 500}, "Flash": takeFlash(w, r),
		"CanEdit": a.canEditVenue(r, slug),
		"OGImage": a.base(r) + "/og.jpg", "URL": a.base(r) + "/venues/" + slug,
	})
}

// canEditVenue is true for an organizer of a game at this venue (this phone holds that game's organizer
// link). Anyone else only sees the terms, so a visitor can't change a venue's commission.
func (a *App) canEditVenue(r *http.Request, slug string) bool {
	for _, c := range r.Cookies() {
		if !strings.HasPrefix(c.Name, "kfa_") {
			continue
		}
		var tok string
		err := a.db.QueryRow(`SELECT admin_token FROM games WHERE id = ? AND venue_slug = ?`,
			strings.TrimPrefix(c.Name, "kfa_"), slug).Scan(&tok)
		if err == nil && subtle.ConstantTimeCompare([]byte(c.Value), []byte(tok)) == 1 {
			return true
		}
	}
	return false
}

func (a *App) venueTerms(w http.ResponseWriter, r *http.Request) {
	slug := r.PathValue("slug")
	if _, err := loadVenue(a.db, slug); err != nil {
		a.fail(w, r, err)
		return
	}
	if !a.canEditVenue(r, slug) {
		flash(w, r, "Only an organizer of a game at this venue can change the terms.")
		http.Redirect(w, r, "/venues/"+slug, http.StatusSeeOther)
		return
	}
	rate, _ := strconv.Atoi(r.FormValue("rate"))
	if rate != 300 && rate != 400 && rate != 500 {
		rate = 400
	}
	if err := saveVenueTerms(a.db, slug, rate, r.FormValue("trial") != ""); err != nil {
		a.fail(w, r, err)
		return
	}
	flash(w, r, "Terms saved.")
	http.Redirect(w, r, "/venues/"+slug, http.StatusSeeOther)
}

func (a *App) about(w http.ResponseWriter, r *http.Request) {
	a.render(w, "about", map[string]any{"OGImage": a.base(r) + "/og.jpg", "URL": a.base(r) + "/about"})
}
