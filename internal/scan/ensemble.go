package scan

import (
	"math"
	"sort"
	"strings"
	"time"

	"ocr-cli/internal/cedula"
)

var anversoFields = []string{
	"apellidos", "nombres", "nacionalidad", "fecha_nacimiento",
	"lugar_nacimiento", "sexo", "numero_documento", "numero_cedula",
	"fecha_vencimiento", "estado_civil", "nui", "nat_can",
}

var reversoFields = []string{
	"padre", "madre", "conyuge", "estado_civil", "lugar_emision", "fecha_emision",
	"fecha_vencimiento", "codigo_dactilar", "tipo_sangre", "donante",
	"instruccion", "profesion",
}

type anversoPassResult struct {
	data    *cedula.Anverso
	conf    map[string]float64
	avisos  []string
	words   []cedula.Word
	variant string
}

type reversoPassResult struct {
	data    *cedula.Reverso
	conf    map[string]float64
	avisos  []string
	words   []cedula.Word
	layout  *cedula.Layout
	variant string
}

var nonNameWords = map[string]bool{
	"ECUATORIANA": true, "ECUATORIANO": true, "HOMBRE": true, "MUJER": true,
	"SOLTERO": true, "SOLTERA": true, "CASADO": true, "CASADA": true,
	"VIUDO": true, "VIUDA": true, "DIVORCIADO": true, "DIVORCIADA": true,
	"UNION": true, "HECHO": true, "CIUDADANIA": true, "CONDICION": true,
	"SEXO": true, "SANGRE": true, "DONANTE": true, "TIPO": true,
	"FIRMA": true, "TITULAR": true, "DIRECTOR": true, "GENERAL": true,
}

var shortNameTokens = map[string]bool{
	"Y": true, "DE": true, "DEL": true, "LA": true, "LAS": true, "LOS": true,
	"EL": true, "SAN": true, "ANA": true, "PAZ": true, "LUZ": true, "SOL": true,
	"FE": true, "REY": true, "GIL": true, "MAR": true, "MIA": true, "LIA": true,
	"NOE": true, "EVA": true, "ADA": true, "IDA": true,
}

func suspiciousNameToken(tok string) bool {
	runes := []rune(tok)
	if shortNameTokens[tok] {
		return false
	}
	for i := 2; i < len(runes); i++ {
		if runes[i] == runes[i-1] && runes[i] == runes[i-2] {
			return true
		}
	}
	if len(runes) >= 2 {
		vowels := 0
		for _, r := range runes {
			if strings.ContainsRune("AEIOUY", r) {
				vowels++
			}
		}
		// Evita ruido de fondo sin descartar nombres cortos como KIM o ALI.
		if vowels == 0 || (len(runes) >= 4 && vowels == len(runes)) {
			return true
		}
	}
	return false
}

func isNameField(field string) bool {
	switch field {
	case "nombres", "apellidos", "padre", "madre", "conyuge":
		return true
	}
	return false
}

// cleanNameValue recorta un valor de nombre al prefijo de tokens plausibles:
// así se descarta el ruido de OCR que suele aparecer después del nombre real
// (p. ej. "LOPEZ RUIZ ANA MARIA | P Iaia").
func cleanNameValue(v string) string {
	tokens := strings.Fields(strings.ToUpper(strings.TrimSpace(v)))
	out := make([]string, 0, len(tokens))
	for i, tok := range tokens {
		// Dos fragmentos cortos consecutivos en una lectura muy larga
		// suelen indicar que el OCR entró en el fondo de seguridad.
		if len(tokens) >= 8 && i+1 < len(tokens) && len(tok) <= 3 && len(tokens[i+1]) <= 3 &&
			!shortNameTokens[tok] && !shortNameTokens[tokens[i+1]] {
			break
		}
		if len([]rune(tok)) == 1 && tok == "Y" {
			out = append(out, tok)
			continue
		}
		ok := true
		for _, r := range tok {
			if r < 'A' || r > 'Z' {
				ok = false
				break
			}
		}
		if !ok || len([]rune(tok)) < 2 || nonNameWords[tok] || templateLabelWords[tok] || suspiciousNameToken(tok) {
			break
		}
		out = append(out, tok)
	}
	return strings.Join(out, " ")
}

func validNameValue(v string) bool {
	if labelish(v) {
		return false
	}
	tokens := strings.Fields(v)
	if len(tokens) == 0 || len(tokens) > 8 || tokens[0] == "Y" || tokens[len(tokens)-1] == "Y" {
		return false
	}
	for _, tok := range tokens {
		for _, r := range tok {
			if r < 'A' || r > 'Z' {
				return false
			}
		}
		if (len([]rune(tok)) < 2 && tok != "Y") || nonNameWords[tok] || suspiciousNameToken(tok) {
			return false
		}
	}
	return len([]rune(strings.ReplaceAll(v, " ", ""))) >= 2
}

func validPlaceValue(v string) bool {
	if labelish(v) {
		return false
	}
	for _, tok := range strings.Fields(v) {
		for _, r := range tok {
			if r >= '0' && r <= '9' {
				return false
			}
		}
	}
	return len([]rune(strings.ReplaceAll(v, " ", ""))) >= 4
}

func plausibleFieldValue(field, value string) bool {
	v := strings.TrimSpace(value)
	if v == "" {
		return false
	}
	switch field {
	case "apellidos", "nombres", "padre", "madre", "conyuge":
		return validNameValue(v)
	case "lugar_nacimiento", "lugar_emision":
		return validPlaceValue(v)
	case "nacionalidad":
		return v == "ECUATORIANA" || len(v) >= 4
	case "fecha_nacimiento":
		return cedula.PlausibleDate("fecha_nacimiento", v)
	case "fecha_vencimiento":
		return cedula.PlausibleDate("fecha_vencimiento", v)
	case "fecha_emision":
		return cedula.PlausibleDate("fecha_emision", v)
	case "sexo":
		return v == "HOMBRE" || v == "MUJER"
	case "codigo_dactilar":
		return len([]rune(v)) == 10
	case "numero_cedula", "nui":
		return cedula.ValidateNUI(v)
	case "instruccion", "profesion":
		return v != "" && !labelish(v)
	case "estado_civil":
		return len([]rune(v)) >= 3 && !labelish(v)
	case "tipo_sangre":
		_, ok := cedula.NormalizeBloodType(v)
		return ok
	case "donante":
		return v == "DONANTE" || v == "NO DONANTE"
	}
	return true
}

func fieldChoiceScore(field, value string, conf float64) float64 {
	if value == "" {
		return math.Inf(-1)
	}
	if !plausibleFieldValue(field, value) {
		return -50000 + conf
	}
	score := conf + 1
	meaningful := 0
	for _, tok := range strings.Fields(value) {
		if isNameField(field) && len(tok) <= 3 && !shortNameTokens[tok] {
			score -= 8
		}
		if len([]rune(tok)) >= 3 {
			meaningful++
		}
		if field != "donante" && suspiciousToken(tok) {
			score -= 4
		}
	}
	if field == "lugar_nacimiento" || field == "lugar_emision" {
		score += wordBonusWith(value, 10, 36)
		score += 8 * float64(cedula.PlaceHits(value))
	} else if meaningful > 1 {
		score += math.Min(12, 4.0*float64(meaningful-1))
	}
	// Un nombre de una sola palabra suele ser un recorte incompleto cuando
	// existe otra candidata con nombre y apellidos completos.
	if isNameField(field) && len(strings.Fields(value)) == 1 {
		score -= 8
	}
	if (field == "numero_cedula" || field == "nui") && cedula.ValidateNUI(value) {
		score += 80
	}
	if field == "nacionalidad" && value == "ECUATORIANA" {
		score += 10
	}
	return score
}

type fieldCandidate struct {
	val   string
	conf  float64
	score float64
}

// Solo se eligen lecturas observadas: el consenso no inventa una combinación
// de palabras que nunca apareció junta. Una variante aporta un voto por posición.
func rankCandidates(field string, cands []fieldCandidate) {
	if isNameField(field) {
		words := make([][]string, len(cands))
		for i, c := range cands {
			words[i] = strings.Fields(c.val)
		}
		for i, tokens := range words {
			for j, other := range words {
				if i == j || cands[j].conf < 40 {
					continue
				}
				if cands[i].val == cands[j].val {
					cands[i].score += 12
				}
				for k, token := range tokens {
					if k < len(other) && token == other[k] {
						cands[i].score += 3
					}
				}
			}
		}
	}
	sort.SliceStable(cands, func(i, j int) bool { return cands[i].score > cands[j].score })
}

func mergeAnversoPasses(passes []anversoPassResult) (*cedula.Anverso, map[string]float64) {
	out := &cedula.Anverso{}
	conf := make(map[string]float64)
	byField := make(map[string][]fieldCandidate, len(anversoFields))
	for _, field := range anversoFields {
		var cands []fieldCandidate
		for _, p := range passes {
			if p.data == nil {
				continue
			}
			val := anversoFieldValue(p.data, field)
			if isNameField(field) {
				val = cleanNameValue(val)
			}
			if !plausibleFieldValue(field, val) {
				continue
			}
			c := p.conf[field]
			score := fieldChoiceScore(field, val, c)
			// El layout de página completa conserva mejor el orden de líneas en
			// lugares de varias líneas que los recortes con PSM sparse.
			if field == "lugar_nacimiento" && p.variant != "plantillas" {
				score += 3
			}
			cands = append(cands, fieldCandidate{val: val, conf: c, score: score})
		}
		rankCandidates(field, cands)
		byField[field] = cands
		if len(cands) > 0 {
			setAnversoField(out, field, cands[0].val)
			conf[field] = cands[0].conf
		}
	}
	// Evitar que apellidos y nombres queden con el mismo valor por un falso
	// positivo de una variante de OCR: si hay otra candidata válida para
	// apellidos, se usa esa.
	if out.Apellidos != "" && out.Apellidos == out.Nombres {
		for _, c := range byField["apellidos"] {
			if c.val == out.Nombres || !plausibleFieldValue("apellidos", c.val) || c.score < -1000 {
				continue
			}
			out.Apellidos = c.val
			conf["apellidos"] = c.conf
			break
		}
	}
	return out, conf
}

// emissionCoherenceBonus premia una fecha de emisión coherente con el
// vencimiento (las cédulas suelen tener 10 años de vigencia). Ayuda a resolver
// confusiones de OCR como 2021/2024 o 2025/2026.
func emissionCoherenceBonus(emision, expiry string) float64 {
	if emision == "" || expiry == "" {
		return 0
	}
	e, err1 := time.Parse("2006-01-02", emision)
	v, err2 := time.Parse("2006-01-02", expiry)
	if err1 != nil || err2 != nil {
		return 0
	}
	if e.Month() != v.Month() || e.Day() != v.Day() {
		return 0
	}
	switch v.Year() - e.Year() {
	case 10:
		return 60
	case 5:
		return 35
	}
	return 0
}

func mergeReversoPasses(passes []reversoPassResult, expiry string) (*cedula.Reverso, map[string]float64) {
	out := &cedula.Reverso{}
	conf := make(map[string]float64)
	var emissions, expirations []fieldCandidate
	for _, field := range reversoFields {
		var cands []fieldCandidate
		for _, p := range passes {
			if p.data == nil {
				continue
			}
			val := reversoFieldValue(p.data, field)
			if isNameField(field) {
				val = cleanNameValue(val)
			}
			if !plausibleFieldValue(field, val) {
				continue
			}
			c := p.conf[field]
			s := fieldChoiceScore(field, val, c)
			if field == "fecha_emision" {
				s += emissionCoherenceBonus(val, expiry)
				if expiry != "" && val >= expiry {
					s -= 200
				}
			}
			cands = append(cands, fieldCandidate{val: val, conf: c, score: s})
		}
		rankCandidates(field, cands)
		switch field {
		case "fecha_emision":
			emissions = cands
		case "fecha_vencimiento":
			expirations = cands
		}
		if len(cands) > 0 {
			setReversoField(out, field, cands[0].val)
			conf[field] = cands[0].conf
		}
	}
	// Ambas fechas en el dorso: comparar pares de lecturas reales, nunca
	// generar una fecha sumando años. Las fechas ISO ya fueron validadas.
	best := math.Inf(-1)
	for _, e := range emissions {
		for _, v := range expirations {
			if e.val >= v.val {
				continue
			}
			score := e.score + v.score
			if expiry == "" {
				score += emissionCoherenceBonus(e.val, v.val)
			}
			if score > best {
				best = score
				out.FechaEmision, out.FechaVencimiento = e.val, v.val
				conf["fecha_emision"], conf["fecha_vencimiento"] = e.conf, v.conf
			}
		}
	}
	return out, conf
}
