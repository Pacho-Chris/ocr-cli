package cedula

import (
	"image"
	"strings"
)

type LabelSpec struct {
	Field  string
	Label  string
	Stop   bool
	Inline bool
}

type labelMatch struct {
	Spec     *LabelSpec
	LineIdx  int
	CellIdx  int
	Start    int // índice de la primera palabra dentro de la celda
	End      int // índice de la última palabra (inclusive)
	Box      image.Rectangle
	CanonLen int
}

func labelTolerance(n int) int {
	switch {
	case n <= 4:
		return 0
	case n <= 8:
		return 1
	default:
		return 3
	}
}

// findLabelMatches busca las etiquetas conocidas dentro de cada celda.
func findLabelMatches(layout *Layout, specs []LabelSpec) []labelMatch {
	type compiled struct {
		spec    *LabelSpec
		compact string
		tol     int
	}
	compiledSpecs := make([]compiled, 0, len(specs))
	for i := range specs {
		c := Compact(specs[i].Label)
		// Normalizar también la etiqueta canónica con labelToken no cambia
		// letras, así que usamos Compact directo.
		tol := labelTolerance(len(c))
		if specs[i].Stop {
			// Las etiquetas de corte suelen venir más degradadas; un poco más
			// de tolerancia evita que el valor anterior se las trague.
			tol += 2
		}
		compiledSpecs = append(compiledSpecs, compiled{spec: &specs[i], compact: c, tol: tol})
	}

	var matches []labelMatch
	for li := range layout.Lines {
		line := &layout.Lines[li]
		for ci := range line.Cells {
			cell := &line.Cells[ci]
			tokens := make([]string, len(cell.Words))
			for i, w := range cell.Words {
				tokens[i] = labelToken(w.Text)
			}
			for i := 0; i < len(cell.Words); {
				if tokens[i] == "" {
					i++
					continue
				}
				bestIdx := -1
				bestEnd := i
				bestDist := 99
				bestLenDiff := 99
				bestLen := 0
				compact := ""
				maxJ := i + 6
				if maxJ >= len(cell.Words) {
					maxJ = len(cell.Words) - 1
				}
				for j := i; j <= maxJ; j++ {
					if tokens[j] != "" {
						compact += tokens[j]
					}
					if len(compact) > 40 {
						break
					}
					for si, cs := range compiledSpecs {
						lenDiff := absInt(len(compact) - len(cs.compact))
						if lenDiff > cs.tol {
							continue
						}
						dist := levenshtein(compact, cs.compact)
						if dist > cs.tol {
							continue
						}
						// Preferir menor distancia de edición; desempatar por
						// longitud (primero la diferencia y luego la etiqueta más larga).
						better := false
						if bestIdx == -1 {
							better = true
						} else if dist < bestDist {
							better = true
						} else if dist == bestDist && lenDiff < bestLenDiff {
							better = true
						} else if dist == bestDist && lenDiff == bestLenDiff && len(cs.compact) > bestLen {
							better = true
						}
						if better {
							bestIdx = si
							bestEnd = j
							bestDist = dist
							bestLenDiff = lenDiff
							bestLen = len(cs.compact)
						}
					}
				}
				if bestIdx >= 0 {
					for bestEnd > i && tokens[bestEnd] == "" {
						bestEnd--
					}
					words := cell.Words[i : bestEnd+1]
					matches = append(matches, labelMatch{
						Spec:     compiledSpecs[bestIdx].spec,
						LineIdx:  li,
						CellIdx:  ci,
						Start:    i,
						End:      bestEnd,
						Box:      unionBox(words),
						CanonLen: bestLen,
					})
					i = bestEnd + 1
				} else {
					i++
				}
			}
		}
	}
	return matches
}

// LabelAnchor describe una etiqueta localizada en el layout, con su caja y la
// línea a la que pertenece. Permite calcular recortes relativos a la etiqueta
// en lugar de usar coordenadas fijas de la tarjeta.
type LabelAnchor struct {
	Field   string
	Label   string
	Box     image.Rectangle
	LineBox image.Rectangle
	LineIdx int
	CellIdx int
	Inline  bool
	Stop    bool
}

// FindAnchors devuelve todas las etiquetas encontradas en el layout.
func FindAnchors(layout *Layout, specs []LabelSpec) []LabelAnchor {
	matches := findLabelMatches(layout, specs)
	out := make([]LabelAnchor, 0, len(matches))
	for _, m := range matches {
		line := layout.Lines[m.LineIdx]
		out = append(out, LabelAnchor{
			Field:   m.Spec.Field,
			Label:   m.Spec.Label,
			Box:     m.Box,
			LineBox: line.Box,
			LineIdx: m.LineIdx,
			CellIdx: m.CellIdx,
			Inline:  m.Spec.Inline,
			Stop:    m.Spec.Stop,
		})
	}
	return out
}

type fieldValue struct {
	Text  string
	Conf  float64
	Words []Word
}

func makeFieldValue(ws []Word) fieldValue {
	if len(ws) == 0 {
		return fieldValue{}
	}
	parts := make([]string, len(ws))
	sum := 0.0
	for i, w := range ws {
		parts[i] = w.Text
		sum += w.Conf
	}
	return fieldValue{
		Text:  cleanSpaces(strings.Join(parts, " ")),
		Conf:  sum / float64(len(ws)),
		Words: ws,
	}
}

// extractFields asigna a cada etiqueta las palabras de su valor.
// maxY (si es > 0) limita la zona donde buscar valores (coordenada Y máxima).
func extractFields(layout *Layout, specs []LabelSpec, maxY int) (map[string]fieldValue, []labelMatch) {
	allMatches := findLabelMatches(layout, specs)
	if maxY > 0 {
		filtered := allMatches[:0]
		for _, m := range allMatches {
			if m.Box.Min.Y < maxY {
				filtered = append(filtered, m)
			}
		}
		allMatches = filtered
	}

	alignTol := 2.0 * layout.MedianH
	if minTol := 0.02 * float64(layout.Width); alignTol < minTol {
		alignTol = minTol
	}

	values := make(map[string]fieldValue)
	for _, m := range allMatches {
		if m.Spec.Stop || m.Spec.Field == "" {
			continue
		}
		if _, exists := values[m.Spec.Field]; exists {
			continue
		}

		// Valor en la misma celda (a la derecha de la etiqueta) o en la
		// siguiente celda de la misma línea.
		if m.Spec.Inline {
			line := &layout.Lines[m.LineIdx]
			cell := &line.Cells[m.CellIdx]
			if m.End+1 < len(cell.Words) {
				values[m.Spec.Field] = makeFieldValue(cell.Words[m.End+1:])
				continue
			}
			if m.CellIdx+1 < len(line.Cells) {
				next := &line.Cells[m.CellIdx+1]
				if next.Box.Min.X >= m.Box.Max.X {
					values[m.Spec.Field] = makeFieldValue(next.Words)
					continue
				}
			}
		}

		// Valor en las celdas inferiores alineadas a la izquierda con la etiqueta.
		val := collectBelow(layout, allMatches, m, alignTol, maxY)
		if val.Text != "" {
			values[m.Spec.Field] = val
		}
	}
	return values, allMatches
}

func collectBelow(layout *Layout, matches []labelMatch, m labelMatch, alignTol float64, maxY int) fieldValue {
	var collected []Word
	linesUsed := 0
	misses := 0
	for li := m.LineIdx + 1; li < len(layout.Lines); li++ {
		line := &layout.Lines[li]
		if maxY > 0 && line.Box.Min.Y >= maxY {
			break
		}

		// ¿Hay una etiqueta en esta línea alineada con nuestra columna?
		stop := false
		for _, other := range matches {
			if other.LineIdx != li {
				continue
			}
			if float64(absInt(other.Box.Min.X-m.Box.Min.X)) > alignTol {
				continue
			}
			// Si es la misma etiqueta repetida como texto (p. ej. el valor
			// "DONANTE" debajo de la etiqueta "DONANTE"), se toma como valor.
			if other.Spec.Field != "" && other.Spec.Field == m.Spec.Field {
				continue
			}
			stop = true
			break
		}
		if stop {
			break
		}

		var lineWords []Word
		for ci := range line.Cells {
			cell := &line.Cells[ci]
			start := -1
			bestDiff := alignTol + 1
			for wi := range cell.Words {
				d := float64(absInt(cell.Words[wi].Box.Min.X - m.Box.Min.X))
				if d <= alignTol && d < bestDiff {
					start = wi
					bestDiff = d
				}
			}
			if start < 0 {
				if float64(absInt(cell.Box.Min.X-m.Box.Min.X)) <= alignTol {
					start = 0
				}
			}
			if start >= 0 {
				lineWords = append(lineWords, cell.Words[start:]...)
			}
		}
		if len(lineWords) == 0 {
			// Líneas con ruido suelto (manchas, márgenes) no deben cortar el
			// valor; toleramos hasta 2 líneas sin contenido alineado.
			misses++
			if misses > 2 {
				break
			}
			continue
		}
		misses = 0
		collected = append(collected, lineWords...)
		linesUsed++
		if linesUsed >= 6 {
			break
		}
	}
	return makeFieldValue(collected)
}

func avgConf(ws []Word) float64 {
	if len(ws) == 0 {
		return 0
	}
	sum := 0.0
	for _, w := range ws {
		sum += w.Conf
	}
	return sum / float64(len(ws))
}
