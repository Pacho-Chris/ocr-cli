package cedula

import (
	"fmt"
	"math"
	"regexp"
	"strings"
)

var nuiRe = regexp.MustCompile(`NU[I1][\s.:\-]*([0-9OQILSB]{10})`)

// docNumRe cubre "No. 0000000000", "No. 000000000-0" y variantes con OCR
// como "N 0000000000" (ya normalizado sin puntos ni guiones).
var docNumRe = regexp.MustCompile(`\bN[O0°º]?\s*([0-9]{9}(?:\s*[0-9])?)`)

// ParseAnverso reconstruye el layout y extrae los campos del anverso usando
// las etiquetas del perfil de formato indicado.
func ParseAnverso(words []Word, imgW, imgH int, specs []LabelSpec) (*Anverso, map[string]float64, []string) {
	return ParseAnversoLayout(NewLayout(words, imgW, imgH), specs)
}

// ParseAnversoLayout extrae los campos desde un layout ya construido.
func ParseAnversoLayout(layout *Layout, specs []LabelSpec) (*Anverso, map[string]float64, []string) {
	values, matches := extractFields(layout, specs, 0)
	_ = matches

	data := &Anverso{}
	conf := make(map[string]float64)
	var avisos []string

	set := func(field, value string, raw fieldValue) {
		if value == "" {
			return
		}
		conf[field] = round1(raw.Conf)
	}

	// apellidos, nombres, nacionalidad y lugar: texto normalizado.
	if v, ok := values["apellidos"]; ok {
		data.Apellidos = cleanSpaces(NormalizeText(v.Text))
		set("apellidos", data.Apellidos, v)
	}
	if v, ok := values["nombres"]; ok {
		data.Nombres = cleanSpaces(NormalizeText(v.Text))
		set("nombres", data.Nombres, v)
	}
	// Algunos diseños (cédula amarilla) tienen una sola etiqueta
	// "APELLIDOS Y NOMBRES" con dos líneas debajo.
	if v, ok := values["apellidos_nombres"]; ok {
		lines := linesFromWords(v.Words)
		if len(lines) >= 2 {
			if data.Apellidos == "" {
				data.Apellidos = cleanSpaces(NormalizeText(lines[0]))
				conf["apellidos"] = round1(v.Conf)
			}
			if data.Nombres == "" {
				data.Nombres = cleanSpaces(NormalizeText(strings.Join(lines[1:], " ")))
				conf["nombres"] = round1(v.Conf)
			}
		} else if len(lines) == 1 && data.Apellidos == "" && data.Nombres == "" {
			toks := strings.Fields(lines[0])
			if len(toks) >= 4 {
				data.Apellidos = cleanSpaces(strings.Join(toks[:2], " "))
				data.Nombres = cleanSpaces(strings.Join(toks[2:], " "))
				conf["apellidos"] = round1(v.Conf)
				conf["nombres"] = round1(v.Conf)
			}
		}
	}
	if v, ok := values["nacionalidad"]; ok {
		data.Nacionalidad = NormalizeNacionalidad(v.Text)
		set("nacionalidad", data.Nacionalidad, v)
	}
	if v, ok := values["estado_civil"]; ok {
		data.EstadoCivil = cleanSpaces(NormalizeText(v.Text))
		set("estado_civil", data.EstadoCivil, v)
	}
	if v, ok := values["lugar_nacimiento"]; ok {
		data.LugarNacimiento = NormalizePlace(v.Text)
		set("lugar_nacimiento", data.LugarNacimiento, v)
	}

	if v, ok := values["fecha_nacimiento"]; ok {
		if iso, valid := ParseAnyDate(v.Text); valid && PlausibleDate("fecha_nacimiento", iso) {
			data.FechaNacimiento = iso
			set("fecha_nacimiento", iso, v)
		} else {
			avisos = append(avisos, fmt.Sprintf("no se pudo interpretar la fecha de nacimiento: %q", cleanSpaces(v.Text)))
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

	if v, ok := values["sexo"]; ok {
		if sex, valid := normalizeSex(v.Text); valid {
			data.Sexo = sex
			set("sexo", sex, v)
		} else {
			avisos = append(avisos, fmt.Sprintf("sexo no reconocido: %q", cleanSpaces(v.Text)))
		}
	}

	if v, ok := values["numero_documento"]; ok {
		digits := digitsOnly(v.Text)
		if digits != "" {
			data.NumeroDocumento = digits
			set("numero_documento", digits, v)
		}
	}
	if data.NumeroDocumento == "" {
		if digits, c := findDocumentNumber(layout); digits != "" {
			data.NumeroDocumento = digits
			conf["numero_documento"] = round1(c)
		}
	}

	if v, ok := values["nat_can"]; ok {
		digits := digitsOnly(v.Text)
		if digits != "" {
			data.NatCan = digits
			set("nat_can", digits, v)
		}
	}

	// NUI: primero por regex (suele venir como "NUI.0102030405"), luego por etiqueta.
	if nui, c, ok := findNUI(layout); ok {
		data.NUI = nui
		conf["nui"] = round1(c)
	} else if v, ok := values["nui"]; ok {
		digits := digitsOnly(v.Text)
		if len(digits) == 10 {
			data.NUI = digits
			set("nui", digits, v)
		}
	}

	// Avisos de campos críticos faltantes.
	required := []struct {
		field string
		value string
	}{
		{"apellidos", data.Apellidos},
		{"nombres", data.Nombres},
		{"numero_documento", data.NumeroDocumento},
		{"fecha_nacimiento", data.FechaNacimiento},
		{"fecha_vencimiento", data.FechaVencimiento},
	}
	for _, r := range required {
		if r.value == "" {
			avisos = append(avisos, "campo no detectado: "+r.field)
		}
	}

	return data, conf, avisos
}

// findDocumentNumber busca un número de documento con prefijo "No." en el
// texto del layout (útil cuando el OCR junta la etiqueta con el número).
func findDocumentNumber(layout *Layout) (string, float64) {
	for li := range layout.Lines {
		line := &layout.Lines[li]
		for ci := range line.Cells {
			cell := &line.Cells[ci]
			norm := NormalizeText(cell.Text)
			if m := docNumRe.FindStringSubmatch(norm); m != nil {
				if digits := digitsOnly(m[1]); len(digits) >= 9 && len(digits) <= 10 {
					return digits, avgConf(cell.Words)
				}
			}
		}
		norm := NormalizeText(lineText(line))
		if m := docNumRe.FindStringSubmatch(norm); m != nil {
			if digits := digitsOnly(m[1]); len(digits) >= 9 && len(digits) <= 10 {
				return digits, avgConf(lineWords(line))
			}
		}
	}
	return "", 0
}

// findNUI busca "NUI" seguido de 10 dígitos en celdas o líneas completas.
func findNUI(layout *Layout) (string, float64, bool) {
	for li := range layout.Lines {
		line := &layout.Lines[li]
		// Primero en cada celda.
		for ci := range line.Cells {
			cell := &line.Cells[ci]
			if m := nuiRe.FindStringSubmatch(strings.ToUpper(cell.Text)); m != nil {
				digits := digitsOnly(m[1])
				if len(digits) == 10 {
					return digits, avgConf(cell.Words), true
				}
			}
		}
		// Luego uniendo las celdas de la línea.
		text := lineText(line)
		if m := nuiRe.FindStringSubmatch(strings.ToUpper(text)); m != nil {
			digits := digitsOnly(m[1])
			if len(digits) == 10 {
				return digits, avgConf(lineWords(line)), true
			}
		}
	}
	return "", 0, false
}

func lineText(line *Line) string {
	parts := make([]string, len(line.Cells))
	for i, c := range line.Cells {
		parts[i] = c.Text
	}
	return strings.Join(parts, "  ")
}

func lineWords(line *Line) []Word {
	var out []Word
	for _, c := range line.Cells {
		out = append(out, c.Words...)
	}
	return out
}

func round1(v float64) float64 {
	return math.Round(v*10) / 10
}
