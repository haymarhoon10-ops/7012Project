package main

import (
	"bytes"
	"html/template"
	"log"
	"net/http"
	"strings"
	"time"
)

var funcs = template.FuncMap{
	"bhd":         bhd,
	"formatLabel": formatLabel,
	"when":        fmtWhen,
	"day":         fmtDay,
	"clock":       fmtClock,
	"wk":          func(t time.Time) string { return t.In(bahrain).Format("Mon") },
	"dnum":        func(t time.Time) string { return t.In(bahrain).Format("2") },
	"mon":         func(t time.Time) string { return t.In(bahrain).Format("Jan") },
	"rel":         relTime,
	"local":       func(t time.Time) string { return t.In(bahrain).Format(dtLocal) },
	"stars":       func(n int) string { return strings.Repeat("●", n) + strings.Repeat("○", 5-n) },
	"skillName": func(n int) string {
		return [...]string{"", "Just for fun", "Casual", "Decent", "Good", "Very strong"}[clampSkill(n)]
	},
	"initial": func(s string) string {
		for _, r := range s {
			return strings.ToUpper(string(r))
		}
		return "?"
	},
	"pct":  func(a, b int) int { return min(100, a*100/max(1, b)) },
	"add":  func(a, b int) int { return a + b },
	"eq2":  func(a, b, c string) bool { return a == b || a == c },
	"year": func() int { return time.Now().In(bahrain).Year() },
}

func parseTemplates() (map[string]*template.Template, error) {
	pages := map[string]*template.Template{}
	for _, name := range []string{"home", "game", "venues", "venue", "about", "message"} {
		t, err := template.New("layout.html").Funcs(funcs).ParseFS(templateFS, "templates/layout.html", "templates/"+name+".html")
		if err != nil {
			return nil, err
		}
		pages[name] = t
	}
	return pages, nil
}

func (a *App) render(w http.ResponseWriter, name string, data any) {
	var buf bytes.Buffer
	if err := a.pages[name].Execute(&buf, data); err != nil {
		log.Printf("render %s: %v", name, err)
		http.Error(w, "Something went wrong.", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	buf.WriteTo(w)
}
