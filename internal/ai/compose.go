package ai

import (
	"fmt"
	"image"
	"image/draw"
	"math"

	"github.com/disintegration/imaging"
	"golang.org/x/image/font"
	"golang.org/x/image/font/basicfont"
	"golang.org/x/image/math/fixed"
)

var fieldLabels = map[string]string{
	"apellidos":           "APELLIDOS",
	"nombres":             "NOMBRES",
	"nacionalidad":        "NACIONALIDAD",
	"fecha_nacimiento":    "FECHA DE NACIMIENTO",
	"lugar_nacimiento":    "LUGAR DE NACIMIENTO",
	"sexo":                "SEXO",
	"numero_documento":    "NUMERO DE DOCUMENTO",
	"numero_cedula":       "NUMERO DE CEDULA",
	"fecha_vencimiento":   "FECHA DE VENCIMIENTO",
	"nat_can":             "NAT/CAN",
	"nui":                 "NUI",
	"padre":               "APELLIDOS Y NOMBRES DEL PADRE",
	"madre":               "APELLIDOS Y NOMBRES DE LA MADRE",
	"conyuge":             "CONYUGE O CONVIVIENTE",
	"estado_civil":        "ESTADO CIVIL",
	"codigo_dactilar":     "CODIGO DACTILAR",
	"tipo_sangre":         "TIPO DE SANGRE",
	"donante":             "DONANTE",
	"lugar_fecha_emision": "LUGAR Y FECHA DE EMISION",
	"instruccion":         "INSTRUCCION",
	"profesion":           "PROFESION",
}

func FieldLabel(field string) string {
	if l, ok := fieldLabels[field]; ok {
		return l
	}
	return field
}

type composedTile struct {
	field string
	label image.Image
	value image.Image
	width int
}

const (
	composePad    = 12
	composeGap    = 12
	labelValueGap = 4
	labelScale    = 2
)

func labelImage(text string) image.Image {
	face := basicfont.Face7x13
	w := font.MeasureString(face, text).Ceil() + 2
	h := 15
	base := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(base, base.Bounds(), image.White, image.Point{}, draw.Src)
	d := &font.Drawer{Dst: base, Src: image.Black, Face: face, Dot: fixed.P(1, 12)}
	d.DrawString(text)
	return imaging.Resize(base, w*labelScale, h*labelScale, imaging.Lanczos)
}

func compactSource(img image.Image) image.Image {
	if img == nil {
		return nil
	}
	b := img.Bounds()
	if b.Dx() > 1000 {
		return imaging.Resize(img, 1000, 0, imaging.Lanczos)
	}
	return img
}

func cropRegion(img image.Image, rect [4]float64) (image.Image, bool) {
	if img == nil {
		return nil, false
	}
	b := img.Bounds()
	if b.Dx() <= 0 || b.Dy() <= 0 {
		return nil, false
	}
	for _, v := range rect {
		if math.IsNaN(v) || math.IsInf(v, 0) || v < 0 || v > 1 {
			return nil, false
		}
	}
	x0 := b.Min.X + int(math.Round(rect[0]*float64(b.Dx())))
	y0 := b.Min.Y + int(math.Round(rect[1]*float64(b.Dy())))
	x1 := b.Min.X + int(math.Round(rect[2]*float64(b.Dx())))
	y1 := b.Min.Y + int(math.Round(rect[3]*float64(b.Dy())))
	r := image.Rect(x0, y0, x1, y1).Intersect(b)
	if r.Dx() < 3 || r.Dy() < 3 {
		return nil, false
	}
	return imaging.Crop(img, r), true
}

func regionFor(sources []Source, field string) (image.Image, [4]float64, bool) {
	for _, src := range sources {
		for _, r := range src.Regions {
			if r.Field == field {
				return compactSource(src.Image), r.Rect, true
			}
		}
	}
	return nil, [4]float64{}, false
}

// Compose arma una imagen blanca con los valores recortados y etiquetas
// legibles. Las etiquetas son propias para no depender de la calidad del
// texto impreso alrededor de cada campo.
func Compose(sources []Source, fields []string) (image.Image, []string, error) {
	if len(sources) == 0 || len(fields) == 0 {
		return nil, nil, fmt.Errorf("no hay campos para componer la imagen de IA")
	}
	var tiles []composedTile
	var present []string
	for _, field := range fields {
		src, rect, ok := regionFor(sources, field)
		if !ok {
			continue
		}
		crop, ok := cropRegion(src, rect)
		if !ok {
			continue
		}
		label := labelImage(FieldLabel(field))
		w := crop.Bounds().Dx()
		if label.Bounds().Dx() > w {
			w = label.Bounds().Dx()
		}
		tiles = append(tiles, composedTile{field: field, label: label, value: crop, width: w})
		present = append(present, field)
	}
	if len(tiles) == 0 {
		return nil, nil, fmt.Errorf("ningún campo tiene región de IA disponible")
	}
	// Una sola columna evita que el modelo lea etiquetas y valores de dos
	// columnas intercalados cuando hay muchos campos.
	cols := 1
	colW := make([]int, cols)
	rowH := make([]int, (len(tiles)+cols-1)/cols)
	for i, t := range tiles {
		c := i % cols
		r := i / cols
		if t.width > colW[c] {
			colW[c] = t.width
		}
		h := t.label.Bounds().Dy() + labelValueGap + t.value.Bounds().Dy()
		if h > rowH[r] {
			rowH[r] = h
		}
	}
	totalW := composePad * 2
	for _, w := range colW {
		totalW += w
	}
	totalW += composeGap * (cols - 1)
	totalH := composePad * 2
	for _, h := range rowH {
		totalH += h
	}
	totalH += composeGap * (len(rowH) - 1)
	canvas := image.NewRGBA(image.Rect(0, 0, totalW, totalH))
	draw.Draw(canvas, canvas.Bounds(), image.White, image.Point{}, draw.Src)
	xOffsets := make([]int, cols)
	x := composePad
	for c := 0; c < cols; c++ {
		xOffsets[c] = x
		x += colW[c] + composeGap
	}
	y := composePad
	for r := range rowH {
		for c := 0; c < cols; c++ {
			i := r*cols + c
			if i >= len(tiles) {
				break
			}
			t := tiles[i]
			x := xOffsets[c]
			draw.Draw(canvas, image.Rect(x, y, x+t.label.Bounds().Dx(), y+t.label.Bounds().Dy()),
				t.label, image.Point{}, draw.Src)
			vy := y + t.label.Bounds().Dy() + labelValueGap
			draw.Draw(canvas, image.Rect(x, vy, x+t.value.Bounds().Dx(), vy+t.value.Bounds().Dy()),
				t.value, image.Point{}, draw.Src)
		}
		y += rowH[r] + composeGap
	}
	return canvas, present, nil
}
