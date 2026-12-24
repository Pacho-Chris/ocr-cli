package cedula

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

// ParseMRZFromText busca 3 líneas MRZ TD1 en el texto OCR y las decodifica.
// Devuelve los datos, avisos y la cantidad de dígitos verificadores válidos
// (0 a 3); se considera MRZ válida cuando son 3.
func ParseMRZFromText(text string) (*MRZData, []string, int) {
	var plausible []string
	for _, raw := range strings.Split(text, "\n") {
		line := normalizeMRZLine(raw)
		if isPlausibleMRZLine(line) {
			plausible = append(plausible, line)
		}
	}
	if len(plausible) < 3 {
		return nil, []string{"no se detectó MRZ en el texto"}, 0
	}

	var best *MRZData
	var bestWarnings []string
	bestChecks := -1

	for i := 0; i+2 < len(plausible); i++ {
		l0, l1, l2 := plausible[i], plausible[i+1], plausible[i+2]
		data, warnings, checks := parseMRZTriple(l0, l1, l2)
		if data == nil {
			continue
		}
		if checks > bestChecks {
			best, bestWarnings, bestChecks = data, warnings, checks
		}
	}
	if best == nil {
		return nil, []string{"no se pudo interpretar la MRZ"}, 0
	}
	if bestChecks < 0 {
		bestChecks = 0
	}
	best.Checks = bestChecks
	return best, bestWarnings, bestChecks
}

func normalizeMRZLine(raw string) string {
	s := strings.ToUpper(strings.TrimSpace(raw))
	repl := strings.NewReplacer(
		"«", "<", "‹", "<", "(", "<", ")", "<", "[", "<", "]", "<", "{", "<", "}", "<",
		"€", "<", "¢", "<", "£", "<", " ", "", "\t", "",
	)
	s = repl.Replace(s)
	// La primera posición es el código de documento: "I<" (cédula). El OCR a
	// veces lee la "I" como "1" o "L".
	if len(s) > 0 && (s[0] == '1' || s[0] == 'L') && strings.Contains(s[:minInt(len(s), 6)], "ECU") {
		s = "I" + s[1:]
	}
	if len(s) > 1 && s[1] != '<' && strings.Contains(s[:minInt(len(s), 7)], "ECU") {
		s = s[:1] + "<" + s[2:]
	}
	return s
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func isPlausibleMRZLine(s string) bool {
	if len(s) < 10 || len(s) > 36 {
		return false
	}
	if strings.Count(s, "<") < 1 {
		return false
	}
	alnum := 0
	onlyLettersAndFill := true
	for _, r := range s {
		if (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '<' {
			alnum++
		}
		if !((r >= 'A' && r <= 'Z') || r == '<') {
			onlyLettersAndFill = false
		}
	}
	if len(s) < 25 {
		// Línea de nombres a la que el OCR le quitó el relleno '<' final.
		return onlyLettersAndFill
	}
	return alnum >= len(s)*9/10
}

func fit30(s string) (string, bool) {
	if len(s) > 30 {
		return s[:30], true
	}
	if len(s) < 30 {
		return s + strings.Repeat("<", 30-len(s)), true
	}
	return s, false
}

func parseMRZTriple(l0, l1, l2 string) (*MRZData, []string, int) {
	var warnings []string
	l0, cut0 := fit30(l0)
	l1, cut1 := fit30(l1)
	if cut0 || cut1 {
		warnings = append(warnings, "longitud de línea MRZ ajustada a 30 caracteres")
	}

	docRaw := fixNumericChars(l0[5:14])
	docCheck := l0[14]
	doc := digitsOnly(docRaw)
	if len(doc) != 9 {
		// Números de documento alfanuméricos son posibles; conservar tal cual.
		doc = strings.Trim(strings.TrimSpace(docRaw), "<")
	}

	optional := l0[15:30]
	nui := extractTenDigits(optional)
	nuiFromDoc := false
	if nui == "" && len(doc) == 9 && len(optional) >= 2 && optional[0] >= '0' && optional[0] <= '9' && optional[1] >= '0' && optional[1] <= '9' {
		// Variante Guayaquil: el número de cédula de 10 dígitos se reparte
		// entre el documento de 9 dígitos y el primer carácter del bloque
		// opcional; el segundo carácter es su dígito verificador ICAO.
		nui = doc + string(optional[0])
		nuiFromDoc = true
	}

	dobRaw := fixNumericChars(l1[0:6])
	dobCheck := l1[6]
	expRaw := fixNumericChars(l1[8:14])
	expCheck := l1[14]
	sexChar := l1[7]
	nationality := strings.Trim(strings.ReplaceAll(l1[15:18], "<", ""), " ")
	nationalityOK := len(nationality) == 3 && isUpperAlpha(nationality)

	dobISO, dobOK := parseMRZYMD(dobRaw, false)
	expISO, expOK := parseMRZYMD(expRaw, true)

	// Dígitos verificadores ICAO (pesos 7,3,1).
	checks := 0
	if nuiFromDoc {
		if int(optional[1]-'0') == icaoCheckDigit(nui) {
			checks++
		} else {
			warnings = append(warnings, "dígito verificador del número de cédula en MRZ no coincide")
		}
	} else if d, ok := parseOneDigit(string(docCheck)); ok && d == icaoCheckDigit(docRaw) {
		checks++
	} else {
		warnings = append(warnings, "dígito verificador del documento en MRZ no coincide")
	}
	if d, ok := parseOneDigit(string(dobCheck)); ok && d == icaoCheckDigit(dobRaw) && dobOK {
		checks++
	} else {
		warnings = append(warnings, "dígito verificador de fecha de nacimiento en MRZ no coincide")
	}
	if d, ok := parseOneDigit(string(expCheck)); ok && d == icaoCheckDigit(expRaw) && expOK {
		checks++
	} else {
		warnings = append(warnings, "dígito verificador de vencimiento en MRZ no coincide")
	}
	if !nationalityOK {
		warnings = append(warnings, "código de nacionalidad en MRZ inválido")
		// Una línea de MRZ con nacionalidad corrupta no debe considerarse
		// plenamente válida ni bloquear otros intentos de lectura.
		if checks >= 3 {
			checks = 2
		}
	}

	// Nombres: línea 3 con separador "<<" entre apellidos y nombres.
	names := strings.TrimRight(l2, "<")
	apellidos, nombres := "", ""
	if idx := strings.Index(names, "<<"); idx >= 0 {
		apellidos = cleanMRZName(names[:idx])
		nombres = cleanMRZName(names[idx+2:])
	} else {
		apellidos = cleanMRZName(names)
	}

	sexo := ""
	switch sexChar {
	case 'M':
		sexo = "HOMBRE"
	case 'F':
		sexo = "MUJER"
	}

	// Debe haber al menos documento y una fecha para considerarla válida.
	if doc == "" && dobISO == "" && expISO == "" {
		return nil, warnings, 0
	}

	return &MRZData{
		Documento:        doc,
		NUI:              nui,
		FechaNacimiento:  dobISO,
		Sexo:             sexo,
		FechaVencimiento: expISO,
		Nacionalidad:     nationality,
		Apellidos:        apellidos,
		Nombres:          nombres,
	}, warnings, checks
}

func cleanMRZName(s string) string {
	s = strings.ReplaceAll(s, "<", " ")
	return cleanSpaces(s)
}

func isUpperAlpha(s string) bool {
	for _, r := range s {
		if r < 'A' || r > 'Z' {
			return false
		}
	}
	return s != ""
}

func fixNumericChars(s string) string {
	var sb strings.Builder
	for _, r := range strings.ToUpper(s) {
		switch r {
		case 'O', 'Q', 'D':
			sb.WriteByte('0')
		case 'I', 'L':
			sb.WriteByte('1')
		case 'Z':
			sb.WriteByte('2')
		case 'S':
			sb.WriteByte('5')
		case 'B':
			sb.WriteByte('8')
		case 'G':
			sb.WriteByte('6')
		default:
			sb.WriteRune(r)
		}
	}
	return sb.String()
}

func extractTenDigits(s string) string {
	fixed := fixNumericChars(s)
	digits := digitsOnly(fixed)
	if len(digits) == 10 {
		return digits
	}
	if len(digits) > 10 {
		return digits[len(digits)-10:]
	}
	return ""
}

func parseOneDigit(s string) (int, bool) {
	if len(s) != 1 || s[0] < '0' || s[0] > '9' {
		return 0, false
	}
	return int(s[0] - '0'), true
}

func icaoCheckDigit(s string) int {
	weights := [3]int{7, 3, 1}
	sum := 0
	for i, r := range strings.ToUpper(s) {
		val := 0
		switch {
		case r >= '0' && r <= '9':
			val = int(r - '0')
		case r >= 'A' && r <= 'Z':
			val = int(r-'A') + 10
		case r == '<':
			val = 0
		default:
			val = 0
		}
		sum += val * weights[i%3]
	}
	return sum % 10
}

func parseMRZYMD(raw string, expiry bool) (string, bool) {
	if len(raw) != 6 {
		return "", false
	}
	yy, e1 := strconv.Atoi(raw[0:2])
	mm, e2 := strconv.Atoi(raw[2:4])
	dd, e3 := strconv.Atoi(raw[4:6])
	if e1 != nil || e2 != nil || e3 != nil {
		return "", false
	}
	year := 2000 + yy
	if !expiry {
		now := time.Now().Year() % 100
		if yy > now {
			year = 1900 + yy
		}
	}
	t := time.Date(year, time.Month(mm), dd, 0, 0, 0, 0, time.UTC)
	if t.Year() != year || int(t.Month()) != mm || t.Day() != dd || mm < 1 || mm > 12 || dd < 1 || dd > 31 {
		return "", false
	}
	return fmt.Sprintf("%04d-%02d-%02d", year, mm, dd), true
}
