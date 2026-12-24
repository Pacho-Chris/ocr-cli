package clasica

import (
	"regexp"
	"sort"
	"strings"

	"ocr-cli/internal/cedula"
)

type textLine struct {
	idx   int
	text  string // texto normalizado (mayúsculas, sin acentos)
	raw   string
	words []cedula.Word
	conf  float64
	minX  int
	maxX  int
	minY  int
	maxY  int
}

func absInt(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

func editDistance(a, b string) int {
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

func avgConf(words []cedula.Word) float64 {
	sum, n := 0.0, 0
	for _, w := range words {
		if w.Conf > 0 {
			sum += w.Conf
			n++
		}
	}
	if n == 0 {
		return 0
	}
	return sum / float64(n)
}

// linesFromLayout arma líneas de texto normalizadas a partir del layout,
// filtrando palabras fuera del rango horizontal [minX, maxX] y, si
// skipSingle es true, tokens de una sola letra/dígito (ruido típico de OCR).
func linesFromLayout(layout *cedula.Layout, minX, maxX int, skipSingle bool) []textLine {
	var out []textLine
	for li := range layout.Lines {
		line := &layout.Lines[li]
		var words []cedula.Word
		for _, c := range line.Cells {
			for _, w := range c.Words {
				if minX > 0 && w.Box.Min.X < minX {
					continue
				}
				if maxX > 0 && w.Box.Min.X > maxX {
					continue
				}
				if strings.TrimSpace(w.Text) == "" {
					continue
				}
				if skipSingle && len([]rune(cedula.Compact(w.Text))) < 2 {
					continue
				}
				words = append(words, w)
			}
		}
		if len(words) == 0 {
			continue
		}
		sort.SliceStable(words, func(i, j int) bool {
			return words[i].Box.Min.X < words[j].Box.Min.X
		})
		parts := make([]string, len(words))
		for i, w := range words {
			parts[i] = w.Text
		}
		raw := strings.Join(parts, " ")
		norm := cedula.NormalizeText(raw)
		if norm == "" {
			continue
		}
		l := textLine{
			idx:   len(out),
			text:  norm,
			raw:   raw,
			words: words,
			conf:  avgConf(words),
			minX:  words[0].Box.Min.X,
			maxX:  words[0].Box.Max.X,
			minY:  words[0].Box.Min.Y,
			maxY:  words[0].Box.Max.Y,
		}
		for _, w := range words[1:] {
			if w.Box.Min.X < l.minX {
				l.minX = w.Box.Min.X
			}
			if w.Box.Max.X > l.maxX {
				l.maxX = w.Box.Max.X
			}
			if w.Box.Min.Y < l.minY {
				l.minY = w.Box.Min.Y
			}
			if w.Box.Max.Y > l.maxY {
				l.maxY = w.Box.Max.Y
			}
		}
		out = append(out, l)
	}
	return out
}

func tokenLike(tok, target string, maxDist int) bool {
	t := cedula.Compact(tok)
	if t == "" {
		return false
	}
	if t == target {
		return true
	}
	if absInt(len(t)-len(target)) > maxDist {
		return false
	}
	return editDistance(t, target) <= maxDist
}

func hasTokenLike(l textLine, target string, maxDist int) bool {
	for _, tok := range strings.Fields(l.text) {
		if tokenLike(tok, target, maxDist) {
			return true
		}
	}
	return false
}

func tokenIndexLike(tokens []string, target string, maxDist int) int {
	for i, tok := range tokens {
		if tokenLike(tok, target, maxDist) {
			return i
		}
	}
	return -1
}

func isFrontLabel(l textLine) bool {
	toks := strings.Fields(l.text)
	for _, tok := range toks {
		for _, kw := range []string{"APELLIDOS", "NOMBRES", "NUMEBRES", "LUGAR", "FECHA", "NACIONALIDAD", "SEXO", "ESTADO", "CEDULA", "CIUDADANIA"} {
			maxDist := 1
			if len(kw) >= 8 {
				maxDist = 2
			}
			if tokenLike(tok, kw, maxDist) {
				return true
			}
		}
	}
	return false
}

func isReverseLabel(l textLine) bool {
	toks := strings.Fields(l.text)
	for _, tok := range toks {
		for _, kw := range []string{"APELLIDOS", "NOMBRES", "NUMEBRES", "LUGAR", "FECHA", "EXPIRACION", "PROFESION", "OCUPACION", "INSTRUCCION", "DIRECTOR"} {
			maxDist := 1
			if len(kw) >= 8 {
				maxDist = 3
			}
			if tokenLike(tok, kw, maxDist) {
				return true
			}
		}
	}
	return false
}

func collectAligned(lines []textLine, labelIdx, tol, maxLines int, stop func(textLine) bool) []textLine {
	if labelIdx < 0 || labelIdx+1 >= len(lines) {
		return nil
	}
	refX := lines[labelIdx].minX
	var out []textLine
	for i := labelIdx + 1; i < len(lines) && len(out) < maxLines; i++ {
		l := lines[i]
		if stop != nil && stop(l) {
			break
		}
		if absInt(l.minX-refX) > tol {
			continue
		}
		out = append(out, l)
	}
	return out
}

func joinLineTexts(ls []textLine) string {
	parts := make([]string, 0, len(ls))
	for _, l := range ls {
		parts = append(parts, l.text)
	}
	return strings.Join(parts, " ")
}

func joinLineWordsConf(ls []textLine) float64 {
	var all []cedula.Word
	for _, l := range ls {
		all = append(all, l.words...)
	}
	return avgConf(all)
}

func lettersOnly(s string) bool {
	for _, r := range s {
		if r < 'A' || r > 'Z' {
			return false
		}
	}
	return s != ""
}

var (
	docPrefixRe = regexp.MustCompile(`(?i)\bN[o0°º.]*\s*([0-9]{9}\s*-?\s*[0-9])`)
	nuiPrefixRe = regexp.MustCompile(`(?i)\bNU[I1]\s*[:.]?\s*([0-9]{9}\s*-?\s*[0-9])`)
	docTokenRe  = regexp.MustCompile(`^[0-9]{9}-[0-9]$|^[0-9]{10}$`)
)

func findDoc(lines []textLine) (string, float64) {
	for _, l := range lines {
		for _, re := range []*regexp.Regexp{docPrefixRe, nuiPrefixRe} {
			if m := re.FindStringSubmatch(l.raw); m != nil {
				digits := digitsOnlyLocal(m[1])
				if len(digits) == 10 {
					return digits, l.conf
				}
			}
		}
	}
	for _, l := range lines {
		for _, w := range l.words {
			tok := strings.TrimSpace(w.Text)
			tok = strings.Trim(tok, ".,:;")
			if !docTokenRe.MatchString(tok) {
				continue
			}
			digits := digitsOnlyLocal(tok)
			if len(digits) == 10 {
				return digits, w.Conf
			}
		}
	}
	return "", 0
}

func digitsOnlyLocal(s string) string {
	var sb strings.Builder
	for _, r := range s {
		if r >= '0' && r <= '9' {
			sb.WriteRune(r)
		}
	}
	return sb.String()
}

func findNames(lines []textLine, width int) (apellidos, nombres string, confA, confN float64, lastIdx int) {
	lastIdx = -1
	tol := int(0.12 * float64(width))
	labelIdx := -1
	for i, l := range lines {
		if hasTokenLike(l, "APELLIDOS", 3) || hasTokenLike(l, "NOMBRES", 3) || hasTokenLike(l, "NUMEBRES", 2) ||
			strings.Contains(l.text, "APELLIDOS") || strings.Contains(l.text, "APELLIADIC") {
			labelIdx = i
			break
		}
	}
	var nameLines []textLine
	if labelIdx >= 0 {
		cand := collectAligned(lines, labelIdx, tol, 4, isFrontLabel)
		for _, l := range cand {
			if l.conf < 30 || strings.ContainsAny(l.text, "0123456789") {
				continue
			}
			ok := true
			for _, tok := range strings.Fields(l.text) {
				if len(tok) < 2 || !lettersOnly(tok) {
					ok = false
					break
				}
			}
			if ok {
				nameLines = append(nameLines, l)
			}
			if len(nameLines) == 2 {
				break
			}
		}
	}
	if len(nameLines) < 2 {
		// Fallback: líneas de nombres entre "CIUDADANIA" y "LUGAR".
		startIdx, endIdx := -1, len(lines)
		for i, l := range lines {
			if hasTokenLike(l, "CIUDADANIA", 3) || strings.Contains(l.text, "CIUDADANIA") {
				startIdx = i
			}
			if startIdx >= 0 && i > startIdx && hasTokenLike(l, "LUGAR", 1) {
				endIdx = i
				break
			}
		}
		var cand []textLine
		if startIdx >= 0 {
			for i := startIdx + 1; i < endIdx; i++ {
				l := lines[i]
				toks := strings.Fields(l.text)
				if len(toks) < 2 || len(toks) > 4 || l.conf < 40 || isFrontLabel(l) {
					continue
				}
				ok := true
				for _, tok := range toks {
					if len(tok) < 2 || !lettersOnly(tok) {
						ok = false
						break
					}
				}
				if ok {
					cand = append(cand, l)
				}
				if len(cand) == 2 {
					break
				}
			}
		}
		if len(cand) == 2 {
			nameLines = cand
		}
	}
	if len(nameLines) >= 2 {
		apellidos = strings.Join(strings.Fields(nameLines[0].text), " ")
		nombres = strings.Join(strings.Fields(nameLines[1].text), " ")
		confA = nameLines[0].conf
		confN = nameLines[1].conf
		lastIdx = nameLines[1].idx
	}
	return
}

func findPlace(lines []textLine, width int) (string, float64) {
	tol := int(0.12 * float64(width))
	idx := -1
	for i, l := range lines {
		if hasTokenLike(l, "LUGAR", 2) {
			idx = i
			break
		}
	}
	if idx < 0 {
		return "", 0
	}
	// Por si el valor viene en la misma línea después de la etiqueta.
	// En las muestras siempre está debajo.
	vals := collectAligned(lines, idx, tol, 4, isFrontLabel)
	if len(vals) == 0 {
		return "", 0
	}
	place := cedula.NormalizePlace(joinLineTexts(vals))
	if place == "" {
		return "", 0
	}
	return place, joinLineWordsConf(vals)
}

// findPlaceFallback ubica el lugar de nacimiento cuando el OCR perdió la
// etiqueta "LUGAR DE NACIMIENTO": toma las líneas alfabéticas posteriores a
// los nombres y anteriores a la fecha de nacimiento/nacionalidad.
func findPlaceFallback(lines []textLine, apellidos, nombres string, width int) (string, float64) {
	start := -1
	for i, l := range lines {
		t := strings.Join(strings.Fields(l.text), " ")
		if apellidos != "" && t == apellidos {
			start = i
		}
		if nombres != "" && t == nombres && i >= start {
			start = i
		}
	}
	if start < 0 {
		return "", 0
	}
	var vals []textLine
	for i := start + 1; i < len(lines); i++ {
		l := lines[i]
		if strings.Contains(l.text, "NACIONALIDAD") || strings.Contains(l.text, "SEXO") ||
			strings.Contains(l.text, "ESTADO") || strings.Contains(l.text, "APELLIDOS") {
			break
		}
		if _, ok := cedula.ParseAnyDate(l.text); ok {
			break
		}
		if l.conf < 40 {
			continue
		}
		ok := true
		for _, tok := range strings.Fields(l.text) {
			if len(tok) < 2 || !lettersOnly(tok) {
				ok = false
				break
			}
		}
		if !ok {
			continue
		}
		vals = append(vals, l)
		if len(vals) >= 4 {
			break
		}
	}
	if len(vals) == 0 {
		return "", 0
	}
	place := cedula.NormalizePlace(joinLineTexts(vals))
	if place == "" {
		return "", 0
	}
	return place, joinLineWordsConf(vals)
}

func findBirthDate(lines []textLine, width int) (string, float64) {
	tol := int(0.12 * float64(width))
	for i, l := range lines {
		if !hasTokenLike(l, "FECHA", 1) && !strings.Contains(l.text, "FECHA") {
			continue
		}
		if iso, ok := cedula.ParseAnyDate(l.text); ok && cedula.PlausibleDate("fecha_nacimiento", iso) {
			return iso, l.conf
		}
		vals := collectAligned(lines, i, tol, 1, isFrontLabel)
		for _, v := range vals {
			if iso, ok := cedula.ParseAnyDate(v.text); ok && cedula.PlausibleDate("fecha_nacimiento", iso) {
				return iso, v.conf
			}
		}
	}
	// Fallback: alguna línea con fecha ISO plausible (la etiqueta puede estar
	// ilegible por el color claro del texto).
	for _, l := range lines {
		if iso, ok := cedula.ParseAnyDate(l.text); ok && cedula.PlausibleDate("fecha_nacimiento", iso) {
			return iso, l.conf
		}
	}
	return "", 0
}

func findNationality(lines []textLine, width int) (string, float64) {
	tol := int(0.12 * float64(width))
	for i, l := range lines {
		up := l.text
		if pos := strings.Index(up, "NACIONALIDAD"); pos >= 0 {
			rest := strings.TrimSpace(up[pos+len("NACIONALIDAD"):])
			conf := l.conf
			if rest == "" {
				vals := collectAligned(lines, i, tol, 1, isFrontLabel)
				if len(vals) > 0 {
					rest = vals[0].text
					conf = vals[0].conf
				}
			}
			if rest != "" {
				return cedula.NormalizeNacionalidad(rest), conf
			}
		}
	}
	return "", 0
}

func normalizeSexLocal(raw string) (string, bool) {
	c := cedula.Compact(raw)
	switch {
	case strings.HasPrefix(c, "HOMBRE"), strings.HasPrefix(c, "MASCULINO"), c == "M", c == "H":
		return "HOMBRE", true
	case strings.HasPrefix(c, "MUJER"), strings.HasPrefix(c, "FEMENINO"), c == "F", c == "MUJ":
		return "MUJER", true
	}
	return "", false
}

func findSex(lines []textLine, width int) (string, float64) {
	tol := int(0.12 * float64(width))
	for i, l := range lines {
		toks := strings.Fields(l.text)
		idx := tokenIndexLike(toks, "SEXO", 1)
		rest := ""
		conf := l.conf
		if idx >= 0 {
			rest = strings.Join(toks[idx+1:], " ")
		} else if pos := strings.Index(l.text, "SEXO"); pos >= 0 {
			// Etiqueta pegada al valor, p. ej. "SEXOHOMBRE".
			rest = strings.TrimSpace(l.text[pos+len("SEXO"):])
		} else {
			continue
		}
		if rest == "" {
			vals := collectAligned(lines, i, tol, 1, isFrontLabel)
			if len(vals) > 0 {
				rest = vals[0].text
				conf = vals[0].conf
			}
		}
		if sex, ok := normalizeSexLocal(rest); ok {
			return sex, conf
		}
	}
	return "", 0
}

func normalizeCivil(raw string) string {
	normalized := cedula.NormalizeText(raw)
	c := strings.ReplaceAll(normalized, " ", "")
	if c == "" {
		return ""
	}
	candidates := []string{
		"SOLTERO", "SOLTERA", "CASADO", "CASADA", "VIUDO", "VIUDA",
		"DIVORCIADO", "DIVORCIADA", "UNIONDEHECHO", "UNIONLIBRE",
	}
	best, bestDist := "", 99
	for _, cand := range candidates {
		// Algunos recortes incluyen fragmentos de la firma después del
		// estado civil. Respetar el límite de palabra antes de comparar.
		if strings.HasPrefix(normalized, cand+" ") {
			best, bestDist = cand, 0
			break
		}
		d := editDistance(c, cand)
		if d < bestDist {
			best, bestDist = cand, d
		}
	}
	if bestDist <= 3 {
		if best == "UNIONDEHECHO" || best == "UNIONLIBRE" {
			return "UNION DE HECHO"
		}
		return best
	}
	return strings.Join(strings.Fields(raw), " ")
}

func findCivil(lines []textLine, width int) (string, float64) {
	tol := int(0.12 * float64(width))
	for i, l := range lines {
		toks := strings.Fields(l.text)
		if tokenIndexLike(toks, "ESTADO", 1) < 0 && !strings.Contains(l.text, "ESTADO") {
			continue
		}
		rest := ""
		conf := l.conf
		if pos := strings.Index(l.text, "CIVIL"); pos >= 0 {
			rest = strings.TrimSpace(l.text[pos+len("CIVIL"):])
		}
		if rest == "" {
			vals := collectAligned(lines, i, tol, 1, isFrontLabel)
			if len(vals) > 0 {
				rest = vals[0].text
				conf = vals[0].conf
			}
		}
		if civil := normalizeCivil(rest); civil != "" {
			return civil, conf
		}
	}
	return "", 0
}

// findInstruction extrae el nivel de instrucción del reverso (por ejemplo
// "SUPERIOR"). La etiqueta "INSTRUCCIÓN" va arriba y el valor debajo, en la
// misma columna (no se toman valores de otras columnas de la misma línea).
func findInstruction(lines []textLine, width int) (string, float64) {
	tol := int(0.12 * float64(width))
	for i, l := range lines {
		if !hasTokenLike(l, "INSTRUCCION", 2) && !strings.Contains(l.text, "INSTRUCCION") {
			continue
		}
		refX := l.minX
		vals := collectAligned(lines, i, tol, 1, isReverseLabel)
		for _, v := range vals {
			var words []cedula.Word
			for _, w := range v.words {
				if absInt(w.Box.Min.X-refX) <= tol {
					words = append(words, w)
				}
			}
			if len(words) == 0 {
				continue
			}
			txt := strings.Join(strings.Fields(cedula.NormalizeText(joinWords(words))), " ")
			if txt != "" && len(txt) >= 2 {
				return txt, v.conf
			}
		}
	}
	return "", 0
}

func joinWords(ws []cedula.Word) string {
	parts := make([]string, len(ws))
	for i, w := range ws {
		parts[i] = w.Text
	}
	return strings.Join(parts, " ")
}

// ParseAnverso extrae los campos del frente de la cédula amarilla.
func ParseAnverso(layout *cedula.Layout) (*cedula.Anverso, map[string]float64, []string) {
	data := &cedula.Anverso{}
	conf := make(map[string]float64)
	lines := linesFromLayout(layout, int(0.26*float64(layout.Width)), 0, false)

	if digits, c := findDoc(lines); digits != "" {
		data.NumeroDocumento = digits
		data.NumeroCedula = digits
		conf["numero_documento"] = round1(c)
		conf["numero_cedula"] = round1(c)
	}
	ap, nom, ca, cn, lastNamesIdx := findNames(lines, layout.Width)
	if ap != "" || nom != "" {
		data.Apellidos = ap
		data.Nombres = nom
		if ap != "" {
			conf["apellidos"] = round1(ca)
		}
		if nom != "" {
			conf["nombres"] = round1(cn)
		}
	}
	place, placeConf := findPlace(lines, layout.Width)
	if place == "" {
		place, placeConf = findPlaceFallback(lines, ap, nom, layout.Width)
	}
	_ = lastNamesIdx
	if place != "" {
		data.LugarNacimiento = place
		conf["lugar_nacimiento"] = round1(placeConf)
	}
	if iso, c := findBirthDate(lines, layout.Width); iso != "" {
		data.FechaNacimiento = iso
		conf["fecha_nacimiento"] = round1(c)
	}
	if nac, c := findNationality(lines, layout.Width); nac != "" {
		data.Nacionalidad = nac
		conf["nacionalidad"] = round1(c)
	}
	if sex, c := findSex(lines, layout.Width); sex != "" {
		data.Sexo = sex
		conf["sexo"] = round1(c)
	}
	if civil, c := findCivil(lines, layout.Width); civil != "" {
		data.EstadoCivil = civil
		conf["estado_civil"] = round1(c)
	}
	// En la cédula amarilla el NUI es el mismo número impreso como "No." /
	// "NUI" (con o sin dígito verificador separado por guion).
	if data.NumeroDocumento != "" {
		data.NUI = data.NumeroDocumento
		conf["nui"] = conf["numero_documento"]
	}

	var avisos []string
	required := []struct{ field, value string }{
		{"apellidos", data.Apellidos},
		{"nombres", data.Nombres},
		{"numero_documento", data.NumeroDocumento},
		{"fecha_nacimiento", data.FechaNacimiento},
		{"sexo", data.Sexo},
	}
	for _, r := range required {
		if r.value == "" {
			avisos = append(avisos, "campo no detectado: "+r.field)
		}
	}
	return data, conf, avisos
}

func round1(v float64) float64 {
	return float64(int(v*10+0.5)) / 10
}

// ParseReverso extrae los campos del reverso de la cédula amarilla.
func ParseReverso(layout *cedula.Layout, mrz *cedula.MRZData) (*cedula.Reverso, map[string]float64, []string) {
	data := &cedula.Reverso{MRZ: mrz}
	conf := make(map[string]float64)
	// Texto principal del reverso (columna izquierda/central). La columna
	// derecha tiene huella y código de barras que generan ruido; el código
	// dactilar se busca aparte sobre todas las líneas.
	allLines := linesFromLayout(layout, 0, 0, true)
	lines := linesFromLayout(layout, 0, int(0.62*float64(layout.Width)), true)
	tol := int(0.12 * float64(layout.Width))

	// Padre y madre: las dos primeras líneas con etiqueta APELLIDOS...
	var nameLabels []int
	for i, l := range lines {
		if hasTokenLike(l, "APELLIDOS", 3) {
			nameLabels = append(nameLabels, i)
		}
	}
	if len(nameLabels) > 0 {
		vals := collectAligned(lines, nameLabels[0], tol, 2, isReverseLabel)
		var good []textLine
		for _, v := range vals {
			if v.conf >= 35 && len(strings.Fields(v.text)) > 0 {
				good = append(good, v)
			}
		}
		if len(good) > 0 {
			if txt := strings.Join(strings.Fields(joinLineTexts(good)), " "); txt != "" {
				data.Padre = txt
				conf["padre"] = round1(joinLineWordsConf(good))
			}
		}
	}
	if len(nameLabels) > 1 {
		vals := collectAligned(lines, nameLabels[1], tol, 2, isReverseLabel)
		var good []textLine
		for _, v := range vals {
			if v.conf >= 35 && len(strings.Fields(v.text)) > 0 {
				good = append(good, v)
			}
		}
		if len(good) > 0 {
			if txt := strings.Join(strings.Fields(joinLineTexts(good)), " "); txt != "" {
				data.Madre = txt
				conf["madre"] = round1(joinLineWordsConf(good))
			}
		}
	}

	// Lugar y fecha de expedición.
	emisionIdx := -1
	for i, l := range lines {
		if hasTokenLike(l, "LUGAR", 2) && hasTokenLike(l, "FECHA", 1) {
			emisionIdx = i
			place, iso, ok := cedula.SplitPlaceDate(l.text)
			if !ok {
				vals := collectAligned(lines, i, tol, 3, isReverseLabel)
				place, iso, ok = cedula.SplitPlaceDate(joinLineTexts(vals))
				if ok {
					conf["lugar_emision"] = round1(joinLineWordsConf(vals))
					conf["fecha_emision"] = round1(joinLineWordsConf(vals))
				}
			} else {
				conf["lugar_emision"] = round1(l.conf)
				conf["fecha_emision"] = round1(l.conf)
			}
			if ok {
				if p := cedula.NormalizePlace(place); p != "" {
					data.LugarEmision = p
				}
				if cedula.PlausibleDate("fecha_emision", iso) {
					data.FechaEmision = iso
				}
			}
			break
		}
	}

	// Fecha de expiración: buscar la etiqueta o una fecha posterior a la
	// expedición.
	findExpiry := func(start int) (string, float64, bool) {
		for i := start; i < len(lines); i++ {
			l := lines[i]
			if iso, ok := cedula.ParseAnyDate(l.text); ok && cedula.PlausibleDate("fecha_vencimiento", iso) && iso != data.FechaEmision {
				return iso, l.conf, true
			}
		}
		return "", 0, false
	}
	start := 0
	if emisionIdx >= 0 {
		start = emisionIdx + 1
	}
	if iso, c, ok := findExpiry(start); ok {
		data.FechaVencimiento = iso
		conf["fecha_vencimiento"] = round1(c)
	} else if emisionIdx >= 0 {
		if iso, c, ok := findExpiry(0); ok {
			data.FechaVencimiento = iso
			conf["fecha_vencimiento"] = round1(c)
		}
	}

	// Código dactilar: probar palabras y textos de celdas.
	for _, l := range allLines {
		for _, w := range l.words {
			if code, ok := cedula.NormalizeDactilar(w.Text); ok {
				data.CodigoDactilar = code
				conf["codigo_dactilar"] = round1(w.Conf)
				break
			}
		}
		if data.CodigoDactilar != "" {
			break
		}
	}

	if inst, c := findInstruction(lines, layout.Width); inst != "" {
		data.Instruccion = inst
		conf["instruccion"] = round1(c)
	}

	var avisos []string
	for _, r := range []struct{ field, value string }{
		{"padre", data.Padre},
		{"madre", data.Madre},
	} {
		if r.value == "" {
			avisos = append(avisos, "campo no detectado: "+r.field)
		}
	}
	return data, conf, avisos
}
