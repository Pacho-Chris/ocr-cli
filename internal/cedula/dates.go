package cedula

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
)

var monthNames = []string{
	"ENE", "FEB", "MAR", "ABR", "MAY", "JUN",
	"JUL", "AGO", "SEP", "OCT", "NOV", "DIC",
}

var dateRe = regexp.MustCompile(`([0-9OQILSB]{1,2})\s*[ /.\-]?\s*([A-Z]{3,})\s*[ /.\-]?\s*([0-9OQILSB]{4})`)

// ParseSpanishDate interpreta fechas como "02 JUL 1990" y devuelve YYYY-MM-DD.
func ParseSpanishDate(raw string) (string, bool) {
	norm := NormalizeText(raw)
	m := dateRe.FindStringSubmatch(norm)
	if m == nil {
		return "", false
	}
	dayStr := digitsOnly(m[1])
	yearStr := digitsOnly(m[3])
	day, err1 := strconv.Atoi(dayStr)
	year, err2 := strconv.Atoi(yearStr)
	month, ok := matchMonth(m[2])
	if err1 != nil || err2 != nil || !ok {
		return "", false
	}
	if day < 1 || day > 31 || year < 1900 || year > 2100 {
		return "", false
	}
	t := time.Date(year, time.Month(month), day, 0, 0, 0, 0, time.UTC)
	if t.Day() != day || int(t.Month()) != month || t.Year() != year {
		return "", false
	}
	return fmt.Sprintf("%04d-%02d-%02d", year, month, day), true
}

func matchMonth(token string) (int, bool) {
	token = strings.ToUpper(token)
	// Algunas OCR confunden letras con dígitos.
	token = labelToken(token)
	if len(token) < 3 {
		return 0, false
	}
	token = token[:3]
	best, bestDist := -1, 99
	for i, m := range monthNames {
		d := levenshtein(token, m)
		if d < bestDist {
			bestDist = d
			best = i
		}
	}
	if bestDist <= 1 {
		return best + 1, true
	}
	return 0, false
}

// normalizeSex converts HOMBRE/MUJER variants.
func normalizeSex(raw string) (string, bool) {
	n := Compact(raw)
	switch {
	case n == "":
		return "", false
	case strings.HasPrefix(n, "HOMBRE"), strings.HasPrefix(n, "MASCULINO"), n == "M", n == "H":
		return "HOMBRE", true
	case strings.HasPrefix(n, "MUJER"), strings.HasPrefix(n, "FEMENINO"), n == "F", n == "MUJ":
		return "MUJER", true
	}
	return "", false
}

var isoDateRe = regexp.MustCompile(`([0-9]{4})\s+([0-9]{2})\s+([0-9]{2})`)

func parseYMD(yearStr, monthStr, dayStr string) (string, bool) {
	year, err1 := strconv.Atoi(yearStr)
	month, err2 := strconv.Atoi(monthStr)
	day, err3 := strconv.Atoi(dayStr)
	if err1 != nil || err2 != nil || err3 != nil {
		return "", false
	}
	if day < 1 || day > 31 || year < 1900 || year > 2100 {
		return "", false
	}
	t := time.Date(year, time.Month(month), day, 0, 0, 0, 0, time.UTC)
	if t.Day() != day || int(t.Month()) != month || t.Year() != year {
		return "", false
	}
	return fmt.Sprintf("%04d-%02d-%02d", year, month, day), true
}

// ParseISODate interpreta fechas como "1980-01-01", "1980 01 01" o
// "19800101" (formato usado en la cédula amarilla).
func ParseISODate(raw string) (string, bool) {
	norm := NormalizeText(raw)
	if m := isoDateRe.FindStringSubmatch(norm); m != nil {
		return parseYMD(m[1], m[2], m[3])
	}
	if len(norm) == 8 {
		allDigits := true
		for _, r := range norm {
			if r < '0' || r > '9' {
				allDigits = false
				break
			}
		}
		if allDigits {
			return parseYMD(norm[0:4], norm[4:6], norm[6:8])
		}
	}
	return "", false
}

// ParseAnyDate acepta fechas ISO de la cédula amarilla y fechas en español de
// la cédula azul.
func ParseAnyDate(raw string) (string, bool) {
	if iso, ok := ParseISODate(raw); ok {
		return iso, true
	}
	return ParseSpanishDate(raw)
}

// SplitPlaceDate separa "CUENCA 01 ENE 2020" o "QUEVEDO 2010-03-01" en lugar
// y fecha ISO.
func SplitPlaceDate(raw string) (string, string, bool) {
	norm := NormalizeText(raw)
	if loc := isoDateRe.FindStringSubmatchIndex(norm); loc != nil {
		dateRaw := norm[loc[0]:loc[1]]
		if iso, ok := ParseISODate(dateRaw); ok {
			place := strings.TrimSpace(norm[:loc[0]])
			place = strings.Trim(place, " -,:")
			return NormalizePlace(place), iso, true
		}
	}
	loc := dateRe.FindStringSubmatchIndex(norm)
	if loc == nil {
		return "", "", false
	}
	dateRaw := norm[loc[0]:loc[1]]
	iso, ok := ParseSpanishDate(dateRaw)
	if !ok {
		return norm, "", false
	}
	place := strings.TrimSpace(norm[:loc[0]])
	place = strings.Trim(place, " -,:")
	return NormalizePlace(place), iso, true
}

// PlausibleDate valida que una fecha ISO sea coherente con el campo al que
// pertenece. Evita aceptar lecturas imposibles como una emisión en 2076.
func PlausibleDate(field, iso string) bool {
	t, err := time.Parse("2006-01-02", iso)
	if err != nil {
		return false
	}
	now := time.Now().UTC()
	now = time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	minDate := time.Date(1900, 1, 1, 0, 0, 0, 0, time.UTC)
	switch field {
	case "fecha_nacimiento":
		return !t.Before(minDate) && !t.After(now)
	case "fecha_emision":
		return !t.Before(time.Date(1950, 1, 1, 0, 0, 0, 0, time.UTC)) && !t.After(now)
	case "fecha_vencimiento":
		return !t.Before(time.Date(1950, 1, 1, 0, 0, 0, 0, time.UTC)) && t.Year() <= now.Year()+40
	default:
		return t.Year() >= 1900 && t.Year() <= 2100
	}
}
