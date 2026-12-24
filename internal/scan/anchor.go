package scan

import (
	"image"
	"math"

	"ocr-cli/internal/cedula"
)

// dynamicRectForAnchor calcula el recorte de un campo a partir de la posición
// real de su etiqueta en el layout, en lugar de usar coordenadas fijas.
// Para campos en bloque toma el espacio debajo de la etiqueta hasta la
// siguiente etiqueta alineada; para campos en línea toma la misma línea a la
// derecha de la etiqueta. maxY limita la zona inferior (para excluir la MRZ).
func dynamicRectForAnchor(layout *cedula.Layout, anchors []cedula.LabelAnchor, field string, maxY int) (image.Rectangle, bool) {
	if layout == nil || layout.Width <= 0 || layout.Height <= 0 {
		return image.Rectangle{}, false
	}
	var anchor *cedula.LabelAnchor
	for i := range anchors {
		a := &anchors[i]
		if a.Stop || a.Field == "" {
			continue
		}
		if a.Field == field {
			anchor = a
			break
		}
	}
	if anchor == nil {
		return image.Rectangle{}, false
	}

	w, h := layout.Width, layout.Height
	pad := int(math.Max(3, 0.006*float64(w)))
	// Límite derecho: etiqueta más cercana a la derecha en la misma línea,
	// o el borde de la columna según la mitad de la tarjeta.
	right := -1
	for _, other := range anchors {
		if other.LineIdx != anchor.LineIdx {
			continue
		}
		if other.Box.Min.X > anchor.Box.Max.X+pad {
			if right < 0 || other.Box.Min.X < right {
				right = other.Box.Min.X
			}
		}
	}
	var x1 int
	switch {
	case right > 0:
		x1 = right - pad
	case anchor.Box.Min.X < int(0.55*float64(w)):
		x1 = int(0.66 * float64(w))
	default:
		x1 = w - pad
	}
	x0 := anchor.Box.Min.X - pad
	if x0 < 0 {
		x0 = 0
	}
	if x1 > w {
		x1 = w
	}
	if x1 <= x0+8 {
		x1 = x0 + int(0.45*float64(w))
		if x1 > w {
			x1 = w
		}
	}

	var y0, y1 int
	if anchor.Inline {
		y0 = anchor.LineBox.Min.Y - pad
		y1 = anchor.LineBox.Max.Y + pad
	} else {
		y0 = anchor.Box.Max.Y + pad
		alignTol := int(math.Max(0.05*float64(w), float64(anchor.Box.Dx())))
		nextY, nextYAny := -1, -1
		for _, other := range anchors {
			if other.LineIdx <= anchor.LineIdx || other.Box.Min.Y <= anchor.Box.Max.Y {
				continue
			}
			// Debe estar en la misma columna (solaparse horizontalmente).
			if other.Box.Max.X < x0 || other.Box.Min.X > x1 {
				continue
			}
			if nextYAny < 0 || other.Box.Min.Y < nextYAny {
				nextYAny = other.Box.Min.Y
			}
			if absScan(other.Box.Min.X-anchor.Box.Min.X) <= alignTol {
				if nextY < 0 || other.Box.Min.Y < nextY {
					nextY = other.Box.Min.Y
				}
			}
		}
		if nextY < 0 {
			nextY = nextYAny
		}
		if nextY > 0 {
			y1 = nextY - pad
		} else if maxY > 0 {
			y1 = maxY
		} else {
			y1 = h - pad
		}
	}
	if y0 < 0 {
		y0 = 0
	}
	if y1 > h {
		y1 = h
	}
	if maxY > 0 && y1 > maxY {
		y1 = maxY
	}
	if y1 <= y0+4 {
		return image.Rectangle{}, false
	}
	// Un recorte dinámico desproporcionado (p. ej. porque no se encontró la
	// siguiente etiqueta) es peor que la plantilla fija de respaldo.
	if float64(y1-y0) > 0.18*float64(h) || float64(x1-x0) > 0.60*float64(w) {
		return image.Rectangle{}, false
	}
	return image.Rect(x0, y0, x1, y1), true
}

func absScan(v int) int {
	if v < 0 {
		return -v
	}
	return v
}
