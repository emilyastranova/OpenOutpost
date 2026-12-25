package picture

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"testing"
)

// sample is dark except for a red mark in its top left corner.
func sample(w, h int) *image.RGBA {
	m := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			c := color.RGBA{20, 20, 20, 255}
			if x < w/4 && y < h/4 {
				c = color.RGBA{230, 20, 20, 255}
			}
			m.SetRGBA(x, y, c)
		}
	}
	return m
}

func withExif(j []byte, turn byte) []byte {
	x := []byte("Exif\x00\x00II\x2a\x00\x08\x00\x00\x00\x01\x00\x12\x01\x03\x00\x01\x00\x00\x00")
	x = append(x, turn, 0, 0, 0, 0, 0, 0, 0)
	x = append(x, "GPS 51.5N SECRET"...)
	out := append([]byte{0xff, 0xd8, 0xff, 0xe1, 0, byte(len(x) + 2)}, x...)
	return append(append(out, j[2:]...), "TRAILING VIDEO"...)
}

func red(m image.Image, x, y int) bool {
	r, g, _, _ := m.At(x, y).RGBA()
	return r>>8 > 150 && g>>8 < 90
}

func TestPhotos(t *testing.T) {
	var buf bytes.Buffer
	jpeg.Encode(&buf, sample(2400, 1200), nil)
	// Turn 6 means the camera was held upright: the top left corner of the
	// stored picture belongs at the top right.
	in := withExif(buf.Bytes(), 6)
	r, err := Process(in, true)
	if err != nil {
		t.Fatal(err)
	}
	if r.Width != 800 || r.Height != 1600 {
		t.Errorf("size %dx%d", r.Width, r.Height)
	}
	m, err := jpeg.Decode(bytes.NewReader(r.Small))
	if err != nil {
		t.Fatal(err)
	}
	if !red(m, 780, 20) || red(m, 20, 20) {
		t.Error("not turned the right way up")
	}
	for name, b := range map[string][]byte{"small": r.Small, "full": r.Full} {
		if bytes.Contains(b, []byte("SECRET")) || bytes.Contains(b, []byte("TRAILING")) {
			t.Error(name, "copy still has hidden details")
		}
	}
	full, err := jpeg.Decode(bytes.NewReader(r.Full))
	if err != nil || full.Bounds().Dx() != 2400 {
		t.Error("full copy:", err)
	}
	if _, turn, _ := stripJPEG(r.Full); turn != 6 {
		t.Error("full copy lost its orientation", turn)
	}
	if r, _ := Process(in, false); r.Full != nil {
		t.Error("kept a full copy without being asked")
	}
}

func TestPNG(t *testing.T) {
	m := image.NewNRGBA(image.Rect(0, 0, 50, 40)) // fully transparent
	var buf bytes.Buffer
	png.Encode(&buf, m)
	b := buf.Bytes()
	text := []byte{0, 0, 0, 6, 't', 'E', 'X', 't', 'S', 'E', 'C', 'R', 'E', 'T', 0, 0, 0, 0}
	in := append(append(append([]byte{}, b[:33]...), text...), b[33:]...)
	r, err := Process(in, true)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(r.Full, []byte("SECRET")) || r.FullExt != "png" {
		t.Error("full copy", r.FullExt)
	}
	s, _ := jpeg.Decode(bytes.NewReader(r.Small))
	if v, _, _, _ := s.At(5, 5).RGBA(); v>>8 < 250 {
		t.Error("transparent areas should become white")
	}
}

func TestDamaged(t *testing.T) {
	var buf bytes.Buffer
	jpeg.Encode(&buf, sample(60, 40), nil)
	good := withExif(buf.Bytes(), 3)
	for i := range good {
		b := bytes.Clone(good)
		b[i] ^= 0xff
		Process(b, true)
		Process(good[:i], true)
	}
	if _, err := Process([]byte("<svg/>"), false); err != ErrType {
		t.Error(err)
	}
}

func TestFace(t *testing.T) {
	enc := func(m image.Image) []byte {
		var b bytes.Buffer
		jpeg.Encode(&b, m, &jpeg.Options{Quality: 95})
		return b.Bytes()
	}
	// The mark is in the corner of the middle square, not of the picture.
	wide := image.NewRGBA(image.Rect(0, 0, 1600, 800))
	for y := range 800 {
		for x := range 1600 {
			c := color.RGBA{20, 20, 20, 255}
			if x >= 400 && x < 600 && y < 200 {
				c = color.RGBA{230, 20, 20, 255}
			}
			wide.Set(x, y, c)
		}
	}
	for turn, at := range map[byte][2]int{1: {60, 60}, 3: {450, 450}, 6: {450, 60}, 8: {60, 450}} {
		b, err := Face(withExif(enc(wide), turn))
		if err != nil {
			t.Fatal(err)
		}
		m, err := jpeg.Decode(bytes.NewReader(b))
		if err != nil || m.Bounds().Dx() != 512 || m.Bounds().Dy() != 512 || !red(m, at[0], at[1]) || red(m, 256, 256) {
			t.Error("turned", turn, err, m.Bounds())
		}
		if bytes.Contains(b, []byte("Exif")) {
			t.Error("hidden details were kept")
		}
	}
	if b, _ := Face(enc(sample(90, 200))); b != nil {
		if m, _ := jpeg.Decode(bytes.NewReader(b)); m.Bounds().Dx() != 90 || m.Bounds().Dy() != 90 {
			t.Error("a small picture became", m.Bounds())
		}
	}
	noise := image.NewRGBA(image.Rect(0, 0, 900, 900))
	n := uint32(1)
	for i := range noise.Pix {
		n = n*1664525 + 1013904223
		noise.Pix[i] = byte(n >> 24)
	}
	if b, err := Face(enc(noise)); err != nil || len(b) > 2*faceBytes {
		t.Error("noise takes", len(b), err)
	} else {
		t.Log("noise takes", len(b))
	}
	if _, err := Face([]byte("<svg/>")); err != ErrType {
		t.Error(err)
	}
}
