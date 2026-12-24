package webcheck

import (
	"testing"
	"time"
)

func TestParseText(t *testing.T) {
	page := `Información general del documento de identidad
Nombres:
JUAN CARLOS
Apellidos:
PEREZ LOPEZ
Fecha nacimiento:
01-02-1990
Condición de cedulado:
CIUDADANIA
Lugar de Expedición:
QUITO
Fecha de Expedición:
15-03-2020
Estado de documento:
El documento 123456789 se encuentra vigente.
`
	d := ParseText(page)
	if d.Nombres != "JUAN CARLOS" || d.Apellidos != "PEREZ LOPEZ" {
		t.Fatalf("nombres/apellidos inesperados: %+v", d)
	}
	if d.FechaNacimiento != "1990-02-01" || d.FechaExpedicion != "2020-03-15" {
		t.Fatalf("fechas inesperadas: %+v", d)
	}
	if d.Condicion != "CIUDADANIA" || d.LugarExpedicion != "QUITO" {
		t.Fatalf("condicion/lugar inesperados: %+v", d)
	}
	if d.Documento != "123456789" || d.EstadoDocumento != "VIGENTE" || d.Vigente == nil || !*d.Vigente {
		t.Fatalf("estado inesperado: %+v", d)
	}
}

func TestParseStateNoVigente(t *testing.T) {
	d := &Data{}
	parseState("El documento 123456789 no se encuentra vigente.", d)
	if d.Documento != "123456789" || d.EstadoDocumento != "NO VIGENTE" || d.Vigente == nil || *d.Vigente {
		t.Fatalf("estado inesperado: %+v", d)
	}
}

func TestValidateURL(t *testing.T) {
	if _, ok := ValidateURL("https://qr.registrocivil.gob.ec/qr?p=abc"); !ok {
		t.Fatal("URL oficial válida rechazada")
	}
	for _, bad := range []string{
		"http://qr.registrocivil.gob.ec/qr?p=abc",
		"https://evil.com/qr?p=abc",
		"https://registrocivil.gob.ec.evil.com/qr",
		"javascript:alert(1)",
	} {
		if _, ok := ValidateURL(bad); ok {
			t.Errorf("URL no oficial aceptada: %s", bad)
		}
	}
}

func TestConsultarURLNoOficialDevuelveCodigo(t *testing.T) {
	r := Consultar(t.Context(), "https://evil.example/qr?p=abc", time.Second)
	if r.OK || r.Codigo != CodigoURLNoOficial {
		t.Fatalf("resultado inesperado: %+v", r)
	}
}

func TestExtractEvalText(t *testing.T) {
	out := "### Result\n\"Nombres:\\nJUAN\\nApellidos:\\nPEREZ\"\n### Ran Playwright code\n```js\n...\n```"
	got := extractEvalText(out)
	want := "Nombres:\nJUAN\nApellidos:\nPEREZ"
	if got != want {
		t.Fatalf("got %q want %q", got, want)
	}
}
