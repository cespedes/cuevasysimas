package publicsite_test

import (
	"bytes"
	"context"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/cespedes/cuevasysimas/internal/httpapi"
	"github.com/cespedes/cuevasysimas/internal/places"
)

var png = append([]byte("\x89PNG\r\n\x1a\n"), bytes.Repeat([]byte{7}, 100)...)

// upload sends a file to a place, as the form of its page does.
func (s *editing) upload(path, name string, content []byte, title, origin string) *httptest.ResponseRecorder {
	s.t.Helper()
	var body bytes.Buffer
	w := multipart.NewWriter(&body)
	if name != "" {
		part, _ := w.CreateFormFile("file", name)
		part.Write(content)
	}
	if title != "" {
		w.WriteField("title", title)
	}
	w.Close()
	req := httptest.NewRequest(http.MethodPost, "https://"+host+path, &body)
	req.RemoteAddr = "192.0.2.1:1234"
	req.Header.Set("Content-Type", w.FormDataContentType())
	if origin != "" {
		req.Header.Set("Origin", origin)
	}
	if s.session != "" {
		req.AddCookie(&http.Cookie{Name: "cuevasysimas_session", Value: s.session})
	}
	rec := httptest.NewRecorder()
	s.h.ServeHTTP(rec, req)
	httpapi.WaitBackground()
	return rec
}

// The photos of a place are for the people who are signed in and may see where it is; they attach images and
// PDFs, and take away their own.
func TestPhotosOfAPlace(t *testing.T) {
	e := newEnv(t)
	e.loadIDs()
	s := e.siteWithEditing()
	ana := s.as(s.signUp("Ana", "ana@example.com", "600000001", 11))
	bea := s.as(s.signUp("Bea", "bea@example.com", "600000002", 12))
	mod := s.as(s.signUp("Mod", "mod@example.com", "600000003", 13))
	s.makeModerator("mod@example.com")
	anon := s.as("")
	p := openPlace(t, e, "Cueva abierta")
	path := "/lugares/" + slugAndID(p)

	if body := ana.get(path).Body.String(); !strings.Contains(body, "Añadir una foto o un PDF") || !strings.Contains(body, "Todavía no hay fotos") || !strings.Contains(body, `enctype="multipart/form-data"`) {
		t.Errorf("the page offers to add one: %s", body)
	}
	if body := anon.get(path).Body.String(); strings.Contains(body, "Fotos y ficheros") || strings.Contains(body, "Añadir una foto") {
		t.Error("the page for anybody says nothing of files")
	}

	if rec := ana.upload(path+"/ficheros", "boca.png", png, "La boca <b>grande</b>", "https://evil.example"); rec.Code != http.StatusForbidden {
		t.Errorf("from another site: %d", rec.Code)
	}
	rec := ana.upload(path+"/ficheros", "boca.png", png, "La boca <b>grande</b>", siteURL)
	if rec.Code != http.StatusSeeOther || redirectedTo(rec) != path+"?aviso=fichero" {
		t.Fatalf("uploading: %d %q %s", rec.Code, redirectedTo(rec), rec.Body.String())
	}
	files, _ := e.service.PlaceFiles(context.Background(), p.ID)
	if len(files) != 1 {
		t.Fatalf("one file: %+v", files)
	}
	url := path + "/ficheros/" + strconv.FormatInt(files[0].ID, 10)

	body := ana.get(path + "?aviso=fichero").Body.String()
	for _, want := range []string{"Fichero añadido.", `<img src="` + url + `"`, "La boca &lt;b&gt;grande&lt;/b&gt;", `action="` + url + `/quitar"`} {
		if !strings.Contains(body, want) {
			t.Errorf("her page lacks %q: %s", want, body)
		}
	}
	if beaBody := bea.get(path).Body.String(); !strings.Contains(beaBody, `<img src="`+url+`"`) || strings.Contains(beaBody, "/quitar") {
		t.Errorf("Bea sees it and cannot remove it: %s", beaBody)
	}

	// The bytes: shown as an image, kept private, never as a page; for nobody who is not signed in.
	got := bea.get(url)
	if got.Code != http.StatusOK || got.Header().Get("Content-Type") != "image/png" || !bytes.Equal(got.Body.Bytes(), png) ||
		!strings.Contains(got.Header().Get("Content-Disposition"), "inline") || got.Header().Get("X-Content-Type-Options") != "nosniff" ||
		!strings.Contains(got.Header().Get("Cache-Control"), "private") {
		t.Errorf("serving: %d %v", got.Code, got.Header())
	}
	if rec := anon.get(url); rec.Code != http.StatusSeeOther || redirectedTo(rec) != "/entrar" {
		t.Errorf("signed out: %d", rec.Code)
	}
	if rec := bea.get(path + "/ficheros/99999"); rec.Code != http.StatusNotFound {
		t.Errorf("a file that is not there: %d", rec.Code)
	}
	if rec := bea.get(path + "/ficheros/abc"); rec.Code != http.StatusNotFound {
		t.Errorf("a bad address: %d", rec.Code)
	}

	// What may not be attached.
	for name, c := range map[string]struct {
		file    string
		content []byte
		want    int
	}{
		"text":  {"notas.txt", []byte("hola"), http.StatusUnsupportedMediaType},
		"html":  {"x.png", []byte("<script>alert(1)</script>"), http.StatusUnsupportedMediaType},
		"empty": {"vacio.png", nil, http.StatusUnprocessableEntity},
		"none":  {"", nil, http.StatusUnprocessableEntity},
		"big":   {"grande.png", append(append([]byte{}, png...), make([]byte, places.MaxFileSize)...), http.StatusRequestEntityTooLarge},
	} {
		if rec := bea.upload(path+"/ficheros", c.file, c.content, "", siteURL); rec.Code != c.want {
			t.Errorf("%s: %d, want %d", name, rec.Code, c.want)
		}
	}
	if rec := anon.upload(path+"/ficheros", "boca.png", png, "", siteURL); rec.Code != http.StatusSeeOther || redirectedTo(rec) != "/entrar" {
		t.Errorf("signed out: %d", rec.Code)
	}

	// Taking away: not Bea; the person who attached it, and a moderator.
	if rec := bea.post(url+"/quitar", nil); rec.Code != http.StatusForbidden {
		t.Errorf("somebody else's: %d", rec.Code)
	}
	if rec := bea.upload(path+"/ficheros", "pdf.pdf", append([]byte("%PDF-1.4\n"), 1, 2, 3), "Topo", siteURL); rec.Code != http.StatusSeeOther {
		t.Fatalf("a PDF: %d", rec.Code)
	}
	if body := mod.get(path).Body.String(); strings.Count(body, "/quitar") != 2 {
		t.Errorf("a moderator can remove both: %s", body)
	}
	if rec := ana.post(url+"/quitar", nil); rec.Code != http.StatusSeeOther || redirectedTo(rec) != path+"?aviso=quitado" {
		t.Errorf("her own: %d", rec.Code)
	}
	files, _ = e.service.PlaceFiles(context.Background(), p.ID)
	if len(files) != 1 || files[0].FileName != "pdf.pdf" {
		t.Fatalf("one left: %+v", files)
	}
	if rec := mod.post(path+"/ficheros/"+strconv.FormatInt(files[0].ID, 10)+"/quitar", nil); rec.Code != http.StatusSeeOther {
		t.Errorf("a moderator: %d", rec.Code)
	}
	if rec := ana.post(url+"/quitar", nil); rec.Code != http.StatusNotFound {
		t.Errorf("twice: %d", rec.Code)
	}

	hist := ana.get(path + "/historial").Body.String()
	for _, want := range []string{"Fichero añadido: boca.png", "Fichero quitado: boca.png"} {
		if !strings.Contains(hist, want) {
			t.Errorf("the history lacks %q", want)
		}
	}
	notes := strings.Join(s.notices.all(), "\n")
	for _, want := range []string{"Ana ha adjuntado «boca.png» al lugar «Cueva abierta»", "Ana ha quitado «boca.png»", "Mod ha quitado «pdf.pdf»"} {
		if !strings.Contains(notes, want) {
			t.Errorf("the notices lack %q: %s", want, notes)
		}
	}
}

// A photo says where a place is: whoever may not see the location may not see the photos either.
func TestPhotosFollowTheLocation(t *testing.T) {
	e := newEnv(t)
	e.loadIDs()
	s := e.siteWithEditing()
	ana := s.as(s.signUp("Ana", "ana@example.com", "600000001", 11))
	// Open to everybody and editable by the registered, but where it is is for the club.
	v := places.Visibility{Place: places.AudiencePublic, Location: places.AudiencePrivate, Content: places.AudiencePublic, Edit: places.AudienceRegistered}
	p := e.place("Cueva escondida", v)
	if _, err := e.service.SetVisibility(context.Background(), p.ID, e.by, v); err != nil {
		t.Fatal(err)
	}
	f, err := e.service.AttachPlaceFile(context.Background(), p.ID, e.by, nil, "entrada.png", png)
	if err != nil {
		t.Fatal(err)
	}
	path := "/lugares/" + slugAndID(p)

	body := ana.get(path).Body.String()
	if !strings.Contains(body, "Cueva escondida") || strings.Contains(body, "Fotos y ficheros") || strings.Contains(body, "entrada.png") {
		t.Errorf("she sees the place and no files: %s", body)
	}
	if rec := ana.get(path + "/ficheros/" + strconv.FormatInt(f.ID, 10)); rec.Code != http.StatusNotFound {
		t.Errorf("serving: %d", rec.Code)
	}
	if rec := ana.upload(path+"/ficheros", "otra.png", png, "", siteURL); rec.Code != http.StatusForbidden {
		t.Errorf("uploading: %d", rec.Code)
	}
	if rec := ana.post(path+"/ficheros/"+strconv.FormatInt(f.ID, 10)+"/quitar", nil); rec.Code != http.StatusNotFound {
		t.Errorf("removing: %d", rec.Code)
	}
}
