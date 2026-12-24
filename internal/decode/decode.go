// Package decode lee códigos QR y de barras (Code128) usando gozxing.
package decode

import (
	"image"

	"github.com/disintegration/imaging"
	"github.com/makiuchi-d/gozxing"
	"github.com/makiuchi-d/gozxing/oned"
	"github.com/makiuchi-d/gozxing/qrcode"

	"ocr-cli/internal/preprocess"
)

// Result contiene los códigos encontrados en la imagen.
type Result struct {
	QR      string
	Code128 string
}

// All intenta decodificar QR y Code128 en la imagen, probando rotaciones para
// códigos de barras verticales.
func All(img image.Image) Result {
	return Result{QR: QR(img), Code128: Code128(img)}
}

// QR intenta leer un código QR en la imagen.
func QR(img image.Image) string {
	reader := qrcode.NewQRCodeReader()
	if v := read(img, reader); v != "" {
		return v
	}
	return read(imaging.Rotate90(img), reader)
}

// QRAdaptive prueba variantes binarizadas localmente (Sauvola/Otsu), útiles
// cuando hay sombras o gradientes sobre el QR.
func QRAdaptive(img image.Image) string {
	reader := qrcode.NewQRCodeReader()
	for _, v := range adaptiveImages(img) {
		if s := read(v, reader); s != "" {
			return s
		}
	}
	return ""
}

// Code128 intenta leer un código de barras Code128 en cualquier orientación.
func Code128(img image.Image) string {
	reader := oned.NewCode128Reader()
	if v := read(img, reader); v != "" {
		return v
	}
	rotations := []func(image.Image) *image.NRGBA{
		imaging.Rotate90,
		imaging.Rotate270,
		imaging.Rotate180,
	}
	for _, rot := range rotations {
		if v := read(rot(img), reader); v != "" {
			return v
		}
	}
	return ""
}

// Code128Adaptive prueba Code128 sobre variantes binarizadas adaptativamente.
func Code128Adaptive(img image.Image) string {
	reader := oned.NewCode128Reader()
	rotations := []func(image.Image) *image.NRGBA{
		imaging.Rotate90,
		imaging.Rotate270,
		imaging.Rotate180,
	}
	for _, v := range adaptiveImages(img) {
		if s := read(v, reader); s != "" {
			return s
		}
		for _, rot := range rotations {
			if s := read(rot(v), reader); s != "" {
				return s
			}
		}
	}
	return ""
}

func adaptiveImages(img image.Image) []image.Image {
	gray := imaging.Grayscale(img)
	w := gray.Bounds().Dx()
	if w < 1 {
		return nil
	}
	radius1 := w / 100
	if radius1 < 8 {
		radius1 = 8
	}
	radius2 := w / 55
	if radius2 < 12 {
		radius2 = 12
	}
	out := []image.Image{
		preprocess.Sauvola(gray, radius1, 0.2),
		preprocess.Sauvola(gray, radius2, 0.2),
		preprocess.BinarizeOtsu(gray),
	}
	// Variante con iluminación normalizada antes de Sauvola para sombras.
	norm := preprocess.NormalizeIllumination(img)
	out = append(out, preprocess.Sauvola(norm, radius2, 0.2))
	return out
}

func read(img image.Image, reader gozxing.Reader) string {
	bmp, err := gozxing.NewBinaryBitmapFromImage(img)
	if err != nil {
		return ""
	}
	result, err := reader.Decode(bmp, nil)
	if err != nil || result == nil {
		return ""
	}
	return result.GetText()
}
