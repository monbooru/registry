package monplug

import (
	"context"
	"errors"
	"fmt"
	"time"
)

// ErrCancelled comes from Progress once the user cancelled the task.
var ErrCancelled = errors.New("cancelled")

// Task is shown in the status bar of monbooru.
type Task struct {
	ID   int64
	p    *Plugin
	said time.Time
}

// Task starts a task, 4 at most at the same time. label has 40 characters at most, and total can
// be 0 if you don't know it.
func (p *Plugin) Task(ctx context.Context, label string, total int) (*Task, error) {
	var out struct {
		ID int64 `json:"id"`
	}
	if err := p.Call(ctx, "POST", "/tasks", map[string]any{"label": label, "total": total}, &out); err != nil {
		return nil, err
	}
	return &Task{ID: out.ID, p: p}, nil
}

// Progress calls monbooru once a second at most, so you can use it at each step of a loop.
// message is cut at 120 characters.
func (t *Task) Progress(ctx context.Context, done int, message string) error {
	if time.Since(t.said) < time.Second {
		return ctx.Err()
	}
	t.said = time.Now()
	var out struct {
		Cancel bool `json:"cancel"`
	}
	err := t.p.Call(ctx, "PATCH", t.route(), map[string]any{"done": done, "message": cut(message, 120)}, &out)
	if err == nil && out.Cancel {
		return ErrCancelled
	}
	return err
}

func (t *Task) End() {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_ = t.p.Call(ctx, "DELETE", t.route(), nil, nil)
}

func (t *Task) route() string { return fmt.Sprintf("/tasks/%d", t.ID) }

func cut(text string, n int) string {
	if r := []rune(text); len(r) > n {
		return string(r[:n])
	}
	return text
}

// Notice shows a line to everyone with monbooru open, 5 per minute at most. text is cut at 200
// characters.
func (p *Plugin) Notice(ctx context.Context, level, text string) error {
	return p.Call(ctx, "POST", "/notices", map[string]string{"level": level, "text": cut(text, 200)}, nil)
}
