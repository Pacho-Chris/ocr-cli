package cedula

import (
	"image"
	"sort"
	"strings"
)

// Word es una palabra reconocida con su caja y confianza.
type Word struct {
	Text string
	Box  image.Rectangle
	Conf float64
}

// Cell es un grupo de palabras en la misma línea separadas por un hueco
// horizontal grande (columna).
type Cell struct {
	Words []Word
	Box   image.Rectangle
	Text  string
}

// Line es una línea visual compuesta por celdas.
type Line struct {
	Cells []Cell
	Box   image.Rectangle
}

// Layout es la reconstrucción espacial de las palabras del OCR.
type Layout struct {
	Width   int
	Height  int
	Lines   []Line
	MedianH float64
}

// NewLayout agrupa palabras en líneas y celdas.
func NewLayout(words []Word, imgW, imgH int) *Layout {
	l := &Layout{Width: imgW, Height: imgH}
	clean := make([]Word, 0, len(words))
	maxX, maxY := 0, 0
	for _, w := range words {
		if strings.TrimSpace(w.Text) == "" || w.Text == "…" || w.Text == "..." {
			continue
		}
		if w.Box.Dx() <= 0 || w.Box.Dy() <= 0 {
			continue
		}
		clean = append(clean, w)
		if w.Box.Max.X > maxX {
			maxX = w.Box.Max.X
		}
		if w.Box.Max.Y > maxY {
			maxY = w.Box.Max.Y
		}
	}
	if l.Width <= 0 {
		l.Width = maxX
	}
	if l.Height <= 0 {
		l.Height = maxY
	}
	if len(clean) == 0 {
		l.MedianH = 10
		return l
	}

	heights := make([]int, len(clean))
	for i, w := range clean {
		heights[i] = w.Box.Dy()
	}
	sort.Ints(heights)
	median := float64(heights[len(heights)/2])
	if median < 1 {
		median = 1
	}
	l.MedianH = median

	yTol := 0.7 * median
	if yTol < 2 {
		yTol = 2
	}
	cellGap := 1.9 * median
	if minGap := 0.022 * float64(l.Width); cellGap < minGap {
		cellGap = minGap
	}

	centerY := func(w Word) float64 { return float64(w.Box.Min.Y+w.Box.Max.Y) / 2 }
	centerX := func(w Word) float64 { return float64(w.Box.Min.X+w.Box.Max.X) / 2 }

	sorted := make([]Word, len(clean))
	copy(sorted, clean)
	sort.SliceStable(sorted, func(i, j int) bool {
		ci, cj := centerY(sorted[i]), centerY(sorted[j])
		if ci != cj {
			return ci < cj
		}
		return centerX(sorted[i]) < centerX(sorted[j])
	})

	var groups [][]Word
	for _, w := range sorted {
		if len(groups) == 0 {
			groups = append(groups, []Word{w})
			continue
		}
		g := groups[len(groups)-1]
		sum := 0.0
		for _, gw := range g {
			sum += centerY(gw)
		}
		mean := sum / float64(len(g))
		if absFloat(centerY(w)-mean) <= yTol {
			groups[len(groups)-1] = append(g, w)
		} else {
			groups = append(groups, []Word{w})
		}
	}

	for _, g := range groups {
		sort.SliceStable(g, func(i, j int) bool { return g[i].Box.Min.X < g[j].Box.Min.X })
		var cells []Cell
		var cur []Word
		flush := func() {
			if len(cur) == 0 {
				return
			}
			cell := Cell{Words: append([]Word(nil), cur...)}
			cell.Box = unionBox(cur)
			parts := make([]string, len(cur))
			for i, w := range cur {
				parts[i] = w.Text
			}
			cell.Text = strings.Join(parts, " ")
			cells = append(cells, cell)
			cur = cur[:0]
		}
		for i, w := range g {
			if i > 0 {
				gap := float64(w.Box.Min.X - g[i-1].Box.Max.X)
				if gap > cellGap {
					flush()
				}
			}
			cur = append(cur, w)
		}
		flush()
		if len(cells) > 0 {
			line := Line{Cells: cells}
			var all []Word
			for _, c := range cells {
				all = append(all, c.Words...)
			}
			line.Box = unionBox(all)
			l.Lines = append(l.Lines, line)
		}
	}
	return l
}

// linesFromWords agrupa palabras consecutivas por línea visual y devuelve el
// texto de cada línea. Se usa para campos combinados de varias líneas, como
// "APELLIDOS Y NOMBRES" en la cédula amarilla.
func linesFromWords(words []Word) []string {
	if len(words) == 0 {
		return nil
	}
	var lines []string
	var cur []string
	var prev Word
	hasPrev := false
	for _, w := range words {
		if hasPrev && !sameTextLine(prev.Box, w.Box) {
			lines = append(lines, strings.Join(cur, " "))
			cur = nil
		}
		cur = append(cur, w.Text)
		prev = w
		hasPrev = true
	}
	if len(cur) > 0 {
		lines = append(lines, strings.Join(cur, " "))
	}
	return lines
}

func sameTextLine(a, b image.Rectangle) bool {
	top := a.Min.Y
	if b.Min.Y > top {
		top = b.Min.Y
	}
	bottom := a.Max.Y
	if b.Max.Y < bottom {
		bottom = b.Max.Y
	}
	overlap := bottom - top
	if overlap <= 0 {
		return false
	}
	minH := a.Dy()
	if b.Dy() < minH {
		minH = b.Dy()
	}
	if minH <= 0 {
		return overlap > 0
	}
	return overlap*2 >= minH
}

func unionBox(words []Word) image.Rectangle {
	if len(words) == 0 {
		return image.Rectangle{}
	}
	b := words[0].Box
	for _, w := range words[1:] {
		b = b.Union(w.Box)
	}
	return b
}

func absFloat(v float64) float64 {
	if v < 0 {
		return -v
	}
	return v
}

func absInt(v int) int {
	if v < 0 {
		return -v
	}
	return v
}
