package ai

import (
	"sort"
	"strings"

	"ocr-cli/internal/cedula"
)

func labelDistance(a, b string) int {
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

func labelCompact(s string) string {
	compact := strings.ReplaceAll(normalizeLine(s), " ", "")
	var sb strings.Builder
	for _, r := range compact {
		switch r {
		case '0':
			sb.WriteByte('O')
		case '1':
			sb.WriteByte('I')
		case '2':
			sb.WriteByte('Z')
		case '3':
			sb.WriteByte('E')
		case '4':
			sb.WriteByte('A')
		case '5':
			sb.WriteByte('S')
		case '6':
			sb.WriteByte('G')
		case '7':
			sb.WriteByte('T')
		case '8':
			sb.WriteByte('B')
		default:
			sb.WriteRune(r)
		}
	}
	return sb.String()
}

type labelAlias struct {
	field   string
	label   string
	compact string
}

var parsedLabelAliases = buildLabelAliases()

func buildLabelAliases() []labelAlias {
	aliases := map[string][]string{
		"apellidos":           {"APELLIDOS"},
		"apellidos_nombres":   {"APELLIDOS Y NOMBRES"},
		"nombres":             {"NOMBRES"},
		"nacionalidad":        {"NACIONALIDAD"},
		"fecha_nacimiento":    {"FECHA DE NACIMIENTO"},
		"lugar_nacimiento":    {"LUGAR DE NACIMIENTO"},
		"sexo":                {"SEXO"},
		"numero_documento":    {"NUMERO DE DOCUMENTO", "NO DE DOCUMENTO", "NO DOCUMENTO"},
		"numero_cedula":       {"NUMERO DE CEDULA"},
		"fecha_vencimiento":   {"FECHA DE VENCIMIENTO"},
		"nat_can":             {"NAT CAN", "NAT/CAN"},
		"nui":                 {"NUI"},
		"padre":               {"APELLIDOS Y NOMBRES DEL PADRE", "PADRE"},
		"madre":               {"APELLIDOS Y NOMBRES DE LA MADRE", "MADRE"},
		"conyuge":             {"APELLIDOS Y NOMBRES DEL CONYUGE O CONVIVIENTE", "CONYUGE O CONVIVIENTE", "CONYUGE"},
		"estado_civil":        {"ESTADO CIVIL"},
		"codigo_dactilar":     {"CODIGO DACTILAR"},
		"tipo_sangre":         {"TIPO DE SANGRE", "TIPO SANGRE"},
		"donante":             {"DONANTE"},
		"lugar_fecha_emision": {"LUGAR Y FECHA DE EMISION", "LUGAR Y FECHA DE EXPEDICION"},
		"instruccion":         {"INSTRUCCION"},
		"profesion":           {"PROFESION", "PROFESION OCUPACION"},
	}
	var out []labelAlias
	for field, labels := range aliases {
		for _, label := range labels {
			norm := normalizeLine(label)
			out = append(out, labelAlias{field: field, label: norm, compact: strings.ReplaceAll(norm, " ", "")})
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if len(out[i].compact) != len(out[j].compact) {
			return len(out[i].compact) > len(out[j].compact)
		}
		return out[i].label < out[j].label
	})
	return out
}

func normalizeLine(s string) string {
	return strings.Join(strings.Fields(cedula.NormalizeText(s)), " ")
}

func matchFieldLabel(normLine string) (string, string, bool) {
	compact := labelCompact(normLine)
	for _, a := range parsedLabelAliases {
		if normLine == a.label {
			return a.field, "", true
		}
		if strings.HasPrefix(normLine, a.label+" ") {
			return a.field, strings.TrimSpace(normLine[len(a.label):]), true
		}
	}
	// Tolerar una confusión típica de OCR en la etiqueta ("APELIDOS").
	if len(compact) >= 4 {
		for _, a := range parsedLabelAliases {
			diff := len(compact) - len(a.compact)
			if diff < 0 {
				diff = -diff
			}
			if diff > 1 {
				continue
			}
			tol := 1
			if len(a.compact) >= 10 {
				tol = 2
			}
			if labelDistance(compact, a.compact) <= tol {
				return a.field, "", true
			}
		}
	}
	return "", "", false
}

var noiseLines = []string{
	"CONDICION CIUDADANIA",
	"CONDICION CIUDADANA",
	"FIRMA DEL TITULAR",
	"FIRMA DEL DIRECTOR",
	"DIRECTOR GENERAL",
	"REPUBLICA DEL ECUADOR",
	"CEDULA DE IDENTIDAD",
	"DIRECCION GENERAL",
	"REGISTRO CIVIL",
	"IDENTIFICACION Y CEDULACION",
	"CONDICION",
}

func isNoiseLine(line string) bool {
	for _, n := range noiseLines {
		if line == n || strings.HasPrefix(line, n+" ") {
			return true
		}
	}
	return false
}

// Parse convierte la salida de texto libre del modelo en un mapa de campos.
// Solo reconoce las etiquetas impresas en la composición; si el modelo omite
// una etiqueta no adivina el campo y devuelve únicamente los que sí encontró.
func Parse(text string) map[string]string {
	out := make(map[string]string)
	current := ""
	var combinedNames []string
	for _, raw := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		if strings.Count(raw, "<") >= 2 {
			continue // líneas MRZ
		}
		line := normalizeLine(raw)
		if strings.Contains(raw, "+") && !strings.Contains(line, "+") {
			line += " +"
		}
		if line == "" || isNoiseLine(line) {
			continue
		}
		field, rest, ok := matchFieldLabel(line)
		if ok {
			current = field
			if rest != "" {
				if field == "apellidos_nombres" {
					combinedNames = append(combinedNames, rest)
				} else {
					appendValue(out, field, rest)
				}
			}
			continue
		}
		if current == "apellidos_nombres" {
			combinedNames = append(combinedNames, line)
			continue
		}
		if current != "" {
			appendValue(out, current, line)
		}
	}
	splitCombinedNames(out, combinedNames)
	return out
}

// splitCombinedNames separa el bloque impreso "APELLIDOS Y NOMBRES" de la
// cédula amarilla: la primera línea contiene los apellidos y las siguientes
// los nombres. Si el modelo devuelve todo en una línea, usa la convención
// habitual de dos apellidos seguidos de los nombres.
func splitCombinedNames(out map[string]string, lines []string) {
	if len(lines) == 0 {
		return
	}
	var apellidos, nombres string
	if len(lines) >= 2 {
		apellidos = lines[0]
		nombres = strings.Join(lines[1:], " ")
	} else {
		tokens := strings.Fields(lines[0])
		if len(tokens) < 3 {
			return
		}
		apellidos = strings.Join(tokens[:2], " ")
		nombres = strings.Join(tokens[2:], " ")
	}
	if value := normalizedName(apellidos); value != "" {
		appendValue(out, "apellidos", value)
	}
	if value := normalizedName(nombres); value != "" {
		appendValue(out, "nombres", value)
	}
}

func appendValue(out map[string]string, field, value string) {
	value = strings.TrimSpace(value)
	if value == "" {
		return
	}
	if out[field] == "" {
		out[field] = value
		return
	}
	out[field] = out[field] + " " + value
}
