package cedula

import "strings"

type estadoCivilCandidate struct {
	name    string
	compact string
}

var estadosCiviles = []estadoCivilCandidate{
	{"SOLTERO", "SOLTERO"},
	{"SOLTERA", "SOLTERA"},
	{"CASADO", "CASADO"},
	{"CASADA", "CASADA"},
	{"VIUDO", "VIUDO"},
	{"VIUDA", "VIUDA"},
	{"DIVORCIADO", "DIVORCIADO"},
	{"DIVORCIADA", "DIVORCIADA"},
	{"UNION DE HECHO", "UNIONDEHECHO"},
	{"UNION LIBRE", "UNIONLIBRE"},
	{"SEPARADO", "SEPARADO"},
	{"SEPARADA", "SEPARADA"},
}

func esMasculino(sexo string) bool {
	up := strings.ToUpper(strings.TrimSpace(sexo))
	return up == "HOMBRE" || up == "M" || up == "MASCULINO"
}

func esFemenino(sexo string) bool {
	up := strings.ToUpper(strings.TrimSpace(sexo))
	return up == "MUJER" || up == "F" || up == "FEMENINO"
}

// NormalizeEstadoCivil interpreta el estado civil impreso y tolera ruido de
// OCR ya conocido en el inicio o en un carácter. Cuando hay empate entre
// SOLTERO y SOLTERA se apoya en el sexo; si no puede decidir conserva el
// texto normalizado para no inventar un dato.
func NormalizeEstadoCivil(raw, sexo string) string {
	norm := NormalizeText(raw)
	if norm == "" {
		return ""
	}
	for _, c := range estadosCiviles {
		if norm == c.name || strings.HasPrefix(norm, c.name+" ") {
			return c.name
		}
	}
	compact := strings.ReplaceAll(norm, " ", "")
	bestDist := 99
	var best []string
	for _, c := range estadosCiviles {
		d := levenshteinRunes(compact, c.compact)
		if d < bestDist {
			bestDist = d
			best = []string{c.name}
		} else if d == bestDist {
			best = append(best, c.name)
		}
	}
	if bestDist <= 2 {
		if len(best) == 1 {
			return best[0]
		}
		for _, name := range best {
			if strings.HasSuffix(name, "A") && esFemenino(sexo) {
				return name
			}
			if strings.HasSuffix(name, "O") && esMasculino(sexo) {
				return name
			}
		}
	}
	return norm
}

// NormalizeEstadoCivilExact acepta solo un estado civil reconocido completo.
// Se usa para los valores de IA: un texto como "SOLTERO NO 309000001 3" no
// debe pasar aunque empiece con un estado válido.
func NormalizeEstadoCivilExact(raw string) (string, bool) {
	norm := NormalizeText(raw)
	if norm == "" {
		return "", false
	}
	compact := strings.ReplaceAll(norm, " ", "")
	for _, c := range estadosCiviles {
		if norm == c.name || compact == c.compact {
			return c.name, true
		}
	}
	return "", false
}

func levenshteinRunes(a, b string) int {
	ar, br := []rune(a), []rune(b)
	if len(ar) == 0 {
		return len(br)
	}
	if len(br) == 0 {
		return len(ar)
	}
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
