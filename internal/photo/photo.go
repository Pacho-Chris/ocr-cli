// Package photo recorta la tarjeta de una foto de cédula y mejora su
// iluminación, contraste y nitidez para exportarla como imagen limpia.
package photo

import (
	"errors"
	"image"
	"math"

	"github.com/disintegration/imaging"

	"ocr-cli/internal/card"
	"ocr-cli/internal/preprocess"
)

const (
	minRectW        = 1800
	maxRectW        = 3000
	DefaultContrast = 15.0
)

// ErrCardNotFound se devuelve cuando se pidió recortar la tarjeta y no se
// detectó en la imagen.
var ErrCardNotFound = errors.New("no se detectó la tarjeta en la imagen")

// Options controla el recorte y la mejora de la foto.
type Options struct {
	// Rectify detecta la tarjeta y la endereza recortando solo esa región.
	Rectify bool
	// Force continúa con la imagen completa si no se detecta la tarjeta.
	Force bool
	// Width es el ancho deseado del resultado (0 = automático).
	Width int
	// Normalize corrige sombras e iluminación despareja.
	Normalize bool
	// Contrast ajusta el contraste (-100 a 100, 0 = sin cambio).
	Contrast float64
	// Sharpen aplica un enfoque suave.
	Sharpen bool
	// Grayscale convierte el resultado a escala de grises.
	Grayscale bool
	// Binarize deja la imagen en blanco y negro puro (Sauvola adaptativo).
	Binarize bool
}

// DefaultOptions devuelve valores pensados para fotos de cédula.
func DefaultOptions() Options {
	return Options{
		Rectify:   true,
		Normalize: true,
		Contrast:  DefaultContrast,
		Sharpen:   true,
	}
}

// Result es la imagen procesada junto con metadatos del proceso.
type Result struct {
	Image          image.Image
	Rectified      bool
	OriginalWidth  int
	OriginalHeight int
	Width          int
	Height         int
}

// Process recorta la tarjeta (si Rectify está activo) y aplica las mejoras.
func Process(img image.Image, opt Options) (Result, error) {
	b := img.Bounds()
	res := Result{OriginalWidth: b.Dx(), OriginalHeight: b.Dy()}
	if opt.Width < 0 {
		opt.Width = 0
	}

	if opt.Rectify {
		quad, ok := card.DetectRobust(img)
		if ok {
			targetW := opt.Width
			if targetW == 0 {
				targetW = rectWidthForQuad(quad)
			}
			targetH := int(math.Round(float64(targetW) / card.AspectRatio))
			img = card.Warp(img, quad, targetW, targetH)
			res.Rectified = true
		} else if !opt.Force {
			return Result{}, ErrCardNotFound
		}
	}

	if opt.Width > 0 && img.Bounds().Dx() != opt.Width {
		img = imaging.Resize(img, opt.Width, 0, imaging.Lanczos)
	}
	if opt.Normalize {
		img = preprocess.NormalizeIlluminationColor(img)
	}
	if opt.Grayscale || opt.Binarize {
		img = imaging.Grayscale(img)
	}
	if opt.Contrast != 0 {
		img = imaging.AdjustContrast(img, opt.Contrast)
	}
	if opt.Sharpen {
		img = imaging.Sharpen(img, 1.0)
	}
	if opt.Binarize {
		w := img.Bounds().Dx()
		radius := int(math.Max(8, float64(w)*0.012))
		img = preprocess.Sauvola(img, radius, 0.2)
	}

	rb := img.Bounds()
	res.Image = img
	res.Width, res.Height = rb.Dx(), rb.Dy()
	return res, nil
}

func rectWidthForQuad(q card.Quad) int {
	dist := func(a, b image.Point) float64 {
		return math.Hypot(float64(a.X-b.X), float64(a.Y-b.Y))
	}
	avg := (dist(q[0], q[1]) + dist(q[3], q[2])) / 2
	w := int(math.Round(avg))
	if w < minRectW {
		w = minRectW
	}
	if w > maxRectW {
		w = maxRectW
	}
	return w
}
