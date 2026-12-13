package monplug

import (
	"bytes"
	"compress/zlib"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"hash/crc32"
	"image"
	_ "image/gif" // monbooru has GIF files too
	"image/jpeg"
	"image/png"
	"io"
	"slices"
)

// ErrPicture is a file that isn't a picture, or not one that Picture can read.
var ErrPicture = errors.New("not a picture that can be read")

// Picture is the image of a gallery, turned the way monbooru and browsers show it: photos are
// often stored sideways. Import golang.org/x/image/webp to also read WebP, AVIF and JPEG XL.
type Picture struct {
	image.Image
	// Format is jpeg, png, gif or webp.
	Format  string
	profile []byte
}

// Picture reads the picture of an image.
func (p *Plugin) Picture(ctx context.Context, gallery string, id int64) (*Picture, error) {
	still, err := p.Still(ctx, gallery, id)
	if err != nil {
		return nil, err
	}
	defer func() { _ = still.Close() }()
	data, err := io.ReadAll(still)
	if err != nil {
		return nil, err
	}
	return readPicture(data)
}

func readPicture(data []byte) (*Picture, error) {
	img, format, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrPicture, err)
	}
	exif, profile := metadata(data, format)
	return &Picture{turn(img, tiffOrientation(exif)), format, profile}, nil
}

// Encode writes an edited version of the picture, with its color profile. A JPEG stays a JPEG,
// anything else becomes a PNG.
func (p *Picture) Encode(w io.Writer, edited image.Image) error {
	var b bytes.Buffer
	head, profile := 2, profileJPEG
	err := error(nil)
	if p.Format == "jpeg" {
		err = jpeg.Encode(&b, edited, &jpeg.Options{Quality: 95})
	} else {
		head, profile = 8+25, profilePNG // after the signature and IHDR
		err = png.Encode(&b, edited)
	}
	if err != nil {
		return err
	}
	out := b.Bytes()
	if _, err := w.Write(out[:head]); err != nil {
		return err
	}
	// The pixels are RGB now, so the profile of a CMYK or a grey file would be wrong.
	if len(p.profile) > 20 && string(p.profile[16:20]) == "RGB " {
		if _, err := w.Write(profile(p.profile)); err != nil {
			return err
		}
	}
	_, err = w.Write(out[head:])
	return err
}

const iccJPEG = "ICC_PROFILE\x00"

func profileJPEG(icc []byte) []byte {
	var out []byte
	parts := slices.Collect(slices.Chunk(icc, 65000))
	for i, part := range parts {
		out = binary.BigEndian.AppendUint16(append(out, 0xFF, 0xE2), uint16(2+len(iccJPEG)+2+len(part)))
		out = append(append(append(out, iccJPEG...), byte(i+1), byte(len(parts))), part...)
	}
	return out
}

func profilePNG(icc []byte) []byte {
	var z bytes.Buffer
	zw := zlib.NewWriter(&z)
	_, _ = zw.Write(icc)
	_ = zw.Close()
	chunk := append([]byte("iCCPicc\x00\x00"), z.Bytes()...)
	out := append(binary.BigEndian.AppendUint32(nil, uint32(len(chunk)-4)), chunk...)
	return binary.BigEndian.AppendUint32(out, crc32.ChecksumIEEE(chunk))
}

// metadata finds the EXIF data and the color profile of a file, each nil without one.
func metadata(data []byte, format string) (exif, profile []byte) {
	const exifHeader = "Exif\x00\x00"
	switch format {
	case "jpeg":
		for at := 2; at+4 <= len(data) && data[at] == 0xFF && data[at+1] != 0xDA; {
			size := int(binary.BigEndian.Uint16(data[at+2:]))
			if size < 2 || at+2+size > len(data) {
				break
			}
			segment := data[at+4 : at+2+size]
			if its, ok := bytes.CutPrefix(segment, []byte(exifHeader)); ok && data[at+1] == 0xE1 && exif == nil {
				exif = its
			}
			if its, ok := bytes.CutPrefix(segment, []byte(iccJPEG)); ok && data[at+1] == 0xE2 && len(its) > 2 {
				profile = append(profile, its[2:]...)
			}
			at += 2 + size
		}
	case "png":
		for at := 8; at+12 <= len(data); {
			size := int(binary.BigEndian.Uint32(data[at:]))
			if size < 0 || size > len(data)-at-12 {
				break
			}
			body := data[at+8 : at+8+size]
			switch string(data[at+4 : at+8]) {
			case "eXIf":
				exif = body
			case "iCCP":
				if _, packed, ok := bytes.Cut(body, []byte{0}); ok && len(packed) > 1 {
					if zr, err := zlib.NewReader(bytes.NewReader(packed[1:])); err == nil {
						profile, _ = io.ReadAll(io.LimitReader(zr, 4<<20))
					}
				}
			}
			at += 12 + size
		}
	case "webp":
		for at := 12; at+8 <= len(data); {
			size := int(binary.LittleEndian.Uint32(data[at+4:]))
			if size < 0 || size > len(data)-at-8 {
				break
			}
			switch body := data[at+8 : at+8+size]; string(data[at : at+4]) {
			case "EXIF":
				exif = bytes.TrimPrefix(body, []byte(exifHeader))
			case "ICCP":
				profile = body
			}
			at += 8 + size + size%2
		}
	}
	return exif, profile
}

// tiffOrientation is 1 to 8, or 0 without one.
func tiffOrientation(tiff []byte) int {
	if len(tiff) < 8 {
		return 0
	}
	var order binary.ByteOrder = binary.BigEndian
	if tiff[0] == 'I' {
		order = binary.LittleEndian
	}
	at := int(order.Uint32(tiff[4:]))
	if at < 8 || at+2 > len(tiff) {
		return 0
	}
	entries := tiff[at+2:]
	for range order.Uint16(tiff[at:]) {
		if len(entries) < 12 {
			return 0
		}
		if tag, kind := order.Uint16(entries), order.Uint16(entries[2:]); tag == 0x0112 && kind == 3 {
			return int(order.Uint16(entries[8:]))
		}
		entries = entries[12:]
	}
	return 0
}

func turn(src image.Image, orientation int) image.Image {
	if orientation < 2 || orientation > 8 {
		return src
	}
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	size := image.Pt(w, h)
	if orientation >= 5 {
		size = image.Pt(h, w)
	}
	out := image.NewRGBA(image.Rectangle{Max: size})
	for y := range h {
		for x := range w {
			to := image.Pt(x, y)
			switch orientation {
			case 2:
				to = image.Pt(w-1-x, y)
			case 3:
				to = image.Pt(w-1-x, h-1-y)
			case 4:
				to = image.Pt(x, h-1-y)
			case 5:
				to = image.Pt(y, x)
			case 6:
				to = image.Pt(h-1-y, x)
			case 7:
				to = image.Pt(h-1-y, w-1-x)
			case 8:
				to = image.Pt(y, w-1-x)
			}
			out.Set(to.X, to.Y, src.At(b.Min.X+x, b.Min.Y+y))
		}
	}
	return out
}
