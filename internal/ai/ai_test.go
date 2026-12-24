package ai

import (
	"context"
	"encoding/json"
	"image"
	"image/color"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"ocr-cli/internal/cedula"
	"ocr-cli/internal/format"
	"ocr-cli/internal/format/amarilla"
	"ocr-cli/internal/format/azul"
	"ocr-cli/internal/format/guayaquil"
	"ocr-cli/internal/merge"
)

func testImage() image.Image {
	img := image.NewRGBA(image.Rect(0, 0, 1000, 629))
	for y := 0; y < 629; y++ {
		for x := 0; x < 1000; x++ {
			img.SetRGBA(x, y, color.RGBA{R: 240, G: 245, B: 250, A: 255})
		}
	}
	return img
}

func testSources() []Source {
	rect := [4]float64{0.2, 0.2, 0.8, 0.3}
	return []Source{{
		Image: testImage(),
		Regions: []format.AIRegion{
			{Field: "apellidos", Rect: rect},
			{Field: "nombres", Rect: rect},
			{Field: "lugar_nacimiento", Rect: rect},
			{Field: "padre", Rect: rect},
			{Field: "madre", Rect: rect},
		},
	}}
}

func TestComposeAndParse(t *testing.T) {
	img, present, err := Compose(testSources(), namesGroup())
	if err != nil {
		t.Fatal(err)
	}
	if img == nil || img.Bounds().Dx() < 100 || img.Bounds().Dy() < 100 {
		t.Fatalf("imagen compuesta inesperada: %v", img.Bounds())
	}
	if len(present) != 5 {
		t.Fatalf("campos presentes=%v, quiero 5", present)
	}
	parsed := Parse("APELLIDOS\nPEREZ\nLOPEZ\nNOMBRES\nJUAN CARLOS\nLUGAR Y FECHA DE EMISION\nCUENCA 01 ENE 2020\n")
	if parsed["apellidos"] != "PEREZ LOPEZ" || parsed["nombres"] != "JUAN CARLOS" {
		t.Fatalf("parseo inesperado: %+v", parsed)
	}
	if parsed["lugar_fecha_emision"] != "CUENCA 01 ENE 2020" {
		t.Fatalf("no reconoció lugar_fecha_emision: %+v", parsed)
	}
	parsed = Parse("APELIDOS\nCONDICIÓN CIUDADANÍA\nPEREZ\nLOPEZ\nNOMBRES\nJUAN CARLOS\nTIPO SANGRE O+\n")
	if parsed["apellidos"] != "PEREZ LOPEZ" || parsed["nombres"] != "JUAN CARLOS" {
		t.Fatalf("variantes de etiqueta: %+v", parsed)
	}
	if got := normalizeAIField("tipo_sangre", parsed["tipo_sangre"]); got["tipo_sangre"] != "O+" {
		t.Fatalf("tipo de sangre: parsed=%q normalized=%v", parsed["tipo_sangre"], got)
	}
}

func TestNormalizeAIFields(t *testing.T) {
	got := normalizeAIField("lugar_fecha_emision", "CUENCA 01 ENE 2020")
	if got["lugar_emision"] != "CUENCA" || got["fecha_emision"] != "2020-01-01" {
		t.Fatalf("lugar_fecha_emision: %+v", got)
	}
	if got := normalizeAIField("nui", "NUI.3090000021"); got["nui"] != "3090000021" {
		t.Fatalf("nui: %+v", got)
	}
	if got := normalizeAIField("fecha_nacimiento", "01 SEP 2000"); got["fecha_nacimiento"] != "2000-09-01" {
		t.Fatalf("fecha: %+v", got)
	}
	if got := normalizeAIField("nui", "3090000022"); got != nil {
		t.Fatalf("NUI inválido aceptado: %+v", got)
	}
	if got := normalizeAIField("lugar_emision", "CATAMBE"); got["lugar_emision"] != "CAYAMBE" {
		t.Fatalf("lugar_emision IA no corregido: %+v", got)
	}
	if got := normalizeAIField("conyuge", "LOPEZ RUIZ ANA MARIA"); got["conyuge"] != "LOPEZ RUIZ ANA MARIA" {
		t.Fatalf("cónyuge IA inesperado: %+v", got)
	}
	if got := normalizeAIField("conyuge", "SI LOPEZ RUIZ ANA MARIA"); got["conyuge"] != "LOPEZ RUIZ ANA MARIA" {
		t.Fatalf("cónyuge IA con ruido inesperado: %+v", got)
	}
}

func fakeOllama(t *testing.T, response string, calls *int32) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/generate" {
			atomic.AddInt32(calls, 1)
			var req ollamaGenerateRequest
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				t.Errorf("payload inválido: %v", err)
			}
			if req.Model != "glm-ocr:latest" || len(req.Images) != 1 || req.Stream {
				t.Errorf("solicitud inesperada: %+v", req)
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"response": response, "total_duration": int64(1000000), "prompt_eval_count": 10, "eval_count": 5,
			})
			return
		}
		http.NotFound(w, r)
	}))
}

func TestEnhanceMotorComposesFields(t *testing.T) {
	var calls int32
	response := "APELLIDOS\nPEREZ LOPEZ\nNOMBRES\nJUAN CARLOS\nSEXO\nMUJER\nESTADO CIVIL\nSOLTERO\nAPELLIDOS Y NOMBRES DEL PADRE\nPEREZ ROJAS LUIS DE LEON\n"
	srv := fakeOllama(t, response, &calls)
	defer srv.Close()
	rect := [4]float64{0.2, 0.2, 0.8, 0.3}
	out := Enhance(context.Background(), Request{
		Options: Options{Mode: ModeMotor, URL: srv.URL, Model: "glm-ocr:latest", Timeout: 5000000000},
		Sources: []Source{
			{Side: "anverso", Image: testImage(),
				Regions: []format.AIRegion{
					{Field: "apellidos", Rect: rect}, {Field: "nombres", Rect: rect}, {Field: "sexo", Rect: rect},
				},
				ExpectedFields: []string{"apellidos", "nombres", "sexo"}},
			{Side: "reverso", Image: testImage(),
				Regions:        []format.AIRegion{{Field: "estado_civil", Rect: rect}, {Field: "padre", Rect: rect}},
				ExpectedFields: []string{"estado_civil", "padre"}},
		},
	})
	if !out.Info.Ejecutado || atomic.LoadInt32(&calls) != 1 || out.Info.Receta != motorCompositeRecipe {
		t.Fatalf("motor no ejecutó una sola composición: %+v calls=%d", out.Info, calls)
	}
	if out.Anverso["apellidos"] != "PEREZ LOPEZ" || out.Anverso["nombres"] != "JUAN CARLOS" {
		t.Fatalf("campos anverso inesperados: %v", out.Anverso)
	}
	if out.Anverso["sexo"] != "MUJER" {
		t.Fatalf("sexo IA inesperado: %v", out.Anverso)
	}
	if out.Reverso["estado_civil"] != "SOLTERA" || out.Reverso["padre"] == "" {
		t.Fatalf("campos reverso inesperados: %v", out.Reverso)
	}
}

func TestEnhanceMotorFallsBackOnIncompleteRegions(t *testing.T) {
	var calls int32
	srv := fakeOllama(t, "APELLIDOS\nPEREZ LOPEZ\n", &calls)
	defer srv.Close()
	rect := [4]float64{0.2, 0.2, 0.8, 0.3}
	out := Enhance(context.Background(), Request{
		Options: Options{Mode: ModeMotor, URL: srv.URL, Model: "glm-ocr:latest", Timeout: 5000000000},
		Sources: []Source{{
			Side: "anverso", Image: testImage(),
			Regions:        []format.AIRegion{{Field: "apellidos", Rect: rect}},
			ExpectedFields: []string{"apellidos", "nombres"},
		}},
	})
	if !out.Info.Ejecutado || atomic.LoadInt32(&calls) != 1 || out.Info.Receta != motorFullRecipe {
		t.Fatalf("debí usar tarjeta completa con regiones incompletas: %+v calls=%d", out.Info, calls)
	}
	if len(out.Avisos) == 0 || !strings.Contains(out.Avisos[0], "recortes incompleta") {
		t.Fatalf("aviso de respaldo ausente: %v", out.Avisos)
	}
}

func TestEnhanceMotorLowQualityUsesFullCard(t *testing.T) {
	var calls int32
	response := "APELLIDOS Y NOMBRES\nTORRES LUNA\nANA ELENA\nSEXO\nMUJER\nESTADO CIVIL\nSOLTERO\nLUGAR DE NACIMIENTO\nGUAYAS MILAGRO\nINSTRUCCION PROFESION OCUPACION\nBASICA ESTUDIANTE A00000000\n"
	srv := fakeOllama(t, response, &calls)
	defer srv.Close()
	out := Enhance(context.Background(), Request{
		Options: Options{Mode: ModeMotor, URL: srv.URL, Model: "glm-ocr:latest", Timeout: 5000000000},
		Sources: []Source{{Side: "anverso", Image: testImage(), LowQuality: true}},
	})
	if !out.Info.Ejecutado || atomic.LoadInt32(&calls) != 1 || out.Info.Receta != motorFullRecipe {
		t.Fatalf("foto de baja calidad debió usar tarjeta completa: %+v calls=%d", out.Info, calls)
	}
	if out.Anverso["apellidos"] != "TORRES LUNA" || out.Anverso["nombres"] != "ANA ELENA" {
		t.Fatalf("nombres mal separados: %v", out.Anverso)
	}
	if out.Anverso["sexo"] != "MUJER" || out.Anverso["estado_civil"] != "SOLTERA" {
		t.Fatalf("sexo/estado civil inesperados: %v", out.Anverso)
	}
	if out.Anverso["lugar_nacimiento"] != "GUAYAS MILAGRO" || out.Anverso["instruccion"] != "BASICA" {
		t.Fatalf("lugar/instrucción inesperados: %v", out.Anverso)
	}
}

func TestEnhanceMotorCompactInsufficientFallsBack(t *testing.T) {
	var calls int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/generate" {
			http.NotFound(w, r)
			return
		}
		n := atomic.AddInt32(&calls, 1)
		response := "APELLIDOS\nEQUIVOCADO\n"
		if n >= 2 {
			response = "APELLIDOS Y NOMBRES\nTORRES LUNA\nANA ELENA\n"
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"response": response, "total_duration": int64(1000000), "prompt_eval_count": 10, "eval_count": 5,
		})
	}))
	defer srv.Close()
	rect := [4]float64{0.2, 0.2, 0.8, 0.3}
	out := Enhance(context.Background(), Request{
		Options: Options{Mode: ModeMotor, URL: srv.URL, Timeout: 5000000000},
		Sources: []Source{{
			Side: "anverso", Image: testImage(),
			Regions: []format.AIRegion{
				{Field: "apellidos", Rect: rect},
				{Field: "nombres", Rect: rect},
			},
			ExpectedFields: []string{"apellidos", "nombres"},
		}},
	})
	if !out.Info.Ejecutado || atomic.LoadInt32(&calls) != 2 || out.Info.Receta != motorFullRecipe {
		t.Fatalf("debí reintentar con tarjeta completa: %+v calls=%d", out.Info, calls)
	}
	if out.Anverso["apellidos"] != "TORRES LUNA" || out.Anverso["nombres"] != "ANA ELENA" {
		t.Fatalf("nombres del respaldo inesperados: %v", out.Anverso)
	}
	if len(out.Avisos) == 0 || !strings.Contains(out.Avisos[len(out.Avisos)-1], "insuficiente") {
		t.Fatalf("aviso de respaldo ausente: %v", out.Avisos)
	}
}

func TestParseCombinedLabelsDoNotLeak(t *testing.T) {
	parsed := Parse("APELLIDOS Y NOMBRES\nTORRES LUNA\nANA ELENA\nESTADO CIVIL\nSOLTERO\nPROFESION / OCUPACION\nINGENIERO\n")
	if parsed["apellidos"] != "TORRES LUNA" || parsed["nombres"] != "ANA ELENA" {
		t.Fatalf("etiqueta compuesta mal separada: %+v", parsed)
	}
	if parsed["estado_civil"] != "SOLTERO" || parsed["profesion"] != "INGENIERO" {
		t.Fatalf("parseo inesperado: %+v", parsed)
	}
	parsed = Parse("APELLIDOS Y NOMBRES DEL CÓNYUGE O CONVIVIENTE\nLOPEZ RUIZ ANA MARIA\nLUGAR Y FECHA DE EMISIÓN\nQUITO 01 JUN 2020\n")
	if parsed["conyuge"] != "LOPEZ RUIZ ANA MARIA" || parsed["lugar_fecha_emision"] != "QUITO 01 JUN 2020" {
		t.Fatalf("cónyuge mal parseado: %+v", parsed)
	}
}

func TestInvalidAIValuesRejected(t *testing.T) {
	cases := []struct{ field, raw, want string }{
		{"estado_civil", "SOLTERO NO 309000001 3", ""},
		{"estado_civil", "SOLTERO", "SOLTERO"},
		{"instruccion", "PROFESION OCCUPACION BASICA ESTUDIANTE A00000000", "BASICA"},
		{"instruccion", "PROFESION OCUPACION ALGO RARO", ""},
		{"instruccion", "BASICA", "BASICA"},
		{"instruccion", "SUPERIOR", "SUPERIOR"},
		{"apellidos", "Y NOMBRES TORRES LUNA ANA ELENA", ""},
		{"nombres", "MIGUEL ANGEL", "MIGUEL ANGEL"},
		{"numero_cedula", "309000001-3", "3090000013"},
	}
	for _, tc := range cases {
		got := normalizeAIField(tc.field, tc.raw)
		if tc.want == "" {
			if len(got) != 0 {
				t.Errorf("%s=%q debió rechazarse, got=%v", tc.field, tc.raw, got)
			}
			continue
		}
		if got[tc.field] != tc.want {
			t.Errorf("%s=%q => %v, quiero %q", tc.field, tc.raw, got, tc.want)
		}
	}
}

func TestInvalidAIDoesNotOverrideOCR(t *testing.T) {
	var calls int32
	srv := fakeOllama(t, "ESTADO CIVIL\nSOLTERO NO 309000001 3\n", &calls)
	defer srv.Close()
	rect := [4]float64{0.2, 0.2, 0.8, 0.3}
	out := Enhance(context.Background(), Request{
		Options: Options{Mode: ModeMotor, URL: srv.URL, Timeout: 5000000000},
		Sources: []Source{{
			Side: "reverso", Image: testImage(),
			Regions:        []format.AIRegion{{Field: "estado_civil", Rect: rect}},
			ExpectedFields: []string{"estado_civil"},
		}},
	})
	res := merge.Build(merge.Entrada{
		Reverso:   &cedula.Reverso{EstadoCivil: "SOLTERO"},
		AIReverso: out.Reverso,
	})
	if res.Cedula.EstadoCivil != "SOLTERO" || len(res.Discrepancias) != 0 {
		t.Fatalf("IA inválida afectó el resultado: %+v discrepancias=%+v", res.Cedula, res.Discrepancias)
	}
}

func TestProfilesAIRegionsComplete(t *testing.T) {
	for _, p := range []format.Profile{azul.Profile, amarilla.Profile, guayaquil.Profile} {
		for _, side := range []struct {
			name    string
			fields  []string
			regions []format.AIRegion
		}{
			{"anverso", p.AnversoAIFields, p.AnversoAIRegions},
			{"reverso", p.ReversoAIFields, p.ReversoAIRegions},
		} {
			have := make(map[string]bool, len(side.regions))
			for _, r := range side.regions {
				have[r.Field] = true
			}
			for _, f := range side.fields {
				if !have[f] {
					t.Errorf("%s/%s: falta región IA para %s", p.ID, side.name, f)
				}
			}
		}
	}
}

func TestEnhanceNamesAndFallback(t *testing.T) {
	var calls int32
	response := "APELLIDOS\nPEREZ\nLOPEZ\nNOMBRES\nJUAN CARLOS\nLUGAR DE NACIMIENTO\nAZUAY CUENCA\nCENTRO\nAPELLIDOS Y NOMBRES DEL PADRE\nPEREZ ROJAS LUIS DE LEON\nAPELLIDOS Y NOMBRES DE LA MADRE\nLOPEZ RUIZ ANA MARIA\n"
	srv := fakeOllama(t, response, &calls)
	defer srv.Close()
	out := Enhance(context.Background(), Request{
		Options: Options{Mode: ModeNombres, URL: srv.URL, Model: "glm-ocr:latest", Timeout: 5000000000},
		Sources: testSources(),
	})
	if !out.Info.Ejecutado || atomic.LoadInt32(&calls) != 1 {
		t.Fatalf("no se ejecutó la IA: %+v calls=%d", out.Info, calls)
	}
	if out.Anverso["apellidos"] != "PEREZ LOPEZ" || out.Reverso["padre"] == "" || out.Reverso["madre"] == "" {
		t.Fatalf("campos IA inesperados: anv=%v rev=%v", out.Anverso, out.Reverso)
	}
	if len(out.Info.Campos) != 5 {
		t.Fatalf("campos info=%v", out.Info.Campos)
	}

	srv.Close() // el servidor ya no responde: debe degradar sin invalidar el OCR
	fallback := Enhance(context.Background(), Request{
		Options: Options{Mode: ModeNombres, URL: srv.URL, Timeout: 200000000},
		Sources: testSources(),
	})
	if fallback.Anverso != nil || fallback.Reverso != nil || fallback.Info.Error == "" || len(fallback.Avisos) == 0 {
		t.Fatalf("fallback inesperado: %+v", fallback)
	}
}

func TestEnhanceAutoSkipsAndAppliesOnlyNeeded(t *testing.T) {
	var calls int32
	srv := fakeOllama(t, "NOMBRES\nNUEVO NOMBRE\nAPELLIDOS\nNUEVOS APELLIDOS\n", &calls)
	defer srv.Close()
	anv := &cedula.Anverso{Apellidos: "PEREZ", Nombres: "JUAN", LugarNacimiento: "QUITO"}
	rev := &cedula.Reverso{Padre: "PADRE", Madre: "MADRE"}
	confA := map[string]float64{"apellidos": 90, "nombres": 50, "lugar_nacimiento": 90}
	confR := map[string]float64{"padre": 90, "madre": 90}
	out := Enhance(context.Background(), Request{
		Options: Options{Mode: ModeAuto, URL: srv.URL, Timeout: 5000000000},
		Sources: testSources(), Anverso: anv, Reverso: rev,
		ConfianzaAnverso: confA, ConfianzaReverso: confR,
	})
	if out.Anverso["nombres"] != "NUEVO NOMBRE" || out.Anverso["apellidos"] != "" || out.Reverso != nil {
		t.Fatalf("auto aplicó campos no necesarios: anv=%v rev=%v", out.Anverso, out.Reverso)
	}
	// Con todo confiable no debe convocar al modelo.
	srv.Close()
	skipped := Enhance(context.Background(), Request{
		Options: Options{Mode: ModeAuto, URL: srv.URL, Timeout: 100000000},
		Sources: testSources(), Anverso: anv, Reverso: rev,
		ConfianzaAnverso: map[string]float64{"apellidos": 90, "nombres": 90, "lugar_nacimiento": 90},
		ConfianzaReverso: confR,
	})
	if skipped.Info.Ejecutado || skipped.Info.Omitido == "" {
		t.Fatalf("auto no omitió: %+v", skipped.Info)
	}
	if strings.Contains(skipped.Info.Modelo, "http") {
		t.Fatal("modelo contaminado")
	}
}

func TestClientStatus(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/version":
			_, _ = w.Write([]byte(`{"version":"0.40.25"}`))
		case "/api/tags":
			_, _ = w.Write([]byte(`{"models":[{"name":"glm-ocr:latest","digest":"abc","size":123}]}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	st := NewClient(Options{URL: srv.URL}).Status(context.Background())
	if !st.Disponible || st.Version != "0.40.25" || st.Digest != "abc" || st.Tamano != 123 {
		t.Fatalf("status inesperado: %+v", st)
	}
}
