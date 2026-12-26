package main

import (
	"crypto/rand"
	"encoding/base32"
	"encoding/base64"
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode"
)

// Bahrain is UTC+3 all year with no daylight saving.
var bahrain = time.FixedZone("AST", 3*3600)

// bhd formats fils (1/1000 BHD) as "BHD 2.000".
func bhd(fils int64) string { return "BHD " + bhdNum(fils) }

func bhdNum(fils int64) string {
	neg := fils < 0
	if neg {
		fils = -fils
	}
	s := fmt.Sprintf("%d.%03d", fils/1000, fils%1000)
	if neg {
		s = "-" + s
	}
	return s
}

// parseBHD parses "20", "20.5" or "20.500" into fils.
func parseBHD(s string) (int64, bool) {
	s = strings.TrimSpace(strings.TrimPrefix(strings.ToUpper(strings.TrimSpace(s)), "BHD"))
	f, err := strconv.ParseFloat(s, 64)
	if err != nil || f <= 0 || f > 1000 {
		return 0, false
	}
	return int64(f*1000 + 0.5), true
}

func fmtWhen(t time.Time) string {
	t = t.In(bahrain)
	return t.Format("Mon 2 Jan") + ", " + fmtClock(t)
}

func fmtClock(t time.Time) string {
	t = t.In(bahrain)
	s := t.Format("3:04pm")
	return strings.Replace(s, ":00", "", 1)
}

func fmtDay(t time.Time) string { return t.In(bahrain).Format("Mon 2 Jan") }

// relTime says how far t is from now, e.g. "in 3 hours" or "2 days ago".
func relTime(t, now time.Time) string {
	d := t.Sub(now)
	past := d < 0
	if past {
		d = -d
	}
	var s string
	switch {
	case d < time.Minute:
		return "now"
	case d < time.Hour:
		s = plural(int(d.Minutes()), "minute")
	case d < 48*time.Hour:
		s = plural(int(d.Hours()), "hour")
	default:
		s = plural(int(d.Hours()/24), "day")
	}
	if past {
		return s + " ago"
	}
	return "in " + s
}

func plural(n int, w string) string {
	if n == 1 {
		return "1 " + w
	}
	return strconv.Itoa(n) + " " + w + "s"
}

const dtLocal = "2006-01-02T15:04"

func parseLocal(s string) (time.Time, bool) {
	t, err := time.ParseInLocation(dtLocal, strings.TrimSpace(s), bahrain)
	return t, err == nil
}

var b32 = base32.NewEncoding("abcdefghijkmnpqrstuvwxyz23456789").WithPadding(base32.NoPadding)

func newID() string {
	b := make([]byte, 5)
	rand.Read(b)
	return b32.EncodeToString(b) // 8 characters
}

func newToken() string {
	b := make([]byte, 18)
	rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

func slugify(s string) string {
	var b strings.Builder
	dash := false
	for _, r := range strings.ToLower(s) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
			dash = false
		} else if !dash && b.Len() > 0 {
			b.WriteByte('-')
			dash = true
		}
	}
	out := strings.TrimSuffix(b.String(), "-")
	if out == "" {
		out = "venue"
	}
	return out
}

func trimText(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	r := []rune(s)
	if len(r) > n {
		return string(r[:n])
	}
	return s
}
