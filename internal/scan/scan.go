// Package scan orquesta el pipeline completo: carga, rectificación de la
// tarjeta, preprocesado, OCR, parseo de campos, plantillas, MRZ y códigos.
package scan

import (
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/disintegration/imaging"

	"ocr-cli/internal/card"
	"ocr-cli/internal/cedula"
	"ocr-cli/internal/decode"
	"ocr-cli/internal/format"
	"ocr-cli/internal/format/azul"
	"ocr-cli/internal/ocr"
	"ocr-cli/internal/preprocess"
	"ocr-cli/internal/quality"
)

const (
	minRectW = 1800
	maxRectW = 3000
)

// Quad son las 4 esquinas de la tarjeta en coordenadas normalizadas (0..1),
// en orden TL, TR, BR, BL.
type Quad [4][2]float64

// Options configura el escaneo.
type Options struct {
	Lang    string
	Raw     bool
	SoloOCR bool
	// Vencimiento impreso en el frente, si el perfil separa ambas fechas.
	FrontExpiry string
	NoRectify   bool
	Debug       bool
	DebugDir    string
	// Format es el perfil de diseño de cédula a aplicar. Si queda vacío se usa
	// el perfil azul.
	Format format.Profile
	// Quad, si no es nil, reemplaza la detección automática de la tarjeta:
	// las esquinas se interpretan en coordenadas normalizadas de la imagen.
	Quad *Quad
	// Debugf se usa para mensajes de depuración (normalmente os.Stderr).
	Debugf func(format string, args ...any)
}

func (o *Options) profile() format.Profile {
	if o != nil && o.Format.ID != "" {
		return o.Format
	}
	return azul.Profile
}

func (o *Options) debugf(format string, args ...any) {
	if o != nil && o.Debug && o.Debugf != nil {
		o.Debugf(format, args...)
	}
}

func (o *Options) lang() string {
	if o.Lang == "" {
		return "spa+eng"
	}
	return o.Lang
}

// SideResult es el resultado del escaneo de un lado de la cédula.
type SideResult struct {
	Lado        string
	Anverso     *cedula.Anverso
	Reverso     *cedula.Reverso
	Confianza   map[string]float64
	Avisos      []string
	Calidad     quality.Metrics
	Rectificado bool
	// Base es la imagen preparada (rectificada o la original alineada) para
	// que el pipeline pueda componer recortes del OCR opcional sin repetir el
	// preprocesamiento.
	Base image.Image
}

// Prepared conserva el encuadre y el diagnóstico de un lado durante una
// solicitud. Usar las mismas opciones de formato en todas sus lecturas.
type Prepared struct {
	codesOnce     sync.Once
	codes         decode.Result
	qualityReport *quality.Report
	baseWords     []ocr.Word
	base          image.Image
	orig          image.Image
	alternate     func() image.Image
	originalFirst bool
	rectified     bool
	origW         int
	origH         int
	path          string
}

// QR permite iniciar la consulta mientras se lee el texto del documento.
func (p *Prepared) QR(opt Options) string { return p.readCodesOnce(opt).QR }

func (p *Prepared) readCodesOnce(opt Options) decode.Result {
	p.codesOnce.Do(func() { p.codes = readCodes(p, opt, opt.profile()) })
	return p.codes
}

func Prepare(path string, opt Options) (*Prepared, error) {
	img, err := preprocess.Open(path)
	if err != nil {
		return nil, err
	}
	b := img.Bounds()
	p := &Prepared{base: img, orig: img, origW: b.Dx(), origH: b.Dy(), path: path}
	if !opt.Raw && !opt.NoRectify {
		var quad card.Quad
		ok := false
		if opt.Quad != nil {
			if q, valid := quadToPixels(*opt.Quad, b); valid {
				quad, ok = q, true
				opt.debugf("usando quad manual %v", quad)
			} else {
				opt.debugf("quad manual inválido; se intenta detección automática")
			}
		}
		if !ok {
			quad, ok = card.DetectRobust(img)
		}
		frameFallback := false
		if ok && opt.Quad == nil && cardFrameMatches(b) && !alignedCrop(quad, b) {
			// La imagen ya tiene proporción de tarjeta pero el detector devolvió
			// un recorte interior (típico con sombras fuertes). Enderezar ese
			// recorte amplía solo una parte de la cédula; conservar el marco
			// completo evita perder campos y alimentar mal al OCR/IA.
			p.base = img
			p.rectified = true
			p.originalFirst = true
			opt.debugf("marco con proporción de tarjeta: se conserva la imagen original (detección descartada)")
			ok = false
			frameFallback = true
		}
		if ok {
			targetW := rectWidthForQuad(quad)
			targetH := int(math.Round(float64(targetW) / card.AspectRatio))
			warp := func() image.Image { return card.Warp(img, quad, targetW, targetH) }
			p.rectified = true
			if opt.Quad == nil && alignedCrop(quad, b) {
				p.originalFirst = true
				p.alternate = warp
				opt.debugf("recorte alineado: se conserva la imagen original")
			} else {
				p.base = warp()
				if opt.Quad == nil {
					p.alternate = func() image.Image { return img }
				}
				opt.debugf("tarjeta rectificada a %dx%d", targetW, targetH)
			}
		} else if !frameFallback {
			opt.debugf("no se detectó la tarjeta; se procesa la imagen completa")
		}
	}
	if !opt.Raw && opt.DebugDir != "" {
		saveDebugImage(opt.DebugDir, "rectificada.png", p.base)
	}
	return p, nil
}

// quadToPixels valida un quad normalizado y lo convierte a coordenadas de la
// imagen. Devuelve false si las esquinas están fuera de rango o degeneran.
func quadToPixels(q Quad, b image.Rectangle) (card.Quad, bool) {
	var out card.Quad
	for i := 0; i < 4; i++ {
		x, y := q[i][0], q[i][1]
		if math.IsNaN(x) || math.IsNaN(y) || math.IsInf(x, 0) || math.IsInf(y, 0) {
			return out, false
		}
		if x < 0 || x > 1 || y < 0 || y > 1 {
			return out, false
		}
		px := b.Min.X + int(math.Round(x*float64(b.Dx())))
		py := b.Min.Y + int(math.Round(y*float64(b.Dy())))
		if px >= b.Max.X {
			px = b.Max.X - 1
		}
		if py >= b.Max.Y {
			py = b.Max.Y - 1
		}
		out[i] = image.Pt(px, py)
	}
	area := quadArea(out)
	if area < 0.02*float64(b.Dx()*b.Dy()) {
		return card.Quad{}, false
	}
	for i := 0; i < 4; i++ {
		if out[i] == out[(i+1)%4] {
			return card.Quad{}, false
		}
	}
	return out, true
}

func quadArea(q card.Quad) float64 {
	area := 0.0
	for i := 0; i < 4; i++ {
		j := (i + 1) % 4
		area += float64(q[i].X*q[j].Y - q[j].X*q[i].Y)
	}
	if area < 0 {
		area = -area
	}
	return area / 2
}

// Detection describe el resultado de detectar el encuadre de la tarjeta para
// mostrarlo en la interfaz o diagnosticar por qué no se aplicó una corrección.
type Detection struct {
	Quad      *Quad    `json:"quad"`
	Detectada bool     `json:"detectada"`
	Metodo    string   `json:"metodo,omitempty"`
	Avisos    []string `json:"avisos,omitempty"`
}

// DetectarTarjetaInfo detecta las esquinas con la variante robusta y devuelve
// además el estado para que la interfaz pueda avisar si conviene ajustar el
// recorte manualmente.
func DetectarTarjetaInfo(path string) (Detection, error) {
	img, err := preprocess.Open(path)
	if err != nil {
		return Detection{}, err
	}
	quad, ok := card.DetectRobust(img)
	b := img.Bounds()
	if ok && cardFrameMatches(b) && !alignedCrop(quad, b) {
		full := Quad{{0, 0}, {1, 0}, {1, 1}, {0, 1}}
		return Detection{
			Quad:      &full,
			Detectada: true,
			Metodo:    "marco_completo",
			Avisos:    []string{"la imagen ya tiene encuadre de tarjeta; se conserva completa"},
		}, nil
	}
	if !ok {
		if cardFrameMatches(b) {
			full := Quad{{0, 0}, {1, 0}, {1, 1}, {0, 1}}
			return Detection{
				Quad:      &full,
				Detectada: true,
				Metodo:    "marco_completo",
				Avisos:    []string{"no se detectó la tarjeta; se usa el marco completo de la imagen"},
			}, nil
		}
		return Detection{
			Detectada: false,
			Metodo:    "robusta",
			Avisos:    []string{"no se detectó la tarjeta automáticamente; ajustá las esquinas"},
		}, nil
	}
	var out Quad
	for i := 0; i < 4; i++ {
		out[i][0] = float64(quad[i].X-b.Min.X) / float64(b.Dx())
		out[i][1] = float64(quad[i].Y-b.Min.Y) / float64(b.Dy())
	}
	return Detection{Quad: &out, Detectada: true, Metodo: "robusta"}, nil
}

// DetectarTarjeta conserva la API anterior para los consumidores existentes.
func DetectarTarjeta(path string) (*Quad, error) {
	d, err := DetectarTarjetaInfo(path)
	if err != nil {
		return nil, err
	}
	return d.Quad, nil
}

// QualityReport evalúa resolución, nitidez e iluminación de una foto de
// cédula y devuelve un diagnóstico con problemas y sugerencias.
func QualityReport(path string) (quality.Report, error) {
	return QualityReportWithQuad(path, nil)
}

// QualityReportWithQuad evalúa la calidad usando un quad manual si se indica.
func QualityReportWithQuad(path string, manual *Quad) (quality.Report, error) {
	p, err := Prepare(path, Options{Quad: manual})
	if err != nil {
		return quality.Report{}, err
	}
	return p.Report(), nil
}

// Quality evalúa resolución, nitidez e iluminación de una foto de cédula.
func Quality(path string) (quality.Metrics, error) {
	rep, err := QualityReport(path)
	if err != nil {
		return quality.Metrics{}, err
	}
	return rep.Metricas, nil
}

// DetectSide intenta determinar si la imagen es "anverso" o "reverso" leyendo
// algunas palabras clave del OCR.
func DetectSide(path string, opt Options) (string, error) {
	p, err := Prepare(path, opt)
	if err != nil {
		return "", err
	}
	return p.DetectSide(opt)
}

func (p *Prepared) DetectSide(opt Options) (string, error) {
	img := p.base
	if img.Bounds().Dx() > 1400 {
		img = imaging.Resize(img, 1400, 0, imaging.Lanczos)
	}
	score := func(gray image.Image) (int, int, error) {
		text, err := ocr.Recognize(gray, ocr.Options{Lang: opt.lang(), PSM: ocr.PSMAuto})
		if err != nil {
			return 0, 0, err
		}
		rawUpper := strings.ToUpper(text)
		compact := strings.ReplaceAll(cedula.NormalizeText(text), " ", "")

		revScore := 0
		for _, kw := range []string{
			"CODIGODACTILAR", "APELLIDOSYNOMBRESDELPADRE", "APELLIDOSYNOMBRESDELAMADRE",
			"LUGARYFECHADEEMISION", "LUGARYFECHADEEXPEDICION", "DONANTE", "TIPOSANGRE",
			"DIRECTORGENERAL", "INSTRUCCION", "PROFESION", "OCUPACION", "FECHAEXPIRACION",
		} {
			if strings.Contains(compact, kw) {
				revScore += 2
			}
		}
		if !opt.SoloOCR && (strings.Count(rawUpper, "<") >= 8 || strings.Contains(rawUpper, "I<ECU")) {
			revScore += 3
		}
		anvScore := 0
		for _, kw := range []string{
			"NACIONALIDAD", "FECHADEVENCIMIENTO", "NODOCUMENTO", "NATCAN", "NUI",
			"FIRMADELTITULAR", "LUGARDENACIMIENTO", "FECHADENACIMIENTO",
			"CEDULADECIUDADANIA", "APELLIDOSYNOMBRES",
		} {
			if strings.Contains(compact, kw) {
				anvScore += 2
			}
		}
		return anvScore, revScore, nil
	}
	gray := imaging.Sharpen(imaging.AdjustContrast(imaging.Grayscale(img), 20), 1.0)
	anvScore, revScore, err := score(gray)
	if err != nil {
		return "", err
	}
	if anvScore == 0 && revScore == 0 {
		// Reintento con iluminación normalizada para fotos con fondo de
		// seguridad o textura que confunde al OCR.
		norm := normalizedVariant(p.base)
		if a, r, e := score(norm); e == nil {
			anvScore, revScore = a, r
		}
	}
	opt.debugf("detección de lado %s: anverso=%d reverso=%d", p.path, anvScore, revScore)
	if anvScore == revScore {
		return "", fmt.Errorf("no se pudo determinar si la imagen es anverso o reverso")
	}
	if revScore > anvScore {
		return "reverso", nil
	}
	return "anverso", nil
}

func rectWidthForQuad(q card.Quad) int {
	dist := func(a, b image.Point) float64 {
		return math.Hypot(float64(a.X-b.X), float64(a.Y-b.Y))
	}
	avg := (dist(q[0], q[1]) + dist(q[3], q[2])) / 2
	w := int(math.Round(avg))
	if w < minRectW {
		w = minRectW
	}
	if w > maxRectW {
		w = maxRectW
	}
	return w
}

type variant struct {
	name string
	img  image.Image
}

func fitForOCR(img image.Image) image.Image {
	w := img.Bounds().Dx()
	switch {
	case w > 2400:
		return imaging.Resize(img, 2400, 0, imaging.Lanczos)
	case w < 1600:
		return imaging.Resize(img, 1600, 0, imaging.Lanczos)
	}
	return img
}

func grayVariant(img image.Image) image.Image {
	opt := preprocess.DefaultOptions()
	opt.Binarize = false
	return preprocess.Apply(img, opt)
}

func normalizedVariant(img image.Image) image.Image {
	base := fitForOCR(img)
	gray := preprocess.NormalizeIllumination(base)
	adj := imaging.AdjustContrast(gray, 20)
	return imaging.Sharpen(adj, 1.0)
}

func sauvolaVariant(gray image.Image) image.Image {
	adj := imaging.AdjustContrast(gray, 15)
	w := gray.Bounds().Dx()
	radius := int(math.Max(8, float64(w)*0.012))
	return preprocess.Sauvola(adj, radius, 0.2)
}

// variantBuilder construye variantes de preprocesado bajo demanda.
type variantBuilder struct {
	p          *Prepared
	opt        Options
	normalized image.Image
}

func newVariantBuilder(p *Prepared, opt Options) *variantBuilder {
	return &variantBuilder{p: p, opt: opt}
}

func (vb *variantBuilder) get(name string) image.Image {
	var img image.Image
	switch name {
	case "original":
		img = vb.p.base
	case "normalizada", "sauvola":
		if vb.normalized == nil {
			vb.normalized = preprocess.NormalizeIllumination(fitForOCR(vb.p.base))
		}
		if name == "normalizada" {
			img = imaging.Sharpen(imaging.AdjustContrast(vb.normalized, 20), 1.0)
		} else {
			img = sauvolaVariant(vb.normalized)
		}
	default:
		img = grayVariant(vb.p.base)
	}
	if vb.opt.DebugDir != "" && !vb.opt.Raw {
		saveDebugImage(vb.opt.DebugDir, "variante-"+name+".png", img)
	}
	return img
}

func toCedulaWords(words []ocr.Word) []cedula.Word {
	out := make([]cedula.Word, len(words))
	for i, w := range words {
		out[i] = cedula.Word{Text: w.Text, Box: w.Box, Conf: w.Confidence}
	}
	return out
}

func imageSize(img image.Image) (int, int) {
	b := img.Bounds()
	return b.Dx(), b.Dy()
}

type ocrPass struct {
	variant string
	psm     int
}

func (vb *variantBuilder) layout(pass ocrPass) (*cedula.Layout, []cedula.Word, error) {
	return vb.layoutWithImage(pass, vb.get(pass.variant))
}

func (vb *variantBuilder) layoutWithImage(pass ocrPass, img image.Image) (*cedula.Layout, []cedula.Word, error) {
	raw := vb.p.baseWords
	if raw == nil || pass.variant != "base" || pass.psm != ocr.PSMAuto || vb.opt.lang() != "spa+eng" {
		var err error
		raw, err = ocr.RecognizeWords(img, ocr.Options{Lang: vb.opt.lang(), PSM: pass.psm})
		if err != nil {
			return nil, nil, err
		}
	}
	words := toCedulaWords(raw)
	w, h := imageSize(img)
	return cedula.NewLayout(words, w, h), words, nil
}

func canParallelPasses(opt Options, passes []ocrPass) bool {
	return len(passes) > 1 && !opt.Debug && opt.DebugDir == ""
}

func anversoPasses(raw bool) []ocrPass {
	if raw {
		return []ocrPass{{"original", ocr.PSMAuto}}
	}
	return []ocrPass{
		{"base", ocr.PSMAuto},
		{"normalizada", ocr.PSMAuto},
		{"sauvola", ocr.PSMSingleBlock},
	}
}

func reversoPasses(raw bool) []ocrPass {
	if raw {
		return []ocrPass{{"original", ocr.PSMAuto}}
	}
	return []ocrPass{
		{"base", ocr.PSMAuto},
		{"normalizada", ocr.PSMAuto},
		{"sauvola", ocr.PSMSingleBlock},
	}
}

// Anverso procesa el frente de la cédula.
func Anverso(path string, opt Options) (*SideResult, error) {
	p, err := Prepare(path, opt)
	if err != nil {
		return nil, err
	}
	return p.Anverso(opt)
}

func (p *Prepared) Anverso(opt Options) (*SideResult, error) {
	passes, err := frontPasses(p, opt)
	if err != nil {
		return nil, err
	}
	best, bestConf := mergeAnversoPasses(passes)
	retry := frontRetry(best, bestConf, opt.profile().ID)
	for _, field := range []string{"nombres", "apellidos"} {
		var readings []string
		for _, pass := range passes {
			readings = append(readings, anversoFieldValue(pass.data, field))
		}
		retryUnconfirmedName(retry, field, anversoFieldValue(best, field), bestConf[field], readings)
	}
	var warnings []string
	if p.alternate != nil && len(retry) > 0 {
		alt, altOpt := p.alternative(opt, retry)
		extra, err := frontPasses(alt, altOpt)
		if err != nil {
			warnings = append(warnings, "no se pudo completar la segunda lectura del anverso")
		} else {
			for i := range extra {
				pass := &extra[i]
				pass.variant = "alternativa-" + pass.variant
				pass.avisos = nil
				for _, field := range anversoFields {
					if !retry[field] {
						setAnversoField(pass.data, field, "")
						delete(pass.conf, field)
					}
				}
			}
			passes = append(passes, extra...)
			best, bestConf = mergeAnversoPasses(passes)
		}
	}
	return finishFront(p, opt, passes, best, bestConf, warnings), nil
}

func frontPasses(p *Prepared, opt Options) ([]anversoPassResult, error) {
	profile := opt.profile()
	cache := newTemplateCache()

	// El layout (etiquetas + posiciones) es la fuente primaria. Las
	// plantillas se aplican después sobre recortes calculados desde las
	// etiquetas detectadas, no sobre coordenadas fijas.
	vb := newVariantBuilder(p, opt)
	specs := anversoPasses(opt.Raw)

	process := func(pass ocrPass, img image.Image) ([]anversoPassResult, error) {
		var (
			layout *cedula.Layout
			words  []cedula.Word
			err    error
		)
		if img == nil {
			layout, words, err = vb.layout(pass)
		} else {
			layout, words, err = vb.layoutWithImage(pass, img)
		}
		if err != nil {
			return nil, err
		}
		var data *cedula.Anverso
		var conf map[string]float64
		var avisos []string
		if profile.ParseAnverso != nil {
			data, conf, avisos = profile.ParseAnverso(layout)
		} else {
			data, conf, avisos = cedula.ParseAnversoLayout(layout, profile.AnversoSpecs)
		}
		var out []anversoPassResult
		if !opt.Raw && p.rectified && data != nil && len(profile.AnversoTemplates) > 0 {
			anchors := cedula.FindAnchors(layout, profile.AnversoSpecs)
			avisos = applyAnversoTemplates(p.base, opt.lang(), data, conf, avisos, opt, cache, layout, anchors)
			names := &cedula.Anverso{}
			scores := readNameRegions(p.base, profile.AnversoTemplates, layout, anchors, 0, pass.variant, opt, func(field, value string) {
				setAnversoField(names, field, value)
			})
			out = append(out, anversoPassResult{data: names, conf: scores, variant: "recorte-" + pass.variant})
		}
		score := scoreAnverso(data, conf)
		opt.debugf("anverso variante=%s psm=%d score=%.2f campos=%d avisos=%d", pass.variant, pass.psm, score, countAnverso(data), len(avisos))
		out = append(out, anversoPassResult{data: data, conf: conf, avisos: avisos, words: words, variant: pass.variant})
		return out, nil
	}

	if !canParallelPasses(opt, specs) {
		var passes []anversoPassResult
		for _, pass := range specs {
			out, err := process(pass, nil)
			if err != nil {
				return nil, err
			}
			passes = append(passes, out...)
		}
		return passes, nil
	}

	imgs := make(map[string]image.Image, len(specs))
	for _, pass := range specs {
		imgs[pass.variant] = vb.get(pass.variant)
	}
	results := make([][]anversoPassResult, len(specs))
	errs := make([]error, len(specs))
	var wg sync.WaitGroup
	for i, pass := range specs {
		wg.Add(1)
		go func(i int, pass ocrPass) {
			defer wg.Done()
			results[i], errs[i] = process(pass, imgs[pass.variant])
		}(i, pass)
	}
	wg.Wait()
	var passes []anversoPassResult
	for i := range specs {
		if errs[i] != nil {
			return nil, errs[i]
		}
		passes = append(passes, results[i]...)
	}
	return passes, nil
}

func finishFront(p *Prepared, opt Options, passes []anversoPassResult, best *cedula.Anverso, bestConf map[string]float64, warnings []string) *SideResult {
	if opt.Debug {
		for _, pass := range passes {
			for _, f := range anversoFields {
				if v := anversoFieldValue(pass.data, f); v != "" {
					opt.debugf("anverso candidato %s %s=%q conf=%.1f score=%.1f", pass.variant, f, v, pass.conf[f], fieldChoiceScore(f, v, pass.conf[f]))
				}
			}
		}
	}
	avisos := append(warnings, nameWarnings(bestConf, "nombres", "apellidos")...)
	for _, pass := range passes {
		avisos = append(avisos, pass.avisos...)
	}
	var present []string
	if best.NUI == "" && best.NumeroCedula == "" {
		avisos = append(avisos, "no se obtuvo un número de cédula con dígito verificador válido por OCR")
	}
	for _, f := range anversoFields {
		if anversoFieldValue(best, f) != "" {
			present = append(present, f)
		}
	}
	avisos = clearFieldAvisos(avisos, present...)

	bestVariant, bestWords := "", []cedula.Word(nil)
	bestScore := math.Inf(-1)
	for _, pass := range passes {
		if pass.data == nil || len(pass.words) == 0 {
			continue
		}
		if sc := scoreAnverso(pass.data, pass.conf); sc > bestScore {
			bestScore, bestVariant, bestWords = sc, pass.variant, pass.words
		}
	}
	if opt.DebugDir != "" && bestVariant != "" {
		saveDebugWords(opt.DebugDir, "anverso-"+bestVariant+".json", bestVariant, bestWords)
	}
	opt.debugf("anverso elegido: variante=%s campos=%d", bestVariant, countAnverso(best))

	m := p.Report().Metricas
	return &SideResult{
		Lado:        "anverso",
		Anverso:     best,
		Confianza:   bestConf,
		Avisos:      dedupe(avisos),
		Calidad:     m,
		Rectificado: p.rectified,
		Base:        p.base,
	}
}

// Reverso procesa el dorso de la cédula.
func Reverso(path string, opt Options) (*SideResult, error) {
	p, err := Prepare(path, opt)
	if err != nil {
		return nil, err
	}
	return p.Reverso(opt)
}

func (p *Prepared) Reverso(opt Options) (*SideResult, error) {
	passes, err := backPasses(p, opt)
	if err != nil {
		return nil, err
	}
	return completeBack(p, opt, passes), nil
}

// Both solapa las lecturas independientes. Los reintentos de emisión sí
// necesitan el vencimiento definitivo del anverso. En depuración se mantiene
// el orden de escritura de las imágenes y del registro.
func Both(ctx context.Context, front, back *Prepared, opt Options) (*SideResult, *SideResult, error) {
	var passes []reversoPassResult
	var backErr error
	parallel := !opt.Debug && opt.DebugDir == ""
	var wg sync.WaitGroup
	if parallel {
		wg.Add(1)
		go func() {
			defer wg.Done()
			passes, backErr = backPasses(back, opt)
		}()
	}
	start := time.Now()
	a, err := front.Anverso(opt)
	opt.debugf("anverso duración=%s", time.Since(start))
	wg.Wait()
	if err != nil {
		return nil, nil, fmt.Errorf("procesando anverso: %w", err)
	}
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	start = time.Now()
	opt.FrontExpiry = a.Anverso.FechaVencimiento
	if !parallel {
		passes, backErr = backPasses(back, opt)
	}
	if backErr != nil {
		return nil, nil, fmt.Errorf("procesando reverso: %w", backErr)
	}
	r := completeBack(back, opt, passes)
	opt.debugf("reverso duración=%s", time.Since(start))
	return a, r, nil
}

func completeBack(p *Prepared, opt Options, passes []reversoPassResult) *SideResult {
	profile := opt.profile()
	first, conf := mergeReversoPasses(passes, opt.FrontExpiry)
	retry := backRetry(first, conf, profile.ID)
	for _, field := range []string{"padre", "madre"} {
		var readings []string
		for _, pass := range passes {
			readings = append(readings, reversoFieldValue(pass.data, field))
		}
		retryUnconfirmedName(retry, field, reversoFieldValue(first, field), conf[field], readings)
	}
	if opt.FrontExpiry != "" && first.FechaEmision >= opt.FrontExpiry {
		retry["fecha_emision"] = true
	}
	var warnings []string
	if p.alternate != nil && len(retry) > 0 {
		alt, altOpt := p.alternative(opt, retry)
		extra, err := backPasses(alt, altOpt)
		if err != nil {
			warnings = append(warnings, "no se pudo completar la segunda lectura del reverso")
		} else {
			for i := range extra {
				pass := &extra[i]
				pass.variant = "alternativa-" + pass.variant
				pass.avisos = nil
				pass.layout = nil
				for _, field := range reversoFields {
					if !retry[field] {
						setReversoField(pass.data, field, "")
						delete(pass.conf, field)
					}
				}
			}
			passes = append(passes, extra...)
		}
	}
	return finishBack(p, opt, passes, warnings)
}

func backPasses(p *Prepared, opt Options) ([]reversoPassResult, error) {
	profile := opt.profile()
	cache := newTemplateCache()

	// En el reverso siempre corremos pasadas de layout; las plantillas se
	// calculan desde las etiquetas detectadas.
	vb := newVariantBuilder(p, opt)
	specs := reversoPasses(opt.Raw)

	process := func(pass ocrPass, img image.Image) ([]reversoPassResult, error) {
		var (
			layout *cedula.Layout
			words  []cedula.Word
			err    error
		)
		if img == nil {
			layout, words, err = vb.layout(pass)
		} else {
			layout, words, err = vb.layoutWithImage(pass, img)
		}
		if err != nil {
			return nil, err
		}
		var data *cedula.Reverso
		var conf map[string]float64
		var avisos []string
		if profile.ParseReverso != nil {
			data, conf, avisos = profile.ParseReverso(layout, nil)
		} else {
			data, conf, avisos = cedula.ParseReversoLayout(layout, nil, profile.ReversoSpecs)
		}
		var out []reversoPassResult
		if !opt.Raw && p.rectified && data != nil && len(profile.ReversoTemplates) > 0 {
			anchors := cedula.FindAnchors(layout, profile.ReversoSpecs)
			maxY := int(0.72 * float64(layout.Height))
			avisos = applyReversoTemplates(p.base, opt.lang(), data, conf, avisos, opt, cache, layout, anchors, maxY)
			names := &cedula.Reverso{}
			scores := readNameRegions(p.base, profile.ReversoTemplates, layout, anchors, maxY, pass.variant, opt, func(field, value string) {
				setReversoField(names, field, value)
			})
			out = append(out, reversoPassResult{data: names, conf: scores, variant: "recorte-" + pass.variant})
		}
		score := scoreReverso(data, conf)
		opt.debugf("reverso variante=%s psm=%d score=%.2f campos=%d avisos=%d", pass.variant, pass.psm, score, countReverso(data), len(avisos))
		out = append(out, reversoPassResult{data: data, conf: conf, avisos: avisos, words: words, layout: layout, variant: pass.variant})
		return out, nil
	}

	if !canParallelPasses(opt, specs) {
		var passes []reversoPassResult
		for _, pass := range specs {
			out, err := process(pass, nil)
			if err != nil {
				return nil, err
			}
			passes = append(passes, out...)
		}
		return passes, nil
	}

	imgs := make(map[string]image.Image, len(specs))
	for _, pass := range specs {
		imgs[pass.variant] = vb.get(pass.variant)
	}
	results := make([][]reversoPassResult, len(specs))
	errs := make([]error, len(specs))
	var wg sync.WaitGroup
	for i, pass := range specs {
		wg.Add(1)
		go func(i int, pass ocrPass) {
			defer wg.Done()
			results[i], errs[i] = process(pass, imgs[pass.variant])
		}(i, pass)
	}
	wg.Wait()
	var passes []reversoPassResult
	for i := range specs {
		if errs[i] != nil {
			return nil, errs[i]
		}
		passes = append(passes, results[i]...)
	}
	return passes, nil
}

func finishBack(p *Prepared, opt Options, passes []reversoPassResult, warnings []string) *SideResult {
	profile := opt.profile()
	if opt.Debug {
		for _, pass := range passes {
			for _, f := range reversoFields {
				if v := reversoFieldValue(pass.data, f); v != "" {
					opt.debugf("reverso candidato %s %s=%q conf=%.1f score=%.1f", pass.variant, f, v, pass.conf[f], fieldChoiceScore(f, v, pass.conf[f]))
				}
			}
		}
	}
	// Layout de referencia para el reintento de MRZ sobre el texto de página.
	var layoutForMRZ *cedula.Layout
	for _, pass := range passes {
		if pass.variant == "base" && pass.layout != nil {
			layoutForMRZ = pass.layout
			break
		}
	}
	if layoutForMRZ == nil {
		for _, pass := range passes {
			if pass.layout != nil {
				layoutForMRZ = pass.layout
			}
		}
	}

	// MRZ (zona inferior de la tarjeta): aporta también el vencimiento para
	// contrastar la fecha de emisión extraída por OCR.
	var mrzData *cedula.MRZData
	var mrzWarnings []string
	if profile.HasMRZ && !opt.SoloOCR {
		mrzData, mrzWarnings = readMRZ(p, opt, layoutForMRZ)
	}
	expiry := opt.FrontExpiry
	if expiry == "" && mrzData != nil {
		expiry = mrzData.FechaVencimiento
	}

	best, bestConf := mergeReversoPasses(passes, expiry)
	if best.FechaVencimiento != "" && best.FechaEmision >= best.FechaVencimiento {
		warnings = append(warnings, "revisar fechas: el vencimiento leído no es posterior a la emisión")
		best.FechaVencimiento = ""
		delete(bestConf, "fecha_vencimiento")
	}
	if mrzData != nil {
		best.MRZ = mrzData
	}

	avisos := append(warnings, nameWarnings(bestConf, "padre", "madre")...)
	for _, pass := range passes {
		avisos = append(avisos, pass.avisos...)
	}
	var present []string
	for _, f := range reversoFields {
		if reversoFieldValue(best, f) != "" {
			present = append(present, f)
		}
	}
	avisos = clearFieldAvisos(avisos, present...)
	if profile.HasMRZ && !opt.SoloOCR {
		if mrzData == nil {
			avisos = append(avisos, "no se pudo leer la MRZ")
		} else {
			avisos = append(avisos, mrzWarnings...)
		}
	}

	bestVariant, bestWords := "", []cedula.Word(nil)
	bestScore := math.Inf(-1)
	for _, pass := range passes {
		if pass.data == nil || len(pass.words) == 0 {
			continue
		}
		if sc := scoreReverso(pass.data, pass.conf); sc > bestScore {
			bestScore, bestVariant, bestWords = sc, pass.variant, pass.words
		}
	}
	if opt.DebugDir != "" && bestVariant != "" {
		saveDebugWords(opt.DebugDir, "reverso-"+bestVariant+".json", bestVariant, bestWords)
	}
	opt.debugf("reverso elegido: variante=%s campos=%d", bestVariant, countReverso(best))

	codes := p.readCodesOnce(opt)
	if codes.Code128 != "" {
		best.CodigoBarras = codes.Code128
	}
	if codes.QR != "" {
		best.QR = codes.QR
	}
	if codes.Code128 != "" && mrzData != nil && mrzData.Documento != "" && codes.Code128 != mrzData.Documento {
		avisos = append(avisos, fmt.Sprintf("el código de barras (%s) no coincide con el documento de la MRZ (%s)", codes.Code128, mrzData.Documento))
	}

	m := p.Report().Metricas
	return &SideResult{
		Lado:        "reverso",
		Reverso:     best,
		Confianza:   bestConf,
		Avisos:      dedupe(avisos),
		Calidad:     m,
		Rectificado: p.rectified,
		Base:        p.base,
	}
}

type mrzAttempt struct {
	data     *cedula.MRZData
	warnings []string
	checks   int
	source   string
	order    int
}

func mrzNamePlausible(d *cedula.MRZData) bool {
	if d == nil || (d.Apellidos == "" && d.Nombres == "") {
		return false
	}
	for _, field := range []string{d.Apellidos, d.Nombres} {
		if field == "" {
			continue
		}
		for _, tok := range strings.Fields(field) {
			if len(tok) < 2 {
				return false
			}
			for _, r := range tok {
				if r < 'A' || r > 'Z' {
					return false
				}
			}
			if suspiciousNameToken(tok) {
				return false
			}
		}
	}
	return true
}

func mrzFieldCount(d *cedula.MRZData) int {
	n := 0
	for _, v := range []string{d.Documento, d.NUI, d.FechaNacimiento, d.FechaVencimiento, d.Apellidos, d.Nombres, d.Sexo, d.Nacionalidad} {
		if v != "" {
			n++
		}
	}
	return n
}

func mrzAttemptScore(a mrzAttempt) int {
	if a.data == nil {
		return -1
	}
	score := a.checks * 100
	if mrzNamePlausible(a.data) {
		score += 30
	}
	if a.data.NUI != "" {
		score += 5
	}
	return score + mrzFieldCount(a.data)
}

func mrzCrop(base image.Image, rectified bool, topFrac float64) image.Image {
	if !rectified {
		return base
	}
	w, h := imageSize(base)
	return imaging.Crop(base, image.Rect(0, int(topFrac*float64(h)), w, h))
}

// readMRZ prueba varias variantes y elige la lectura más consistente: más
// dígitos verificadores válidos, nombres plausibles y, en empate, la lectura
// de nombres que aparece con más frecuencia entre los intentos válidos.
func readMRZ(p *Prepared, opt Options, layout *cedula.Layout) (*cedula.MRZData, []string) {
	var attempts []mrzAttempt
	var lastErr error
	consider := func(img image.Image, psm int, whitelist, name, lang string) {
		text, err := ocr.Recognize(img, ocr.Options{Lang: lang, PSM: psm, Whitelist: whitelist})
		if err != nil {
			lastErr = err
			return
		}
		opt.debugf("MRZ OCR %s:\n%s", name, text)
		data, warnings, checks := cedula.ParseMRZFromText(text)
		if data == nil {
			return
		}
		attempts = append(attempts, mrzAttempt{
			data: data, warnings: warnings, checks: checks, source: name, order: len(attempts),
		})
		opt.debugf("MRZ %s: checks=%d documento=%q nui=%q apellidos=%q nombres=%q",
			name, checks, data.Documento, data.NUI, data.Apellidos, data.Nombres)
	}
	const mrzWhitelist = "ABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789<"
	extraLang := "eng"
	if ocr.HasLanguage("ocrb") {
		extraLang = "ocrb"
		opt.debugf("MRZ: usando modelo ocrb")
	}

	// Intento 1: franja inferior (desde 62% de la altura), gris + contraste + enfoque.
	crop1 := mrzCrop(p.base, p.rectified, 0.62)
	img1 := fitForOCR(crop1)
	g1 := imaging.Grayscale(img1)
	if g1.Bounds().Dx() < 1800 {
		g1 = imaging.Resize(g1, 1800, 0, imaging.Lanczos)
	}
	g1 = imaging.AdjustContrast(g1, 25)
	img1 = imaging.Sharpen(g1, 1.0)
	if opt.DebugDir != "" && !opt.Raw {
		saveDebugImage(opt.DebugDir, "reverso-mrz.png", img1)
	}
	consider(img1, ocr.PSMSingleBlock, mrzWhitelist, "1-crop", opt.lang())
	consider(img1, ocr.PSMSingleBlock, mrzWhitelist, "1-crop-"+extraLang, extraLang)

	// Intento 2: imagen original sin rectificar (cuando hubo rectificación).
	// En fotos con encuadres/realces distintos (p. ej. CamScanner) el texto de
	// la MRZ puede leerse mejor sin el remuestreo de la rectificación.
	if p.rectified && p.orig != nil {
		orig := fitForOCR(p.orig)
		og := imaging.Grayscale(orig)
		if og.Bounds().Dx() < 1800 {
			og = imaging.Resize(og, 1800, 0, imaging.Lanczos)
		}
		og = imaging.Sharpen(imaging.AdjustContrast(og, 25), 1.0)
		consider(og, ocr.PSMSingleBlock, mrzWhitelist, "2-original", opt.lang())
		consider(og, ocr.PSMSingleBlock, mrzWhitelist, "2-original-"+extraLang, extraLang)
	}

	// Intento 3: texto del layout de la página.
	if layout != nil {
		var textLines []string
		for i := range layout.Lines {
			line := &layout.Lines[i]
			var parts []string
			for _, c := range line.Cells {
				parts = append(parts, c.Text)
			}
			textLines = append(textLines, strings.Join(parts, " "))
		}
		if data, warnings, checks := cedula.ParseMRZFromText(strings.Join(textLines, "\n")); data != nil {
			attempts = append(attempts, mrzAttempt{
				data: data, warnings: warnings, checks: checks, source: "3-layout", order: len(attempts),
			})
			opt.debugf("MRZ 3-layout: checks=%d apellidos=%q nombres=%q", checks, data.Apellidos, data.Nombres)
		}
	}

	// Intento 4: iluminación normalizada.
	crop2 := mrzCrop(p.base, p.rectified, 0.60)
	img2 := fitForOCR(crop2)
	norm := preprocess.NormalizeIllumination(img2)
	img2 = imaging.Sharpen(imaging.AdjustContrast(norm, 25), 1.0)
	consider(img2, ocr.PSMSingleBlock, mrzWhitelist, "4-normalizada", opt.lang())

	// Intento 5: PSM automático sobre gris.
	img3 := imaging.Grayscale(fitForOCR(mrzCrop(p.base, p.rectified, 0.58)))
	img3 = imaging.Sharpen(imaging.AdjustContrast(img3, 20), 1.0)
	consider(img3, ocr.PSMAuto, mrzWhitelist, "5-auto", opt.lang())

	if len(attempts) == 0 {
		if lastErr != nil {
			return nil, []string{fmt.Sprintf("error leyendo MRZ: %v", lastErr)}
		}
		return nil, nil
	}

	// Elegir la mejor lectura.
	best := attempts[0]
	bestScore := mrzAttemptScore(best)
	for _, a := range attempts[1:] {
		if sc := mrzAttemptScore(a); sc > bestScore {
			best, bestScore = a, sc
		}
	}
	// Si hay varias lecturas con el mismo puntaje, preferir la de nombres
	// que más se repita entre las lecturas válidas.
	if best.checks >= 3 {
		freq := map[string]int{}
		for _, a := range attempts {
			if a.checks == best.checks && mrzNamePlausible(a.data) {
				key := strings.ToUpper(a.data.Apellidos) + "|" + strings.ToUpper(a.data.Nombres)
				freq[key]++
			}
		}
		if len(freq) > 1 {
			bestCount := 0
			var chosen mrzAttempt
			chosenOK := false
			for _, a := range attempts {
				if a.checks != best.checks || !mrzNamePlausible(a.data) {
					continue
				}
				key := strings.ToUpper(a.data.Apellidos) + "|" + strings.ToUpper(a.data.Nombres)
				sc := mrzAttemptScore(a)
				if freq[key] > bestCount || (freq[key] == bestCount && chosenOK && sc > mrzAttemptScore(chosen)) {
					bestCount = freq[key]
					chosen = a
					chosenOK = true
				}
			}
			if chosenOK && chosenCountBetter(freq, chosen, best) {
				best = chosen
			}
		}
	}

	if best.checks < 3 {
		best.warnings = append(best.warnings, fmt.Sprintf("MRZ con %d/3 dígitos verificadores válidos", best.checks))
	}
	return best.data, best.warnings
}

func chosenCountBetter(freq map[string]int, chosen, current mrzAttempt) bool {
	kc := strings.ToUpper(chosen.data.Apellidos) + "|" + strings.ToUpper(chosen.data.Nombres)
	kr := strings.ToUpper(current.data.Apellidos) + "|" + strings.ToUpper(current.data.Nombres)
	if freq[kc] != freq[kr] {
		return freq[kc] > freq[kr]
	}
	return mrzAttemptScore(chosen) > mrzAttemptScore(current)
}

func readCodes(p *Prepared, opt Options, profile format.Profile) decode.Result {
	var codes decode.Result
	if opt.SoloOCR {
		return codes
	}
	base := p.base
	w, h := imageSize(base)
	work := base
	if w > 2000 {
		work = imaging.Resize(base, 2000, 0, imaging.Lanczos)
		w, h = imageSize(work)
	}

	done := func() bool {
		okQR := !profile.HasQR || codes.QR != ""
		okC128 := !profile.HasCode128 || codes.Code128 != ""
		return okQR && okC128
	}

	// 1. Imagen completa a resolución de trabajo.
	if profile.HasQR {
		codes.QR = decode.QR(work)
	}
	if profile.HasCode128 && !done() {
		codes.Code128 = decode.Code128(work)
	}
	if done() {
		opt.debugf("códigos: qr=%q code128=%q", codes.QR, codes.Code128)
		return codes
	}

	// 1b. QR con binarización adaptativa (sombras/gradientes).
	if profile.HasQR && codes.QR == "" {
		codes.QR = decode.QRAdaptive(work)
	}
	if done() {
		opt.debugf("códigos: qr=%q code128=%q", codes.QR, codes.Code128)
		return codes
	}

	// 2. QR: recorte de la zona inferior derecha (donde va en el reverso) a
	// varias escalas. Muchas veces el QR solo decodifica en un tamaño puntual.
	if profile.HasQR && codes.QR == "" && p.rectified {
		qrCrop := imaging.Crop(work, image.Rect(
			int(0.74*float64(w)), int(0.32*float64(h)),
			w, int(0.72*float64(h)),
		))
		for _, tw := range []int{450, 600, 800, 1000, 1200} {
			scaled := qrCrop
			if qrCrop.Bounds().Dx() != tw {
				scaled = imaging.Resize(qrCrop, tw, 0, imaging.Lanczos)
			}
			if v := decode.QR(scaled); v != "" {
				codes.QR = v
				break
			}
		}
	}
	if profile.HasQR && codes.QR == "" && p.rectified {
		qrCrop := imaging.Crop(work, image.Rect(
			int(0.74*float64(w)), int(0.32*float64(h)),
			w, int(0.72*float64(h)),
		))
		codes.QR = decode.QRAdaptive(qrCrop)
	}
	if profile.HasQR && codes.QR == "" {
		for _, tw := range []int{1200, 1600, 2400} {
			scaled := imaging.Resize(base, tw, 0, imaging.Lanczos)
			if v := decode.QR(scaled); v != "" {
				codes.QR = v
				break
			}
		}
	}
	if profile.HasQR && codes.QR == "" {
		gray := imaging.AdjustContrast(imaging.Grayscale(work), 20)
		if v := decode.QR(gray); v != "" {
			codes.QR = v
		}
	}

	// 3. Code128: probar recortes del margen izquierdo con varias anchuras,
	// fondos y rotaciones (el código va vertical en el borde de la tarjeta).
	if profile.HasCode128 && codes.Code128 == "" && p.rectified {
		gray := imaging.AdjustContrast(imaging.Grayscale(work), 20)
		for _, source := range []image.Image{work, gray} {
			sw, sh := imageSize(source)
			y0 := int(0.03 * float64(sh))
			y1 := int(0.65 * float64(sh))
			for _, frac := range []float64{0.05, 0.07, 0.10, 0.14} {
				x1 := int(frac * float64(sw))
				if x1 < 16 {
					continue
				}
				strip := imaging.Crop(source, image.Rect(0, y0, x1, y1))
				if v := decode.Code128(imaging.Rotate90(strip)); v != "" {
					codes.Code128 = v
					break
				}
				if v := decode.Code128(imaging.Rotate270(strip)); v != "" {
					codes.Code128 = v
					break
				}
				if frac == 0.07 {
					if v := decode.Code128(strip); v != "" {
						codes.Code128 = v
						break
					}
				}
				if v := decode.Code128Adaptive(strip); v != "" {
					codes.Code128 = v
					break
				}
			}
			if codes.Code128 != "" {
				break
			}
		}
	}
	if profile.HasCode128 && codes.Code128 == "" {
		gray := imaging.AdjustContrast(imaging.Grayscale(work), 20)
		codes.Code128 = decode.Code128(gray)
	}

	// Fallback opcional con zbarimg (más tolerante con JPEG/QR degradados) si
	// está instalado. Se ejecuta sobre la imagen original, antes de rectificar.
	if (profile.HasQR && codes.QR == "") || (profile.HasCode128 && codes.Code128 == "") {
		ext := decode.External(p.path)
		if profile.HasQR && codes.QR == "" && ext.QR != "" {
			codes.QR = ext.QR
		}
		if profile.HasCode128 && codes.Code128 == "" && ext.Code128 != "" {
			codes.Code128 = ext.Code128
		}
	}

	opt.debugf("códigos: qr=%q code128=%q", codes.QR, codes.Code128)
	return codes
}

func dedupe(in []string) []string {
	seen := make(map[string]bool, len(in))
	out := make([]string, 0, len(in))
	for _, s := range in {
		if s == "" || seen[s] {
			continue
		}
		seen[s] = true
		out = append(out, s)
	}
	return out
}

func saveDebugImage(dir, name string, img image.Image) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return
	}
	f, err := os.Create(filepath.Join(dir, name))
	if err != nil {
		return
	}
	defer f.Close()
	_ = png.Encode(f, img)
}

type debugWord struct {
	Text string  `json:"text"`
	X0   int     `json:"x0"`
	Y0   int     `json:"y0"`
	X1   int     `json:"x1"`
	Y1   int     `json:"y1"`
	Conf float64 `json:"conf"`
}

func saveDebugWords(dir, name, variantName string, words []cedula.Word) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return
	}
	out := struct {
		Variant string      `json:"variant"`
		Words   []debugWord `json:"words"`
	}{Variant: variantName, Words: make([]debugWord, 0, len(words))}
	for _, w := range words {
		out.Words = append(out.Words, debugWord{
			Text: w.Text,
			X0:   w.Box.Min.X, Y0: w.Box.Min.Y, X1: w.Box.Max.X, Y1: w.Box.Max.Y,
			Conf: math.Round(w.Conf*10) / 10,
		})
	}
	b, err := json.MarshalIndent(out, "", "  ")
	if err != nil {
		return
	}
	_ = os.WriteFile(filepath.Join(dir, name), b, 0o644)
}
