package main

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"io"
	"mime/multipart"

	monplug "github.com/monbooru/registry/sdk/go"
	_ "golang.org/x/image/webp" // monbooru converts AVIF and JPEG XL to WebP
)

// monbooru updates the hash, size and thumbnail, and keeps the tags, sources and
// relations.
func (p plugin) replace(ctx context.Context, gallery string, id int64, pic *monplug.Picture, edited image.Image) error {
	answer, err := p.upload(ctx, fmt.Sprintf("/images/%d/file", id)+monplug.In(gallery), pic, edited)
	if err != nil {
		return err
	}
	return answer.Close()
}

func (p plugin) addVersion(ctx context.Context, gallery string, id int64, pic *monplug.Picture, edited image.Image) error {
	answer, err := p.upload(ctx, "/images"+monplug.In(gallery), pic, edited)
	if err != nil {
		return err
	}
	defer func() { _ = answer.Close() }()
	// With a warning, monbooru puts the image under "image".
	var added struct {
		ID    int64
		Image struct{ ID int64 }
	}
	if err := json.NewDecoder(answer).Decode(&added); err != nil {
		return err
	}
	version := cmp.Or(added.ID, added.Image.ID)
	if version == id {
		return nil
	}
	return p.Call(ctx, "POST", "/relations"+monplug.In(gallery), map[string]any{"type": "version", "a": id, "b": version}, nil)
}

func (p plugin) upload(ctx context.Context, route string, pic *monplug.Picture, edited image.Image) (io.ReadCloser, error) {
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	name := "edited.png"
	if pic.Format == "jpeg" {
		name = "edited.jpg"
	}
	file, err := form.CreateFormFile("file", name)
	if err != nil {
		return nil, err
	}
	if err := errors.Join(pic.Encode(file, edited), form.Close()); err != nil {
		return nil, err
	}
	resp, err := p.Send(ctx, "POST", route, form.FormDataContentType(), &body)
	if err != nil {
		return nil, err
	}
	return resp.Body, nil
}
