package server

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"openoutpost/internal/clean"
	"openoutpost/internal/picture"
	"openoutpost/internal/store"
)

const (
	maxImages  = 6
	maxUpload  = 40 << 20 // everything in one request
	defaultMax = 2000     // MB of pictures, unless the operator sets another limit
)

var imageID = regexp.MustCompile(`^[0-9a-f]{20}$`)

func (s *Server) imageDir() string { return filepath.Join(s.opt.DataDir, "community", "images") }

func (s *Server) imageFile(id, suffix string) string {
	return filepath.Join(s.imageDir(), id+suffix)
}

// saveImage stores an uploaded picture. It is not shown to anyone until a
// contribution uses it.
func (s *Server) saveImage(data []byte, full bool) (store.Image, error) {
	limit := int64(s.config().ImageLimit)
	if limit <= 0 {
		limit = defaultMax
	}
	if s.imageUse() > limit<<20 {
		return store.Image{}, errors.New("this outpost has no more room for pictures. Tell someone who looks after it, or post without one")
	}
	p, err := picture.Process(data, full)
	if err != nil {
		return store.Image{}, err
	}
	sum := sha256.New()
	sum.Write(p.Small)
	sum.Write(p.Full)
	im := store.Image{ID: hex.EncodeToString(sum.Sum(nil)[:10]), Width: p.Width, Height: p.Height, Bytes: int64(len(p.Small)), Full: p.FullExt, FullSize: int64(len(p.Full))}
	if err := os.MkdirAll(s.imageDir(), 0o755); err != nil {
		return im, err
	}
	if err := store.WriteFile(s.imageFile(im.ID, ".jpg"), p.Small, 0o644); err != nil {
		return im, err
	}
	if p.Full != nil {
		if err := store.WriteFile(s.imageFile(im.ID, "-full."+p.FullExt), p.Full, 0o644); err != nil {
			return im, err
		}
	}
	b, _ := json.Marshal(im)
	return im, store.WriteFile(s.imageFile(im.ID, ".json"), b, 0o644)
}

func (s *Server) imageInfo(id string) (store.Image, bool) {
	var im store.Image
	if !imageID.MatchString(id) {
		return im, false
	}
	b, err := os.ReadFile(s.imageFile(id, ".json"))
	return im, err == nil && json.Unmarshal(b, &im) == nil && im.ID == id
}

func (s *Server) imageUse() (n int64) {
	l, _ := os.ReadDir(s.imageDir())
	for _, e := range l {
		if i, err := e.Info(); err == nil {
			n += i.Size()
		}
	}
	return n
}

// sweepImages deletes pictures that no contribution uses. Recent ones are
// left alone, because someone may still be writing the post they belong to.
func (s *Server) sweepImages(age time.Duration) {
	used := map[string]bool{}
	for _, it := range s.db.All(func(i store.Item) bool { return len(i.Images) > 0 }) {
		for _, im := range it.Images {
			used[im.ID] = true
		}
	}
	l, _ := os.ReadDir(s.imageDir())
	for _, e := range l {
		if len(e.Name()) < 20 || used[e.Name()[:20]] {
			continue
		}
		if i, err := e.Info(); err == nil && time.Since(i.ModTime()) >= age {
			if err := os.Remove(filepath.Join(s.imageDir(), e.Name())); err != nil {
				log.Print("pictures: ", err)
			}
		}
	}
}

func (s *Server) imageVisible(id string, all bool) bool {
	return len(s.db.All(func(i store.Item) bool {
		if i.Hidden && !all {
			return false
		}
		for _, im := range i.Images {
			if im.ID == id {
				return true
			}
		}
		return false
	})) > 0
}

func (s *Server) image(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if len(name) < 24 || !imageID.MatchString(name[:20]) || !s.imageVisible(name[:20], s.duty(r).Sees()) {
		http.NotFound(w, r)
		return
	}
	switch name[20:] {
	case ".jpg", "-full.jpg":
		w.Header().Set("Content-Type", "image/jpeg")
	case "-full.png":
		w.Header().Set("Content-Type", "image/png")
	default:
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Cache-Control", "private, max-age=3600")
	http.ServeFile(w, r, filepath.Join(s.imageDir(), name))
}

// gallery is the HTML for a contribution's pictures.
func gallery(images []store.Image, full bool, away []string) string {
	var b strings.Builder
	for _, im := range images {
		if slices.Contains(away, im.ID) {
			b.WriteString("<p><em>A picture belongs here. It has not arrived yet, and comes with a parcel")
			if im.Caption != "" {
				b.WriteString(": " + clean.Escape(im.Caption))
			}
			b.WriteString("</em></p>")
			continue
		}
		fmt.Fprintf(&b, `<figure><img src="/images/%s.jpg" alt="%s" width="%d" height="%d" loading="lazy"/>`, im.ID, clean.Escape(im.Caption), im.Width, im.Height)
		full := full && im.Full != ""
		if im.Caption != "" || full {
			b.WriteString("<figcaption>" + clean.Escape(im.Caption))
			if full {
				fmt.Fprintf(&b, ` <a href="/images/%s-full.%s">Full size, %s</a>`, im.ID, im.Full, sizeText(im.FullSize))
			}
			b.WriteString("</figcaption>")
		}
		b.WriteString("</figure>")
	}
	return b.String()
}

// takesPictures reports whether a request may be as large as a few photos.
func takesPictures(r *http.Request) bool {
	p := r.URL.Path
	if p == "/api/v1/images" || p == "/account/picture" {
		return true
	}
	return strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/form-data") &&
		(p == "/board" || strings.HasPrefix(p, "/board/") || p == "/community" || p == "/maps/places" || p == "/operator/places" || p == "/operator/branding" || p == "/operator/plugins")
}

// readForm parses a form that may contain files, and answers the visitor
// itself if that fails.
func (s *Server) readForm(w http.ResponseWriter, r *http.Request) bool {
	err := r.ParseMultipartForm(8 << 20)
	if err == nil || errors.Is(err, http.ErrNotMultipart) {
		return true
	}
	var big *http.MaxBytesError
	if errors.As(err, &big) {
		w.Header().Set("Connection", "close")
		s.message(w, r, 413, "That is too much at once", fmt.Sprintf("Everything sent together can be up to %d MB. Go back to keep what you wrote, then add fewer or smaller pictures.", big.Limit>>20))
	} else {
		s.message(w, r, 400, "The form did not arrive whole", "The connection may have dropped. Go back to keep what you wrote, then try again.")
	}
	return false
}

// attached checks the pictures named in a contribution against what is stored.
func (s *Server) attached(in []store.Image) ([]store.Image, error) {
	if len(in) > maxImages {
		return nil, fmt.Errorf("you can add up to %d pictures", maxImages)
	}
	var out []store.Image
	seen := map[string]bool{}
	for _, i := range in {
		im, ok := s.imageInfo(i.ID)
		if !ok {
			return nil, errors.New("one of the pictures is no longer here. Add it again")
		}
		if seen[im.ID] {
			continue
		}
		seen[im.ID] = true
		im.Caption = strings.Join(strings.Fields(strings.ToValidUTF8(i.Caption, "")), " ")
		if len([]rune(im.Caption)) > 200 {
			return nil, errors.New("keep picture descriptions under 200 characters")
		}
		out = append(out, im)
	}
	return out, nil
}

// formImages collects the pictures of a submitted form: those kept from
// before, then new files.
func (s *Server) formImages(r *http.Request) ([]store.Image, error) {
	var out []store.Image
	caption := func(k string) string { return strings.Join(strings.Fields(r.FormValue(k)), " ") }
	for _, id := range r.Form["keep"] {
		if im, ok := s.imageInfo(id); ok && len(out) < maxImages {
			im.Caption = caption("caption-" + id)
			out = append(out, im)
		}
	}
	if r.MultipartForm == nil {
		return out, nil
	}
	for _, f := range r.MultipartForm.File["image"] {
		if f.Size == 0 {
			continue
		}
		if len(out) == maxImages {
			return out, fmt.Errorf("you can add up to %d pictures", maxImages)
		}
		data, err := readUpload(f)
		if err != nil {
			return out, err
		}
		im, err := s.saveImage(data, r.FormValue("quality") == "full")
		if err != nil {
			return out, err
		}
		im.Caption = caption("caption")
		out = append(out, im)
	}
	return out, nil
}

func readUpload(h *multipart.FileHeader) ([]byte, error) {
	f, err := h.Open()
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return io.ReadAll(f)
}

// apiImage accepts one picture as the request body.
func (s *Server) apiImage(w http.ResponseWriter, r *http.Request) {
	if !s.limit.allow("image "+visitor(clientIP(r)), 24, 12) {
		w.Header().Set("Retry-After", "30")
		apiError(w, r, 429, "too many pictures, try again shortly")
		return
	}
	if s.config().AccountsOnly && s.user(r) == nil && s.duty(r) == 0 {
		apiError(w, r, 403, errSignIn.Error())
		return
	}
	data, err := io.ReadAll(r.Body)
	if err != nil {
		apiError(w, r, 413, fmt.Sprintf("pictures can be up to %d MB", maxUpload>>20))
		return
	}
	im, err := s.saveImage(data, r.URL.Query().Get("quality") == "full")
	if err != nil {
		apiError(w, r, 400, err.Error())
		return
	}
	reply(w, r, 201, im)
}
