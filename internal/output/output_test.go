package output

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"

	"ocr-cli/internal/merge"
	"ocr-cli/internal/quality"
	"ocr-cli/internal/webcheck"
)

func fixtureResultado() merge.Resultado {
	return merge.Resultado{
		Cedula: merge.CedulaFinal{
			NumeroCedula:     "0000000000",
			Nombres:          "NOMBRES DE EJEMPLO",
			Apellidos:        "APELLIDOS DE EJEMPLO",
			Sexo:             "HOMBRE",
			Nacionalidad:     "ECUATORIANA",
			FechaNacimiento:  "2000-01-01",
			LugarNacimiento:  "AZUAY CUENCA",
			EstadoCivil:      "SOLTERO",
			Padre:            "PADRE DE EJEMPLO",
			Madre:            "MADRE DE EJEMPLO",
			Conyuge:          "CONYUGE DE EJEMPLO",
			LugarEmision:     "CUENCA",
			FechaEmision:     "2020-01-01",
			FechaVencimiento: "2030-01-01",
			CodigoDactilar:   "A1234B5678",
			Instruccion:      "SUPERIOR",
		},
		Discrepancias: []merge.Discrepancia{{
			Campo:       "nombres",
			FuenteUsada: "qr",
			ValorUsado:  "NOMBRES DE EJEMPLO",
			Valores: map[string]string{
				"ocr": "NOMBRES DE EJEMPL0",
				"mrz": "NOMBRES DE EJEMPLO",
				"qr":  "NOMBRES DE EJEMPLO",
			},
		}},
		Procedencia: map[string]string{"nombres": "qr", "numero_cedula": "ocr"},
		Calidad: map[string]quality.Metrics{
			"anverso": {Ancho: 3000, Alto: 1893, Nitidez: 1000.5, Brillo: 220, Apto: true},
		},
		Web: &webcheck.Result{
			Consultado: true,
			URL:        "https://qr.registrocivil.gob.ec/qr?token=SECRETO",
			OK:         true,
			Datos: &webcheck.Data{
				Nombres:         "NOMBRES DE EJEMPLO",
				Apellidos:       "APELLIDOS DE EJEMPLO",
				FechaNacimiento: "2000-01-01",
				Condicion:       "CIUDADANIA",
				LugarExpedicion: "CUENCA",
				FechaExpedicion: "2020-01-01",
				Documento:       "000000000",
				EstadoDocumento: "VIGENTE",
			},
		},
		MRZChecks: 3,
		Mensajes:  []string{"mensaje interno"},
	}
}

func marshal(t *testing.T, v any) []byte {
	t.Helper()
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		t.Fatalf("json.Marshal: %v", err)
	}
	return b
}

func TestEstandarContratoGolden(t *testing.T) {
	got := marshal(t, Estandar(fixtureResultado()))
	wantBytes, err := os.ReadFile(filepath.Join("testdata", "cedula_v1.json"))
	if err != nil {
		t.Fatalf("leer golden: %v", err)
	}
	var gotAny, wantAny any
	if err := json.Unmarshal(got, &gotAny); err != nil {
		t.Fatalf("unmarshal got: %v", err)
	}
	if err := json.Unmarshal(wantBytes, &wantAny); err != nil {
		t.Fatalf("unmarshal golden: %v", err)
	}
	if !reflect.DeepEqual(gotAny, wantAny) {
		t.Errorf("la salida estándar no coincide con el golden.\n--- got ---\n%s\n--- want ---\n%s", got, wantBytes)
	}
}

func TestEstandarClavesNullYArrays(t *testing.T) {
	r := merge.Resultado{
		Cedula: merge.CedulaFinal{Nombres: "NOMBRE"},
	}
	b := marshal(t, Estandar(r))
	var doc map[string]any
	if err := json.Unmarshal(b, &doc); err != nil {
		t.Fatal(err)
	}
	datos := doc["datos"].(map[string]any)
	if len(datos) != 16 {
		t.Errorf("datos debe tener las 16 claves siempre presentes, tiene %d", len(datos))
	}
	if datos["nombres"] != "NOMBRE" {
		t.Errorf("nombres=%v", datos["nombres"])
	}
	if v, ok := datos["apellidos"]; !ok || v != nil {
		t.Errorf("apellidos debe estar presente como null: %v (ok=%v)", v, ok)
	}
	if _, ok := doc["discrepancias"].([]any); !ok {
		t.Errorf("discrepancias debe ser un array, es %T", doc["discrepancias"])
	}
	if _, ok := doc["verificacion"]; ok {
		t.Errorf("la salida estándar no debe incluir verificacion")
	}
	s := string(b)
	for _, forbidden := range []string{`"url"`, `SECRETO`, `"lugar_expedicion"`, `"fecha_expedicion"`, `"vigente"`, `"confiable"`, `"estado"`} {
		if strings.Contains(s, forbidden) {
			t.Errorf("la salida estándar no debe contener %s:\n%s", forbidden, s)
		}
	}
}

func TestSoloDatosEnvelopeMinimo(t *testing.T) {
	b := marshal(t, SoloDatosDe(fixtureResultado()))
	var doc map[string]any
	if err := json.Unmarshal(b, &doc); err != nil {
		t.Fatal(err)
	}
	if len(doc) != 3 {
		t.Fatalf("solo-datos debe tener version, tipo y datos; tiene %v", doc)
	}
	for _, key := range []string{"version", "tipo", "datos"} {
		if _, ok := doc[key]; !ok {
			t.Errorf("falta %s", key)
		}
	}
	if _, ok := doc["discrepancias"]; ok {
		t.Error("solo-datos no debe incluir discrepancias")
	}
}

func TestDetalladoIncluyeDiagnosticoSinURL(t *testing.T) {
	b := marshal(t, Detallado(fixtureResultado()))
	var doc map[string]any
	if err := json.Unmarshal(b, &doc); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"version", "tipo", "datos", "discrepancias", "diagnostico"} {
		if _, ok := doc[key]; !ok {
			t.Errorf("falta %s en detallado", key)
		}
	}
	diag := doc["diagnostico"].(map[string]any)
	for _, key := range []string{"calidad", "procedencia", "web", "mrz_checks", "mensajes"} {
		if _, ok := diag[key]; !ok {
			t.Errorf("falta diagnostico.%s", key)
		}
	}
	web := diag["web"].(map[string]any)
	if _, ok := web["url"]; ok {
		t.Error("diagnostico.web no debe exponer la URL")
	}
	datosWeb := web["datos"].(map[string]any)
	if _, ok := datosWeb["lugar_emision"]; !ok {
		t.Error("diagnostico.web.datos debe usar lugar_emision")
	}
	if _, ok := datosWeb["fecha_emision"]; !ok {
		t.Error("diagnostico.web.datos debe usar fecha_emision")
	}
	for _, forbidden := range []string{"SECRETO", `"url"`, `"lugar_expedicion"`, `"fecha_expedicion"`} {
		if strings.Contains(string(b), forbidden) {
			t.Errorf("detallado no debe contener %s", forbidden)
		}
	}
}

func TestDetalladoWebNullYListas(t *testing.T) {
	r := merge.Resultado{}
	b := marshal(t, Detallado(r))
	var doc map[string]any
	if err := json.Unmarshal(b, &doc); err != nil {
		t.Fatal(err)
	}
	diag := doc["diagnostico"].(map[string]any)
	if diag["web"] != nil {
		t.Errorf("diagnostico.web debe ser null si no hubo web: %v", diag["web"])
	}
	if _, ok := diag["mensajes"].([]any); !ok {
		t.Errorf("mensajes debe ser array: %T", diag["mensajes"])
	}
}

func TestSchemaSincronizadoConDatos(t *testing.T) {
	schemaBytes, err := os.ReadFile(filepath.Join("..", "..", "schema", "cedula-v1.schema.json"))
	if err != nil {
		t.Fatalf("leer schema: %v", err)
	}
	var schema map[string]any
	if err := json.Unmarshal(schemaBytes, &schema); err != nil {
		t.Fatalf("schema JSON inválido: %v", err)
	}
	// Campos requeridos de datos deben coincidir con los tags de Datos.
	want := []string{}
	typ := reflect.TypeOf(Datos{})
	for i := 0; i < typ.NumField(); i++ {
		tag := strings.Split(typ.Field(i).Tag.Get("json"), ",")[0]
		want = append(want, tag)
	}
	gotAny := schema["$defs"].(map[string]any)["datos"].(map[string]any)["required"].([]any)
	got := make([]string, 0, len(gotAny))
	for _, v := range gotAny {
		got = append(got, v.(string))
	}
	sort.Strings(want)
	sort.Strings(got)
	if !reflect.DeepEqual(got, want) {
		t.Errorf("required de datos en schema no coincide con Datos.\nschema=%v\nstruct=%v", got, want)
	}
	topRequired := schema["required"].([]any)
	top := make([]string, 0, len(topRequired))
	for _, v := range topRequired {
		top = append(top, v.(string))
	}
	sort.Strings(top)
	wantTop := []string{"datos", "discrepancias", "tipo", "version"}
	if !reflect.DeepEqual(top, wantTop) {
		t.Errorf("required superior del schema = %v, quiero %v", top, wantTop)
	}
}
