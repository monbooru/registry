package main

import (
	"context"
	"errors"
	"image/png"
	"io"
	"log"
	"os"
	"path/filepath"
	"sync"
	"time"

	monplug "github.com/monbooru/registry/sdk/go"
)

// Same name as in plugin.toml. Another model has to take RGB pixels from 0 to 1
// and give them back 2 or 4 times larger.
const model = "realesrgan-x4"

// Copies are named by the sha256 of the image. An id can be used again after a
// delete, and a replaced file needs a new copy.
type upscale struct {
	*monplug.Plugin

	mu   sync.Mutex
	runs map[string]*run
}

type run struct {
	done, total int
	err         error
	// Started by the button: it goes on when the viewer leaves.
	asked bool
	end   context.CancelFunc
	// Closed once monbooru took the run or refused it.
	taken   chan struct{}
	refused error
}

// Returns false when the image is too large to need a copy. A run monbooru
// refuses is said at once.
func (u *upscale) start(ctx context.Context, gallery string, id int64, asked bool) (bool, error) {
	img, err := u.Image(ctx, gallery, id)
	if err != nil {
		return false, err
	}
	if max(img.Width, img.Height) >= u.Settings().Int("below") {
		return false, nil
	}
	u.mu.Lock()
	if r := u.runs[img.SHA256]; r != nil && r.err == nil {
		r.asked = r.asked || asked
		u.mu.Unlock()
		<-r.taken
		u.mu.Lock()
		defer u.mu.Unlock()
		return r.refused == nil, r.refused
	}
	if _, ok := u.copy(img.SHA256); ok {
		u.mu.Unlock()
		return true, nil
	}
	r := &run{total: 1, asked: asked, taken: make(chan struct{})}
	u.runs[img.SHA256] = r
	runCtx, end := context.WithCancel(context.Background())
	r.end = end
	u.mu.Unlock()
	job, err := u.StartInfer(runCtx, model, gallery, img.ID)
	u.mu.Lock()
	r.refused = err
	if err != nil && u.runs[img.SHA256] == r {
		delete(u.runs, img.SHA256)
	}
	u.mu.Unlock()
	close(r.taken)
	if err != nil {
		end()
		return false, err
	}
	u.Go(func(stopped context.Context) {
		defer context.AfterFunc(stopped, end)()
		u.make(runCtx, r, gallery, img, job)
	})
	return true, nil
}

func (u *upscale) make(ctx context.Context, r *run, gallery string, img monplug.Image, job *monplug.Job) {
	defer r.end()
	picture, err := job.Result(ctx, func(done, total int) {
		u.mu.Lock()
		defer u.mu.Unlock()
		r.done, r.total = done, total
	})
	if err == nil {
		err = u.keep(img.SHA256, picture)
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	if err == nil || ctx.Err() != nil {
		delete(u.runs, img.SHA256)
		return
	}
	log.Printf("%s #%d: %v", gallery, img.ID, err)
	r.err = err
}

// An error is only shown once, the next call tries again.
func (u *upscale) progress(sha string) (at float64, running bool, err error) {
	u.mu.Lock()
	defer u.mu.Unlock()
	r := u.runs[sha]
	switch {
	case r == nil:
		return 0, false, nil
	case r.err != nil:
		delete(u.runs, sha)
		return 0, false, r.err
	}
	return float64(r.done) / float64(r.total), true, nil
}

// A run started by the button only stops with the stop button.
func (u *upscale) cancel(sha string, asked bool) {
	u.mu.Lock()
	defer u.mu.Unlock()
	if r := u.runs[sha]; r != nil && (asked || !r.asked) {
		r.end()
	}
}

// The sha comes from the URL, so Base keeps it in the folder.
func (u *upscale) file(sha string) string {
	return filepath.Join(u.DataDir, filepath.Base(sha)+".png")
}

// Renamed at the end, so a copy is never shown half written.
func (u *upscale) keep(sha string, picture io.ReadCloser) error {
	defer func() { _ = picture.Close() }()
	part := u.file(sha) + ".part"
	f, err := os.Create(part)
	if err != nil {
		return err
	}
	_, err = io.Copy(f, picture)
	if err = errors.Join(err, f.Close()); err != nil {
		_ = os.Remove(part)
		return err
	}
	return os.Rename(part, u.file(sha))
}

// The date of the file is the last time it was looked at.
func (u *upscale) open(sha string) io.ReadCloser {
	f, err := os.Open(u.file(sha))
	if err != nil {
		return nil
	}
	now := time.Now()
	_ = os.Chtimes(u.file(sha), now, now)
	return f
}

type picture struct {
	width, height int
	size          int64
	seen          time.Time
}

func (u *upscale) copy(sha string) (picture, bool) {
	f, err := os.Open(u.file(sha))
	if err != nil {
		return picture{}, false
	}
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil {
		return picture{}, false
	}
	size, err := png.DecodeConfig(f)
	return picture{size.Width, size.Height, info.Size(), info.ModTime()}, err == nil
}

func (u *upscale) remove(sha string) error {
	if err := os.Remove(u.file(sha)); !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

func (u *upscale) forgetOld(ctx context.Context) {
	for ctx.Err() == nil {
		u.dropOlder(time.Now().AddDate(0, 0, -u.Settings().Int("keep")))
		select {
		case <-ctx.Done():
		case <-time.After(time.Hour):
		}
	}
}

func (u *upscale) dropOlder(than time.Time) {
	files, _ := filepath.Glob(u.file("*"))
	for _, file := range files {
		if info, err := os.Stat(file); err == nil && info.ModTime().Before(than) {
			_ = os.Remove(file)
		}
	}
}
