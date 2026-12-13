package main

import (
	"cmp"
	_ "embed"
	"html/template"
	"image"
	"image/draw"
	"net/http"
	"net/url"
	"strconv"
)

//go:embed crop.html
var cropHTML string

var page = template.Must(template.New("crop").Parse(cropHTML))

// The page is served under /plugins/simple-rotate-and-crop/, so its links are
// relative.
func (p plugin) cropPage(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = page.Execute(w, map[string]string{"ID": r.PathValue("image_id"), "Back": back(r, r.FormValue("back"))})
}

// The page gets the same pixels as the crop, so the box is always right.
func (p plugin) picture(w http.ResponseWriter, r *http.Request) {
	pic, err := p.Picture(r.Context(), r.PathValue("gallery"), id(r))
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	_ = pic.Encode(w, pic)
}

// Going back to monbooru at the end closes the page.
func (p plugin) crop(w http.ResponseWriter, r *http.Request) {
	gallery := r.PathValue("gallery")
	pic, err := p.Picture(r.Context(), gallery, id(r))
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	px := func(name string) int { n, _ := strconv.Atoi(r.FormValue(name)); return n }
	box := image.Rect(px("x"), px("y"), px("x")+px("w"), px("y")+px("h")).Intersect(pic.Bounds())
	if box.Empty() {
		http.Error(w, "the box covers none of the image", http.StatusBadRequest)
		return
	}
	out := blank(pic, box.Dx(), box.Dy())
	draw.Draw(out, out.Bounds(), pic, box.Min, draw.Src)

	save := p.replace
	if r.FormValue("mode") == "version" {
		save = p.addVersion
	}
	if err := save(r.Context(), gallery, id(r), pic, out); err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	http.Redirect(w, r, back(r, r.FormValue("back")), http.StatusSeeOther)
}

func id(r *http.Request) int64 {
	n, _ := strconv.ParseInt(r.PathValue("image_id"), 10, 64)
	return n
}

// back_url comes back through the browser, so it is only followed to monbooru.
func back(r *http.Request, raw string) string {
	host := r.Header.Get("X-Forwarded-Host")
	if u, err := url.Parse(raw); err == nil && u.Host == host {
		return raw
	}
	return cmp.Or(r.Header.Get("X-Forwarded-Proto"), "http") + "://" + host + "/"
}
