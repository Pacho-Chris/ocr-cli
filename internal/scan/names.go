package scan

import (
	"image"
	"math"
	"strings"

	"github.com/disintegration/imaging"

	"ocr-cli/internal/cedula"
	"ocr-cli/internal/format"
	"ocr-cli/internal/ocr"
	"ocr-cli/internal/preprocess"
)

// Extiende la columna si una palabra llega al borde o continúa a poca
// distancia. Las etiquetas vecinas limitan el margen derecho.
func nameRegion(tf format.TemplateField, layout *cedula.Layout, anchors []cedula.LabelAnchor, maxY int) (image.Rectangle, int) {
	w, h := layout.Width, layout.Height
	r, ok := dynamicRectForAnchor(layout, anchors, tf.Field, maxY)
	if !ok {
		r = image.Rect(int(tf.Rect[0]*float64(w)), int(tf.Rect[1]*float64(h)),
			int(tf.Rect[2]*float64(w)), int(tf.Rect[3]*float64(h)))
	}
	pad := max(2, w/160)
	right := w - pad
	for _, a := range anchors {
		if a.Box.Min.X > r.Min.X && a.Box.Min.Y < r.Max.Y && a.Box.Max.Y > r.Min.Y {
			right = min(right, a.Box.Min.X-pad)
		}
	}
	lines := 0
	for _, line := range layout.Lines {
		found := false
		for _, cell := range line.Cells {
			for _, word := range cell.Words {
				b := word.Box
				y := (b.Min.Y + b.Max.Y) / 2
				if y < r.Min.Y || y >= r.Max.Y || b.Max.X <= r.Min.X || b.Min.X > r.Max.X+2*pad ||
					b.Max.X > right || word.Conf < 30 || len(lettersAndSpaces(word.Text)) < 2 {
					continue
				}
				found = true
				r.Max.X = max(r.Max.X, b.Max.X+2*pad)
			}
		}
		if found {
			lines++
		}
	}
	r.Max.X = min(r.Max.X, right)
	return r, lines
}

// Una lectura independiente del recorte por variante de página. El bloque
// conserva el orden de las líneas; solo usamos línea única si el layout la ve.
func readNameRegions(base image.Image, fields []format.TemplateField, layout *cedula.Layout, anchors []cedula.LabelAnchor, maxY int, variant string, opt Options, set func(string, string)) map[string]float64 {
	scores := make(map[string]float64)
	if layout.Width <= 0 || layout.Height <= 0 {
		return scores
	}
	b := base.Bounds()
	sx, sy := float64(b.Dx())/float64(layout.Width), float64(b.Dy())/float64(layout.Height)
	for _, tf := range fields {
		if !isNameField(tf.Field) {
			continue
		}
		r, lines := nameRegion(tf, layout, anchors, maxY)
		if r.Empty() {
			continue
		}
		r = image.Rect(int(float64(r.Min.X)*sx), int(float64(r.Min.Y)*sy),
			int(float64(r.Max.X)*sx), int(float64(r.Max.Y)*sy)).Add(b.Min).Intersect(b)
		if r.Dx() < 8 || r.Dy() < 4 {
			continue
		}
		crop := imaging.Crop(base, r)
		scale := math.Min(3, math.Max(1, 40/math.Max(1, layout.MedianH*sy)))
		width := min(3000, int(float64(r.Dx())*scale))
		var img image.Image = imaging.Resize(crop, width, 0, imaging.Lanczos)
		psm := ocr.PSMSingleBlock
		switch variant {
		case "normalizada":
			img = unsharpMild(blueChannel(img), 1, 0.5)
			if lines == 1 {
				psm = ocr.PSMSingleLine
			}
		case "sauvola":
			img = preprocess.Sauvola(img, max(8, width/50), 0.2)
		default:
			img = imaging.Sharpen(imaging.AdjustContrast(preprocess.ToGray(img), 15), 0.8)
		}
		if opt.DebugDir != "" {
			saveDebugImage(opt.DebugDir, "nombre-"+tf.Field+"-"+variant+".png", img)
		}
		words, err := ocr.RecognizeWords(img, ocr.Options{Lang: opt.lang(), PSM: psm})
		if err != nil || len(words) == 0 {
			continue
		}
		var parts []string
		for _, word := range words {
			if word.Confidence >= 20 {
				parts = append(parts, word.Text)
			}
		}
		cand, ok := normalizeTemplate(strings.Join(parts, " "), tf)
		if !ok || !templatePlausible(tf, cand) {
			continue
		}
		scores[tf.Field] = round1(templateConfidence(words, tf, cand))
		set(tf.Field, cand.values[tf.Field])
	}
	return scores
}

func nameWarnings(scores map[string]float64, fields ...string) []string {
	var warnings []string
	for _, field := range fields {
		if score, ok := scores[field]; ok && score < 70 {
			warnings = append(warnings, "revisar "+field+": baja confianza del OCR")
		}
	}
	return warnings
}
