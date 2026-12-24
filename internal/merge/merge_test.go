package merge

import (
	"testing"
	"time"

	"ocr-cli/internal/cedula"
	"ocr-cli/internal/quality"
	"ocr-cli/internal/webcheck"
)

func baseInput() Entrada {
	return Entrada{
		Anverso: &cedula.Anverso{
			Apellidos:        "PEREZ LOPEZ",
			Nombres:          "JUAN CARL", // error OCR simulado
			Nacionalidad:     "ECUATORIANA",
			FechaNacimiento:  "1990-02-01",
			LugarNacimiento:  "PICHINCHA QUITO",
			Sexo:             "HOMBRE",
			NumeroDocumento:  "123456789",
			FechaVencimiento: "2030-03-15",
			NUI:              "3090000021",
		},
		Reverso: &cedula.Reverso{
			EstadoCivil:    "SOLTERO",
			LugarEmision:   "QUITO",
			FechaEmision:   "2020-03-15",
			CodigoDactilar: "A1234B5678",
			TipoSangre:     "O+",
			Donante:        "NO DONANTE",
			Padre:          "PADRE UNO",
			Madre:          "MADRE DOS",
			Instruccion:    "SUPERIOR",
			MRZ: &cedula.MRZData{
				Documento:        "123456789",
				NUI:              "3090000021",
				FechaNacimiento:  "1990-02-01",
				Sexo:             "HOMBRE",
				FechaVencimiento: "2030-03-15",
				Nacionalidad:     "ECU",
				Apellidos:        "PEREZ LOPEZ",
				Nombres:          "JUAN CARLOS",
				Checks:           3,
			},
		},
		Web: &webcheck.Result{
			Consultado: true,
			OK:         true,
			Datos: &webcheck.Data{
				Nombres:         "JUAN CARLOS",
				Apellidos:       "PEREZ LOPEZ",
				FechaNacimiento: "1990-02-01",
				Condicion:       "CIUDADANIA",
				LugarExpedicion: "QUITO",
				FechaExpedicion: "2020-03-15",
				Documento:       "123456789",
				EstadoDocumento: "VIGENTE",
			},
		},
		Calidad: map[string]quality.Metrics{
			"anverso": {Apto: true},
			"reverso": {Apto: true},
		},
		Ahora: time.Date(2026, 12, 18, 0, 0, 0, 0, time.UTC),
	}
}

func findDiscrepancia(ds []Discrepancia, campo string) *Discrepancia {
	for i := range ds {
		if ds[i].Campo == campo {
			return &ds[i]
		}
	}
	return nil
}

func TestBuildUsaQRYRegistraDiscrepancias(t *testing.T) {
	r := Build(baseInput())
	if r.Cedula.Nombres != "JUAN CARLOS" {
		t.Errorf("nombres=%q, quiero el valor del QR", r.Cedula.Nombres)
	}
	if r.Cedula.Apellidos != "PEREZ LOPEZ" || r.Cedula.NumeroCedula != "3090000021" {
		t.Errorf("datos base inesperados: %+v", r.Cedula)
	}
	if r.Cedula.Instruccion != "SUPERIOR" {
		t.Errorf("instruccion=%q", r.Cedula.Instruccion)
	}
	if r.Procedencia["nombres"] != "qr" || r.Procedencia["lugar_emision"] != "qr" {
		t.Errorf("procedencia inesperada: %v", r.Procedencia)
	}
	d := findDiscrepancia(r.Discrepancias, "nombres")
	if d == nil {
		t.Fatal("falta la discrepancia de nombres")
	}
	if d.FuenteUsada != "qr" || d.ValorUsado != "JUAN CARLOS" {
		t.Errorf("discrepancia inesperada: %+v", d)
	}
	if d.Valores["ocr"] != "JUAN CARL" || d.Valores["mrz"] != "JUAN CARLOS" || d.Valores["qr"] != "JUAN CARLOS" {
		t.Errorf("valores de la discrepancia inesperados: %v", d.Valores)
	}
	if got := findDiscrepancia(r.Discrepancias, "numero_cedula"); got != nil {
		t.Errorf("no debería haber discrepancia de numero_cedula: %+v", got)
	}
	if r.MRZChecks != 3 {
		t.Errorf("mrz_checks=%d, quiero 3", r.MRZChecks)
	}
}

func TestBuildPriorizaIAvalidadaSobreOCRYQR(t *testing.T) {
	in := baseInput()
	in.Web = nil
	in.Reverso.MRZ = nil
	in.Anverso.Nombres = "NOMBRE OCR"
	in.AIAnverso = map[string]string{"nombres": "NOMBRE IA", "apellidos": "APELLIDOS IA"}
	r := Build(in)
	if r.Cedula.Nombres != "NOMBRE IA" || r.Procedencia["nombres"] != "ia" {
		t.Fatalf("nombres IA no priorizados: %q, fuente=%q", r.Cedula.Nombres, r.Procedencia["nombres"])
	}
	if d := findDiscrepancia(r.Discrepancias, "nombres"); d == nil || d.Valores["ia"] != "NOMBRE IA" {
		t.Fatalf("falta discrepancia IA/OCR: %+v", d)
	}
}

func TestBuildQRPrevaleceSobreIA(t *testing.T) {
	in := baseInput()
	in.AIAnverso = map[string]string{"nombres": "NOMBRE IA"}
	r := Build(in)
	if r.Cedula.Nombres != "JUAN CARLOS" || r.Procedencia["nombres"] != "qr" {
		t.Fatalf("QR debería prevalecer: %q, fuente=%q", r.Cedula.Nombres, r.Procedencia["nombres"])
	}
}

func TestBuildNormalizaEstadoCivil(t *testing.T) {
	in := baseInput()
	in.Web = nil
	in.Reverso.MRZ = nil
	in.Anverso.EstadoCivil = ""
	in.Reverso.EstadoCivil = "AY SOLTERO"
	in.Anverso.Sexo = "HOMBRE"
	r := Build(in)
	if r.Cedula.EstadoCivil != "SOLTERO" {
		t.Fatalf("estado civil = %q, quiero SOLTERO", r.Cedula.EstadoCivil)
	}
}

func TestBuildDropsContradictoryExpiry(t *testing.T) {
	in := baseInput()
	in.Web = nil
	in.Reverso.MRZ = nil
	in.Anverso.FechaVencimiento = in.Reverso.FechaEmision
	r := Build(in)
	if r.Cedula.FechaVencimiento != "" || r.Procedencia["fecha_vencimiento"] != "" || len(r.Mensajes) == 0 {
		t.Fatal("no se descartó el vencimiento igual a la emisión")
	}
}

func TestBuildSinQrUsaMRZValida(t *testing.T) {
	in := baseInput()
	in.Web = nil
	r := Build(in)
	if r.Cedula.Nombres != "JUAN CARLOS" {
		t.Errorf("sin QR y con MRZ válida debe usarse la MRZ: %q", r.Cedula.Nombres)
	}
	if r.Procedencia["nombres"] != "mrz" {
		t.Errorf("procedencia de nombres=%q, quiero mrz", r.Procedencia["nombres"])
	}
	d := findDiscrepancia(r.Discrepancias, "nombres")
	if d == nil {
		t.Fatal("falta la discrepancia OCR/MRZ de nombres")
	}
	if d.FuenteUsada != "mrz" || d.ValorUsado != "JUAN CARLOS" {
		t.Errorf("discrepancia inesperada: %+v", d)
	}
	if d.Valores["ocr"] != "JUAN CARL" {
		t.Errorf("valores inesperados: %v", d.Valores)
	}
}

func TestBuildSinQrMRZInvalidaUsaOCR(t *testing.T) {
	in := baseInput()
	in.Web = nil
	in.Reverso.MRZ.Checks = 2
	r := Build(in)
	if r.Cedula.Nombres != "JUAN CARL" {
		t.Errorf("con MRZ inválida debe usarse el OCR: %q", r.Cedula.Nombres)
	}
	if r.Procedencia["nombres"] != "ocr" {
		t.Errorf("procedencia de nombres=%q, quiero ocr", r.Procedencia["nombres"])
	}
}

func TestBuildMRZTruncadaNoEsDiscrepancia(t *testing.T) {
	in := baseInput()
	in.Web = nil
	in.Anverso.Nombres = "JUAN CARLOS"
	in.Reverso.MRZ.Nombres = "JUAN CARL" // truncado por ancho de MRZ
	r := Build(in)
	if r.Cedula.Nombres != "JUAN CARLOS" {
		t.Errorf("nombres=%q", r.Cedula.Nombres)
	}
	if d := findDiscrepancia(r.Discrepancias, "nombres"); d != nil {
		t.Errorf("la MRZ truncada no debe marcarse como discrepancia: %+v", d)
	}
}

func TestBuildDiscrepanciaNumeroCedula(t *testing.T) {
	in := baseInput()
	in.Reverso.MRZ.NUI = "9999999999"
	r := Build(in)
	d := findDiscrepancia(r.Discrepancias, "numero_cedula")
	if d == nil {
		t.Fatal("falta la discrepancia de numero_cedula")
	}
	if d.FuenteUsada != "ocr" || d.ValorUsado != "3090000021" {
		t.Errorf("con MRZ inválida debe preferirse el OCR válido por módulo 10: %+v", d)
	}
	if d.Valores["mrz"] != "9999999999" {
		t.Errorf("valores inesperados: %v", d.Valores)
	}
}
