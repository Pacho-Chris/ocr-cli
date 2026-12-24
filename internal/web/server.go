// Package web expone el pipeline de cédulas en un servidor HTTP local con una
// interfaz mínima renderizada en el servidor y potenciada con htmx.
package web

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"ocr-cli/internal/ai"
	"ocr-cli/internal/merge"
	"ocr-cli/internal/output"
	"ocr-cli/internal/pipeline"
	"ocr-cli/internal/quality"
	"ocr-cli/internal/scan"
)

//go:embed templates/*.html static
var assets embed.FS

const (
	maxTotalBytes = 60 << 20
	maxImageBytes = 25 << 20
	maxConcurrent = 2
)

// Config configura el servidor web.
type Config struct {
	Lang   string
	Debug  bool
	Debugf func(format string, args ...any)
}

type server struct {
	tmpl      *template.Template
	lang      string
	debug     bool
	debugf    func(format string, args ...any)
	semaphore chan struct{}
}

// New construye el handler HTTP de la interfaz web.
func New(cfg Config) http.Handler {
	if cfg.Lang == "" {
		cfg.Lang = "spa+eng"
	}
	if cfg.Debugf == nil {
		cfg.Debugf = func(string, ...any) {}
	}
	tmpl := template.Must(template.New("").ParseFS(assets, "templates/*.html"))
	s := &server{
		tmpl:      tmpl,
		lang:      cfg.Lang,
		debug:     cfg.Debug,
		debugf:    cfg.Debugf,
		semaphore: make(chan struct{}, maxConcurrent),
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", s.handleIndex)
	mux.Handle("GET /static/", http.FileServerFS(assets))
	mux.HandleFunc("POST /calidad", s.handleCalidad)
	mux.HandleFunc("POST /detectar", s.handleDetectar)
	mux.HandleFunc("POST /procesar", s.handleProcesar)
	return securityHeaders(mux)
}

func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Content-Security-Policy",
			"default-src 'self'; img-src 'self' blob: data:; style-src 'self' 'unsafe-inline'; "+
				"script-src 'self' 'unsafe-inline'; connect-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'self'")
		next.ServeHTTP(w, r)
	})
}

type formatOption struct {
	ID       string
	Name     string
	Years    string
	Selected bool
	HasWeb   bool
}

type indexView struct {
	Formatos []formatOption
}

func (s *server) handleIndex(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	var view indexView
	for _, p := range pipeline.Formats() {
		view.Formatos = append(view.Formatos, formatOption{
			ID: p.ID, Name: p.Name, Years: p.Years, Selected: p.ID == pipeline.DefaultFormat, HasWeb: p.HasQR,
		})
	}
	if err := s.tmpl.ExecuteTemplate(w, "index.html", view); err != nil {
		s.debugf("error renderizando index: %v", err)
		http.Error(w, "error interno", http.StatusInternalServerError)
	}
}

func (s *server) handleCalidad(w http.ResponseWriter, r *http.Request) {
	if !sameOrigin(r) {
		http.Error(w, "origen no permitido", http.StatusForbidden)
		return
	}
	side := calidadSide(r)
	fail := func(msg string) { s.renderCalidadError(w, side, msg) }

	limit := int64(maxImageBytes + (1 << 20))
	r.Body = http.MaxBytesReader(w, r.Body, limit)
	if err := r.ParseMultipartForm(limit); err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			fail("La imagen supera el máximo de 25 MB.")
		} else {
			fail("No se pudo leer la imagen: " + err.Error())
		}
		return
	}
	if r.MultipartForm != nil {
		defer r.MultipartForm.RemoveAll()
	}

	var file multipart.File
	var header *multipart.FileHeader
	for _, field := range []string{"archivo", "anverso", "reverso"} {
		f, h, err := r.FormFile(field)
		if err == nil {
			file, header = f, h
			break
		}
	}
	if file == nil {
		fail("No se recibió ninguna imagen.")
		return
	}
	defer file.Close()
	if header.Size > maxImageBytes {
		fail("La imagen puede pesar como máximo 25 MB.")
		return
	}

	dir, err := os.MkdirTemp("", "ocr-quality-*")
	if err != nil {
		fail("No se pudo preparar la revisión: " + err.Error())
		return
	}
	defer os.RemoveAll(dir)

	path, err := saveUpload(dir, "calidad", header.Filename, file)
	if err != nil {
		fail(err.Error())
		return
	}
	quad := parseQuadForm(r.FormValue("quad"))
	rep, err := scan.QualityReportWithQuad(path, quad)
	if err != nil {
		fail("No se pudo leer la imagen: " + err.Error())
		return
	}
	s.renderCalidad(w, side, rep)
}

func (s *server) handleDetectar(w http.ResponseWriter, r *http.Request) {
	if !sameOrigin(r) {
		http.Error(w, "origen no permitido", http.StatusForbidden)
		return
	}
	limit := int64(maxImageBytes + (1 << 20))
	r.Body = http.MaxBytesReader(w, r.Body, limit)
	if err := r.ParseMultipartForm(limit); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "no se pudo leer la imagen"})
		return
	}
	if r.MultipartForm != nil {
		defer r.MultipartForm.RemoveAll()
	}
	var file multipart.File
	var header *multipart.FileHeader
	for _, field := range []string{"archivo", "anverso", "reverso"} {
		f, h, err := r.FormFile(field)
		if err == nil {
			file, header = f, h
			break
		}
	}
	if file == nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "no se recibió ninguna imagen"})
		return
	}
	defer file.Close()
	if header.Size > maxImageBytes {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "la imagen supera el máximo"})
		return
	}
	dir, err := os.MkdirTemp("", "ocr-detect-*")
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "no se pudo preparar la detección"})
		return
	}
	defer os.RemoveAll(dir)
	path, err := saveUpload(dir, "detectar", header.Filename, file)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	quad, err := scan.DetectarTarjetaInfo(path)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"quad":      quad.Quad,
		"detectada": quad.Detectada,
		"metodo":    quad.Metodo,
		"avisos":    quad.Avisos,
	})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func calidadSide(r *http.Request) string {
	switch strings.ToLower(strings.TrimSpace(r.URL.Query().Get("lado"))) {
	case "anverso":
		return "Anverso"
	case "reverso":
		return "Reverso"
	}
	return ""
}

type calidadView struct {
	Estado    string
	Lado      string
	Titulo    string
	Resumen   string
	Apto      bool
	Error     string
	Problemas []quality.Issue
}

func calidadViewFromReport(rep quality.Report) calidadView {
	title := "Imagen lista"
	switch rep.Estado {
	case quality.EstadoAviso:
		title = "Imagen aceptable con avisos"
	case quality.EstadoRechazada:
		title = "La imagen no cumple los requisitos"
	}
	m := rep.Metricas
	return calidadView{
		Estado:    rep.Estado,
		Titulo:    title,
		Resumen:   fmt.Sprintf("%d×%d px · nitidez %.1f · brillo %.1f", m.Ancho, m.Alto, m.Nitidez, m.Brillo),
		Apto:      rep.Apto,
		Problemas: rep.Problemas,
	}
}

func (s *server) renderCalidad(w http.ResponseWriter, side string, rep quality.Report) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	view := calidadViewFromReport(rep)
	view.Lado = side
	if err := s.tmpl.ExecuteTemplate(w, "calidad.html", view); err != nil {
		s.debugf("error renderizando calidad: %v", err)
		http.Error(w, "error interno", http.StatusInternalServerError)
	}
}

func (s *server) renderCalidadError(w http.ResponseWriter, side, message string) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	view := calidadView{
		Estado: "error",
		Lado:   side,
		Titulo: "No se pudo revisar la imagen",
		Error:  message,
	}
	if err := s.tmpl.ExecuteTemplate(w, "calidad.html", view); err != nil {
		s.debugf("error renderizando calidad: %v", err)
		http.Error(w, "error interno", http.StatusInternalServerError)
	}
}

func (s *server) handleProcesar(w http.ResponseWriter, r *http.Request) {
	if !sameOrigin(r) {
		http.Error(w, "origen no permitido", http.StatusForbidden)
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, maxTotalBytes)
	if err := r.ParseMultipartForm(maxTotalBytes); err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			s.renderError(w, "Las imágenes superan el límite de 60 MB en total.")
		} else {
			s.renderError(w, "No se pudo leer el formulario: "+err.Error())
		}
		return
	}
	if r.MultipartForm != nil {
		// Los archivos temporales de multipart contienen datos personales.
		defer r.MultipartForm.RemoveAll()
	}

	profile, err := pipeline.ResolveFormat(r.FormValue("formato"))
	if err != nil {
		s.renderError(w, err.Error())
		return
	}
	lado := strings.ToLower(strings.TrimSpace(r.FormValue("lado")))
	if lado == "" {
		lado = "ambos"
	}
	switch lado {
	case "ambos", "anverso", "reverso":
	default:
		s.renderError(w, "Valor de lado inválido.")
		return
	}
	motor := strings.ToLower(strings.TrimSpace(r.FormValue("motor")))
	if motor == "" {
		motor = "ocr"
	}
	aiOpts := ai.DefaultOptions()
	switch motor {
	case "ocr":
		aiOpts.Mode = ai.ModeOff
	case "ia":
		aiOpts.Mode = ai.ModeMotor
	default:
		s.renderError(w, "Motor de lectura inválido.")
		return
	}
	modo := strings.ToLower(strings.TrimSpace(r.FormValue("modo")))
	if modo == "" {
		modo = "json"
	}
	switch modo {
	case "json", "datos", "detallado":
	default:
		s.renderError(w, "Modo de salida inválido.")
		return
	}

	dir, err := os.MkdirTemp("", "ocr-web-*")
	if err != nil {
		s.renderError(w, "No se pudo preparar el procesamiento: "+err.Error())
		return
	}
	// Las copias temporales se borran siempre al terminar el pedido.
	defer os.RemoveAll(dir)

	saveSide := func(field string) (string, error) {
		f, h, err := r.FormFile(field)
		if err != nil {
			return "", fmt.Errorf("Falta la imagen del %s.", field)
		}
		defer f.Close()
		if h.Size > maxImageBytes {
			return "", fmt.Errorf("Cada imagen puede pesar como máximo 25 MB.")
		}
		path, err := saveUpload(dir, field, h.Filename, f)
		if err != nil {
			return "", fmt.Errorf("No se pudo guardar el %s: %v", field, err)
		}
		return path, nil
	}
	var anvPath, revPath string
	if lado == "ambos" || lado == "anverso" {
		anvPath, err = saveSide("anverso")
		if err != nil {
			s.renderError(w, err.Error())
			return
		}
	}
	if lado == "ambos" || lado == "reverso" {
		revPath, err = saveSide("reverso")
		if err != nil {
			s.renderError(w, err.Error())
			return
		}
	}

	req := pipeline.Request{
		Anverso:     anvPath,
		Reverso:     revPath,
		Formato:     profile.ID,
		Lado:        lado,
		AI:          aiOpts,
		Forzar:      isChecked(r.FormValue("continuar_calidad")),
		Lang:        s.lang,
		Debug:       s.debug,
		DebugDir:    "",
		Debugf:      s.debugf,
		AnversoQuad: parseQuadForm(r.FormValue("anverso_quad")),
		ReversoQuad: parseQuadForm(r.FormValue("reverso_quad")),
	}

	ctx, cancel := context.WithTimeout(r.Context(), 4*time.Minute)
	defer cancel()

	select {
	case s.semaphore <- struct{}{}:
		defer func() { <-s.semaphore }()
	case <-ctx.Done():
		s.renderError(w, "Se agotó el tiempo de espera antes de poder procesar las imágenes.")
		return
	}

	resultado, err := pipeline.Procesar(ctx, req)
	if err != nil {
		s.debugf("error procesando cédula: %v", err)
		var pe *pipeline.Error
		switch {
		case errors.As(err, &pe):
			s.renderError(w, pe.Message)
		case pipeline.EsCancelacion(err):
			s.renderError(w, "El procesamiento tardó demasiado o fue cancelado. Probá de nuevo.")
		default:
			s.renderError(w, "No se pudo procesar la cédula: "+err.Error())
		}
		return
	}

	s.renderResult(w, resultado, modo, profile.Name)
}

func sameOrigin(r *http.Request) bool {
	if site := r.Header.Get("Sec-Fetch-Site"); site != "" && site != "same-origin" && site != "none" {
		return false
	}
	origin := r.Header.Get("Origin")
	if origin == "" {
		return true
	}
	u, err := url.Parse(origin)
	if err != nil {
		return false
	}
	return strings.EqualFold(u.Host, r.Host)
}

func isChecked(v string) bool {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "on", "true", "1", "yes":
		return true
	}
	return false
}

// parseQuadForm interpreta un quad enviado como JSON [[x,y],...] con 4
// esquinas normalizadas. Devuelve nil si está vacío o es inválido.
func parseQuadForm(v string) *scan.Quad {
	v = strings.TrimSpace(v)
	if v == "" || v == "null" {
		return nil
	}
	var raw [4][2]float64
	if err := json.Unmarshal([]byte(v), &raw); err != nil {
		return nil
	}
	q := scan.Quad(raw)
	for _, p := range q {
		if p[0] < 0 || p[0] > 1 || p[1] < 0 || p[1] > 1 {
			return nil
		}
	}
	return &q
}

func formTimeout(v string) time.Duration {
	secs, err := strconv.Atoi(strings.TrimSpace(v))
	if err != nil || secs < 5 || secs > 120 {
		secs = 30
	}
	return time.Duration(secs) * time.Second
}

// saveUpload copia el archivo subido a un archivo temporal privado.
func saveUpload(dir, side, originalName string, src io.Reader) (string, error) {
	ext := strings.ToLower(filepath.Ext(originalName))
	switch ext {
	case ".jpg", ".jpeg", ".png", ".tif", ".tiff", ".bmp", ".gif":
	default:
		ext = ".img"
	}
	f, err := os.CreateTemp(dir, side+"-*"+ext)
	if err != nil {
		return "", err
	}
	path := f.Name()
	if err := f.Chmod(0o600); err != nil {
		f.Close()
		return "", err
	}
	// LimitReader con un byte extra detecta archivos que superan el máximo
	// aunque el tamaño informado por el cliente no sea confiable.
	n, err := io.Copy(f, io.LimitReader(src, maxImageBytes+1))
	if err != nil {
		f.Close()
		return "", err
	}
	if err := f.Close(); err != nil {
		return "", err
	}
	if n > maxImageBytes {
		return "", fmt.Errorf("la imagen supera el máximo de %d MB", maxImageBytes>>20)
	}
	if n == 0 {
		return "", fmt.Errorf("el archivo está vacío")
	}
	return path, nil
}

func (s *server) renderError(w http.ResponseWriter, message string) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	data := struct{ Message string }{Message: message}
	if err := s.tmpl.ExecuteTemplate(w, "error.html", data); err != nil {
		s.debugf("error renderizando error: %v", err)
		http.Error(w, "error interno", http.StatusInternalServerError)
	}
}

// --- Modelo de vista del resultado ---

type rowView struct {
	Key   string
	Label string
	Value string
	Empty bool
}

type groupView struct {
	Title string
	Rows  []rowView
}

type discrepancyView struct {
	Field  string
	Source string
	Value  string
	Values []kvView
}

type kvView struct {
	Source string
	Value  string
}

type resultView struct {
	Nombre, Numero string
	Formato        string
	IA             string
	Groups         []groupView
	Discrepancies  []discrepancyView
	HasDiscrep     bool
	JSON           string
	JSONTitulo     string
}

var fieldOrder = []struct {
	Key   string
	Label string
	Group int
}{
	{"nombres", "Nombres", 0},
	{"apellidos", "Apellidos", 0},
	{"sexo", "Sexo", 0},
	{"fecha_nacimiento", "Fecha de nacimiento", 0},
	{"lugar_nacimiento", "Lugar de nacimiento", 0},
	{"nacionalidad", "Nacionalidad", 0},
	{"estado_civil", "Estado civil", 0},
	{"numero_cedula", "Número de cédula", 1},
	{"lugar_emision", "Lugar de emisión", 1},
	{"fecha_emision", "Fecha de emisión", 1},
	{"fecha_vencimiento", "Fecha de vencimiento", 1},
	{"codigo_dactilar", "Código dactilar", 1},
	{"instruccion", "Instrucción", 1},
	{"padre", "Padre", 2},
	{"madre", "Madre", 2},
	{"conyuge", "Cónyuge / conviviente", 2},
}

var groupTitles = []string{"Persona", "Documento", "Filiación"}

var fieldLabels = map[string]string{
	"numero_cedula": "Número de cédula", "nombres": "Nombres", "apellidos": "Apellidos",
	"sexo": "Sexo", "nacionalidad": "Nacionalidad",
	"fecha_nacimiento": "Fecha de nacimiento", "lugar_nacimiento": "Lugar de nacimiento",
	"estado_civil": "Estado civil", "padre": "Padre", "madre": "Madre",
	"conyuge":       "Cónyuge / conviviente",
	"lugar_emision": "Lugar de emisión", "fecha_emision": "Fecha de emisión",
	"fecha_vencimiento": "Fecha de vencimiento", "codigo_dactilar": "Código dactilar",
	"instruccion": "Instrucción",
}

func (s *server) renderResult(w http.ResponseWriter, r merge.Resultado, modo, formato string) {
	estandar := output.Estandar(r)
	var payload any
	jsonTitulo := "Ver JSON (contrato v1)"
	switch modo {
	case "datos":
		payload = output.SoloDatosDe(r)
		jsonTitulo = "Ver JSON (solo datos)"
	case "detallado":
		payload = output.Detallado(r)
		jsonTitulo = "Ver JSON completo (contrato v1 + diagnóstico)"
	default:
		payload = estandar
	}

	jsonBytes, err := json.MarshalIndent(payload, "", "  ")
	if err != nil {
		s.renderError(w, "No se pudo serializar el resultado: "+err.Error())
		return
	}

	d := estandar.Datos
	raw := map[string]any{
		"numero_cedula": d.NumeroCedula, "nombres": d.Nombres, "apellidos": d.Apellidos,
		"sexo": d.Sexo, "nacionalidad": d.Nacionalidad,
		"fecha_nacimiento": d.FechaNacimiento, "lugar_nacimiento": d.LugarNacimiento,
		"estado_civil": d.EstadoCivil, "padre": d.Padre, "madre": d.Madre,
		"conyuge":       d.Conyuge,
		"lugar_emision": d.LugarEmision, "fecha_emision": d.FechaEmision,
		"fecha_vencimiento": d.FechaVencimiento, "codigo_dactilar": d.CodigoDactilar,
		"instruccion": d.Instruccion,
	}

	groups := make([]groupView, len(groupTitles))
	for i, t := range groupTitles {
		groups[i].Title = t
	}
	for _, f := range fieldOrder {
		val, empty := displayValue(raw[f.Key])
		groups[f.Group].Rows = append(groups[f.Group].Rows, rowView{
			Key: f.Key, Label: f.Label, Value: val, Empty: empty,
		})
	}

	nombre := strings.TrimSpace(strings.Join([]string{valueOrBlank(d.Nombres), valueOrBlank(d.Apellidos)}, " "))
	view := resultView{
		Nombre:     nombre,
		Numero:     valueOrBlank(d.NumeroCedula),
		Formato:    formato,
		IA:         iaStatusText(r.IA),
		Groups:     groups,
		HasDiscrep: len(estandar.Discrepancias) > 0,
		JSON:       string(jsonBytes),
		JSONTitulo: jsonTitulo,
	}

	for _, d := range estandar.Discrepancias {
		dv := discrepancyView{
			Field:  fieldLabel(d.Campo),
			Source: sourceLabel(d.FuenteUsada),
			Value:  d.ValorUsado,
		}
		keys := make([]string, 0, len(d.Valores))
		for k := range d.Valores {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			dv.Values = append(dv.Values, kvView{Source: sourceLabel(k), Value: d.Valores[k]})
		}
		view.Discrepancies = append(view.Discrepancies, dv)
	}

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	if err := s.tmpl.ExecuteTemplate(w, "resultado.html", view); err != nil {
		s.debugf("error renderizando resultado: %v", err)
		http.Error(w, "error interno", http.StatusInternalServerError)
	}
}

func valueOrBlank(value any) string {
	text, empty := displayValue(value)
	if empty {
		return ""
	}
	return text
}

func displayValue(v any) (string, bool) {
	switch val := v.(type) {
	case nil:
		return "Sin dato", true
	case *string:
		if val == nil || strings.TrimSpace(*val) == "" {
			return "Sin dato", true
		}
		return *val, false
	case *bool:
		if val == nil {
			return "Sin dato", true
		}
		if *val {
			return "Sí", false
		}
		return "No", false
	default:
		return fmt.Sprint(val), false
	}
}

func fieldLabel(key string) string {
	if key == "" {
		return ""
	}
	if l, ok := fieldLabels[key]; ok {
		return l
	}
	return key
}

func sourceLabel(source string) string {
	switch source {
	case "":
		return ""
	case "ocr":
		return "OCR"
	case "mrz":
		return "MRZ"
	case "qr":
		return "QR / Registro Civil"
	case "ia":
		return "IA local"
	case "anverso":
		return "Anverso"
	case "reverso":
		return "Reverso"
	case "codigo_barras":
		return "Código de barras"
	case "web":
		return "Registro Civil"
	}
	return source
}

func iaStatusText(info *merge.AIInfo) string {
	if info == nil {
		return ""
	}
	if info.Ejecutado {
		n := len(info.Campos)
		return fmt.Sprintf("IA local: ejecutada (%s, modo %s, %d campo(s))", info.Modelo, info.Modo, n)
	}
	if info.Error != "" {
		return "IA local: no disponible (" + info.Error + ")"
	}
	if info.Omitido != "" {
		return "IA local: omitida (" + info.Omitido + ")"
	}
	return ""
}
