package monplug

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime/multipart"
	"time"
)

// Infer runs a model on an image. Close the result. progress can be nil, and ending ctx cancels.
// A plugin has one run at a time and 8 waiting at most, the image open in the viewer goes first.
func (p *Plugin) Infer(ctx context.Context, model, gallery string, imageID int64, progress func(done, total int)) (io.ReadCloser, error) {
	job, err := p.StartInfer(ctx, model, gallery, imageID)
	if err != nil {
		return nil, err
	}
	return job.Result(ctx, progress)
}

// Job is a run monbooru took. Call Result, or it waits there.
type Job struct {
	p  *Plugin
	id string
}

// StartInfer is the first half of Infer: it answers once monbooru took the run or said why it can't,
// so a button can tell it at once.
func (p *Plugin) StartInfer(ctx context.Context, model, gallery string, imageID int64) (*Job, error) {
	var out struct {
		Job string `json:"job"`
	}
	in := map[string]any{"model": model, "image_id": imageID}
	if err := p.Call(ctx, "POST", "/infer"+In(gallery), in, &out); err != nil {
		return nil, err
	}
	return &Job{p, out.Job}, nil
}

// Result waits for the run and gives its picture, as Infer does.
func (j *Job) Result(ctx context.Context, progress func(done, total int)) (io.ReadCloser, error) {
	return j.p.result(ctx, j.id, progress)
}

// InferFile is Infer on a picture of your own, 64 MiB at most.
func (p *Plugin) InferFile(ctx context.Context, model string, picture io.Reader, progress func(done, total int)) (io.ReadCloser, error) {
	body, w := io.Pipe()
	form := multipart.NewWriter(w)
	go func() {
		err := form.WriteField("model", model)
		if err == nil {
			var part io.Writer
			if part, err = form.CreateFormFile("file", "picture"); err == nil {
				_, err = io.Copy(part, picture)
			}
		}
		w.CloseWithError(errors.Join(err, form.Close()))
	}()
	resp, err := p.Send(ctx, "POST", "/infer", form.FormDataContentType(), body)
	if err != nil {
		return nil, err
	}
	var out struct {
		Job string `json:"job"`
	}
	err = json.NewDecoder(resp.Body).Decode(&out)
	_ = resp.Body.Close()
	if err != nil {
		return nil, err
	}
	return p.result(ctx, out.Job, progress)
}

func (p *Plugin) result(ctx context.Context, job string, progress func(done, total int)) (io.ReadCloser, error) {
	route := "/infer/" + job
	free := func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = p.Call(ctx, "DELETE", route, nil, nil)
	}
	for {
		var at struct {
			Done, Total int
			Error       string
		}
		err := p.Call(ctx, "GET", route, nil, &at)
		if err == nil && at.Error != "" {
			err = errors.New(at.Error)
		}
		if err != nil {
			free()
			return nil, err
		}
		if progress != nil {
			progress(at.Done, at.Total)
		}
		if at.Total > 0 && at.Done >= at.Total {
			break
		}
		pause(ctx, time.Second)
	}
	resp, err := p.Send(ctx, "GET", route+"/result", "", nil)
	if err != nil {
		free()
		return nil, err
	}
	return &freed{resp.Body, free}, nil
}

type freed struct {
	io.ReadCloser
	free func()
}

func (f *freed) Close() error {
	err := f.ReadCloser.Close()
	f.free()
	return err
}
