package main

import (
	"database/sql"
	"encoding/json"
	"errors"
	"net/url"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

const schema = `
CREATE TABLE IF NOT EXISTS games (
  id TEXT PRIMARY KEY,
  admin_token TEXT NOT NULL,
  title TEXT NOT NULL,
  venue TEXT NOT NULL,
  venue_slug TEXT NOT NULL,
  cost_fils INTEGER NOT NULL,
  needed INTEGER NOT NULL,
  orig_needed INTEGER NOT NULL,
  kickoff INTEGER NOT NULL,
  deadline INTEGER NOT NULL,
  pay_lock INTEGER NOT NULL,
  pay_to TEXT NOT NULL DEFAULT '',
  organizer TEXT NOT NULL,
  closed INTEGER NOT NULL DEFAULT 0,
  cancelled INTEGER NOT NULL DEFAULT 0,
  prepaid_at INTEGER,
  teams TEXT,
  refills INTEGER NOT NULL DEFAULT 0,
  version INTEGER NOT NULL DEFAULT 1,
  created_at INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS games_venue ON games(venue_slug);
CREATE TABLE IF NOT EXISTS players (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  game_id TEXT NOT NULL REFERENCES games(id),
  device TEXT NOT NULL DEFAULT '',
  name TEXT NOT NULL,
  status TEXT NOT NULL,
  skill INTEGER NOT NULL,
  paid_fils INTEGER NOT NULL DEFAULT 0,
  claimed INTEGER NOT NULL DEFAULT 0,
  refund_state TEXT NOT NULL DEFAULT '',
  refund_fils INTEGER NOT NULL DEFAULT 0,
  organizer INTEGER NOT NULL DEFAULT 0,
  demo INTEGER NOT NULL DEFAULT 0,
  wait_since INTEGER NOT NULL DEFAULT 0,
  joined_at INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS players_game ON players(game_id);
CREATE INDEX IF NOT EXISTS players_device ON players(device);
CREATE TABLE IF NOT EXISTS events (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  game_id TEXT NOT NULL,
  at INTEGER NOT NULL,
  msg TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS events_game ON events(game_id, id);
CREATE TABLE IF NOT EXISTS venues (
  slug TEXT PRIMARY KEY,
  rate_bp INTEGER NOT NULL DEFAULT 400,
  trial INTEGER NOT NULL DEFAULT 1
);
`

var errNotFound = errors.New("not found")

func openDB(path string) (*sql.DB, error) {
	dsn := "file:" + url.PathEscape(path) + "?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)&_pragma=synchronous(NORMAL)"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(schema); err != nil {
		return nil, err
	}
	// Migrations for databases made by earlier versions.
	if _, err := db.Exec(`ALTER TABLE players ADD COLUMN org_skill INTEGER NOT NULL DEFAULT 0`); err != nil &&
		!strings.Contains(err.Error(), "duplicate column") {
		return nil, err
	}
	return db, nil
}

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}

func unix(t time.Time) int64 {
	if t.IsZero() {
		return 0
	}
	return t.Unix()
}

func fromUnix(s int64) time.Time {
	if s == 0 {
		return time.Time{}
	}
	return time.Unix(s, 0).In(bahrain)
}

const gameCols = `id, admin_token, title, venue, venue_slug, cost_fils, needed, orig_needed, kickoff, deadline,
pay_lock, pay_to, organizer, closed, cancelled, prepaid_at, teams, refills, version, created_at`

type scanner interface{ Scan(...any) error }

func scanGame(r scanner) (*Game, error) {
	g := &Game{}
	var kick, dl, created int64
	var prepaid sql.NullInt64
	var teams sql.NullString
	var payLock, closed, cancelled int
	err := r.Scan(&g.ID, &g.AdminToken, &g.Title, &g.Venue, &g.VenueSlug, &g.CostFils, &g.Needed, &g.OrigNeeded,
		&kick, &dl, &payLock, &g.PayTo, &g.Organizer, &closed, &cancelled, &prepaid, &teams, &g.Refills, &g.Version, &created)
	if err != nil {
		return nil, err
	}
	g.Kickoff, g.Deadline, g.CreatedAt = fromUnix(kick), fromUnix(dl), fromUnix(created)
	g.PayLock, g.Closed, g.Cancelled = payLock == 1, closed == 1, cancelled == 1
	if prepaid.Valid {
		t := fromUnix(prepaid.Int64)
		g.PrepaidAt = &t
	}
	if teams.Valid && teams.String != "" {
		g.Teams = &Teams{}
		if json.Unmarshal([]byte(teams.String), g.Teams) != nil {
			g.Teams = nil
		}
	}
	return g, nil
}

func loadGame(db *sql.DB, id string) (*Game, error) {
	g, err := scanGame(db.QueryRow(`SELECT `+gameCols+` FROM games WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, errNotFound
	}
	if err != nil {
		return nil, err
	}
	rows, err := db.Query(`SELECT id, device, name, status, skill, org_skill, paid_fils, claimed, refund_state, refund_fils,
		organizer, demo, wait_since, joined_at FROM players WHERE game_id = ? ORDER BY id`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		p := &Player{}
		var claimed, org, demo int
		var ws, ja int64
		if err := rows.Scan(&p.ID, &p.Device, &p.Name, &p.Status, &p.Skill, &p.OrgSkill, &p.PaidFils, &claimed, &p.RefundState,
			&p.RefundFils, &org, &demo, &ws, &ja); err != nil {
			return nil, err
		}
		p.Claimed, p.Organizer, p.Demo = claimed == 1, org == 1, demo == 1
		p.WaitSince, p.JoinedAt = fromUnix(ws), fromUnix(ja)
		g.Players = append(g.Players, p)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	ev, err := db.Query(`SELECT at, msg FROM events WHERE game_id = ? ORDER BY id DESC LIMIT 60`, id)
	if err != nil {
		return nil, err
	}
	defer ev.Close()
	for ev.Next() {
		var at int64
		var e Event
		if err := ev.Scan(&at, &e.Msg); err != nil {
			return nil, err
		}
		e.At = fromUnix(at)
		g.Events = append(g.Events, e)
	}
	return g, ev.Err()
}

func teamsJSON(t *Teams) any {
	if t == nil {
		return nil
	}
	b, _ := json.Marshal(t)
	return string(b)
}

func insertGame(db *sql.DB, g *Game) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	_, err = tx.Exec(`INSERT INTO games (`+gameCols+`) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		g.ID, g.AdminToken, g.Title, g.Venue, g.VenueSlug, g.CostFils, g.Needed, g.OrigNeeded, unix(g.Kickoff), unix(g.Deadline),
		b2i(g.PayLock), g.PayTo, g.Organizer, b2i(g.Closed), b2i(g.Cancelled), nil, nil, g.Refills, 1, unix(g.CreatedAt))
	if err != nil {
		return err
	}
	if err := savePlayersAndEvents(tx, g); err != nil {
		return err
	}
	return tx.Commit()
}

func saveGame(db *sql.DB, g *Game) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var prepaid any
	if g.PrepaidAt != nil {
		prepaid = g.PrepaidAt.Unix()
	}
	_, err = tx.Exec(`UPDATE games SET needed=?, closed=?, cancelled=?, prepaid_at=?, teams=?, refills=?, version=version+1 WHERE id=?`,
		g.Needed, b2i(g.Closed), b2i(g.Cancelled), prepaid, teamsJSON(g.Teams), g.Refills, g.ID)
	if err != nil {
		return err
	}
	if err := savePlayersAndEvents(tx, g); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	g.Version++
	g.newEv = nil
	return nil
}

func savePlayersAndEvents(tx *sql.Tx, g *Game) error {
	for _, p := range g.Players {
		if p.ID == 0 {
			res, err := tx.Exec(`INSERT INTO players (game_id, device, name, status, skill, paid_fils, claimed, refund_state,
				refund_fils, organizer, demo, wait_since, joined_at) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?)`,
				g.ID, p.Device, p.Name, p.Status, p.Skill, p.PaidFils, b2i(p.Claimed), p.RefundState, p.RefundFils,
				b2i(p.Organizer), b2i(p.Demo), unix(p.WaitSince), unix(p.JoinedAt))
			if err != nil {
				return err
			}
			p.ID, _ = res.LastInsertId()
			continue
		}
		_, err := tx.Exec(`UPDATE players SET device=?, name=?, status=?, skill=?, org_skill=?, paid_fils=?, claimed=?, refund_state=?,
			refund_fils=?, wait_since=? WHERE id=? AND game_id=?`,
			p.Device, p.Name, p.Status, p.Skill, p.OrgSkill, p.PaidFils, b2i(p.Claimed), p.RefundState, p.RefundFils, unix(p.WaitSince), p.ID, g.ID)
		if err != nil {
			return err
		}
	}
	// Teams reference player IDs; new players get IDs above, so teams are only made from saved players.
	for _, e := range g.newEv {
		if _, err := tx.Exec(`INSERT INTO events (game_id, at, msg) VALUES (?,?,?)`, g.ID, unix(e.At), e.Msg); err != nil {
			return err
		}
	}
	return nil
}

func gameVersion(db *sql.DB, id string) (int, error) {
	var v int
	err := db.QueryRow(`SELECT version FROM games WHERE id = ?`, id).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, errNotFound
	}
	return v, err
}

// GameSummary is a row in a list of games.
type GameSummary struct {
	ID, Title, Venue, VenueSlug string
	Kickoff                     time.Time
	Needed, In, Paid            int
	CostFils                    int64
	Cancelled, Prepaid, Admin   bool
	Refills                     int
}

func listGames(db *sql.DB, where string, args ...any) ([]GameSummary, error) {
	rows, err := db.Query(`SELECT g.id, g.title, g.venue, g.venue_slug, g.kickoff, g.needed, g.cost_fils, g.cancelled,
		g.prepaid_at IS NOT NULL, g.refills,
		(SELECT COUNT(*) FROM players p WHERE p.game_id = g.id AND p.status = 'in'),
		(SELECT COUNT(*) FROM players p WHERE p.game_id = g.id AND p.status = 'in' AND p.paid_fils > 0)
		FROM games g WHERE `+where+` ORDER BY g.kickoff DESC LIMIT 100`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []GameSummary
	for rows.Next() {
		var s GameSummary
		var k int64
		var c, pre int
		if err := rows.Scan(&s.ID, &s.Title, &s.Venue, &s.VenueSlug, &k, &s.Needed, &s.CostFils, &c, &pre, &s.Refills, &s.In, &s.Paid); err != nil {
			return nil, err
		}
		s.Kickoff, s.Cancelled, s.Prepaid = fromUnix(k), c == 1, pre == 1
		out = append(out, s)
	}
	return out, rows.Err()
}

type Venue struct {
	Slug, Name string
	RateBP     int
	Trial      bool
	Games      int
}

func loadVenue(db *sql.DB, slug string) (Venue, error) {
	v := Venue{Slug: slug, RateBP: 400, Trial: true}
	err := db.QueryRow(`SELECT venue FROM games WHERE venue_slug = ? ORDER BY created_at DESC LIMIT 1`, slug).Scan(&v.Name)
	if errors.Is(err, sql.ErrNoRows) {
		return v, errNotFound
	}
	if err != nil {
		return v, err
	}
	var trial int
	err = db.QueryRow(`SELECT rate_bp, trial FROM venues WHERE slug = ?`, slug).Scan(&v.RateBP, &trial)
	if err == nil {
		v.Trial = trial == 1
	} else if !errors.Is(err, sql.ErrNoRows) {
		return v, err
	}
	return v, nil
}

func listVenues(db *sql.DB) ([]Venue, error) {
	rows, err := db.Query(`SELECT venue_slug, MAX(venue), COUNT(*) FROM games GROUP BY venue_slug ORDER BY COUNT(*) DESC, venue_slug LIMIT 100`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Venue
	for rows.Next() {
		var v Venue
		if err := rows.Scan(&v.Slug, &v.Name, &v.Games); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

func saveVenueTerms(db *sql.DB, slug string, rateBP int, trial bool) error {
	_, err := db.Exec(`INSERT INTO venues (slug, rate_bp, trial) VALUES (?,?,?)
		ON CONFLICT(slug) DO UPDATE SET rate_bp = excluded.rate_bp, trial = excluded.trial`, slug, rateBP, b2i(trial))
	return err
}
