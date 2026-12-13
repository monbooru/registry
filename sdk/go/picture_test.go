package monplug

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"net/http"
	"testing"
)

func tiff(order binary.AppendByteOrder, orientation uint16) []byte {
	out := []byte("II*\x00")
	if order == binary.AppendByteOrder(binary.BigEndian) {
		out = []byte("MM\x00*")
	}
	out = order.AppendUint32(out, 8)
	out = order.AppendUint16(out, 2)
	for tag, v := range map[uint16]uint16{0x0100: 9, 0x0112: orientation} {
		out = order.AppendUint16(out, tag)
		out = order.AppendUint16(out, 3)
		out = order.AppendUint32(out, 1)
		out = order.AppendUint16(out, v)
		out = order.AppendUint16(out, 0)
	}
	return order.AppendUint32(out, 0)
}

func withEXIF(t *testing.T, img image.Image, format string, exif []byte) []byte {
	t.Helper()
	var b bytes.Buffer
	if format == "jpeg" {
		if err := jpeg.Encode(&b, img, &jpeg.Options{Quality: 100}); err != nil {
			t.Fatal(err)
		}
		segment := append([]byte("Exif\x00\x00"), exif...)
		head := binary.BigEndian.AppendUint16([]byte{0xFF, 0xD8, 0xFF, 0xE1}, uint16(len(segment)+2))
		return append(append(head, segment...), b.Bytes()[2:]...)
	}
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	const header = 8 + 25 // the signature and IHDR
	chunk := append([]byte("eXIf"), exif...)
	out := binary.BigEndian.AppendUint32(bytes.Clone(b.Bytes()[:header]), uint32(len(exif)))
	out = binary.BigEndian.AppendUint32(append(out, chunk...), crc32.ChecksumIEEE(chunk))
	return append(out, b.Bytes()[header:]...)
}

func TestPictureIsTurnedAsItIsShown(t *testing.T) {
	// Red at the top left of what is stored, 48 x 32.
	stored := image.NewRGBA(image.Rect(0, 0, 48, 32))
	for y := range 32 {
		for x := range 48 {
			stored.Set(x, y, color.White)
			if x < 16 && y < 16 {
				stored.Set(x, y, color.RGBA{R: 255, A: 255})
			}
		}
	}
	red := func(img image.Image, x, y int) bool {
		r, g, _, _ := img.At(x, y).RGBA()
		return r > 0xC000 && g < 0x4000
	}
	wide, tall := image.Pt(48, 32), image.Pt(32, 48)
	for orientation, want := range map[uint16]struct {
		size image.Point
		x, y int
	}{
		1: {wide, 8, 8}, 2: {wide, 40, 8}, 3: {wide, 40, 24}, 4: {wide, 8, 24},
		5: {tall, 8, 8}, 6: {tall, 24, 8}, 7: {tall, 24, 40}, 8: {tall, 8, 40},
		9: {wide, 8, 8},
	} {
		for _, format := range []string{"jpeg", "png"} {
			for _, order := range []binary.AppendByteOrder{binary.LittleEndian, binary.BigEndian} {
				f := newFake(t)
				f.mux.HandleFunc("GET /api/v1/images/7/still", func(w http.ResponseWriter, _ *http.Request) {
					_, _ = w.Write(withEXIF(t, stored, format, tiff(order, orientation)))
				})
				p := f.managed()
				img, err := p.Picture(context.Background(), "main", 7)
				if err != nil || img.Format != format || img.Bounds().Size() != want.size || !red(img, want.x, want.y) {
					t.Fatalf("%s, orientation %d: %v, %v", format, orientation, img, err)
				}
			}
		}
	}
}

func TestOrientationOfABrokenFile(t *testing.T) {
	img := image.NewGray(image.Rect(0, 0, 8, 8))
	for _, format := range []string{"jpeg", "png"} {
		whole := withEXIF(t, img, format, tiff(binary.LittleEndian, 6))
		for n := range whole {
			metadata(whole[:n], format)
		}
	}
	webp := append([]byte("RIFF\x00\x00\x00\x00WEBPEXIF"), binary.LittleEndian.AppendUint32(nil, 38)...)
	webp = append(webp, tiff(binary.LittleEndian, 6)...)
	if exif, _ := metadata(webp, "webp"); tiffOrientation(exif) != 6 {
		t.Errorf("webp: %v", exif)
	}
	for n := range webp {
		metadata(webp[:n], "webp")
	}
	for at := range 38 {
		bad := tiff(binary.LittleEndian, 6)
		bad[at] = 0xFF
		tiffOrientation(bad)
	}
}

func TestEncodeKeepsTheColorProfile(t *testing.T) {
	img := image.NewNRGBA(image.Rect(0, 0, 8, 8))
	rgb := append(append(make([]byte, 16), "RGB XYZ "...), bytes.Repeat([]byte{1, 2, 3, 4, 5}, 30000)...)
	cmyk := append(append(make([]byte, 16), "CMYKLab "...), make([]byte, 100)...)
	for _, format := range []string{"jpeg", "png", "webp"} {
		for name, c := range map[string]struct{ profile, want []byte }{"rgb": {rgb, rgb}, "cmyk": {cmyk, nil}, "none": {nil, nil}} {
			var b bytes.Buffer
			if err := (&Picture{img, format, c.profile}).Encode(&b, img); err != nil {
				t.Fatal(err)
			}
			again, err := readPicture(b.Bytes())
			if err != nil || !bytes.Equal(again.profile, c.want) || again.Bounds() != img.Bounds() || again.Format != map[bool]string{true: "jpeg", false: "png"}[format == "jpeg"] {
				t.Errorf("%s, %s: %v, a profile of %d bytes in %+v", format, name, err, len(again.profile), again.Format)
			}
		}
	}
}

func TestWhatIsNoPicture(t *testing.T) {
	if _, err := readPicture([]byte("<svg/>")); !errors.Is(err, ErrPicture) {
		t.Errorf("%v", err)
	}
}
