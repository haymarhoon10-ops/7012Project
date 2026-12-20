package main

import (
	"fmt"
	"math/rand/v2"
	"sort"
	"strings"
	"time"
	"unicode/utf8"
)

// Player statuses. A "locked" player is an "in" player who has paid (PaidFils > 0).
const (
	StIn    = "in"
	StMaybe = "maybe"
	StWait  = "wait"
	StOut   = "out"
)

// Refund states for a player whose money must go back to them.
const (
	RefundNone    = ""
	RefundPending = "pending" // dropped out after paying; refunded once a replacement pays
	RefundOwed    = "owed"    // organizer should send the money back now
	RefundDone    = "done"
)

const maxPlayers = 40

type Format struct {
	N     int
	Label string
}

var Formats = []Format{
	{14, "7-a-side · 14 players"},
	{12, "6-a-side · 12 players"},
	{10, "5-a-side · 10 players"},
	{8, "4-a-side · 8 players"},
}

func formatLabel(n int) string {
	for _, f := range Formats {
		if f.N == n {
			return f.Label
		}
	}
	return fmt.Sprintf("%d players", n)
}

type Game struct {
	ID         string
	AdminToken string
	Title      string
	Venue      string
	VenueSlug  string
	CostFils   int64
	Needed     int
	OrigNeeded int
	Kickoff    time.Time
	Deadline   time.Time
	PayLock    bool
	PayTo      string
	Organizer  string
	Closed     bool
	Cancelled  bool
	PrepaidAt  *time.Time
	Teams      *Teams
	Refills    int
	Version    int
	CreatedAt  time.Time

	Players []*Player
	Events  []Event // newest first (as loaded)
	newEv   []Event // appended during this request, saved by saveGame
}

type Player struct {
	ID          int64
	Device      string
	Name        string
	Status      string
	Skill       int // self-rated
	OrgSkill    int // set by the organizer; 0 = not verified
	PaidFils    int64
	Claimed     bool
	RefundState string
	RefundFils  int64
	Organizer   bool
	Demo        bool
	WaitSince   time.Time
	JoinedAt    time.Time
}

type Teams struct {
	A  []int64 `json:"a"`
	B  []int64 `json:"b"`
	SA int     `json:"sa"`
	SB int     `json:"sb"`
}

type Event struct {
	At  time.Time
	Msg string
}

// UserErr is an error whose text is safe to show to the person.
type UserErr string

func (e UserErr) Error() string { return string(e) }

// ---------- derived values ----------

// Share is each player's fixed share at a full squad, in fils, rounded up.
func (g *Game) Share() int64 {
	n := int64(g.Needed)
	return (g.CostFils + n - 1) / n
}

func (g *Game) with(st string) []*Player {
	var out []*Player
	for _, p := range g.Players {
		if p.Status == st {
			out = append(out, p)
		}
	}
	return out
}

func (g *Game) Committed() []*Player { return g.with(StIn) }

func (g *Game) Waitlist() []*Player {
	w := g.with(StWait)
	sort.SliceStable(w, func(i, j int) bool { return w[i].WaitSince.Before(w[j].WaitSince) })
	return w
}

func (g *Game) Locked(p *Player) bool    { return p.Status == StIn && p.PaidFils > 0 }
func (g *Game) FullyPaid(p *Player) bool { return p.Status == StIn && p.PaidFils >= g.Share() }

func (g *Game) LockedCount() int {
	n := 0
	for _, p := range g.Players {
		if g.Locked(p) {
			n++
		}
	}
	return n
}

func (g *Game) FullyPaidCount() int {
	n := 0
	for _, p := range g.Players {
		if g.FullyPaid(p) {
			n++
		}
	}
	return n
}

// AllPaidNow is true while every spot is currently paid. PrepaidAt stays set once the booking
// was fully prepaid, but a paid drop-out can leave a spot waiting for its replacement's payment.
func (g *Game) AllPaidNow() bool { return g.FullyPaidCount() >= g.Needed }

func (g *Game) DeadlinePassed(now time.Time) bool { return g.Closed || !now.Before(g.Deadline) }
func (g *Game) Started(now time.Time) bool        { return !now.Before(g.Kickoff) }
func (g *Game) Short() int                        { return max(0, g.Needed-len(g.Committed())) }

func (g *Game) Player(id int64) *Player {
	for _, p := range g.Players {
		if p.ID == id {
			return p
		}
	}
	return nil
}

func (g *Game) ByDevice(dev string) *Player {
	if dev == "" {
		return nil
	}
	for _, p := range g.Players {
		if p.Device == dev {
			return p
		}
	}
	return nil
}

func (g *Game) logf(now time.Time, format string, a ...any) {
	e := Event{At: now, Msg: fmt.Sprintf(format, a...)}
	g.newEv = append(g.newEv, e)
	g.Events = append([]Event{e}, g.Events...)
}

// ---------- rules ----------

// Tick applies time-based rules. It returns true if anything changed.
func (g *Game) Tick(now time.Time) bool {
	if !g.Closed && !g.Cancelled && !now.Before(g.Deadline) {
		g.CloseReplies(now)
		return true
	}
	return false
}

func cleanName(s string) (string, error) {
	s = strings.Join(strings.Fields(s), " ")
	if s == "" {
		return "", UserErr("Please enter your name.")
	}
	if utf8.RuneCountInString(s) > 30 {
		return "", UserErr("That name is too long (30 characters at most).")
	}
	return s, nil
}

func clampSkill(s int) int { return min(5, max(1, s)) }

// Join adds a player (or claims a player the organizer added by name) and sets their reply.
func (g *Game) Join(name, device string, skill int, intent string, now time.Time) (*Player, string, error) {
	name, err := cleanName(name)
	if err != nil {
		return nil, "", err
	}
	if g.Cancelled {
		return nil, "", UserErr("This game was cancelled.")
	}
	if g.Started(now) {
		return nil, "", UserErr("This game has already kicked off.")
	}
	if device != "" {
		if p := g.ByDevice(device); p != nil {
			res, err := g.SetStatus(p, intent, now)
			return p, res, err
		}
		// Claim a player the organizer added by hand with the same name.
		for _, p := range g.Players {
			if p.Device == "" && !p.Demo && strings.EqualFold(p.Name, name) {
				p.Device = device
				p.Skill = clampSkill(skill)
				g.logf(now, "%s opened the link.", p.Name)
				if p.Status == StIn || p.Status == StWait {
					return p, p.Status, nil
				}
				res, err := g.SetStatus(p, intent, now)
				return p, res, err
			}
		}
	}
	if len(g.Players) >= maxPlayers {
		return nil, "", UserErr("This game has reached the maximum number of people.")
	}
	// Two people with the same name confuse the organizer when confirming payments.
	for _, o := range g.Players {
		if o.Status != StOut && strings.EqualFold(o.Name, name) {
			return nil, "", UserErr("Someone called " + name + " has already replied. Add a surname or nickname so the organizer can tell you apart.")
		}
	}
	p := &Player{Device: device, Name: name, Status: StOut, Skill: clampSkill(skill), JoinedAt: now}
	g.Players = append(g.Players, p)
	res, err := g.SetStatus(p, intent, now)
	if err != nil {
		g.Players = g.Players[:len(g.Players)-1]
		return nil, "", err
	}
	return p, res, nil
}

// SetStatus applies a player's own reply. It returns the status they ended up with.
func (g *Game) SetStatus(p *Player, st string, now time.Time) (string, error) {
	if g.Cancelled {
		return "", UserErr("This game was cancelled.")
	}
	if g.Started(now) {
		return "", UserErr("This game has already kicked off.")
	}
	prev := p.Status
	switch st {
	case StIn:
		if prev == StIn || prev == StWait {
			return prev, nil
		}
		if len(g.Committed()) >= g.Needed {
			p.Status = StWait
			p.WaitSince = now
			g.logf(now, "%s joined the waitlist (game is full).", p.Name)
			return StWait, nil
		}
		p.Status = StIn
		g.logf(now, "%s is in.", p.Name)
		g.Teams = nil
		return StIn, nil
	case StMaybe:
		if g.DeadlinePassed(now) {
			return "", UserErr("The reply window has closed, so it's \"I'm in\" or \"Can't make it\" now.")
		}
		if g.Locked(p) {
			return "", UserErr("You've already paid for your spot. Use \"Can't make it\" if you need to drop out.")
		}
		if prev == StMaybe {
			return prev, nil
		}
		p.Status = StMaybe
		if prev == StIn {
			g.logf(now, "%s changed to maybe.", p.Name)
			g.freeSpot(p, now)
		} else {
			g.logf(now, "%s said maybe.", p.Name)
		}
		return StMaybe, nil
	case StOut:
		if prev == StOut {
			return prev, nil
		}
		p.Status = StOut
		p.Claimed = false
		switch prev {
		case StIn:
			g.logf(now, "%s dropped out.", p.Name)
			g.freeSpot(p, now)
		case StWait:
			g.logf(now, "%s left the waitlist.", p.Name)
		default:
			g.logf(now, "%s can't make it.", p.Name)
		}
		return StOut, nil
	}
	return "", UserErr("Unknown reply.")
}

// freeSpot runs after an "in" player leaves: their payment waits for a replacement,
// and the first person on the waitlist moves up.
func (g *Game) freeSpot(p *Player, now time.Time) {
	g.Teams = nil
	if p.PaidFils > 0 {
		p.RefundState = RefundPending
		p.RefundFils += p.PaidFils
		p.PaidFils = 0
		g.logf(now, "%s's %s will be refunded once a replacement pays.", p.Name, bhd(p.RefundFils))
	}
	g.promote(now, 1)
}

func (g *Game) promote(now time.Time, n int) int {
	moved := 0
	for _, w := range g.Waitlist() {
		if moved >= n || len(g.Committed()) >= g.Needed {
			break
		}
		w.Status = StIn
		g.Refills++
		moved++
		g.logf(now, "%s moved up from the waitlist.", w.Name)
	}
	return moved
}

// ClaimSent records that the player says they sent their share by BenefitPay.
func (g *Game) ClaimSent(p *Player, now time.Time) error {
	if !g.PayLock {
		return UserErr("This game doesn't use pay-to-lock.")
	}
	if p.Status != StIn {
		return UserErr("Only players who are in can pay for a spot.")
	}
	due := g.Share() - p.PaidFils
	if due <= 0 {
		return UserErr("Your spot is already paid.")
	}
	if p.Claimed {
		return nil
	}
	p.Claimed = true
	g.logf(now, "%s says they sent %s by BenefitPay.", p.Name, bhd(due))
	return nil
}

// ConfirmPaid is the organizer confirming the money arrived. It tops a player up to the full share.
func (g *Game) ConfirmPaid(p *Player, now time.Time) error {
	if p.Status != StIn {
		return UserErr(p.Name + " isn't in the game, so there's nothing to confirm.")
	}
	due := g.Share() - p.PaidFils
	if due <= 0 {
		return UserErr(p.Name + " has already paid in full.")
	}
	wasNew := p.PaidFils == 0
	p.PaidFils = g.Share()
	p.Claimed = false
	if wasNew {
		g.logf(now, "%s's payment of %s was confirmed. Spot locked.", p.Name, bhd(due))
		// The oldest drop-out still waiting for a replacement can now be refunded.
		var oldest *Player
		for _, x := range g.Players {
			if x.RefundState == RefundPending && x != p {
				oldest = x
				break
			}
		}
		if oldest != nil {
			oldest.RefundState = RefundOwed
			g.logf(now, "%s took a freed spot, so %s can now be refunded %s.", p.Name, oldest.Name, bhd(oldest.RefundFils))
		}
	} else {
		g.logf(now, "%s's top-up of %s was confirmed.", p.Name, bhd(due))
	}
	g.checkPrepaid(now)
	return nil
}

func (g *Game) UndoPaid(p *Player, now time.Time) error {
	if p.PaidFils == 0 {
		return UserErr(p.Name + " has no payment recorded.")
	}
	g.logf(now, "Organizer removed %s's recorded payment of %s.", p.Name, bhd(p.PaidFils))
	p.PaidFils = 0
	return nil
}

func (g *Game) MarkRefunded(p *Player, now time.Time) error {
	if p.RefundState != RefundOwed && p.RefundState != RefundPending {
		return UserErr("No refund is due to " + p.Name + ".")
	}
	g.logf(now, "Organizer refunded %s %s.", p.Name, bhd(p.RefundFils))
	p.RefundState = RefundDone
	return nil
}

func (g *Game) checkPrepaid(now time.Time) {
	if g.PrepaidAt == nil && g.FullyPaidCount() >= g.Needed {
		t := now
		g.PrepaidAt = &t
		g.logf(now, "All %d spots are paid. The booking at %s is fully prepaid.", g.Needed, g.Venue)
	}
}

// CloseReplies ends the reply window: maybes are released and empty spots filled from the waitlist.
func (g *Game) CloseReplies(now time.Time) {
	if g.Closed {
		return
	}
	g.Closed = true
	for _, p := range g.with(StMaybe) {
		p.Status = StOut
		g.logf(now, "%s didn't decide in time and was released.", p.Name)
	}
	g.promote(now, g.Needed)
	g.logf(now, "Reply window closed: %d of %d players are in.", len(g.Committed()), g.Needed)
}

// ReleaseUnpaid removes "in" players who haven't paid, so people on the waitlist get a chance.
func (g *Game) ReleaseUnpaid(now time.Time) (int, error) {
	if !g.PayLock {
		return 0, UserErr("This game doesn't use pay-to-lock.")
	}
	n := 0
	for _, p := range g.Committed() {
		if p.PaidFils == 0 && !p.Organizer {
			p.Status = StOut
			p.Claimed = false
			n++
			g.logf(now, "%s hadn't paid and was released.", p.Name)
		}
	}
	if n == 0 {
		return 0, UserErr("Everyone who is in has paid.")
	}
	g.Teams = nil
	g.promote(now, n)
	return n, nil
}

// ReplanOptions lists smaller formats the committed players can still fill.
func (g *Game) ReplanOptions() []Format {
	c := len(g.Committed())
	var out []Format
	for _, f := range Formats {
		if f.N < g.Needed && f.N <= c {
			out = append(out, f)
		}
	}
	return out
}

func (g *Game) Replan(n int, now time.Time) error {
	ok := false
	for _, f := range g.ReplanOptions() {
		if f.N == n {
			ok = true
		}
	}
	if !ok {
		return UserErr("That format isn't available for this game.")
	}
	old := g.Needed
	g.Needed = n
	g.Teams = nil
	// Too many players for the smaller format: the newest unpaid players go to the front of the waitlist.
	extra := len(g.Committed()) - n
	if extra > 0 {
		c := g.Committed()
		sort.SliceStable(c, func(i, j int) bool {
			// The organizer and paid players keep their spots; newest unpaid players move first.
			ki, kj := c[i].PaidFils > 0 || c[i].Organizer, c[j].PaidFils > 0 || c[j].Organizer
			if ki != kj {
				return !ki
			}
			if !c[i].JoinedAt.Equal(c[j].JoinedAt) {
				return c[i].JoinedAt.After(c[j].JoinedAt)
			}
			return c[i].ID > c[j].ID
		})
		first := now
		for _, w := range g.Waitlist() {
			if w.WaitSince.Before(first) {
				first = w.WaitSince
			}
		}
		for i := 0; i < extra; i++ {
			c[i].Status = StWait
			c[i].WaitSince = first.Add(-time.Duration(extra-i) * time.Second)
			g.logf(now, "%s moved to the waitlist for the smaller format.", c[i].Name)
		}
	}
	g.logf(now, "Re-planned from %d to %d players. New share: %s each.", old, n, bhd(g.Share()))
	if g.LockedCount() > 0 {
		g.logf(now, "Players who already paid owe a top-up to the new share.")
	}
	g.checkPrepaid(now)
	return nil
}

func (g *Game) Cancel(now time.Time) error {
	if g.Cancelled {
		return UserErr("This game is already cancelled.")
	}
	g.Cancelled = true
	g.Teams = nil
	for _, p := range g.Players {
		if p.Organizer {
			// The organizer collected the money, so there is nothing to refund to themselves.
			p.PaidFils = 0
		} else if p.PaidFils > 0 {
			p.RefundFils += p.PaidFils
			p.PaidFils = 0
			p.RefundState = RefundOwed
		} else if p.RefundState == RefundPending {
			p.RefundState = RefundOwed
		}
		p.Claimed = false
	}
	g.logf(now, "Game cancelled by the organizer. Everyone who paid is owed a refund.")
	return nil
}

// MakeTeams splits the committed players into two teams of equal size with skill totals as close as possible.
// Level is the level used for teams: the organizer's rating if set, otherwise the player's own.
func (p *Player) Level() int {
	if p.OrgSkill > 0 {
		return p.OrgSkill
	}
	return p.Skill
}

// Verified means the level comes from the organizer (or is the organizer's own).
func (p *Player) Verified() bool { return p.OrgSkill > 0 || p.Organizer }

// SetLevel lets the organizer set a player's real level. 0 goes back to the player's own rating.
func (g *Game) SetLevel(p *Player, lvl int, now time.Time) error {
	if lvl < 0 || lvl > 5 {
		return UserErr("Pick a level from 1 to 5.")
	}
	p.OrgSkill = lvl
	g.Teams = nil
	if lvl == 0 {
		g.logf(now, "Organizer cleared %s's level, so teams use their own rating again.", p.Name)
	} else {
		g.logf(now, "Organizer set %s's level for teams.", p.Name)
	}
	return nil
}

// MakeTeams splits the committed players into two teams of equal size with level totals as close as possible.
// Unverified (self-rated) players are spread evenly, so one player who overrated themselves can't stack a side.
func (g *Game) MakeTeams(rng *rand.Rand, now time.Time) error {
	ps := g.Committed()
	if len(ps) < 2 {
		return UserErr("You need at least 2 players who are in to make teams.")
	}
	rng.Shuffle(len(ps), func(i, j int) { ps[i], ps[j] = ps[j], ps[i] })
	sort.SliceStable(ps, func(i, j int) bool { return ps[i].Level() > ps[j].Level() })
	sizeA := (len(ps) + 1) / 2
	sizeB := len(ps) - sizeA
	var unv int
	for _, p := range ps {
		if !p.Verified() {
			unv++
		}
	}
	t := &Teams{}
	ua, ub := 0, 0
	for _, p := range ps {
		toA := (t.SA <= t.SB && len(t.A) < sizeA) || len(t.B) >= sizeB
		if !p.Verified() {
			// Keep the unverified counts within one of each other.
			if toA && ua > ub && len(t.B) < sizeB {
				toA = false
			} else if !toA && ub > ua && len(t.A) < sizeA {
				toA = true
			}
		}
		if toA {
			t.A = append(t.A, p.ID)
			t.SA += p.Level()
			if !p.Verified() {
				ua++
			}
		} else {
			t.B = append(t.B, p.ID)
			t.SB += p.Level()
			if !p.Verified() {
				ub++
			}
		}
	}
	// Improve with pairwise swaps of players with the same verified status (keeps sizes and the spread).
	pl := func(id int64) *Player { return g.Player(id) }
	for improved := true; improved; {
		improved = false
		for i := range t.A {
			for j := range t.B {
				pa, pb := pl(t.A[i]), pl(t.B[j])
				if pa.Verified() != pb.Verified() {
					continue
				}
				a, b := pa.Level(), pb.Level()
				if abs((t.SA-a+b)-(t.SB-b+a)) < abs(t.SA-t.SB) {
					t.A[i], t.B[j] = t.B[j], t.A[i]
					t.SA, t.SB = t.SA-a+b, t.SB-b+a
					improved = true
				}
			}
		}
	}
	g.Teams = t
	g.logf(now, "Balanced teams made: Team A %d points, Team B %d points.", t.SA, t.SB)
	return nil
}

func abs(x int) int {
	if x < 0 {
		return -x
	}
	return x
}

var demoNames = []string{"Ali", "Hamad", "Yousif", "Mahdi", "Ahmed", "Sayed Hasan", "Abbas", "Jaffar",
	"Mohammed", "Hussain", "Fadhel", "Qassim", "Isa", "Salman", "Redha", "Mustafa", "Kumail", "Ammar"}

// AddDemo adds demo players for a live demo of the product.
func (g *Game) AddDemo(n int, rng *rand.Rand, now time.Time) int {
	used := map[string]bool{}
	for _, p := range g.Players {
		used[strings.ToLower(p.Name)] = true
	}
	added := 0
	for _, name := range demoNames {
		if added >= n || len(g.Players) >= maxPlayers {
			break
		}
		if used[strings.ToLower(name)] {
			continue
		}
		p := &Player{Name: name, Status: StOut, Skill: 1 + rng.IntN(5), Demo: true, JoinedAt: now}
		g.Players = append(g.Players, p)
		intent := StIn
		if added%3 == 2 && !g.DeadlinePassed(now) {
			intent = StMaybe
		}
		if _, err := g.SetStatus(p, intent, now); err != nil {
			g.Players = g.Players[:len(g.Players)-1]
			break
		}
		added++
	}
	return added
}
