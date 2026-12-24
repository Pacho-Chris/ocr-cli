package web

import (
	"bytes"
	"html/template"
	"image"
	"image/color"
	"image/png"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"ocr-cli/internal/merge"
)

func TestIndex(t *testing.T) {
	h := New(Config{})
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, quiero 200", rec.Code)
	}
	body := rec.Body.String()
	for _, want := range []string{
		`hx-post="/procesar"`,
		`id="calidad-anverso"`,
		`id="calidad-reverso"`,
		`hx-encoding="multipart/form-data"`,
		`src="/static/htmx.min.js"`,
		`name="anverso"`,
		`name="reverso"`,
		`name="formato"`,
		`value="azul" data-web="true" checked required>`,
		`value="amarilla" data-web="false" required>`,
		`value="guayaquil" data-web="false" required>`,
		`name="lado"`,
		`name="motor"`,
		`value="ia"`,
		`slot-quad`,
		`detect-status`,
		`data-side="anverso"`,
		`name="continuar_calidad"`,
		`name="anverso_quad"`,
		`name="reverso_quad"`,
		`id="crop-modal"`,
		`src="/static/app.js"`,
		`href="/static/app.css"`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("la página no contiene %q", want)
		}
	}
	for _, legacy := range []string{`name="sin_web"`, `name="solo_ocr"`, `name="forzar"`, `name="ia"`, `name="modo"`} {
		if strings.Contains(body, legacy) {
			t.Errorf("la página todavía contiene la opción anterior %q", legacy)
		}
	}
}

func TestIAStatusText(t *testing.T) {
	if got := iaStatusText(nil); got != "" {
		t.Fatalf("nil: %q", got)
	}
	if got := iaStatusText(&merge.AIInfo{Modo: "motor", Modelo: "glm-ocr", Ejecutado: true, Campos: []string{"nombres"}}); !strings.Contains(got, "ejecutada") || !strings.Contains(got, "motor") {
		t.Fatalf("ejecutada: %q", got)
	}
	if got := iaStatusText(&merge.AIInfo{Modo: "auto", Omitido: "campos suficientes"}); !strings.Contains(got, "omitida") {
		t.Fatalf("omitida: %q", got)
	}
}

func TestStaticAssets(t *testing.T) {
	h := New(Config{})
	for file, mime := range map[string]string{
		"htmx.min.js": "javascript", "app.js": "javascript",
		"app.css": "text/css", "crop.css": "text/css",
		"archivo.woff2": "font/woff2", "plex.woff2": "font/woff2",
	} {
		req := httptest.NewRequest(http.MethodGet, "/static/"+file, nil)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK || rec.Body.Len() == 0 {
			t.Errorf("%s: status %d, bytes %d", file, rec.Code, rec.Body.Len())
		}
		if ct := rec.Header().Get("Content-Type"); !strings.Contains(ct, mime) {
			t.Errorf("%s: Content-Type = %q", file, ct)
		}
	}
}

func TestResultHeading(t *testing.T) {
	s := &server{tmpl: template.Must(template.ParseFS(assets, "templates/*.html"))}
	for _, tc := range []struct {
		doc   merge.CedulaFinal
		title string
	}{
		{merge.CedulaFinal{Nombres: "Ana", Apellidos: "Pérez", NumeroCedula: "0000000001"}, "Ana Pérez"},
		{merge.CedulaFinal{Apellidos: "Pérez"}, "Pérez"},
		{merge.CedulaFinal{}, "Datos extraídos"},
	} {
		rec := httptest.NewRecorder()
		s.renderResult(rec, merge.Resultado{Cedula: tc.doc}, "json", "Azul")
		body := rec.Body.String()
		if !strings.Contains(body, "<h2>"+tc.title+"</h2>") {
			t.Errorf("falta el encabezado %q", tc.title)
		}
		if strings.Contains(body, `class="numero"`) != (tc.doc.NumeroCedula != "") {
			t.Error("visibilidad incorrecta del número de cédula")
		}
	}
}

func TestCrossOriginRejected(t *testing.T) {
	h := New(Config{})
	req := httptest.NewRequest(http.MethodPost, "/procesar", nil)
	req.Header.Set("Origin", "https://ejemplo.invalid")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusForbidden {
		t.Fatalf("status = %d, quiero 403", rec.Code)
	}
}

func TestMissingFilesShowsError(t *testing.T) {
	h := New(Config{})
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	_ = mw.WriteField("formato", "azul")
	_ = mw.Close()

	req := httptest.NewRequest(http.MethodPost, "/procesar", &buf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, quiero 200 para que htmx intercambie el fragmento", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "Falta la imagen del anverso") {
		t.Errorf("cuerpo inesperado: %s", rec.Body.String())
	}
}

func TestMissingFormatShowsError(t *testing.T) {
	h := New(Config{})
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	_ = mw.Close()

	req := httptest.NewRequest(http.MethodPost, "/procesar", &buf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, quiero 200", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "se requiere indicar el formato") {
		t.Errorf("cuerpo inesperado: %s", rec.Body.String())
	}
}

func TestCalidadEndpoint(t *testing.T) {
	var imgBuf bytes.Buffer
	img := image.NewRGBA(image.Rect(0, 0, 100, 80))
	for y := 0; y < 80; y++ {
		for x := 0; x < 100; x++ {
			img.Set(x, y, color.RGBA{R: 120, G: 130, B: 140, A: 255})
		}
	}
	if err := png.Encode(&imgBuf, img); err != nil {
		t.Fatal(err)
	}

	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	part, err := mw.CreateFormFile("archivo", "chica.png")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := part.Write(imgBuf.Bytes()); err != nil {
		t.Fatal(err)
	}
	_ = mw.Close()

	h := New(Config{})
	req := httptest.NewRequest(http.MethodPost, "/calidad", &body)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, quiero 200", rec.Code)
	}
	out := rec.Body.String()
	for _, want := range []string{"La imagen no cumple los requisitos", "resolución insuficiente", "Acercate"} {
		if !strings.Contains(out, want) {
			t.Errorf("la respuesta de calidad no contiene %q: %s", want, out)
		}
	}
}

func TestCalidadMissingFile(t *testing.T) {
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	_ = mw.Close()

	h := New(Config{})
	req := httptest.NewRequest(http.MethodPost, "/calidad", &body)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, quiero 200", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "No se recibió ninguna imagen") {
		t.Errorf("cuerpo inesperado: %s", rec.Body.String())
	}
}

func TestUnknownFormatShowsError(t *testing.T) {
	h := New(Config{})
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	_ = mw.WriteField("formato", "inexistente")
	_ = mw.Close()

	req := httptest.NewRequest(http.MethodPost, "/procesar", &buf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, quiero 200", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "formato de cédula no disponible") {
		t.Errorf("cuerpo inesperado: %s", rec.Body.String())
	}
}

func TestProcesarNuevasOpciones(t *testing.T) {
	cases := []struct {
		fields map[string]string
		want   string
	}{
		{map[string]string{"formato": "azul", "lado": "arriba"}, "Valor de lado inválido"},
		{map[string]string{"formato": "azul", "motor": "magia"}, "Motor de lectura inválido"},
		{map[string]string{"formato": "azul", "modo": "xml"}, "Modo de salida inválido"},
		{map[string]string{"formato": "azul", "lado": "reverso"}, "Falta la imagen del reverso"},
		{map[string]string{"formato": "azul", "lado": "anverso"}, "Falta la imagen del anverso"},
	}
	for _, tc := range cases {
		h := New(Config{})
		var buf bytes.Buffer
		mw := multipart.NewWriter(&buf)
		for k, v := range tc.fields {
			_ = mw.WriteField(k, v)
		}
		_ = mw.Close()
		req := httptest.NewRequest(http.MethodPost, "/procesar", &buf)
		req.Header.Set("Content-Type", mw.FormDataContentType())
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), tc.want) {
			t.Errorf("campos=%v status=%d cuerpo=%q, quiero %q", tc.fields, rec.Code, rec.Body.String(), tc.want)
		}
	}
}

func TestParseQuadForm(t *testing.T) {
	if q := parseQuadForm(""); q != nil {
		t.Errorf("vacío debe ser nil: %v", q)
	}
	if q := parseQuadForm("basura"); q != nil {
		t.Errorf("inválido debe ser nil: %v", q)
	}
	if q := parseQuadForm("[[0,0],[1,0],[1,1],[0,1]]"); q == nil || q[2][0] != 1 || q[2][1] != 1 {
		t.Errorf("quad válido mal parseado: %v", q)
	}
	if q := parseQuadForm("[[0,0],[1.2,0],[1,1],[0,1]]"); q != nil {
		t.Errorf("fuera de rango debe ser nil: %v", q)
	}
}

func TestDetectarEndpoint(t *testing.T) {
	var imgBuf bytes.Buffer
	img := image.NewRGBA(image.Rect(0, 0, 200, 120))
	for y := 0; y < 120; y++ {
		for x := 0; x < 200; x++ {
			img.Set(x, y, color.RGBA{R: 20, G: 20, B: 20, A: 255})
		}
	}
	if err := png.Encode(&imgBuf, img); err != nil {
		t.Fatal(err)
	}
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	part, err := mw.CreateFormFile("archivo", "oscura.png")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := part.Write(imgBuf.Bytes()); err != nil {
		t.Fatal(err)
	}
	_ = mw.Close()

	h := New(Config{})
	req := httptest.NewRequest(http.MethodPost, "/detectar", &body)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, quiero 200: %s", rec.Code, rec.Body.String())
	}
	if ct := rec.Header().Get("Content-Type"); !strings.Contains(ct, "application/json") {
		t.Errorf("Content-Type = %q", ct)
	}
	if !strings.Contains(rec.Body.String(), `"quad"`) ||
		!strings.Contains(rec.Body.String(), `"detectada"`) ||
		!strings.Contains(rec.Body.String(), `"metodo"`) {
		t.Errorf("respuesta inesperada: %s", rec.Body.String())
	}
}

func TestFormHelpers(t *testing.T) {
	if !isChecked("on") || !isChecked("true") || isChecked("") || isChecked("off") {
		t.Error("isChecked no reconoce los valores esperados")
	}
	if got := formTimeout("60"); got != 60*time.Second {
		t.Errorf("formTimeout(60) = %v", got)
	}
	if got := formTimeout("999"); got != 30*time.Second {
		t.Errorf("formTimeout fuera de rango = %v, quiero 30s", got)
	}
	if got := formTimeout("basura"); got != 30*time.Second {
		t.Errorf("formTimeout inválido = %v, quiero 30s", got)
	}
}
