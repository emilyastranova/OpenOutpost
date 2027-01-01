// Package picture prepares uploaded photos: it makes a small copy for
// everyday viewing and removes hidden details such as where a photo was taken.
package picture

import (
	"bytes"
	"encoding/binary"
	"errors"
	"image"
	"image/color"
	"image/draw"
	_ "image/gif"
	"image/jpeg"
	_ "image/png"
	"sync"
)

const (
	maxSide  = 1600
	quality  = 78
	maxJPEG  = 60_000_000 // pixels
	maxOther = 24_000_000 // these need four times the memory per pixel
)

var ErrType = errors.New("that picture is not a JPEG, PNG or GIF. Save it as a JPEG and try again")

type Result struct {
	Small         []byte // always a JPEG
	Width, Height int
	Full          []byte // the original without hidden details, or nil
	FullExt       string // "jpg" or "png"
}

// One picture is unpacked at a time, so a burst of uploads cannot exhaust the
// memory of a small machine.
var one sync.Mutex

func Process(data []byte, keepFull bool) (Result, error) {
	cfg, kind, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return Result{}, ErrType
	}
	limit := maxOther
	if kind == "jpeg" {
		limit = maxJPEG
	}
	if cfg.Width < 1 || cfg.Height < 1 || cfg.Width > limit/cfg.Height {
		return Result{}, errors.New("that picture has too many pixels for this outpost to handle. Make it smaller and try again")
	}
	one.Lock()
	defer one.Unlock()

	turn := 1
	var stripped []byte
	switch kind {
	case "jpeg":
		if stripped, turn, err = stripJPEG(data); err != nil {
			return Result{}, errors.New("that picture is damaged")
		}
	case "png":
		if stripped, err = stripPNG(data); err != nil {
			return Result{}, errors.New("that picture is damaged")
		}
	}
	res := Result{}
	if keepFull && stripped != nil {
		res.Full, res.FullExt = stripped, "jpg"
		if kind == "png" {
			res.FullExt = "png"
		}
	}
	// A photo the browser already made small is kept as it is, because
	// compressing twice loses detail for nothing.
	if kind == "jpeg" && turn == 1 && max(cfg.Width, cfg.Height) <= maxSide && len(stripped) < cfg.Width*cfg.Height/3+20_000 {
		if _, err := jpeg.Decode(bytes.NewReader(stripped)); err != nil {
			return Result{}, errors.New("that picture is damaged")
		}
		res.Small, res.Width, res.Height = stripped, cfg.Width, cfg.Height
		return res, nil
	}
	if kind == "png" {
		data = stripped
	}
	src, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return Result{}, errors.New("that picture is damaged")
	}
	small := rotate(shrink(src, maxSide), turn)
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, small, &jpeg.Options{Quality: quality}); err != nil {
		return Result{}, err
	}
	res.Small, res.Width, res.Height = buf.Bytes(), small.Rect.Dx(), small.Rect.Dy()
	return res, nil
}

// Limits for a profile picture.
const (
	faceSide  = 512
	faceBytes = 80_000
)

// Face makes a profile picture: the middle of a picture as a square of at most
// 512 pixels. It is always compressed again, so the limits hold for anything.
func Face(data []byte) ([]byte, error) {
	one.Lock()
	defer one.Unlock()
	src, turn, err := decode(data)
	if err != nil {
		return nil, err
	}
	b := src.Bounds()
	n := min(b.Dx(), b.Dy())
	at := image.Pt(b.Min.X+(b.Dx()-n)/2, b.Min.Y+(b.Dy()-n)/2)
	if c, ok := src.(interface {
		SubImage(image.Rectangle) image.Image
	}); ok {
		src = c.SubImage(image.Rectangle{Min: at, Max: at.Add(image.Pt(n, n))})
	}
	small := rotate(shrink(src, faceSide), turn)
	var buf bytes.Buffer
	for q := 82; ; q -= 12 {
		buf.Reset()
		if err := jpeg.Encode(&buf, small, &jpeg.Options{Quality: q}); err != nil {
			return nil, err
		}
		if buf.Len() <= faceBytes || q <= 34 {
			return buf.Bytes(), nil
		}
	}
}

// Small makes a small copy for lists of many pictures.
func Small(data []byte, side int) ([]byte, error) {
	one.Lock()
	defer one.Unlock()
	src, turn, err := decode(data)
	if err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	err = jpeg.Encode(&buf, rotate(shrink(src, side), turn), &jpeg.Options{Quality: 74})
	return buf.Bytes(), err
}

func decode(data []byte) (src image.Image, turn int, err error) {
	cfg, kind, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, 0, ErrType
	}
	limit := maxOther
	if kind == "jpeg" {
		limit = maxJPEG
	}
	if cfg.Width < 1 || cfg.Height < 1 || cfg.Width > limit/cfg.Height {
		return nil, 0, errors.New("that picture has too many pixels for this outpost to handle. Make it smaller and try again")
	}
	turn = 1
	if kind == "jpeg" {
		if _, turn, err = stripJPEG(data); err != nil {
			return nil, 0, errors.New("that picture is damaged")
		}
	}
	src, _, err = image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, 0, errors.New("that picture is damaged")
	}
	return src, turn, nil
}

// shrink averages blocks of pixels down to at most side, on white.
func shrink(src image.Image, side int) *image.RGBA {
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	dw, dh := w, h
	if m := max(w, h); m > side {
		dw, dh = max(1, w*side/m), max(1, h*side/m)
	}
	out := image.NewRGBA(image.Rect(0, 0, dw, dh))
	white := image.NewUniform(color.White)
	rows := h/dh + 2
	band := image.NewRGBA(image.Rect(0, 0, w, rows))
	for y := range dh {
		y0, y1 := y*h/dh, max((y+1)*h/dh, y*h/dh+1)
		r := image.Rect(0, 0, w, y1-y0)
		draw.Draw(band, r, white, image.Point{}, draw.Src)
		draw.Draw(band, r, src, image.Pt(b.Min.X, b.Min.Y+y0), draw.Over)
		for x := range dw {
			x0, x1 := x*w/dw, max((x+1)*w/dw, x*w/dw+1)
			var sum [3]int
			for yy := range y1 - y0 {
				line := band.Pix[yy*band.Stride+x0*4 : yy*band.Stride+x1*4]
				for i := 0; i < len(line); i += 4 {
					sum[0] += int(line[i])
					sum[1] += int(line[i+1])
					sum[2] += int(line[i+2])
				}
			}
			n := (x1 - x0) * (y1 - y0)
			o := out.PixOffset(x, y)
			for i := range sum {
				out.Pix[o+i] = byte((sum[i] + n/2) / n)
			}
			out.Pix[o+3] = 255
		}
	}
	return out
}

// rotate applies a camera's orientation mark, numbered 1 to 8 as in EXIF.
func rotate(m *image.RGBA, turn int) *image.RGBA {
	if turn < 2 || turn > 8 {
		return m
	}
	w, h := m.Rect.Dx(), m.Rect.Dy()
	dw, dh := w, h
	if turn >= 5 {
		dw, dh = h, w
	}
	out := image.NewRGBA(image.Rect(0, 0, dw, dh))
	for y := range dh {
		for x := range dw {
			sx, sy := x, y
			switch turn {
			case 2:
				sx = w - 1 - x
			case 3:
				sx, sy = w-1-x, h-1-y
			case 4:
				sy = h - 1 - y
			case 5:
				sx, sy = y, x
			case 6:
				sx, sy = y, h-1-x
			case 7:
				sx, sy = w-1-y, h-1-x
			case 8:
				sx, sy = w-1-y, x
			}
			copy(out.Pix[out.PixOffset(x, y):][:4], m.Pix[m.PixOffset(sx, sy):][:4])
		}
	}
	return out
}

var errBad = errors.New("damaged")

// stripJPEG copies a JPEG without its metadata, which can include the place
// and time of the photo and the owner's name. Image data is untouched. It
// also drops anything after the end, where some phones attach a video.
func stripJPEG(b []byte) ([]byte, int, error) {
	turn := 1
	if len(b) < 4 || b[0] != 0xff || b[1] != 0xd8 {
		return nil, 0, errBad
	}
	body := []byte{}
	i := 2
	for {
		for i < len(b) && b[i] == 0xff && i+1 < len(b) && b[i+1] == 0xff {
			i++ // padding
		}
		if i+2 > len(b) || b[i] != 0xff {
			return nil, 0, errBad
		}
		m := b[i+1]
		if m == 0xd9 {
			body = append(body, 0xff, 0xd9)
			break
		}
		if m == 0x01 || m >= 0xd0 && m <= 0xd7 {
			body = append(body, b[i:i+2]...)
			i += 2
			continue
		}
		if i+4 > len(b) {
			return nil, 0, errBad
		}
		n := int(b[i+2])<<8 | int(b[i+3])
		if n < 2 || i+2+n > len(b) {
			return nil, 0, errBad
		}
		seg := b[i : i+2+n]
		keep := m != 0xfe && (m < 0xe0 || m > 0xef || m == 0xe0 || m == 0xee || m == 0xe2 && bytes.HasPrefix(seg[4:], []byte("ICC_PROFILE\x00")))
		if m == 0xe1 && bytes.HasPrefix(seg[4:], []byte("Exif\x00\x00")) {
			turn = orientation(seg[10:])
		}
		if keep {
			body = append(body, seg...)
		}
		i += 2 + n
		if m == 0xda { // image data runs until the next real marker
			start := i
			for i+1 < len(b) && !(b[i] == 0xff && b[i+1] != 0 && b[i+1] != 0xff && (b[i+1] < 0xd0 || b[i+1] > 0xd7)) {
				i++
			}
			if i+1 >= len(b) { // cut short, but often still viewable
				body = append(append(body, b[start:]...), 0xff, 0xd9)
				break
			}
			body = append(body, b[start:i]...)
		}
	}
	out := []byte{0xff, 0xd8}
	if turn != 1 { // keep only which way up it goes
		out = append(out, 0xff, 0xe1, 0, 34)
		out = append(out, "Exif\x00\x00MM\x00\x2a\x00\x00\x00\x08\x00\x01\x01\x12\x00\x03\x00\x00\x00\x01\x00"...)
		out = append(out, byte(turn), 0, 0, 0, 0, 0, 0)
	}
	return append(out, body...), turn, nil
}

func orientation(t []byte) int {
	if len(t) < 8 {
		return 1
	}
	var o binary.ByteOrder = binary.BigEndian
	if t[0] == 'I' {
		o = binary.LittleEndian
	}
	at := int(o.Uint32(t[4:]))
	if at < 8 || at+2 > len(t) {
		return 1
	}
	n := int(o.Uint16(t[at:]))
	for i := range n {
		e := at + 2 + i*12
		if e+12 > len(t) {
			break
		}
		if o.Uint16(t[e:]) == 0x112 {
			if v := int(o.Uint16(t[e+8:])); v >= 1 && v <= 8 {
				return v
			}
		}
	}
	return 1
}

// stripPNG keeps only the parts of a PNG that affect how it looks.
func stripPNG(b []byte) ([]byte, error) {
	if len(b) < 8 {
		return nil, errBad
	}
	out := append([]byte{}, b[:8]...)
	for i := 8; ; {
		if i+12 > len(b) {
			return nil, errBad
		}
		n := int(binary.BigEndian.Uint32(b[i:]))
		if n < 0 || n > len(b)-i-12 {
			return nil, errBad
		}
		switch t := string(b[i+4 : i+8]); t {
		case "IHDR", "PLTE", "IDAT", "tRNS", "gAMA", "cHRM", "sRGB", "iCCP", "sBIT", "bKGD", "pHYs":
			out = append(out, b[i:i+12+n]...)
		case "IEND":
			return append(out, b[i:i+12+n]...), nil
		}
		i += 12 + n
	}
}
