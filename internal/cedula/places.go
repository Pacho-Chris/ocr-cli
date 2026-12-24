package cedula

import "strings"

// Diccionario de provincias, cantones y lugares frecuentes del Ecuador. Se
// usa para corregir confusiones típicas del OCR (p. ej. "GUNYAS" -> "GUAYAS")
// y para puntuar candidatos de lugar de nacimiento/emisión.
var placeDict = map[string]bool{}

func init() {
	words := []string{
		// Provincias.
		"AZUAY", "BOLIVAR", "CANAR", "CARCHI", "CHIMBORAZO", "COTOPAXI",
		"ESMERALDAS", "GALAPAGOS", "GUAYAS", "IMBABURA", "LOJA", "MANABI",
		"MORONA", "SANTIAGO", "NAPO", "ORELLANA", "PASTAZA", "PICHINCHA",
		"SUCUMBIOS", "TUNGURAHUA", "ZAMORA", "CHINCHIPE", "DOMINGO",
		"TSACHILAS", "ELENA", "RIOS", "ORO",
		// Cantones y ciudades frecuentes.
		"CUENCA", "QUITO", "GUAYAQUIL", "MILAGRO", "DURAN", "DAULE",
		"SAMBORONDON", "QUININDE", "TULCAN", "IBARRA", "OTAVALO",
		"LATACUNGA", "AMBATO", "RIOBAMBA", "MACHALA", "PORTOVIEJO", "MANTA",
		"BABAHOYO", "QUEVEDO", "TENA", "PUYO", "MACAS", "NUEVA", "LOJA",
		"FRANCISCO", "COCA", "JOYA", "SACHAS", "AZOGUES", "GUARANDA",
		"SALINAS", "LIBERTAD", "SANTO", "SANTA", "RIOBAMBA", "ZAMORA",
		"LAGO", "AGRIO", "SHUSHUFINDI", "PLAYAS", "PASAJE", "HUAQUILLAS", "VALENCIA",
		"JIPIJAPA", "MONTECRISTI", "CAYAMBE",
	}
	for _, w := range words {
		placeDict[w] = true
	}
}

func isPlaceConnector(s string) bool {
	switch s {
	case "DE", "DEL", "LA", "LAS", "EL", "LOS", "SAN", "SANTA", "Y":
		return true
	}
	return false
}

// matchPlaceWord busca una palabra del diccionario, permitiendo pequeñas
// diferencias de OCR. Solo acepta correcciones no ambiguas.
func matchPlaceWord(s string) (string, bool) {
	if placeDict[s] {
		return s, true
	}
	if len(s) < 4 || isPlaceConnector(s) {
		return "", false
	}
	maxDist := 1
	if len(s) >= 6 {
		maxDist = 2
	}
	best, bestDist, bestLenDiff, ties := "", maxDist+1, 99, 0
	for word := range placeDict {
		ld := absInt(len(word) - len(s))
		if ld > maxDist {
			continue
		}
		d := levenshtein(s, word)
		if d > maxDist {
			continue
		}
		if d < bestDist || (d == bestDist && ld < bestLenDiff) {
			best, bestDist, bestLenDiff, ties = word, d, ld, 0
		} else if d == bestDist && ld == bestLenDiff {
			ties++
		}
	}
	if best != "" && ties == 0 {
		return best, true
	}
	return "", false
}

func digitsOnlyInt(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

func appendUniqueToken(out []string, tok string) []string {
	if tok == "" {
		return out
	}
	if len(out) > 0 && out[len(out)-1] == tok {
		return out
	}
	return append(out, tok)
}

func isPlaceStopToken(tok string) bool {
	up := strings.ToUpper(tok)
	for _, kw := range []string{
		"FECHA", "VENCIMIENTO", "DOCUMENTO", "FIRMA", "TITULAR",
		"NACIONALIDAD", "SEXO", "ESTADO", "APELLIDOS", "NOMBRES",
	} {
		if strings.HasPrefix(up, kw) || levenshtein(up, kw) <= 1 {
			return true
		}
	}
	return false
}

// NormalizePlace normaliza un lugar de la cédula: quita ruido de OCR, une
// palabras partidas y corrige provincias/cantones conocidos.
func NormalizePlace(raw string) string {
	tokens := strings.Fields(NormalizeText(raw))
	out := make([]string, 0, len(tokens))
	for i := 0; i < len(tokens); i++ {
		tok := tokens[i]
		if isPlaceStopToken(tok) {
			break
		}
		if len(tok) >= 5 && digitsOnlyInt(tok) {
			continue
		}
		if i+1 < len(tokens) && len(tok) >= 3 && len(tokens[i+1]) >= 3 {
			joined := tok + tokens[i+1]
			if fixed, ok := matchPlaceWord(joined); ok {
				out = appendUniqueToken(out, fixed)
				i++
				continue
			}
		}
		if fixed, ok := matchPlaceWord(tok); ok {
			out = appendUniqueToken(out, fixed)
			continue
		}
		if len(tok) >= 3 || isPlaceConnector(tok) {
			out = appendUniqueToken(out, tok)
		}
	}
	return strings.Join(out, " ")
}

// PlaceHits cuenta cuántas palabras del diccionario aparecen en el texto.
// Se usa para preferir candidatos de OCR plausibles.
func PlaceHits(raw string) int {
	tokens := strings.Fields(NormalizeText(raw))
	hits := 0
	for i := 0; i < len(tokens); i++ {
		if i+1 < len(tokens) && len(tokens[i]) >= 3 && len(tokens[i+1]) >= 3 {
			if _, ok := matchPlaceWord(tokens[i] + tokens[i+1]); ok {
				hits++
				i++
				continue
			}
		}
		if _, ok := matchPlaceWord(tokens[i]); ok {
			hits++
		}
	}
	return hits
}

// NormalizeNacionalidad corrige variantes de OCR de "ECUATORIANA".
func NormalizeNacionalidad(raw string) string {
	v := cleanSpaces(NormalizeText(raw))
	if v == "" {
		return ""
	}
	c := Compact(v)
	if c == "ECUATORIANA" || levenshtein(c, "ECUATORIANA") <= 3 ||
		(strings.HasPrefix(c, "ECUA") && len(c) >= 8) {
		return "ECUATORIANA"
	}
	return v
}
