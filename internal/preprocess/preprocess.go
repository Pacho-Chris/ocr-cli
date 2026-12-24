// Package preprocess mejora imágenes (especialmente fotos de texto)
// antes de pasarlas al motor OCR.
package preprocess

import (
	"fmt"
	"image"
	"image/draw"

	"github.com/disintegration/imaging"
)

// Options controla el pipeline de mejora.
type Options struct {
	// Enabled permite desactivar todo el pipeline (-raw).
	Enabled bool
	// Grayscale convierte la imagen a escala de grises.
	Grayscale bool
	// MinWidth agranda la imagen si es más angosta que esto (0 = no agrandar).
	MinWidth int
	// MaxWidth achica la imagen si es más ancha que esto (0 = no achicar).
	MaxWidth int
	// Contrast ajusta el contraste en porcentaje (-100 a 100, 0 = sin cambio).
	Contrast float64
	// Sharpen aplica un enfoque suave.
	Sharpen bool
	// Binarize aplica umbralización adaptativa de Otsu (blanco y negro puro).
	Binarize bool
}

// DefaultOptions devuelve valores pensados para fotos de texto.
func DefaultOptions() Options {
	return Options{
		Enabled:   true,
		Grayscale: true,
		MinWidth:  1600,
		MaxWidth:  2400,
		Contrast:  20,
		Sharpen:   true,
		Binarize:  false,
	}
}

// Open abre una imagen (png, jpg, gif, tiff, bmp) y corrige la orientación
// EXIF de las fotos de cámara.
func Open(path string) (image.Image, error) {
	img, err := imaging.Open(path, imaging.AutoOrientation(true))
	if err != nil {
		return nil, fmt.Errorf("no se pudo abrir la imagen %q: %w", path, err)
	}
	return img, nil
}

// Apply ejecuta el pipeline de mejora y devuelve la imagen resultante.
func Apply(img image.Image, opt Options) image.Image {
	if !opt.Enabled {
		return img
	}

	if opt.Grayscale {
		img = imaging.Grayscale(img)
	}

	b := img.Bounds()
	width := b.Dx()
	switch {
	case opt.MinWidth > 0 && width < opt.MinWidth:
		img = imaging.Resize(img, opt.MinWidth, 0, imaging.Lanczos)
	case opt.MaxWidth > 0 && width > opt.MaxWidth:
		img = imaging.Resize(img, opt.MaxWidth, 0, imaging.Lanczos)
	}

	if opt.Contrast != 0 {
		img = imaging.AdjustContrast(img, opt.Contrast)
	}

	if opt.Sharpen {
		img = imaging.Sharpen(img, 1.0)
	}

	if opt.Binarize {
		img = BinarizeOtsu(img)
	}

	return img
}

// BinarizeOtsu convierte la imagen a blanco y negro puro usando el umbral de Otsu.
func BinarizeOtsu(img image.Image) *image.Gray {
	b := img.Bounds()
	gray := image.NewGray(b)
	draw.Draw(gray, b, img, b.Min, draw.Src)

	hist := make([]int, 256)
	for _, v := range gray.Pix {
		hist[v]++
	}
	threshold := OtsuThreshold(hist)

	out := image.NewGray(b)
	for i, v := range gray.Pix {
		if int(v) > threshold {
			out.Pix[i] = 255
		} else {
			out.Pix[i] = 0
		}
	}
	return out
}

// OtsuThreshold devuelve el umbral que maximiza la varianza entre clases.
func OtsuThreshold(hist []int) int {
	total := 0
	sumAll := 0.0
	for level, count := range hist {
		total += count
		sumAll += float64(level) * float64(count)
	}
	if total == 0 {
		return 127
	}

	var sumB, weightB float64
	maxVariance := -1.0
	threshold := 127

	for level, count := range hist {
		weightB += float64(count)
		if weightB == 0 {
			continue
		}
		weightF := float64(total) - weightB
		if weightF == 0 {
			break
		}
		sumB += float64(level) * float64(count)

		meanB := sumB / weightB
		meanF := (sumAll - sumB) / weightF
		diff := meanB - meanF
		variance := weightB * weightF * diff * diff
		if variance > maxVariance {
			maxVariance = variance
			threshold = level
		}
	}
	return threshold
}
