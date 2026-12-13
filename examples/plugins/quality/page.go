package main

import (
	"context"
	_ "embed"
	"html/template"
	"log"
	"net/http"
	"strconv"
	"time"

	monplug "github.com/monbooru/registry/sdk/go"
)

//go:embed page.html
var pageHTML string

var pageTemplate = template.Must(template.New("page").Parse(pageHTML))

const perPage = 48

type card struct {
	ID    int64
	Score float64
}

func (q *quality) worstPage(w http.ResponseWriter, r *http.Request) {
	gallery := r.PathValue("gallery")
	number, _ := strconv.Atoi(r.FormValue("page"))
	number = max(number, 1)
	found, err := q.worst(r.Context(), gallery, monplug.Visible(r)+" "+q.scored(), number, perPage)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	low, err1 := q.Count(r.Context(), gallery, monplug.Visible(r)+" "+q.under())
	left, err2 := q.Count(r.Context(), gallery, q.wanted(q.noScore()))
	if err1 != nil || err2 != nil {
		log.Printf("count: %v %v", err1, err2)
	}
	view := map[string]any{
		"Gallery": gallery, "Scored": found.Total, "Low": low, "Left": left, "Scoring": q.runs.Load() > 0,
		"Page": number, "Pages": (found.Total + perPage - 1) / perPage, "Before": number - 1, "After": number + 1,
	}
	var cards []card
	for _, img := range found.Results {
		cards = append(cards, card{img.ID, q.scoreOf(img)})
	}
	view["Cards"] = cards
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := pageTemplate.Execute(w, view); err != nil {
		log.Print(err)
	}
}

// monbooru turns the path of the plugin into the one the browser sees.
func (q *quality) scoreRest(w http.ResponseWriter, r *http.Request) {
	if _, _, err := q.startSearch(r.Context(), r.PathValue("gallery"), q.wanted(q.noScore())); err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	http.Redirect(w, r, r.URL.EscapedPath(), http.StatusSeeOther)
}

func (q *quality) status() (level, text string) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	galleries, err := q.Galleries(ctx)
	scored := 0
	for _, gallery := range galleries {
		n, e := q.Count(ctx, gallery, q.scored())
		scored += n
		if e != nil {
			err = e
		}
	}
	if err != nil {
		return monplug.Warn, "cannot count"
	}
	return monplug.OK, strconv.Itoa(scored) + " scored"
}
