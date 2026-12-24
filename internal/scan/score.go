package scan

import "ocr-cli/internal/cedula"

func scoreAnverso(a *cedula.Anverso, conf map[string]float64) float64 {
	if a == nil {
		return -1
	}
	score := 0.0
	add := func(field, value string, weight float64) {
		if value != "" {
			score += weight
		}
	}
	add("apellidos", a.Apellidos, 3)
	add("nombres", a.Nombres, 3)
	add("numero_cedula", a.NumeroCedula, 3)
	add("numero_documento", a.NumeroDocumento, 3)
	add("fecha_nacimiento", a.FechaNacimiento, 3)
	add("fecha_vencimiento", a.FechaVencimiento, 2)
	add("sexo", a.Sexo, 1.5)
	add("nacionalidad", a.Nacionalidad, 1)
	add("lugar_nacimiento", a.LugarNacimiento, 2)
	add("nui", a.NUI, 2.5)
	add("nat_can", a.NatCan, 1)
	for _, c := range conf {
		score += c * 0.001
	}
	return score
}

func countAnverso(a *cedula.Anverso) int {
	if a == nil {
		return 0
	}
	n := 0
	vals := []string{a.Apellidos, a.Nombres, a.Nacionalidad, a.FechaNacimiento, a.LugarNacimiento,
		a.Sexo, a.NumeroCedula, a.NumeroDocumento, a.FechaVencimiento, a.NUI, a.NatCan}
	for _, v := range vals {
		if v != "" {
			n++
		}
	}
	return n
}

func scoreReverso(r *cedula.Reverso, conf map[string]float64) float64 {
	if r == nil {
		return -1
	}
	score := 0.0
	add := func(value string, weight float64) {
		if value != "" {
			score += weight
		}
	}
	add(r.Padre, 3)
	add(r.Madre, 3)
	add(r.CodigoDactilar, 3)
	add(r.EstadoCivil, 1)
	add(r.LugarEmision, 1)
	add(r.FechaEmision, 1)
	add(r.FechaVencimiento, 1)
	add(r.Instruccion, 1)
	add(r.TipoSangre, 1)
	add(r.Donante, 1)
	for _, c := range conf {
		score += c * 0.001
	}
	return score
}

func countReverso(r *cedula.Reverso) int {
	if r == nil {
		return 0
	}
	n := 0
	vals := []string{r.Padre, r.Madre, r.CodigoDactilar, r.EstadoCivil, r.LugarEmision,
		r.FechaEmision, r.FechaVencimiento, r.Instruccion, r.TipoSangre, r.Donante}
	for _, v := range vals {
		if v != "" {
			n++
		}
	}
	return n
}
