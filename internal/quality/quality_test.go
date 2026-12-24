package quality

import (
	"image"
	"image/color"
	"testing"
)

// pattern crea una imagen con cuadros claros y oscuros para asegurar nitidez.
func pattern(w, h int, dark, light uint8) image.Image {
	img := image.NewGray(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			v := dark
			if ((x/10)+(y/10))%2 == 0 {
				v = light
			}
			img.SetGray(x, y, color.Gray{Y: v})
		}
	}
	return img
}

func uniform(w, h int, v uint8) image.Image {
	img := image.NewGray(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetGray(x, y, color.Gray{Y: v})
		}
	}
	return img
}

func hasIssue(r Report, codigo string) bool {
	for _, is := range r.Problemas {
		if is.Codigo == codigo {
			return len(is.Sugerencias) > 0
		}
	}
	return false
}

func TestEvaluateReportGood(t *testing.T) {
	img := pattern(2000, 1200, 40, 220)
	r := EvaluateReport(img, 2000, 1200, true)
	if !r.Apto || r.Estado != EstadoOK || len(r.Problemas) != 0 {
		t.Fatalf("reporte inesperado: %+v", r)
	}
	if r.Metricas.Nitidez < MinSharpness || len(r.Metricas.Avisos) != 0 {
		t.Errorf("métricas inesperadas: %+v", r.Metricas)
	}
}

func TestEvaluateReportResolution(t *testing.T) {
	chica := pattern(900, 500, 40, 220)
	r := EvaluateReport(chica, 900, 500, true)
	if r.Apto || r.Estado != EstadoRechazada {
		t.Fatalf("imagen chica debería rechazarse: %+v", r)
	}
	if !hasIssue(r, CodigoResolucionInsuficiente) {
		t.Errorf("falta issue %s con sugerencias: %+v", CodigoResolucionInsuficiente, r.Problemas)
	}

	aceptable := pattern(1300, 780, 40, 220)
	r = EvaluateReport(aceptable, 1300, 780, true)
	if !r.Apto || r.Estado != EstadoAviso {
		t.Fatalf("1300px debería ser apta con aviso: %+v", r)
	}
	if !hasIssue(r, CodigoResolucionBaja) {
		t.Errorf("falta issue %s: %+v", CodigoResolucionBaja, r.Problemas)
	}

	// Imágenes apenas debajo del mínimo anterior (1200x700) pero nítidas deben
	// seguir siendo aptas con aviso.
	borderline := pattern(1185, 788, 40, 220)
	r = EvaluateReport(borderline, 1185, 788, true)
	if !r.Apto || r.Estado != EstadoAviso {
		t.Fatalf("1185x788 debería ser apta con aviso: %+v", r)
	}
}

func TestEvaluateReportLightingAndBlur(t *testing.T) {
	borrosa := uniform(2000, 1200, 128)
	r := EvaluateReport(borrosa, 2000, 1200, true)
	if r.Apto || r.Estado != EstadoRechazada || !hasIssue(r, CodigoImagenBorrosa) {
		t.Errorf("borrosa: %+v", r)
	}

	oscura := pattern(2000, 1200, 5, 15)
	r = EvaluateReport(oscura, 2000, 1200, true)
	if r.Apto || !hasIssue(r, CodigoImagenOscura) {
		t.Errorf("oscura: %+v", r)
	}

	clara := pattern(2000, 1200, 245, 255)
	r = EvaluateReport(clara, 2000, 1200, true)
	if r.Apto || !hasIssue(r, CodigoImagenSobreexpuesta) {
		t.Errorf("sobreexpuesta: %+v", r)
	}
}

func TestEvaluateReportCardNotDetected(t *testing.T) {
	img := pattern(2000, 1200, 40, 220)
	r := EvaluateReport(img, 2000, 1200, false)
	if !r.Apto || r.Estado != EstadoAviso || !hasIssue(r, CodigoTarjetaNoDetectada) {
		t.Errorf("sin tarjeta detectada: %+v", r)
	}
}

func TestReadableTextPreservesOtherErrors(t *testing.T) {
	for _, width := range []int{800, 1400} {
		r := EvaluateReport(uniform(width, 800, 128), width, 800, true)
		r.AcceptReadableText()
		if r.Apto != (width >= MinWidth) || r.Apto != r.Metricas.Apto || !hasIssue(r, CodigoImagenBorrosa) {
			t.Fatalf("la excepción solo debe afectar a nitidez: %+v", r)
		}
	}
}

func TestEvaluateReportInvalid(t *testing.T) {
	r := EvaluateReport(nil, 0, 0, false)
	if r.Apto || r.Estado != EstadoRechazada || !hasIssue(r, CodigoImagenInvalida) {
		t.Errorf("imagen nil: %+v", r)
	}
}

func TestEvaluateCompatibility(t *testing.T) {
	img := pattern(900, 500, 40, 220)
	m := Evaluate(img, 900, 500, true)
	if m.Apto {
		t.Error("Evaluate debería conservar Apto=false")
	}
	if len(m.Avisos) == 0 {
		t.Error("Evaluate debería conservar Avisos")
	}
}
