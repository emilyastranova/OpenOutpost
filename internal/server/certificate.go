package server

import (
	"errors"
	"net/http"
	"slices"
	"strings"

	"openoutpost/internal/certs"
)

func (s *Server) certificate(w http.ResponseWriter, r *http.Request) {
	s.showCertificate(w, r, 200, map[string]any{"Done": r.URL.Query().Get("done")})
}

func (s *Server) showCertificate(w http.ResponseWriter, r *http.Request, status int, d map[string]any) {
	if s.auth != nil {
		d["On"], d["Base"], d["Extra"], d["Own"], d["Fingerprint"], d["Port"] = true, s.auth.Base(), s.addedNames(), s.config().Address, certs.Fingerprint(s.auth.Own()), s.securePort()
		d["Town"] = s.townName()
		_, d["Holds"] = s.auth.Town()
		if d["Text"] == nil {
			d["Text"] = strings.Join(s.addedNames(), "\n")
		}
	}
	s.render(w, r, status, "certificate", "Certificate", "operator", d)
}

func (s *Server) certificateSave(w http.ResponseWriter, r *http.Request) {
	if s.auth == nil {
		s.notFound(w, r)
		return
	}
	d, done := map[string]any{}, ""
	var err error
	switch r.FormValue("do") {
	case "names":
		text := r.FormValue("names")
		d["Text"] = text
		done = "names"
		if err = s.auth.SetExtra(append([]string{s.config().Address}, strings.FieldsFunc(text, func(c rune) bool { return strings.ContainsRune(" ,;\r\n\t", c) })...)); err == nil && s.opt.Named != nil {
			s.opt.Named(s.auth.Extra())
			s.tellNames()
		}
	case "renew":
		done = "renew"
		if r.FormValue("sure") == "" {
			err = errors.New("tick the box to confirm")
		} else {
			err = s.auth.Renew(s.config().Name)
		}
	default:
		err = errors.New("choose what to do")
	}
	if err != nil {
		d["Error"] = sentence(err) + "."
		s.showCertificate(w, r, 400, d)
		return
	}
	http.Redirect(w, r, "/operator/certificate?done="+done, http.StatusSeeOther)
}

// addedNames lists the names in the certificate that the operator added.
func (s *Server) addedNames() []string {
	return slices.DeleteFunc(s.auth.Extra(), func(n string) bool { return n == s.config().Address })
}
