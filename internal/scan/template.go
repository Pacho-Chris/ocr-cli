package scan

import (
	"fmt"
	"image"
	"math"
	"regexp"
	"sort"
	"strings"
	"sync"
	"unicode"

	"github.com/disintegration/imaging"

	"ocr-cli/internal/cedula"
	"ocr-cli/internal/format"
	"ocr-cli/internal/ocr"
	"ocr-cli/internal/preprocess"
)

type templateCandidate struct {
	values map[string]string
	conf   float64
	text   string
}

type templateCached struct {
	cand templateCandidate
	ok   bool
}

type templateCache struct {
	mu    sync.Mutex
	items map[string]templateCached
}

func newTemplateCache() *templateCache {
	return &templateCache{items: make(map[string]templateCached)}
}

func extractCached(base image.Image, tf format.TemplateField, lang string, opt Options, cache *templateCache) (templateCandidate, bool) {
	key := fmt.Sprintf("%s|%.4f|%.4f|%.4f|%.4f",
		tf.Field, tf.Rect[0], tf.Rect[1], tf.Rect[2], tf.Rect[3])
	if cache != nil {
		cache.mu.Lock()
		c, ok := cache.items[key]
		cache.mu.Unlock()
		if ok {
			return c.cand, c.ok
		}
	}
	cand, ok := extractTemplateField(base, tf, lang, opt)
	if cache != nil {
		cache.mu.Lock()
		cache.items[key] = templateCached{cand: cand, ok: ok}
		cache.mu.Unlock()
	}
	return cand, ok
}

// dynamicTemplateField reemplaza el rectángulo fijo de la plantilla por uno
// calculado desde la etiqueta detectada en el layout.
func dynamicTemplateField(tf format.TemplateField, layout *cedula.Layout, anchors []cedula.LabelAnchor, maxY int) (format.TemplateField, bool) {
	if layout == nil || layout.Width <= 0 || layout.Height <= 0 {
		return tf, false
	}
	rect, ok := dynamicRectForAnchor(layout, anchors, tf.Field, maxY)
	if !ok {
		return tf, false
	}
	tf.Rect = [4]float64{
		float64(rect.Min.X) / float64(layout.Width),
		float64(rect.Min.Y) / float64(layout.Height),
		float64(rect.Max.X) / float64(layout.Width),
		float64(rect.Max.Y) / float64(layout.Height),
	}
	return tf, true
}

var nuiTemplateRe = regexp.MustCompile(`NU[I1][\s.:\-]*([0-9OQILSB]{10})`)

var nuiDigitsRe = regexp.MustCompile(`[0-9][0-9OQILSB]{8,10}`)

// extractTemplateField recorta la región del campo y prueba variantes de
// preprocesado/OCR, devolviendo la mejor candidata válida.
func extractTemplateField(base image.Image, tf format.TemplateField, lang string, opt Options) (templateCandidate, bool) {
	b := base.Bounds()
	W, H := b.Dx(), b.Dy()
	rect := image.Rect(
		int(math.Round(tf.Rect[0]*float64(W))),
		int(math.Round(tf.Rect[1]*float64(H))),
		int(math.Round(tf.Rect[2]*float64(W))),
		int(math.Round(tf.Rect[3]*float64(H))),
	).Intersect(b)
	if rect.Dx() < 8 || rect.Dy() < 4 {
		return templateCandidate{}, false
	}
	crop := imaging.Crop(base, rect)

	// Preparar cada variante sólo si la anterior no resolvió el campo.
	cropW := crop.Bounds().Dx()
	var grayUp *image.Gray
	plain := func() image.Image {
		grayUp = preprocess.ToGray(imaging.Resize(crop, cropW*2, 0, imaging.Lanczos))
		return imaging.Sharpen(imaging.AdjustContrast(grayUp, 15), 0.8)
	}
	blue := func() image.Image {
		blueUp := imaging.Resize(blueChannel(crop), cropW*2, 0, imaging.Lanczos)
		return unsharpMild(blueUp, 1.0, 0.5)
	}

	primaryPSM := ocr.PSMSingleLine
	secondaryPSM := ocr.PSMSingleBlock
	if tf.Multi {
		primaryPSM = ocr.PSMSparseText
		secondaryPSM = ocr.PSMAuto
	}

	best := templateCandidate{}
	bestScore := -1.0
	acceptConf := 78.0
	voteCount := map[string]int{}
	voteScore := map[string]float64{}
	voteCand := map[string]templateCandidate{}
	pickBest := func() (templateCandidate, bool) {
		if tf.Kind == "placeDate" && len(voteCount) > 0 {
			keys := make([]string, 0, len(voteCount))
			for k := range voteCount {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			bestKey, bestN := "", -1
			for _, k := range keys {
				if voteCount[k] > bestN || (voteCount[k] == bestN && voteScore[k] > voteScore[bestKey]) {
					bestKey, bestN = k, voteCount[k]
				}
			}
			if bestKey != "" {
				return voteCand[bestKey], true
			}
		}
		if bestScore < 0 {
			return templateCandidate{}, false
		}
		return best, true
	}
	switch tf.Kind {
	case "dactilar", "nui", "blood", "sex", "date":
		acceptConf = 70.0
	case "placeDate":
		acceptConf = 74.0
	case "digits":
		acceptConf = 82.0
	}

	// Los límites de Otsu pueden producir varias veces el mismo umbral.
	// Conservar cada voto de fecha, pero reconocer cada imagen una sola vez.
	type attempt struct {
		name string
		psm  int
	}
	readings := make(map[attempt][]ocr.Word)
	tryImage := func(name string, img image.Image, psm int) bool {
		key := attempt{name, psm}
		words, seen := readings[key]
		if !seen {
			var err error
			words, err = ocr.RecognizeWords(img, ocr.Options{Lang: lang, PSM: psm})
			if err != nil {
				return false
			}
			readings[key] = words
		}
		if len(words) == 0 {
			return false
		}
		raw := joinOCRWords(words)
		conf := avgOCRConf(words)
		cand, ok := normalizeTemplate(raw, tf)
		if ok {
			ok = templatePlausible(tf, cand)
		}
		if ok {
			conf = templateConfidence(words, tf, cand)
		}
		opt.debugf("plantilla %s %s psm=%d conf=%.1f valido=%v raw=%q", tf.Field, name, psm, conf, ok, raw)
		if !ok {
			return false
		}
		cand.conf = conf
		cand.text = raw
		score := templateCandidateScore(tf, cand, conf)
		if isNameField(tf.Field) {
			score = fieldChoiceScore(tf.Field, cand.values[tf.Field], conf)
		}
		if score > bestScore {
			best = cand
			bestScore = score
		}
		if tf.Kind == "placeDate" {
			key := cand.values["fecha_emision"]
			voteCount[key]++
			if score >= voteScore[key] {
				voteScore[key] = score
				voteCand[key] = cand
			}
			return false
		}
		if isNameField(tf.Field) && len(strings.Fields(cand.values[tf.Field])) == 1 {
			return false
		}
		if tf.Multi && conf < 90 {
			return false
		}
		return conf >= acceptConf
	}

	// Pasadas rápidas: gris y canal azul (en el orden que mejor funciona según
	// el campo), probando el PSM principal y el alternativo de cada variante.
	first, second := plain, blue
	firstName, secondName := "plain", "blue"
	if tf.BlueFirst {
		first, second = blue, plain
		firstName, secondName = "blue", "plain"
	}
	img := first()
	if tryImage(firstName, img, primaryPSM) || tryImage(firstName, img, secondaryPSM) {
		return best, true
	}
	img = second()
	if tryImage(secondName, img, primaryPSM) || tryImage(secondName, img, secondaryPSM) {
		return best, true
	}
	// Umbrales fijos cerca de Otsu para quitar el fondo de seguridad.
	hist := make([]int, 256)
	for _, v := range grayUp.Pix {
		hist[v]++
	}
	otsu := preprocess.OtsuThreshold(hist)
	var thresholds []uint8
	for _, delta := range []int{-35, -20, -5, 10, 25, 40, -45, -60} {
		thresholds = append(thresholds, uint8(max(80, min(220, otsu+delta))))
	}
	for _, lv := range thresholds {
		bin := preprocess.Threshold(grayUp, lv)
		if opt.DebugDir != "" && !opt.Raw && lv == thresholds[0] {
			saveDebugImage(opt.DebugDir, "plantilla-"+tf.Field+"-bin.png", bin)
		}
		if tryImage(fmt.Sprintf("bin%d", lv), bin, primaryPSM) {
			return best, true
		}
	}
	for _, lv := range thresholds {
		bin := preprocess.Threshold(grayUp, lv)
		if tryImage(fmt.Sprintf("bin%d", lv), bin, secondaryPSM) {
			return best, true
		}
	}
	// Si ya hay una candidata válida con buena confianza, no hace falta pagar
	// la deconvolución (que es la parte más costosa).
	if bestScore >= 82 {
		return pickBest()
	}

	// Variante 3: deconvolución (para fotos desenfocadas) + escala + enfoque.
	sigma := 5.0 * float64(W) / 3200.0
	if sigma < 1.5 {
		sigma = 1.5
	}
	de := preprocess.Deblur(crop, sigma, 22)
	deUp := imaging.Resize(de, cropW*2, 0, imaging.Lanczos)
	deGray := preprocess.ToGray(deUp)
	deSharp := unsharpMild(imaging.AdjustContrast(deGray, 15), 1.0, 0.5)
	if opt.DebugDir != "" && !opt.Raw {
		saveDebugImage(opt.DebugDir, "plantilla-"+tf.Field+"-deblur.png", deSharp)
	}
	for _, v := range []struct {
		name string
		img  image.Image
	}{{"deblur", deSharp}} {
		if tryImage(v.name, v.img, primaryPSM) {
			return best, true
		}
		if tryImage(v.name, v.img, secondaryPSM) {
			return best, true
		}
	}
	// Deconvolución binarizada con los mismos umbrales.
	for _, lv := range thresholds[:2] {
		bin := preprocess.Threshold(deGray, lv)
		if tryImage(fmt.Sprintf("deblur-bin%d", lv), bin, primaryPSM) {
			return best, true
		}
		if tryImage(fmt.Sprintf("deblur-bin%d", lv), bin, secondaryPSM) {
			return best, true
		}
	}

	return pickBest()
}

func joinOCRWords(words []ocr.Word) string {
	parts := make([]string, len(words))
	for i, w := range words {
		parts[i] = w.Text
	}
	return strings.Join(parts, " ")
}

func avgOCRConf(words []ocr.Word) float64 {
	if len(words) == 0 {
		return 0
	}
	sum := 0.0
	n := 0
	for _, w := range words {
		if w.Confidence > 0 {
			sum += w.Confidence
			n++
		}
	}
	if n == 0 {
		return 0
	}
	return sum / float64(n)
}

// templateConfidence calcula la confianza usando solo las palabras que
// aportaron texto válido al candidato. Así el ruido de fondo (símbolos sueltos
// con confianza baja) no arrastra la confianza de un campo bien leído.
func templateConfidence(words []ocr.Word, tf format.TemplateField, cand templateCandidate) float64 {
	switch tf.Kind {
	case "letters", "place", "nacionalidad", "civil", "sex":
		target := cand.values[tf.Field]
		sum, n := 0.0, 0
		for _, w := range words {
			tok := lettersAndSpaces(w.Text)
			if tok == "" || !strings.Contains(target, tok) {
				continue
			}
			c := w.Confidence
			if c <= 0 {
				c = 1
			}
			sum += c
			n++
		}
		if n > 0 {
			return sum / float64(n)
		}
	}
	return avgOCRConf(words)
}

var templateLabelWords = map[string]bool{
	"APELLIDOS": true, "NOMBRES": true, "NACIONALIDAD": true, "FECHA": true,
	"NACIMIENTO": true, "LUGAR": true, "EMISION": true, "SEXO": true,
	"DOCUMENTO": true, "VENCIMIENTO": true, "FIRMA": true, "TITULAR": true,
	"CONDICION": true, "CIUDADANIA": true, "CIVIL": true, "ESTADO": true,
	"CONYUGE": true, "CONVIVIENTE": true, "DIRECTOR": true, "GENERAL": true,
	"TIPO": true, "SANGRE": true, "DONANTE": true, "CODIGO": true,
	"DACTILAR": true,
}

func templatePlausible(tf format.TemplateField, cand templateCandidate) bool {
	value := cand.values[tf.Field]
	switch tf.Kind {
	case "nui":
		return cedula.ValidateNUI(value)
	case "letters", "place":
		if labelish(value) {
			return false
		}
		if tf.Kind == "letters" {
			if !validNameValue(value) {
				return false
			}
			return true
		}
		if tf.Kind == "place" {
			if len(strings.ReplaceAll(value, " ", "")) < 5 {
				return false
			}
			hasLong := false
			for _, tok := range strings.Fields(value) {
				if len(tok) >= 3 {
					hasLong = true
					break
				}
			}
			if !hasLong {
				return false
			}
		}
	case "placeDate":
		place := cand.values["lugar_emision"]
		iso := cand.values["fecha_emision"]
		if place == "" || iso == "" || labelish(place) {
			return false
		}
		if !cedula.PlausibleDate("fecha_emision", iso) {
			return false
		}
	case "nacionalidad":
		return value == "ECUATORIANA"
	case "date":
		return cedula.PlausibleDate(tf.Field, value)
	}
	return true
}

func labelish(value string) bool {
	for _, tok := range strings.Fields(strings.ToUpper(value)) {
		tok = strings.TrimFunc(tok, func(r rune) bool { return !unicode.IsLetter(r) })
		if templateLabelWords[tok] {
			return true
		}
	}
	return false
}

func templateCandidateScore(tf format.TemplateField, cand templateCandidate, conf float64) float64 {
	value := cand.values[tf.Field]
	if tf.Kind == "placeDate" {
		value = cand.values["lugar_emision"] + " " + cand.values["fecha_emision"]
	}
	score := conf
	if tf.Kind == "place" || tf.Kind == "placeDate" {
		score += wordBonusWith(value, 10, 36)
		score += 8 * float64(cedula.PlaceHits(value))
	} else {
		score += meaningfulWordBonus(value)
	}
	if tf.Kind == "nacionalidad" && value == "ECUATORIANA" {
		score += 10
	}
	for _, tok := range strings.Fields(value) {
		if suspiciousToken(tok) {
			score -= 4
		}
	}
	return score
}

func meaningfulWordBonus(value string) float64 {
	return wordBonusWith(value, 4, 12)
}

func wordBonusWith(value string, perWord, cap float64) float64 {
	n := 0
	for _, tok := range strings.Fields(value) {
		if len(tok) >= 3 {
			n++
		}
	}
	if n > 1 {
		return math.Min(cap, perWord*float64(n-1))
	}
	return 0
}

func suspiciousToken(tok string) bool {
	if strings.ContainsAny(tok, "0123456789") {
		return false
	}
	letters := 0
	for _, r := range tok {
		if unicode.IsLetter(r) {
			letters++
		}
	}
	if letters == 0 || letters > 2 {
		return false
	}
	switch strings.ToUpper(tok) {
	case "DE", "DEL", "LA", "LAS", "EL", "LOS", "SAN", "Y":
		return false
	}
	return true
}

// normalizeTemplate valida y normaliza el texto OCR según el tipo de campo.
func normalizeTemplate(raw string, tf format.TemplateField) (templateCandidate, bool) {
	c := templateCandidate{}
	set := func(v string) (templateCandidate, bool) {
		c.values = map[string]string{tf.Field: v}
		return c, true
	}
	switch tf.Kind {
	case "letters":
		v := cleanNameValue(lettersAndSpaces(raw))
		if len(v) < 2 {
			return c, false
		}
		return set(v)
	case "place":
		v := lettersAndSpaces(raw)
		v = stripPlaceLabelPrefix(v)
		v = cedula.NormalizePlace(v)
		if len(strings.ReplaceAll(v, " ", "")) < 5 {
			return c, false
		}
		return set(v)
	case "nacionalidad":
		v := lettersAndSpaces(raw)
		if len(v) < 4 {
			return c, false
		}
		return set(cedula.NormalizeNacionalidad(v))
	case "civil":
		v := lettersAndSpaces(raw)
		if len(v) < 3 {
			return c, false
		}
		return set(v)
	case "date":
		v, ok := cedula.ParseSpanishDate(raw)
		if !ok || !cedula.PlausibleDate(tf.Field, v) {
			return c, false
		}
		return set(v)
	case "sex":
		v, ok := sexFromText(raw)
		if !ok {
			return c, false
		}
		return set(v)
	case "digits":
		v := digitsFromText(raw)
		if len(v) < 4 || len(v) > 12 {
			return c, false
		}
		return set(v)
	case "nui":
		up := strings.ToUpper(raw)
		if m := nuiTemplateRe.FindStringSubmatch(up); m != nil {
			d := digitsFromText(m[1])
			if len(d) == 10 {
				return set(d)
			}
		}
		// OCR suele leer "NUI.0102030405" como "RULO102030405": el prefijo se
		// come el 0 inicial y quedan 9 dígitos. Si encontramos una secuencia
		// de 9 dígitos al inicio de un token, anteponemos el 0.
		for _, tok := range strings.Fields(up) {
			if m := nuiDigitsRe.FindString(tok); m != "" {
				d := digitsFromText(m)
				if len(d) == 10 {
					return set(d)
				}
				if len(d) == 9 {
					return set("0" + d)
				}
			}
		}
		return c, false
	case "dactilar":
		v, ok := cedula.NormalizeDactilar(raw)
		if !ok {
			return c, false
		}
		return set(v)
	case "blood":
		v, ok := cedula.NormalizeBloodType(raw)
		if !ok {
			return c, false
		}
		return set(v)
	case "donor":
		v := cedula.NormalizeDonante(raw)
		if v == "" {
			return c, false
		}
		return set(v)
	case "placeDate":
		place, iso, ok := cedula.SplitPlaceDate(raw)
		if !ok || place == "" || !cedula.PlausibleDate("fecha_emision", iso) {
			return c, false
		}
		c.values = map[string]string{"lugar_emision": place, "fecha_emision": iso}
		return c, true
	}
	return c, false
}

// unsharpMild aplica una máscara de enfoque suave (equivalente a unsharp con
// cantidad amount), menos agresiva que imaging.Sharpen.
func unsharpMild(img image.Image, sigma, amount float64) *image.NRGBA {
	src := imaging.Clone(img)
	blurred := imaging.Blur(img, sigma)
	out := image.NewNRGBA(src.Bounds())
	for i := 0; i+3 < len(src.Pix) && i+3 < len(blurred.Pix); i += 4 {
		for c := 0; c < 3; c++ {
			v := float64(src.Pix[i+c]) + amount*(float64(src.Pix[i+c])-float64(blurred.Pix[i+c]))
			if v < 0 {
				v = 0
			} else if v > 255 {
				v = 255
			}
			out.Pix[i+c] = uint8(math.Round(v))
		}
		out.Pix[i+3] = 255
	}
	return out
}

func blueChannel(img image.Image) *image.Gray {
	b := img.Bounds()
	out := image.NewGray(image.Rect(0, 0, b.Dx(), b.Dy()))
	w := b.Dx()
	if src, ok := img.(*image.NRGBA); ok && src.Opaque() {
		for y := 0; y < b.Dy(); y++ {
			row := src.Pix[y*src.Stride:]
			for x := 0; x < w; x++ {
				out.Pix[y*w+x] = row[4*x+2]
			}
		}
		return out
	}
	for y := 0; y < b.Dy(); y++ {
		for x := 0; x < w; x++ {
			_, _, bl, _ := img.At(b.Min.X+x, b.Min.Y+y).RGBA()
			out.Pix[y*w+x] = uint8(bl >> 8)
		}
	}
	return out
}

// stripPlaceLabelPrefix quita un posible prefijo "LUGAR DE NACIMIENTO"
// capturado en el recorte del campo, incluso con errores de OCR.
func stripPlaceLabelPrefix(value string) string {
	toks := strings.Fields(value)
	for i, tok := range toks {
		up := strings.ToUpper(tok)
		if len(up) >= 7 && levenshtein(up, "NACIMIENTO") <= 3 {
			if i+1 <= len(toks) {
				return strings.Join(toks[i+1:], " ")
			}
		}
	}
	for len(toks) > 0 {
		up := strings.ToUpper(toks[0])
		if up == "DE" || len(up) >= 4 && levenshtein(up, "LUGAR") <= 2 {
			toks = toks[1:]
			continue
		}
		break
	}
	return strings.Join(toks, " ")
}

func lettersAndSpaces(raw string) string {
	var tokens []string
	for _, tok := range strings.Fields(raw) {
		norm := cedula.NormalizeText(tok)
		var sb strings.Builder
		for _, r := range norm {
			if unicode.IsLetter(r) {
				sb.WriteRune(r)
			}
		}
		letters := sb.String()
		if len([]rune(letters)) >= 2 || letters == "Y" {
			tokens = append(tokens, letters)
		}
	}
	return strings.Join(tokens, " ")
}

func digitsFromText(raw string) string {
	var sb strings.Builder
	for _, r := range strings.ToUpper(raw) {
		switch {
		case r >= '0' && r <= '9':
			sb.WriteRune(r)
		case r == 'O' || r == 'Q' || r == 'D':
			sb.WriteByte('0')
		case r == 'I' || r == 'L':
			sb.WriteByte('1')
		case r == 'Z':
			sb.WriteByte('2')
		case r == 'S':
			sb.WriteByte('5')
		case r == 'G' || r == 'B':
			sb.WriteByte('8')
		}
	}
	return sb.String()
}

func sexFromText(raw string) (string, bool) {
	c := cedula.Compact(raw)
	switch {
	case c == "":
		return "", false
	case strings.HasPrefix(c, "HOMBRE"), strings.HasPrefix(c, "MASCULINO"), c == "M", c == "H":
		return "HOMBRE", true
	case strings.HasPrefix(c, "MUJER"), strings.HasPrefix(c, "FEMENINO"), c == "F", c == "MUJ":
		return "MUJER", true
	}
	return "", false
}

func levenshtein(a, b string) int {
	ar, br := []rune(a), []rune(b)
	prev := make([]int, len(br)+1)
	curr := make([]int, len(br)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(ar); i++ {
		curr[0] = i
		for j := 1; j <= len(br); j++ {
			cost := 1
			if ar[i-1] == br[j-1] {
				cost = 0
			}
			m := prev[j] + 1
			if curr[j-1]+1 < m {
				m = curr[j-1] + 1
			}
			if prev[j-1]+cost < m {
				m = prev[j-1] + cost
			}
			curr[j] = m
		}
		prev, curr = curr, prev
	}
	return prev[len(br)]
}

// applyAnversoTemplates completa o corrige campos del anverso usando recortes
// calculados desde las etiquetas detectadas en el layout.
func applyAnversoTemplates(base image.Image, lang string, data *cedula.Anverso, conf map[string]float64, avisos []string, opt Options, cache *templateCache, layout *cedula.Layout, anchors []cedula.LabelAnchor) []string {
	for _, tf := range opt.profile().AnversoTemplates {
		current := anversoFieldValue(data, tf.Field)
		if current != "" && conf[tf.Field] >= 75 && plausibleFieldValue(tf.Field, current) &&
			(!isNameField(tf.Field) || len(strings.Fields(current)) > 1) {
			continue
		}
		useTF, dynamic := dynamicTemplateField(tf, layout, anchors, 0)
		if !dynamic {
			useTF = tf
		}
		cand, ok := extractCached(base, useTF, lang, opt, cache)
		if !ok {
			continue
		}
		if !dynamic {
			cand.conf *= 0.85
		}
		value := cand.values[tf.Field]
		if value == "" || !plausibleFieldValue(tf.Field, value) {
			continue
		}
		if current != "" && fieldChoiceScore(tf.Field, value, cand.conf) <= fieldChoiceScore(tf.Field, current, conf[tf.Field]) {
			continue
		}
		setAnversoField(data, tf.Field, value)
		conf[tf.Field] = round1(cand.conf)
		avisos = clearFieldAvisos(avisos, tf.Field)
		opt.debugf("anverso plantilla %s=%q conf=%.1f dinamica=%v (ocr=%q)", tf.Field, value, cand.conf, dynamic, cand.text)
	}
	return avisos
}

func applyReversoTemplates(base image.Image, lang string, data *cedula.Reverso, conf map[string]float64, avisos []string, opt Options, cache *templateCache, layout *cedula.Layout, anchors []cedula.LabelAnchor, maxY int) []string {
	for _, tf := range opt.profile().ReversoTemplates {
		current := reversoFieldValue(data, tf.Field)
		metricKey := tf.Field
		if tf.Field == "lugar_fecha_emision" {
			current = data.LugarEmision
			metricKey = "lugar_emision"
		}
		if current != "" && conf[metricKey] >= 75 && plausibleFieldValue(metricKey, current) &&
			(!isNameField(tf.Field) || len(strings.Fields(current)) > 1) {
			continue
		}
		useTF, dynamic := dynamicTemplateField(tf, layout, anchors, maxY)
		if !dynamic {
			useTF = tf
		}
		cand, ok := extractCached(base, useTF, lang, opt, cache)
		if !ok {
			continue
		}
		if !dynamic {
			cand.conf *= 0.85
		}
		if tf.Field == "lugar_fecha_emision" {
			place := cand.values["lugar_emision"]
			iso := cand.values["fecha_emision"]
			if place == "" || iso == "" {
				continue
			}
			if data.LugarEmision != "" && cand.conf <= conf[metricKey]+5 {
				continue
			}
			data.LugarEmision = place
			data.FechaEmision = iso
			conf["lugar_emision"] = round1(cand.conf)
			conf["fecha_emision"] = round1(cand.conf)
			avisos = clearFieldAvisos(avisos, "lugar_emision", "fecha_emision")
			opt.debugf("reverso plantilla lugar_fecha=%q %q conf=%.1f dinamica=%v (ocr=%q)", place, iso, cand.conf, dynamic, cand.text)
			continue
		}
		value := cand.values[tf.Field]
		if value == "" || !plausibleFieldValue(tf.Field, value) {
			continue
		}
		if current != "" {
			if isNameField(tf.Field) {
				if fieldChoiceScore(tf.Field, value, cand.conf) <= fieldChoiceScore(tf.Field, current, conf[tf.Field]) {
					continue
				}
			} else if cand.conf <= conf[tf.Field]+5 {
				continue
			}
		}
		setReversoField(data, tf.Field, value)
		conf[tf.Field] = round1(cand.conf)
		avisos = clearFieldAvisos(avisos, tf.Field)
		opt.debugf("reverso plantilla %s=%q conf=%.1f dinamica=%v (ocr=%q)", tf.Field, value, cand.conf, dynamic, cand.text)
	}
	return avisos
}

func anversoFieldValue(a *cedula.Anverso, field string) string {
	switch field {
	case "apellidos":
		return a.Apellidos
	case "nombres":
		return a.Nombres
	case "nacionalidad":
		return a.Nacionalidad
	case "fecha_nacimiento":
		return a.FechaNacimiento
	case "lugar_nacimiento":
		return a.LugarNacimiento
	case "sexo":
		return a.Sexo
	case "numero_documento":
		return a.NumeroDocumento
	case "numero_cedula":
		return a.NumeroCedula
	case "fecha_vencimiento":
		return a.FechaVencimiento
	case "estado_civil":
		return a.EstadoCivil
	case "nui":
		return a.NUI
	case "nat_can":
		return a.NatCan
	}
	return ""
}

func setAnversoField(a *cedula.Anverso, field, value string) {
	switch field {
	case "apellidos":
		a.Apellidos = value
	case "nombres":
		a.Nombres = value
	case "nacionalidad":
		a.Nacionalidad = value
	case "fecha_nacimiento":
		a.FechaNacimiento = value
	case "lugar_nacimiento":
		a.LugarNacimiento = value
	case "sexo":
		a.Sexo = value
	case "numero_documento":
		a.NumeroDocumento = value
	case "numero_cedula":
		a.NumeroCedula = value
	case "fecha_vencimiento":
		a.FechaVencimiento = value
	case "estado_civil":
		a.EstadoCivil = value
	case "nui":
		a.NUI = value
	case "nat_can":
		a.NatCan = value
	}
}

func reversoFieldValue(r *cedula.Reverso, field string) string {
	switch field {
	case "padre":
		return r.Padre
	case "madre":
		return r.Madre
	case "conyuge":
		return r.Conyuge
	case "estado_civil":
		return r.EstadoCivil
	case "lugar_emision":
		return r.LugarEmision
	case "fecha_emision":
		return r.FechaEmision
	case "fecha_vencimiento":
		return r.FechaVencimiento
	case "codigo_dactilar":
		return r.CodigoDactilar
	case "tipo_sangre":
		return r.TipoSangre
	case "donante":
		return r.Donante
	case "instruccion":
		return r.Instruccion
	case "profesion":
		return r.Profesion
	}
	return ""
}

func setReversoField(r *cedula.Reverso, field, value string) {
	switch field {
	case "padre":
		r.Padre = value
	case "madre":
		r.Madre = value
	case "conyuge":
		r.Conyuge = value
	case "estado_civil":
		r.EstadoCivil = value
	case "lugar_emision":
		r.LugarEmision = value
	case "fecha_emision":
		r.FechaEmision = value
	case "fecha_vencimiento":
		r.FechaVencimiento = value
	case "codigo_dactilar":
		r.CodigoDactilar = value
	case "tipo_sangre":
		r.TipoSangre = value
	case "donante":
		r.Donante = value
	case "instruccion":
		r.Instruccion = value
	case "profesion":
		r.Profesion = value
	}
}

func clearFieldAvisos(avisos []string, fields ...string) []string {
	keywords := map[string][]string{
		"fecha_nacimiento":  {"fecha de nacimiento"},
		"fecha_vencimiento": {"fecha de vencimiento"},
		"sexo":              {"sexo no reconocido"},
		"codigo_dactilar":   {"código dactilar"},
		"tipo_sangre":       {"tipo de sangre"},
		"donante":           {"valor de donante"},
		"lugar_emision":     {"lugar y fecha de emisión"},
		"fecha_emision":     {"lugar y fecha de emisión"},
	}
	out := make([]string, 0, len(avisos))
	for _, a := range avisos {
		drop := false
		for _, f := range fields {
			if a == "campo no detectado: "+f {
				drop = true
				break
			}
			for _, kw := range keywords[f] {
				if strings.Contains(a, kw) {
					drop = true
					break
				}
			}
			if drop {
				break
			}
		}
		if !drop {
			out = append(out, a)
		}
	}
	return out
}

func round1(v float64) float64 {
	return math.Round(v*10) / 10
}
