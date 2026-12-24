package scan

import (
	"image"
	"math"
	"strings"

	"ocr-cli/internal/card"
	"ocr-cli/internal/cedula"
	"ocr-cli/internal/format"
	"ocr-cli/internal/ocr"
	"ocr-cli/internal/quality"
)

// Un escaneo ajustado puede ser pequeño. La geometría, no el número de
// píxeles, determina si se necesita corregir perspectiva.
func cardFrameMatches(b image.Rectangle) bool {
	w, h := b.Dx(), b.Dy()
	if w <= 0 || h <= 0 {
		return false
	}
	return math.Abs(float64(w)/float64(h)/card.AspectRatio-1) <= 0.03
}

func alignedCrop(q card.Quad, b image.Rectangle) bool {
	w, h := b.Dx(), b.Dy()
	if w <= 0 || h <= 0 || math.Abs(float64(w)/float64(h)/card.AspectRatio-1) > 0.07 ||
		quadArea(q) < 0.90*float64(w)*float64(h) {
		return false
	}
	return absScan(q[0].Y-q[1].Y) <= h/50 && absScan(q[2].Y-q[3].Y) <= h/50 &&
		absScan(q[0].X-q[3].X) <= w/50 && absScan(q[1].X-q[2].X) <= w/50
}

// El segundo encuadre solo aporta candidatos para los campos dudosos. En
// particular, nunca aplicar coordenadas fijas al fondo de una foto sin recortar.
func (p *Prepared) alternative(opt Options, retry map[string]bool) (*Prepared, Options) {
	filter := func(fields []format.TemplateField) []format.TemplateField {
		var out []format.TemplateField
		for _, f := range fields {
			if retry[f.Field] || (f.Field == "lugar_fecha_emision" && (retry["fecha_emision"] || retry["lugar_emision"])) {
				out = append(out, f)
			}
		}
		return out
	}
	opt.Format = opt.profile()
	opt.Format.AnversoTemplates = filter(opt.Format.AnversoTemplates)
	opt.Format.ReversoTemplates = filter(opt.Format.ReversoTemplates)
	opt.DebugDir = ""
	opt.debugf("segunda lectura rectificada=%t campos=%v", p.originalFirst, retry)
	return &Prepared{base: p.alternate(), rectified: p.originalFirst}, opt
}

func frontRetry(a *cedula.Anverso, scores map[string]float64, id string) map[string]bool {
	fields := []string{"nombres", "apellidos", "fecha_nacimiento", "lugar_nacimiento", "nacionalidad", "sexo"}
	if id == "azul" {
		fields = append(fields, "nui", "numero_documento", "fecha_vencimiento")
	} else {
		fields = append(fields, "numero_cedula", "estado_civil")
	}
	retry := map[string]bool{}
	for _, f := range fields {
		v := anversoFieldValue(a, f)
		if (f == "numero_cedula" || f == "nui") && cedula.ValidateNUI(v) {
			continue
		}
		if v == "" || scores[f] < 70 {
			retry[f] = true
		}
	}
	return retry
}

// Una lectura aislada puede corresponder a otra línea del documento incluso
// si los caracteres individuales se reconocieron con confianza alta.
func retryUnconfirmedName(retry map[string]bool, field, value string, confidence float64, readings []string) {
	if confidence >= 90 || retry[field] {
		return
	}
	agreements := 0
	for _, v := range readings {
		if cleanNameValue(v) == value {
			agreements++
		}
	}
	if agreements < 2 {
		retry[field] = true
	}
}

func backRetry(r *cedula.Reverso, scores map[string]float64, id string) map[string]bool {
	fields := []string{"padre", "madre", "lugar_emision", "fecha_emision"}
	if id == "azul" {
		fields = append(fields, "estado_civil")
	} else {
		fields = append(fields, "fecha_vencimiento", "instruccion")
	}
	if id != "guayaquil" {
		fields = append(fields, "codigo_dactilar")
	}
	retry := map[string]bool{}
	for _, f := range fields {
		if reversoFieldValue(r, f) == "" || scores[f] < 70 {
			retry[f] = true
		}
	}
	if id != "azul" && (retry["fecha_emision"] || retry["fecha_vencimiento"] || r.FechaEmision >= r.FechaVencimiento) {
		retry["fecha_emision"], retry["fecha_vencimiento"] = true, true
	}
	return retry
}

func (p *Prepared) Report() quality.Report {
	if p.qualityReport == nil {
		report := p.evaluate()
		p.qualityReport = &report
	}
	return *p.qualityReport
}

func (p *Prepared) evaluate() quality.Report {
	r := quality.EvaluateReport(p.base, p.origW, p.origH, p.rectified)
	if r.Apto || r.Metricas.Nitidez == 0 {
		return r
	}
	for _, issue := range r.Problemas {
		if issue.Severidad == quality.SeveridadError && issue.Codigo != quality.CodigoImagenBorrosa {
			return r
		}
	}
	// La varianza del laplaciano puede ser baja incluso en documentos
	// perfectamente legibles. Comprobar palabras distintas antes de bloquear.
	words, err := ocr.RecognizeWords(grayVariant(p.base), ocr.Options{Lang: "spa+eng", PSM: ocr.PSMAuto})
	if err == nil {
		p.baseWords = words
		if readable(words) {
			r.AcceptReadableText()
		}
	}
	return r
}

func readable(words []ocr.Word) bool {
	seen := map[string]bool{}
	for _, w := range words {
		text := cedula.NormalizeText(w.Text)
		if w.Confidence >= 75 && len([]rune(text)) >= 4 && !strings.ContainsAny(text, " 0123456789") {
			seen[text] = true
		}
	}
	return len(seen) >= 4
}
