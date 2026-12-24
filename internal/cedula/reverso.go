package cedula

import (
	"fmt"
	"regexp"
	"strings"
)

var (
	dactilarRe = regexp.MustCompile(`^[A-Z][0-9]{4}[A-Z][0-9A-Z]{4}$`)
	sangreRe   = regexp.MustCompile(`(AB|A|B|O)\s*([+\-])`)
)

// ParseReverso reconstruye el layout y extrae los campos del reverso usando
// las etiquetas del perfil de formato indicado.
func ParseReverso(words []Word, imgW, imgH int, specs []LabelSpec) (*Reverso, map[string]float64, []string) {
	return ParseReversoLayout(NewLayout(words, imgW, imgH), nil, specs)
}

// ParseReversoLayout extrae los campos desde un layout ya construido.
// mrz puede ser nil; si viene, se adjunta al resultado.
func ParseReversoLayout(layout *Layout, mrz *MRZData, specs []LabelSpec) (*Reverso, map[string]float64, []string) {
	// La parte inferior de la tarjeta es la MRZ; limitar la búsqueda de
	// etiquetas a la zona superior.
	maxY := 0
	if layout.Height > 0 {
		maxY = int(0.72 * float64(layout.Height))
	}
	values, _ := extractFields(layout, specs, maxY)

	data := &Reverso{MRZ: mrz}
	conf := make(map[string]float64)
	var avisos []string

	set := func(field, value string, raw fieldValue) {
		if value == "" {
			return
		}
		conf[field] = round1(raw.Conf)
	}

	if v, ok := values["padre"]; ok {
		data.Padre = cleanSpaces(NormalizeText(v.Text))
		set("padre", data.Padre, v)
	}
	if v, ok := values["madre"]; ok {
		data.Madre = cleanSpaces(NormalizeText(v.Text))
		set("madre", data.Madre, v)
	}
	if v, ok := values["conyuge"]; ok {
		data.Conyuge = cleanSpaces(NormalizeText(v.Text))
		set("conyuge", data.Conyuge, v)
	}
	if v, ok := values["estado_civil"]; ok {
		data.EstadoCivil = cleanSpaces(NormalizeText(v.Text))
		set("estado_civil", data.EstadoCivil, v)
	}
	if v, ok := values["lugar_fecha_emision"]; ok {
		place, iso, okSplit := SplitPlaceDate(v.Text)
		if okSplit {
			data.LugarEmision = NormalizePlace(place)
			set("lugar_emision", data.LugarEmision, v)
			if PlausibleDate("fecha_emision", iso) {
				data.FechaEmision = iso
				set("fecha_emision", iso, v)
			} else {
				avisos = append(avisos, fmt.Sprintf("fecha de emisión fuera de rango: %q", iso))
			}
		} else {
			data.LugarEmision = NormalizePlace(v.Text)
			set("lugar_emision", data.LugarEmision, v)
			avisos = append(avisos, fmt.Sprintf("no se pudo separar lugar y fecha de emisión: %q", cleanSpaces(v.Text)))
		}
	}
	if v, ok := values["fecha_vencimiento"]; ok {
		if iso, valid := ParseAnyDate(v.Text); valid && PlausibleDate("fecha_vencimiento", iso) {
			data.FechaVencimiento = iso
			set("fecha_vencimiento", iso, v)
		} else {
			avisos = append(avisos, fmt.Sprintf("no se pudo interpretar la fecha de vencimiento: %q", cleanSpaces(v.Text)))
		}
	}
	if v, ok := values["codigo_dactilar"]; ok {
		code, valid := NormalizeDactilar(v.Text)
		if valid {
			data.CodigoDactilar = code
			set("codigo_dactilar", code, v)
		} else {
			avisos = append(avisos, fmt.Sprintf("código dactilar con formato inválido: %q", cleanSpaces(v.Text)))
		}
	}
	if v, ok := values["tipo_sangre"]; ok {
		blood, valid := NormalizeBloodType(v.Text)
		if valid {
			data.TipoSangre = blood
			set("tipo_sangre", blood, v)
		} else {
			avisos = append(avisos, fmt.Sprintf("tipo de sangre no reconocido: %q", cleanSpaces(v.Text)))
		}
	}
	if v, ok := values["donante"]; ok {
		donor := NormalizeDonante(v.Text)
		if donor != "" {
			data.Donante = donor
			set("donante", donor, v)
		} else {
			avisos = append(avisos, fmt.Sprintf("valor de donante no reconocido: %q", cleanSpaces(v.Text)))
		}
	}

	required := []struct {
		field string
		value string
	}{
		{"padre", data.Padre},
		{"madre", data.Madre},
		{"codigo_dactilar", data.CodigoDactilar},
	}
	for _, r := range required {
		if r.value == "" {
			avisos = append(avisos, "campo no detectado: "+r.field)
		}
	}

	return data, conf, avisos
}

// NormalizeDactilar corrige confusiones típicas del OCR (p. ej. "£3333E3222")
// y valida el formato: letra, 4 dígitos, letra, 4 dígitos. Si el texto trae
// ruido alrededor (recortes con otras palabras), busca un token válido.
func NormalizeDactilar(raw string) (string, bool) {
	if res, ok := normalizeDactilarStrict(raw); ok {
		return res, true
	}
	for _, tok := range strings.Fields(raw) {
		if res, ok := normalizeDactilarStrict(tok); ok {
			return res, true
		}
	}
	return "", false
}

func normalizeDactilarStrict(raw string) (string, bool) {
	s := strings.NewReplacer("£", "E", "€", "E", "¢", "E", "«", "E").Replace(strings.ToUpper(raw))
	s = Compact(s)
	if len(s) != 10 {
		return "", false
	}
	out := make([]byte, 10)
	for i := 0; i < 10; i++ {
		c := s[i]
		if i == 0 || i == 5 {
			switch c {
			case '0':
				c = 'O'
			case '1':
				c = 'I'
			case '5':
				c = 'S'
			case '8':
				c = 'B'
			}
			if c < 'A' || c > 'Z' {
				return "", false
			}
			out[i] = c
		} else {
			switch c {
			case 'O', 'Q', 'D':
				c = '0'
			case 'I', 'L':
				c = '1'
			case 'Z':
				c = '2'
			case 'S':
				c = '5'
			case 'G':
				c = '6'
			case 'B':
				c = '8'
			}
			if !((c >= '0' && c <= '9') || (c >= 'A' && c <= 'Z')) {
				return "", false
			}
			out[i] = c
		}
	}
	res := string(out)
	if !dactilarRe.MatchString(res) {
		return "", false
	}
	return res, true
}

// NormalizeBloodType normaliza el tipo de sangre (p. ej. "0 +" -> "O+").
func NormalizeBloodType(raw string) (string, bool) {
	s := strings.ToUpper(raw)
	s = strings.NewReplacer(" ", "", ".", "", "0", "O").Replace(s)
	if m := sangreRe.FindStringSubmatch(s); m != nil {
		return m[1] + m[2], true
	}
	return "", false
}

// NormalizeDonante normaliza el valor del campo donante, tolerando errores
// típicos del OCR en la tipografía de la cédula.
func NormalizeDonante(raw string) string {
	c := Compact(raw)
	switch {
	case c == "DONANTE", c == "SI", c == "S":
		return "DONANTE"
	case c == "NODONANTE", c == "NO":
		return "NO DONANTE"
	case strings.HasPrefix(c, "NO") && strings.Contains(c, "DONANTE"):
		return "NO DONANTE"
	case strings.HasPrefix(c, "NO") && len(c) >= 5 && len(c) <= 14 && levenshtein(c, "NODONANTE") <= 5:
		return "NO DONANTE"
	case strings.Contains(c, "DONANTE"):
		if idx := strings.Index(c, "DONANTE"); idx > 0 {
			prefix := c[:idx]
			if prefix == "SI" || prefix == "S" {
				return "DONANTE"
			}
			if levenshtein(prefix, "NO") <= 1 {
				return "NO DONANTE"
			}
		}
		return "DONANTE"
	case levenshtein(c, "DONANTE") <= 2 && len(c) >= 5:
		return "DONANTE"
	}
	return ""
}
