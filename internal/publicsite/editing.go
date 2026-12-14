package publicsite

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/cespedes/cuevasysimas/internal/access"
	"github.com/cespedes/cuevasysimas/internal/areas"
	"github.com/cespedes/cuevasysimas/internal/httpapi"
	"github.com/cespedes/cuevasysimas/internal/people"
	"github.com/cespedes/cuevasysimas/internal/places"
	"github.com/cespedes/cuevasysimas/internal/publicplaces"
)

// Editor is what the pages that edit places ask of the catalogue: places.Service.
type Editor interface {
	Catalogue
	CreatePlace(ctx context.Context, by int64, in places.Input) (places.Place, error)
	Edit(ctx context.Context, id, by int64, viewer access.Viewer, e places.Edit) (places.Place, error)
	Revert(ctx context.Context, id, by int64, viewer access.Viewer, number, base int, summary string) (places.Place, error)
	History(ctx context.Context, id int64, limit int) ([]places.HistoryEntry, error)
	LatestRevision(ctx context.Context, id int64) (int, error)
	CheckEditRate(ctx context.Context, account int64, creating bool) error
	Report(ctx context.Context, placeID, account int64, reason string) error
	DeletePlace(ctx context.Context, id int64) error
	PlaceFiles(ctx context.Context, placeID int64) ([]places.File, error)
	AttachPlaceFile(ctx context.Context, placeID, account int64, title *string, name string, content []byte) (places.File, error)
	DetachPlaceFile(ctx context.Context, placeID, fileID, account int64, privileged bool) (places.File, error)
	OpenPlaceFile(ctx context.Context, placeID, fileID int64) (places.File, *os.File, error)
	ListTypes(ctx context.Context) ([]places.Type, error)
	ListSubtypes(ctx context.Context) ([]places.Subtype, error)
	ListGeologies(ctx context.Context) ([]places.Geology, error)
}

// Zones is what the pages ask of the tree of zones: areas.Service.
type Zones interface {
	Search(ctx context.Context, text string, limit int) ([]areas.Area, error)
	Get(ctx context.Context, id int64) (areas.Area, error)
}

// WithEditing lets the people of the site create and edit places, see their history, restore an earlier
// revision and report them. It needs the accounts (WithAccounts). The notifier, if there is one, is told
// of every change, as it is of those the clients make.
func (h *Handler) WithEditing(editor Editor, zones Zones, notifier httpapi.MutationNotifier) *Handler {
	h.editor, h.zones, h.notifier = editor, zones, notifier
	h.edits = httpapi.NewIPRateLimiter(60, time.Hour)
	return h
}

func (h *Handler) registerEditingRoutes(mux *http.ServeMux, host string) {
	if h.people == nil || h.editor == nil {
		return
	}
	get := func(path string, fn http.HandlerFunc) { mux.Handle("GET "+host+path, h.route(fn, false)) }
	post := func(path string, fn http.HandlerFunc) {
		mux.Handle("POST "+host+path, h.route(h.edits.Limit(h.sameOrigin(fn)).ServeHTTP, false))
	}
	get("/lugares/nuevo", h.newForm)
	post("/lugares/nuevo", h.newSubmit)
	get("/lugares/{slug}/editar", h.editForm)
	app := func(path string, spec appPageSpec) {
		policy := appPolicy
		if spec.withMap {
			policy = appMapPolicy
		}
		mux.Handle("GET "+host+"/app/lugares/{slug}"+path, h.routeWith(h.appPage(spec), policy))
	}
	mux.Handle("GET "+host+"/app/lugares", h.routeWith(h.appPlaces, appMapPolicy))
	mux.Handle("GET "+host+"/app/lugares/nuevo", h.routeWith(h.appNewPlace, appPolicy))
	mux.Handle("GET "+host+"/app/brujula", h.routeWith(h.appCompass, appPolicy))
	mux.Handle("GET "+host+"/app/catalogos", h.routeWith(h.appSystems("Tipos, clases y geologías", "catalogue-page.js"), appPolicy))
	mux.Handle("GET "+host+"/app/zonas", h.routeWith(h.appSystems("Zonas", "zones-page.js"), appPolicy))
	mux.Handle("GET "+host+"/app/sistemas", h.routeWith(h.appSystems("Sistemas", "systems-page.js"), appPolicy))
	mux.Handle("GET "+host+"/app/sistemas/{id}", h.routeWith(h.appSystems("Sistema", "system-page.js"), appMapPolicy))
	app("", appPageSpec{script: "place-page.js", withMap: true})
	app("/editar", appPageSpec{title: "Editar", script: "place-edit-page.js", plain: "/editar", needsEdit: true})
	app("/historial", appPageSpec{title: "Historial de", script: "place-history-page.js", plain: "/historial"})
	app("/avisar", appPageSpec{title: "Avisar de un problema en", script: "place-report-page.js", plain: "/avisar"})
	app("/permisos", appPageSpec{title: "Permisos de", script: "place-permissions-page.js", needsManage: true})
	post("/lugares/{slug}/editar", h.editSubmit)
	get("/lugares/{slug}/historial", h.historyPage)
	post("/lugares/{slug}/restaurar", h.restoreSubmit)
	get("/lugares/{slug}/avisar", h.reportForm)
	post("/lugares/{slug}/avisar", h.reportSubmit)
	get("/lugares/{slug}/borrar", h.deletePlaceForm)
	post("/lugares/{slug}/borrar", h.deletePlaceSubmit)
	get("/lugares/{slug}/ficheros/{id}", h.fileServe)
	post("/lugares/{slug}/ficheros", h.fileUpload)
	post("/lugares/{slug}/ficheros/{id}/quitar", h.fileRemove)
}

// viewerOf is who is looking: the person who is signed in, or nobody.
func viewerOf(r *http.Request) access.Viewer {
	if p, ok := personOf(r); ok {
		return p.Viewer()
	}
	return access.Anonymous()
}

// placesJSON is the list of the places for the map (the map asks for it as the person who is looking, which the
// public API cannot say: it knows no cookie): what /api/v1/public/places says to anybody, and to a signed-in
// person what they may see (more, if the place is open to the registered).
func (h *Handler) placesJSON(w http.ResponseWriter, r *http.Request) {
	filter, err := publicplaces.FilterOf(r)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	items, err := h.catalogue.ListPlaces(r.Context())
	if err != nil {
		http.Error(w, "could not list the places", http.StatusInternalServerError)
		return
	}
	viewer := viewerOf(r)
	if _, ok := personOf(r); ok {
		w.Header().Set("Cache-Control", "private, no-store")
	} else {
		w.Header().Set("Cache-Control", "public, max-age=60, stale-while-revalidate=300")
	}
	httpapi.WriteJSON(w, http.StatusOK, filter.Apply(publicplaces.ViewList(items, viewer, h.now())))
}

// ---- finding the place of a page

// placeOf reads the place of the address and checks that the viewer may know it: a place that is closed to
// them is not there. It writes the answer if it is not.
func (h *Handler) placeOf(w http.ResponseWriter, r *http.Request) (places.Place, places.Place, bool) {
	id, ok := placeIDOf(r.PathValue("slug"))
	if !ok {
		h.notFound(w, r)
		return places.Place{}, places.Place{}, false
	}
	p, err := h.editor.GetPlace(r.Context(), id)
	if errors.Is(err, places.ErrNotFound) {
		h.notFound(w, r)
		return places.Place{}, places.Place{}, false
	}
	if err != nil {
		slog.Error("could not read a place", "error", err)
		h.message(w, r, http.StatusInternalServerError, "Lugar", "Ha habido un problema. Inténtalo de nuevo en unos minutos.")
		return places.Place{}, places.Place{}, false
	}
	seen, ok := p.ViewedBy(viewerOf(r), h.now())
	if !ok {
		h.notFound(w, r)
		return places.Place{}, places.Place{}, false
	}
	return p, seen, true
}

func (h *Handler) placeLink(p places.Place) string { return placePath(p.ID, p.Name) }

// canEditAny says whether the viewer may change the place at all.
func (h *Handler) canEdit(p places.Place, r *http.Request) bool {
	return p.CanEdit(viewerOf(r), h.now(), access.PartPlace)
}

// ---- the form

type typeOption struct {
	ID       int64
	Name     string
	Kind     places.Kind
	HasState bool
	Selected bool
}

type namedOption struct {
	ID       int64
	Name     string
	Selected bool
}

type stateOption struct {
	Value, Label string
	Selected     bool
}

type pointRow struct {
	N                                    int
	Kind, Name, Lat, Lon, Altitude, Note string
	Delete                               bool
	Kinds                                []namedKind
}

type namedKind struct {
	Value, Label string
	Selected     bool
}

type zoneOption struct {
	ID   int64
	Path string
}

// formView is what the form of a place shows.
type formView struct {
	New         bool
	Action      string
	Title       string
	Fields      map[string]string
	Can         map[string]bool
	Types       []typeOption
	Subtypes    []namedOption
	Geologies   []namedOption
	States      []stateOption
	Points      []pointRow
	ZoneName    string
	ZoneOptions []zoneOption
	Base        int
	Problems    []string
	Cancel      string
}

var pointKinds = []namedKind{
	{Value: "parking", Label: "Aparcamiento"}, {Value: "approach", Label: "Inicio de la aproximación"},
	{Value: "waypoint", Label: "Punto de paso"}, {Value: "access", Label: "Acceso"}, {Value: "other", Label: "Otro"},
}

// pointKindLabel is what a kind of point is called in the pages; a kind that is not known is said as it is.
func pointKindLabel(kind string) string {
	for _, k := range pointKinds {
		if k.Value == kind {
			return k.Label
		}
	}
	return kind
}

// extraPointRows are the blank rows the form offers to add points with.
const extraPointRows = 3

func pointKindsFor(selected string) []namedKind {
	out := make([]namedKind, len(pointKinds))
	for i, k := range pointKinds {
		out[i] = k
		out[i].Selected = k.Value == selected
	}
	return out
}

func decimal(f float64) string { return strconv.FormatFloat(f, 'f', -1, 64) }

func intText(n *int) string {
	if n == nil {
		return ""
	}
	return strconv.Itoa(*n)
}

func idText(n *int64) string {
	if n == nil {
		return ""
	}
	return strconv.FormatInt(*n, 10)
}

// fieldsOf are the values of the form for a place as it is.
func fieldsOf(p places.Place) map[string]string {
	return map[string]string{
		"name": p.Name, "alt_names": strings.Join(p.AltNames, "\n"), "type_id": strconv.FormatInt(p.TypeID, 10),
		"subtype_id": idText(p.SubtypeID), "state": string(p.State), "area_id": strconv.FormatInt(p.AreaID, 10),
		"lat": decimal(p.Lat), "lon": decimal(p.Lon), "altitude": intText(p.AltitudeM), "depth": intText(p.DepthM),
		"length": intText(p.HorizontalLengthM), "geology_id": idText(p.GeologyID),
		"access": text(p.Access), "description": text(p.Description), "technical_sheet": text(p.TechnicalSheet),
	}
}

func text(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func pointsOf(p places.Place) []pointRow {
	rows := make([]pointRow, 0, len(p.Points)+extraPointRows)
	for _, pt := range p.Points {
		rows = append(rows, pointRow{
			N: len(rows), Kind: string(pt.Kind), Name: text(pt.Name), Lat: decimal(pt.Lat), Lon: decimal(pt.Lon),
			Altitude: intText(pt.AltitudeM), Note: text(pt.Note),
		})
	}
	return rows
}

// partsOf are the parts of the form that the viewer may change, under the names the template uses.
func (h *Handler) partsOf(p places.Place, r *http.Request) map[string]bool {
	viewer, now := viewerOf(r), h.now()
	can := func(part access.Part) bool { return p.CanEdit(viewer, now, part) }
	return map[string]bool{
		"place": can(access.PartPlace), "measures": can(access.PartMeasures), "coordinates": can(access.PartCoordinates),
		"points": can(access.PartPoints), "access": can(access.PartAccess), "sheet": can(access.PartSheet),
	}
}

// view builds what the template of the form needs from the values in it (those of the place, or those that
// the person sent and that were not saved).
func (h *Handler) view(ctx context.Context, v *formView) error {
	types, err := h.editor.ListTypes(ctx)
	if err != nil {
		return err
	}
	subtypes, err := h.editor.ListSubtypes(ctx)
	if err != nil {
		return err
	}
	geologies, err := h.editor.ListGeologies(ctx)
	if err != nil {
		return err
	}
	for _, t := range types {
		v.Types = append(v.Types, typeOption{ID: t.ID, Name: t.Name, Kind: t.Kind, HasState: t.HasState, Selected: strconv.FormatInt(t.ID, 10) == v.Fields["type_id"]})
	}
	for i, s := range subtypes {
		// A new place starts as the first of the classes, which is what most places are (a cueva).
		selected := strconv.FormatInt(s.ID, 10) == v.Fields["subtype_id"] || (v.New && v.Fields["subtype_id"] == "" && i == 0)
		v.Subtypes = append(v.Subtypes, namedOption{ID: s.ID, Name: s.Name, Selected: selected})
	}
	for _, g := range geologies {
		v.Geologies = append(v.Geologies, namedOption{ID: g.ID, Name: g.Name, Selected: strconv.FormatInt(g.ID, 10) == v.Fields["geology_id"]})
	}
	for _, s := range []places.State{places.StateOpen, places.StatePermitRequired, places.StateTourist, places.StateClosed} {
		v.States = append(v.States, stateOption{Value: string(s), Label: stateLabel(s), Selected: string(s) == v.Fields["state"]})
	}
	if id, err := strconv.ParseInt(v.Fields["area_id"], 10, 64); err == nil && h.zones != nil {
		if a, err := h.zones.Get(ctx, id); err == nil {
			v.ZoneName = zonePath(a)
		}
	}
	for i := range v.Points {
		v.Points[i].Kinds = pointKindsFor(v.Points[i].Kind)
	}
	for range extraPointRows {
		v.Points = append(v.Points, pointRow{N: len(v.Points), Kinds: pointKindsFor("")})
	}
	return nil
}

// zonePath says a zone and the ones it is in, from the most specific to the country.
func zonePath(a areas.Area) string {
	parts := []string{a.Name}
	for i := len(a.Ancestors) - 1; i >= 0; i-- {
		parts = append(parts, a.Ancestors[i].Name)
	}
	return strings.Join(parts, ", ")
}

func (h *Handler) renderForm(w http.ResponseWriter, r *http.Request, status int, v formView) {
	if err := h.view(r.Context(), &v); err != nil {
		slog.Error("could not prepare the form of a place", "error", err)
		h.message(w, r, http.StatusInternalServerError, "Lugar", "Ha habido un problema. Inténtalo de nuevo en unos minutos.")
		return
	}
	data := h.accountPageData(r, v.Title)
	data.Edit = &v
	h.render(w, status, "place_form", data)
}

// ---- reading what the form sent

// numbers are read with a point or a comma as the decimal separator, as people write them.
func number(s string) (float64, error) {
	return strconv.ParseFloat(strings.ReplaceAll(strings.TrimSpace(s), ",", "."), 64)
}

type reader struct {
	r        *http.Request
	problems []string
}

func (f *reader) text(name string) string { return strings.TrimSpace(f.r.PostForm.Get(name)) }

func (f *reader) optText(name string) *string {
	if s := f.text(name); s != "" {
		return &s
	}
	return nil
}

func (f *reader) optInt(name, label string) *int {
	s := f.text(name)
	if s == "" {
		return nil
	}
	n, err := strconv.Atoi(s)
	if err != nil {
		f.problems = append(f.problems, label+" tiene que ser un número entero.")
		return nil
	}
	return &n
}

func (f *reader) optID(name string) *int64 {
	if n, err := strconv.ParseInt(f.text(name), 10, 64); err == nil && n > 0 {
		return &n
	}
	return nil
}

func (f *reader) coordinate(name, label string) *float64 {
	s := f.text(name)
	if s == "" {
		f.problems = append(f.problems, "Falta "+label+".")
		return nil
	}
	n, err := number(s)
	if err != nil {
		f.problems = append(f.problems, label[:1]+label[1:]+" no es un número.")
		return nil
	}
	return &n
}

func (f *reader) altNames() []string {
	var names []string
	for _, line := range strings.Split(strings.ReplaceAll(f.r.PostForm.Get("alt_names"), "\r", ""), "\n") {
		if line = strings.TrimSpace(line); line != "" {
			names = append(names, line)
		}
	}
	return names
}

// sent is what the form of a place said.
type sent struct {
	places.Edit
	// zoneSearch is the person asking for the zones that match the text, and not for the place to be saved.
	zoneSearch bool
	zoneQuery  string
	problems   []string
	fields     map[string]string
	points     []pointRow
}

var formFields = []string{
	"name", "alt_names", "type_id", "subtype_id", "state", "area_id", "lat", "lon", "altitude", "depth", "length",
	"geology_id", "access", "description", "technical_sheet", "summary", "zone_query",
}

// readForm reads the form of a place. What does not belong to the type the person chose (the subtype and the
// measures of a cave, the sheet of a cave or a canyon, the state of a type that has none) is left out, so that
// a form that cannot hide it does not refuse for it.
func (h *Handler) readForm(r *http.Request) (sent, error) {
	if err := r.ParseForm(); err != nil {
		return sent{}, err
	}
	types, err := h.editor.ListTypes(r.Context())
	if err != nil {
		return sent{}, err
	}
	f := &reader{r: r}
	s := sent{fields: map[string]string{}, zoneQuery: f.text("zone_query"), zoneSearch: r.PostForm.Get("action") == "zone"}
	for _, name := range formFields {
		s.fields[name] = r.PostForm.Get(name)
	}
	s.fields["base"] = r.PostForm.Get("base")
	typeID := f.optID("type_id")
	var kind places.Kind
	hasState := false
	for _, t := range types {
		if typeID != nil && t.ID == *typeID {
			kind, hasState = t.Kind, t.HasState
		}
	}
	in := places.Input{Name: f.text("name"), AltNames: f.altNames(), Access: f.optText("access"), Description: f.optText("description")}
	if typeID != nil {
		in.TypeID = *typeID
	}
	if hasState {
		in.State = f.text("state")
	}
	if kind == places.KindCave {
		in.SubtypeID = f.optID("subtype_id")
		in.DepthM = f.optInt("depth", "La profundidad")
		in.HorizontalLengthM = f.optInt("length", "El desarrollo horizontal")
		in.GeologyID = f.optID("geology_id")
	}
	if kind == places.KindCave || kind == places.KindCanyon {
		in.TechnicalSheet = f.optText("technical_sheet")
	}
	// The zone is the one chosen among the results of a search, if one was, and else the one it had.
	if choice := f.optID("zone_choice"); choice != nil {
		in.AreaID = *choice
		s.fields["area_id"] = strconv.FormatInt(*choice, 10)
	} else if id := f.optID("area_id"); id != nil {
		in.AreaID = *id
	}
	if !s.zoneSearch {
		in.Lat, in.Lon = f.coordinate("lat", "la latitud"), f.coordinate("lon", "la longitud")
		in.AltitudeM = f.optInt("altitude", "La altitud")
	} else {
		lat, lon := 0.0, 0.0
		in.Lat, in.Lon = &lat, &lon
	}
	rows, _ := strconv.Atoi(r.PostForm.Get("point_rows"))
	for i := 0; i < min(rows, places.MaxPoints+extraPointRows+10); i++ {
		n := strconv.Itoa(i)
		row := pointRow{
			N: i, Kind: r.PostForm.Get("point_kind_" + n), Name: strings.TrimSpace(r.PostForm.Get("point_name_" + n)),
			Lat: strings.TrimSpace(r.PostForm.Get("point_lat_" + n)), Lon: strings.TrimSpace(r.PostForm.Get("point_lon_" + n)),
			Altitude: strings.TrimSpace(r.PostForm.Get("point_alt_" + n)), Note: strings.TrimSpace(r.PostForm.Get("point_note_" + n)),
			Delete: r.PostForm.Get("point_delete_"+n) != "",
		}
		blank := row.Name == "" && row.Lat == "" && row.Lon == "" && row.Altitude == "" && row.Note == ""
		if row.Delete || blank {
			if row.Delete && !blank {
				s.points = append(s.points, row) // Kept in the form only if the person has to correct something else.
			}
			continue
		}
		s.points = append(s.points, row)
		var p places.PointInput
		p.Kind = row.Kind
		if row.Name != "" {
			p.Name = &row.Name
		}
		if row.Note != "" {
			p.Note = &row.Note
		}
		lat, latErr := number(row.Lat)
		lon, lonErr := number(row.Lon)
		if row.Lat == "" || row.Lon == "" || latErr != nil || lonErr != nil {
			f.problems = append(f.problems, fmt.Sprintf("El punto %d necesita una latitud y una longitud que sean números.", i+1))
			continue
		}
		p.Lat, p.Lon = &lat, &lon
		if row.Altitude != "" {
			alt, err := strconv.Atoi(row.Altitude)
			if err != nil {
				f.problems = append(f.problems, fmt.Sprintf("La altitud del punto %d tiene que ser un número entero.", i+1))
				continue
			}
			p.AltitudeM = &alt
		}
		s.Points = append(s.Points, p)
	}
	s.Summary = f.text("summary")
	s.Input = in
	if base, err := strconv.Atoi(r.PostForm.Get("base")); err == nil {
		s.Base = base
	}
	s.problems = f.problems
	// The rows that were deleted are not kept on the form: the ones left are numbered again.
	kept := s.points[:0]
	for _, row := range s.points {
		if !row.Delete {
			kept = append(kept, row)
		}
	}
	s.points = kept
	return s, nil
}

// zoneSearchOptions are the zones that match the text of a search.
func (h *Handler) zoneSearchOptions(ctx context.Context, query string) ([]zoneOption, error) {
	found, err := h.zones.Search(ctx, query, 15)
	if err != nil {
		return nil, err
	}
	options := make([]zoneOption, 0, len(found))
	for _, a := range found {
		options = append(options, zoneOption{ID: a.ID, Path: zonePath(a)})
	}
	return options, nil
}

// problemText says in Spanish what is wrong with a place, and whether the error is one of those.
func problemText(err error) (string, int) {
	switch {
	case errors.Is(err, places.ErrBlankName):
		return "Escribe el nombre del lugar.", http.StatusUnprocessableEntity
	case errors.Is(err, places.ErrTypeRequired), errors.Is(err, places.ErrUnknownType):
		return "Elige qué tipo de lugar es.", http.StatusUnprocessableEntity
	case errors.Is(err, places.ErrAreaRequired), errors.Is(err, places.ErrUnknownArea):
		return "Elige la zona en la que está: escribe un municipio o una provincia y pulsa «Buscar zona».", http.StatusUnprocessableEntity
	case errors.Is(err, places.ErrInvalidState):
		return "Elige en qué estado está el lugar.", http.StatusUnprocessableEntity
	case errors.Is(err, places.ErrInvalidCoords):
		return "Las coordenadas no son válidas: la latitud va de −90 a 90 y la longitud de −180 a 180.", http.StatusUnprocessableEntity
	case errors.Is(err, places.ErrInvalidAltitude):
		return "La altitud no es válida: de −500 a 9000 metros sobre el nivel del mar.", http.StatusUnprocessableEntity
	case errors.Is(err, places.ErrInvalidMeasure):
		return "La profundidad o el desarrollo no son válidos.", http.StatusUnprocessableEntity
	case errors.Is(err, places.ErrFieldsForKind):
		return "Algún dato no corresponde a este tipo de lugar.", http.StatusUnprocessableEntity
	case errors.Is(err, places.ErrSubtypeRequired), errors.Is(err, places.ErrUnknownSubtype):
		return "Elige si es una cueva, una sima, una torca…", http.StatusUnprocessableEntity
	case errors.Is(err, places.ErrUnknownGeology):
		return "Esa geología no existe.", http.StatusUnprocessableEntity
	case errors.Is(err, places.ErrInvalidAltNames):
		return "Los otros nombres son como mucho 20, de 200 caracteres cada uno.", http.StatusUnprocessableEntity
	case errors.Is(err, places.ErrInvalidPointKind):
		return "Elige qué es cada punto.", http.StatusUnprocessableEntity
	case errors.Is(err, places.ErrTextTooLong):
		return "Algún texto es demasiado largo.", http.StatusUnprocessableEntity
	case errors.Is(err, places.ErrTooManyPoints):
		return fmt.Sprintf("Un lugar tiene como mucho %d puntos más.", places.MaxPoints), http.StatusUnprocessableEntity
	case errors.Is(err, places.ErrEditConflict):
		return "Otra persona ha cambiado este lugar mientras lo editabas. Revisa lo que ha cambiado (en el historial) y, si quieres, guarda de nuevo tus cambios: se sobrescribirá lo suyo.", http.StatusConflict
	case errors.Is(err, places.ErrTooManyEdits):
		return "Has hecho muchos cambios en poco tiempo. Espera un rato antes de seguir.", http.StatusTooManyRequests
	case errors.Is(err, places.ErrTooManyCreations):
		return "Has añadido muchos lugares hoy. Espera un poco antes de añadir más.", http.StatusTooManyRequests
	}
	return "", 0
}

// ---- new place

func (h *Handler) newForm(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.signedIn(w, r); !ok {
		return
	}
	h.renderForm(w, r, http.StatusOK, formView{
		New: true, Action: "/lugares/nuevo", Title: "Añadir un lugar", Fields: map[string]string{"state": "open"},
		Can:    map[string]bool{"place": true, "measures": true, "coordinates": true, "points": true, "access": true, "sheet": true},
		Cancel: "/",
	})
}

func (h *Handler) newSubmit(w http.ResponseWriter, r *http.Request) {
	person, ok := personOf(r)
	if !ok {
		http.Redirect(w, r, "/entrar", http.StatusSeeOther)
		return
	}
	s, err := h.readForm(r)
	if err != nil {
		h.message(w, r, http.StatusBadRequest, "Añadir un lugar", "No se ha entendido el formulario.")
		return
	}
	view := formView{
		New: true, Action: "/lugares/nuevo", Title: "Añadir un lugar", Fields: s.fields, Points: s.points, Cancel: "/",
		Can: map[string]bool{"place": true, "measures": true, "coordinates": true, "points": true, "access": true, "sheet": true},
	}
	if s.zoneSearch {
		h.renderZoneSearch(w, r, view, s)
		return
	}
	if len(s.problems) > 0 {
		view.Problems = s.problems
		h.renderForm(w, r, http.StatusUnprocessableEntity, view)
		return
	}
	if err := h.editor.CheckEditRate(r.Context(), person.AccountID, true); err != nil {
		h.failedEdit(w, r, view, err)
		return
	}
	// Whoever makes a place manages it, as with the API.
	s.Input.Visibility, s.Input.Grants = &places.OpenVisibility, places.OwnerGrant(person.Viewer())
	p, err := h.editor.CreatePlace(r.Context(), person.AccountID, s.Input)
	if err != nil {
		h.failedEdit(w, r, view, err)
		return
	}
	if len(s.Points) > 0 {
		// The points go with the place, as one more change of it.
		if _, err := h.editor.Edit(r.Context(), p.ID, person.AccountID, person.Viewer(), places.Edit{
			Base: 1, Input: s.Input, Points: s.Points, Summary: "Puntos del lugar",
		}); err != nil {
			slog.Warn("the points of a new place were not saved", "error", err)
		}
	}
	h.notify(fmt.Sprintf("📍 %s ha añadido el lugar «%s»%s: %s", person.DisplayName, p.Name, inWhere(p.Where), h.canonical(h.placeLink(p))))
	http.Redirect(w, r, h.placeLink(p)+"?aviso=creado", http.StatusSeeOther)
}

func inWhere(where string) string {
	if where == "" {
		return ""
	}
	return " en " + where
}

func (h *Handler) notify(text string) { httpapi.NotifyAsync(h.notifier, text) }

// failedEdit answers an edit that did not work, with what was typed kept.
func (h *Handler) failedEdit(w http.ResponseWriter, r *http.Request, view formView, err error) {
	msg, status := problemText(err)
	if msg == "" {
		slog.Error("could not save a place", "error", err)
		h.message(w, r, http.StatusInternalServerError, "Lugar", "Ha habido un problema. Inténtalo de nuevo en unos minutos.")
		return
	}
	view.Problems = []string{msg}
	h.renderForm(w, r, status, view)
}

// renderZoneSearch shows the form again with the zones that match what the person wrote.
func (h *Handler) renderZoneSearch(w http.ResponseWriter, r *http.Request, view formView, s sent) {
	options, err := h.zoneSearchOptions(r.Context(), s.zoneQuery)
	if err != nil {
		slog.Error("could not search the zones", "error", err)
		h.message(w, r, http.StatusInternalServerError, "Zona", "Ha habido un problema. Inténtalo de nuevo en unos minutos.")
		return
	}
	view.ZoneOptions = options
	if len(options) == 0 {
		view.Problems = []string{"No hay ninguna zona que se llame así. Prueba con otro nombre."}
	}
	view.Base = s.Base
	h.renderForm(w, r, http.StatusOK, view)
}

// ---- editing a place

func (h *Handler) editForm(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.signedIn(w, r); !ok {
		return
	}
	p, seen, ok := h.placeOf(w, r)
	if !ok {
		return
	}
	if !h.canEdit(p, r) {
		h.message(w, r, http.StatusForbidden, "Editar", "Este lugar no se puede editar desde aquí.", "Si quieres corregir algo, usa «Avisar de un problema».")
		return
	}
	base, err := h.editor.LatestRevision(r.Context(), p.ID)
	if err != nil {
		slog.Error("could not read the revision of a place", "error", err)
		h.message(w, r, http.StatusInternalServerError, "Editar", "Ha habido un problema. Inténtalo de nuevo en unos minutos.")
		return
	}
	h.renderForm(w, r, http.StatusOK, formView{
		Action: h.placeLink(p) + "/editar", Title: "Editar «" + p.Name + "»", Fields: fieldsOf(seen), Points: pointsOf(seen),
		Can: h.partsOf(p, r), Base: base, Cancel: h.placeLink(p),
	})
}

// appPlaces is the page of the application that lists the places and shows them on a map: a shell, for the people
// who are signed in, with Leaflet and the script that asks the API for the places that the person may see.
func (h *Handler) appPlaces(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.signedIn(w, r); !ok {
		return
	}
	data := h.newPage(r, "Lugares", "", "")
	data.Canonical, data.NoIndex, data.AppMap, data.Script = "", true, true, appScript("places-page.js")
	h.render(w, http.StatusOK, "app_places", data)
}

// appPageSpec says what a page of the application about a place is: its title (before the name of the place, or
// the name alone if empty), the script that does the rest, the page of the server that does the same (for whoever has
// no script: its path after the place), whether it needs the right to edit and whether it draws a map.
type appPageSpec struct {
	title, script, plain string
	needsEdit, withMap   bool
	// needsManage is for the pages of whoever manages the place (who made it, the moderators…).
	needsManage bool
}

// appNewPlace is the page of the application that adds a place: the shell with no place, whose script does the rest.
func (h *Handler) appNewPlace(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.signedIn(w, r); !ok {
		return
	}
	data := h.newPage(r, "Añadir un lugar", "", "")
	data.Canonical, data.NoIndex, data.Script = "", true, appScript("place-new-page.js")
	data.PlaceURL, data.PlainURL = "/", "/lugares/nuevo"
	h.render(w, http.StatusOK, "app_place", data)
}

// appCompass is the page of the application that says how far a point is and which way, for the people who are signed in:
// the shell, whose script does the rest in the browser with the GPS and the compass; the point comes in the address.
func (h *Handler) appCompass(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.signedIn(w, r); !ok {
		return
	}
	data := h.newPage(r, "Ir a un punto", "", "")
	data.Canonical, data.NoIndex, data.Script = "", true, appScript("compass-page.js")
	data.PlaceURL, data.PlainURL = "/", "/"
	h.render(w, http.StatusOK, "app_place", data)
}

// appSystems is a page of the application with no place in it, for the people who are signed in (the systems of cavities: the list of them, or one;
// the reference data; the zones)
// (whose number is in the address, and which draws a map). Only the shell: the script asks the API, which says what each person may
// know of them.
func (h *Handler) appSystems(title, script string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if _, ok := h.signedIn(w, r); !ok {
			return
		}
		data := h.newPage(r, title, "", "")
		data.Canonical, data.NoIndex, data.AppMap, data.Script = "", true, r.PathValue("id") != "", appScript(script)
		data.PlaceURL, data.PlainURL = "/", "/"
		h.render(w, http.StatusOK, "app_place", data)
	}
}

// appPage is a page of the application about a place: only the shell, with the number of the place and the script
// that does the rest through the API (static/js/app). It is the same thing that the page of the server does, made by
// the code that the intranet is to use too (docs/integration.md). It needs the same account and the same rights:
// the place has to be seen, and edited if `needsEdit`.
func (h *Handler) appPage(spec appPageSpec) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if _, ok := h.signedIn(w, r); !ok {
			return
		}
		p, _, ok := h.placeOf(w, r)
		if !ok {
			return
		}
		if spec.needsEdit && !h.canEdit(p, r) {
			h.message(w, r, http.StatusForbidden, spec.title, "Este lugar no se puede editar desde aquí.", "Si quieres corregir algo, usa «Avisar de un problema».")
			return
		}
		if spec.needsManage && !p.CanManage(viewerOf(r), h.now()) {
			h.message(w, r, http.StatusForbidden, spec.title, "Solo quien gestiona este lugar puede cambiar sus permisos.", "Quien lo ha creado lo gestiona.")
			return
		}
		title := p.Name
		if spec.title != "" {
			title = spec.title + " «" + p.Name + "»"
		}
		data := h.newPage(r, title, "", "")
		data.Canonical, data.NoIndex, data.AppMap, data.Script = "", true, spec.withMap, appScript(spec.script)
		data.PlaceID, data.PlaceURL, data.PlainURL = p.ID, h.placeLink(p), h.placeLink(p)+spec.plain
		h.render(w, http.StatusOK, "app_place", data)
	}
}

func (h *Handler) editSubmit(w http.ResponseWriter, r *http.Request) {
	person, ok := personOf(r)
	if !ok {
		http.Redirect(w, r, "/entrar", http.StatusSeeOther)
		return
	}
	p, _, ok := h.placeOf(w, r)
	if !ok {
		return
	}
	if !h.canEdit(p, r) {
		h.message(w, r, http.StatusForbidden, "Editar", "Este lugar no se puede editar desde aquí.")
		return
	}
	s, err := h.readForm(r)
	if err != nil {
		h.message(w, r, http.StatusBadRequest, "Editar", "No se ha entendido el formulario.")
		return
	}
	view := formView{
		Action: h.placeLink(p) + "/editar", Title: "Editar «" + p.Name + "»", Fields: s.fields, Points: s.points,
		Can: h.partsOf(p, r), Base: s.Base, Cancel: h.placeLink(p),
	}
	if s.zoneSearch {
		h.renderZoneSearch(w, r, view, s)
		return
	}
	if len(s.problems) > 0 && h.partsOf(p, r)["coordinates"] {
		view.Problems = s.problems
		h.renderForm(w, r, http.StatusUnprocessableEntity, view)
		return
	}
	if err := h.editor.CheckEditRate(r.Context(), person.AccountID, false); err != nil {
		h.failedEdit(w, r, view, err)
		return
	}
	updated, err := h.editor.Edit(r.Context(), p.ID, person.AccountID, person.Viewer(), s.Edit)
	switch {
	case errors.Is(err, places.ErrNothingChanged):
		http.Redirect(w, r, h.placeLink(p)+"?aviso=igual", http.StatusSeeOther)
	case errors.Is(err, places.ErrEditConflict):
		// The form carries the new revision, so that saving again is a decision to overwrite.
		if latest, lerr := h.editor.LatestRevision(r.Context(), p.ID); lerr == nil {
			view.Base = latest
		}
		h.failedEdit(w, r, view, err)
	case err != nil:
		h.failedEdit(w, r, view, err)
	default:
		h.notify(fmt.Sprintf("✏️ %s ha editado el lugar «%s»%s: %s", person.DisplayName, updated.Name, inWhere(updated.Where), h.canonical(h.placeLink(updated)+"/historial")))
		http.Redirect(w, r, h.placeLink(updated)+"?aviso=guardado", http.StatusSeeOther)
	}
}

// ---- the history

type changeView struct {
	Label    string
	Old, New string
	Long     bool
}

type revisionView struct {
	Number     int
	Author     string
	When       string
	Kind       string
	Summary    string
	Reverts    int
	Changes    []changeView
	CanRestore bool
}

var fieldLabels = map[string]string{
	"name": "Nombre", "alt_names": "Otros nombres", "type": "Tipo", "subtype": "Subtipo", "state": "Estado", "zone": "Zona",
	"coordinates": "Coordenadas", "altitude": "Altitud", "depth": "Profundidad", "length": "Desarrollo horizontal",
	"geology": "Geología", "access": "Cómo llegar", "description": "Descripción", "sheet": "Ficha técnica",
	"points": "Otros puntos", "visibility": "Visibilidad", "grants": "Permisos", "system": "Sistema", "osm": "Vínculo con OpenStreetMap",
}

func (h *Handler) historyPage(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.signedIn(w, r); !ok {
		return
	}
	p, seen, ok := h.placeOf(w, r)
	if !ok {
		return
	}
	entries, err := h.editor.History(r.Context(), p.ID, 50)
	if err != nil {
		slog.Error("could not read the history of a place", "error", err)
		h.message(w, r, http.StatusInternalServerError, "Historial", "Ha habido un problema. Inténtalo de nuevo en unos minutos.")
		return
	}
	canEdit := h.canEdit(p, r)
	// What a person is told of the history is what the catalogue lets them read, as for the API.
	var rows []revisionView
	for i, item := range p.ListItem.HistoryFor(entries, viewerOf(r), h.now()) {
		row := revisionView{
			Number: item.Number, Author: item.Author, When: item.CreatedAt.Local().Format("02/01/2006 15:04"),
			Kind: item.Kind, Summary: item.Summary, Reverts: item.Reverts, CanRestore: canEdit && i > 0,
		}
		for _, c := range item.Changes {
			if label := fieldLabels[c.Field]; label != "" {
				row.Changes = append(row.Changes, changeView{Label: label, Old: c.Old, New: c.New, Long: c.Long})
			}
		}
		rows = append(rows, row)
	}
	latest := 0
	if len(entries) > 0 {
		latest = entries[0].Number
	}
	data := h.accountPageData(r, "Historial de «"+seen.Name+"»")
	data.Place = nil
	data.History, data.HistoryPlace, data.HistoryLink, data.Base = rows, seen.Name, h.placeLink(p), latest
	h.render(w, http.StatusOK, "history", data)
}

func (h *Handler) restoreSubmit(w http.ResponseWriter, r *http.Request) {
	person, ok := personOf(r)
	if !ok {
		http.Redirect(w, r, "/entrar", http.StatusSeeOther)
		return
	}
	p, _, ok := h.placeOf(w, r)
	if !ok {
		return
	}
	if !h.canEdit(p, r) {
		h.message(w, r, http.StatusForbidden, "Restaurar", "Este lugar no se puede editar desde aquí.")
		return
	}
	if err := r.ParseForm(); err != nil {
		h.message(w, r, http.StatusBadRequest, "Restaurar", "No se ha entendido el formulario.")
		return
	}
	number, err1 := strconv.Atoi(r.PostForm.Get("number"))
	base, err2 := strconv.Atoi(r.PostForm.Get("base"))
	if err1 != nil || err2 != nil {
		h.message(w, r, http.StatusBadRequest, "Restaurar", "No se ha entendido el formulario.")
		return
	}
	if err := h.editor.CheckEditRate(r.Context(), person.AccountID, false); err != nil {
		msg, status := problemText(err)
		h.message(w, r, status, "Restaurar", msg)
		return
	}
	_, err := h.editor.Revert(r.Context(), p.ID, person.AccountID, person.Viewer(), number, base, strings.TrimSpace(r.PostForm.Get("summary")))
	switch {
	case errors.Is(err, places.ErrRevisionNotFound):
		h.message(w, r, http.StatusNotFound, "Restaurar", "Esa versión no existe.")
	case errors.Is(err, places.ErrNothingChanged):
		h.message(w, r, http.StatusOK, "Restaurar", "El lugar ya estaba así: no hay nada que restaurar.", "Vuelve al historial.")
	case err != nil:
		if msg, status := problemText(err); msg != "" {
			h.message(w, r, status, "Restaurar", msg, "Vuelve al historial para ver cómo está ahora.")
			return
		}
		slog.Error("could not restore a revision", "error", err)
		h.message(w, r, http.StatusInternalServerError, "Restaurar", "Ha habido un problema. Inténtalo de nuevo en unos minutos.")
	default:
		h.notify(fmt.Sprintf("↩️ %s ha restaurado la versión %d del lugar «%s»: %s", person.DisplayName, number, p.Name, h.canonical(h.placeLink(p)+"/historial")))
		http.Redirect(w, r, h.placeLink(p)+"/historial", http.StatusSeeOther)
	}
}

// ---- reporting

func (h *Handler) reportForm(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.signedIn(w, r); !ok {
		return
	}
	_, seen, ok := h.placeOf(w, r)
	if !ok {
		return
	}
	data := h.accountPageData(r, "Avisar de un problema")
	data.Message, data.HistoryLink, data.Form = seen.Name, h.placeLink(seen), map[string]string{}
	h.render(w, http.StatusOK, "report", data)
}

func (h *Handler) reportSubmit(w http.ResponseWriter, r *http.Request) {
	person, ok := personOf(r)
	if !ok {
		http.Redirect(w, r, "/entrar", http.StatusSeeOther)
		return
	}
	p, seen, ok := h.placeOf(w, r)
	if !ok {
		return
	}
	if err := r.ParseForm(); err != nil {
		h.message(w, r, http.StatusBadRequest, "Avisar de un problema", "No se ha entendido el formulario.")
		return
	}
	reason := r.PostForm.Get("reason")
	err := h.editor.Report(r.Context(), p.ID, person.AccountID, reason)
	switch {
	case errors.Is(err, places.ErrInvalidReport):
		data := h.accountPageData(r, "Avisar de un problema")
		data.Message, data.HistoryLink, data.Form = seen.Name, h.placeLink(seen), map[string]string{"reason": reason}
		data.Error = "Cuéntanos qué pasa en unas pocas frases (entre 3 y 1000 caracteres)."
		h.render(w, http.StatusUnprocessableEntity, "report", data)
	case errors.Is(err, places.ErrTooManyReports):
		h.message(w, r, http.StatusTooManyRequests, "Avisar de un problema", "Has enviado muchos avisos hoy. Espera un poco antes de enviar más.")
	case err != nil:
		slog.Error("could not keep a report", "error", err)
		h.message(w, r, http.StatusInternalServerError, "Avisar de un problema", "Ha habido un problema. Inténtalo de nuevo en unos minutos.")
	default:
		h.notify(fmt.Sprintf("🚩 %s avisa de un problema en el lugar «%s»: %s\n%s", person.DisplayName, p.Name, strings.TrimSpace(reason), h.canonical(h.placeLink(p)+"/historial")))
		h.message(w, r, http.StatusOK, "Gracias", "Hemos recibido tu aviso.", "Alguien lo revisará. Mientras tanto, si es algo que puedes corregir tú, puedes editar el lugar.")
	}
}

// ---- deleting

// managedPlace is the place of the path when the person is signed in and manages it (who made it, the moderators…): it answers
// the others and says false.
func (h *Handler) managedPlace(w http.ResponseWriter, r *http.Request) (people.Person, places.Place, bool) {
	person, ok := h.signedIn(w, r)
	if !ok {
		return people.Person{}, places.Place{}, false
	}
	p, seen, ok := h.placeOf(w, r)
	if !ok {
		return people.Person{}, places.Place{}, false
	}
	if !p.CanManage(person.Viewer(), h.now()) {
		h.message(w, r, http.StatusForbidden, "Borrar el lugar", "Solo quien gestiona «"+seen.Name+"» puede borrarlo.", "Quien lo ha creado lo gestiona; si no eres tú, avisa de un problema para que lo revise alguien.")
		return people.Person{}, places.Place{}, false
	}
	return person, p, true
}

func (h *Handler) deletePlaceForm(w http.ResponseWriter, r *http.Request) {
	_, p, ok := h.managedPlace(w, r)
	if !ok {
		return
	}
	data := h.accountPageData(r, "Borrar el lugar")
	data.Message, data.HistoryLink = p.Name, h.placeLink(p)
	h.render(w, http.StatusOK, "place_delete", data)
}

func (h *Handler) deletePlaceSubmit(w http.ResponseWriter, r *http.Request) {
	person, p, ok := h.managedPlace(w, r)
	if !ok {
		return
	}
	switch err := h.editor.DeletePlace(r.Context(), p.ID); {
	case errors.Is(err, places.ErrInUse):
		h.message(w, r, http.StatusConflict, "Borrar el lugar", "Hay otros servicios que usan este lugar: no se puede borrar.")
	case err != nil:
		slog.Error("could not delete a place", "error", err)
		h.message(w, r, http.StatusInternalServerError, "Borrar el lugar", "Ha habido un problema. Inténtalo de nuevo en unos minutos.")
	default:
		where := ""
		if p.Where != "" {
			where = " en " + p.Where
		}
		h.notify(fmt.Sprintf("🗑️ %s ha borrado el lugar «%s»%s.", person.DisplayName, p.Name, where))
		h.message(w, r, http.StatusOK, "Lugar borrado", "«"+p.Name+"» se ha borrado, con sus puntos y sus ficheros.")
	}
}
