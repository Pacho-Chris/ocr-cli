package preprocess

import (
	"image"
	"image/draw"
	"math"

	"github.com/disintegration/imaging"
)

// ToGray convierte una imagen a *image.Gray con origen (0,0).
func ToGray(img image.Image) *image.Gray {
	b := img.Bounds()
	gray := image.NewGray(image.Rect(0, 0, b.Dx(), b.Dy()))
	draw.Draw(gray, gray.Bounds(), img, b.Min, draw.Src)
	return gray
}

// Threshold binariza la imagen con un umbral fijo (0-255): mayor que el umbral
// queda blanco y el resto negro.
func Threshold(img image.Image, level uint8) *image.Gray {
	gray := ToGray(img)
	for i, v := range gray.Pix {
		if v > level {
			gray.Pix[i] = 255
		} else {
			gray.Pix[i] = 0
		}
	}
	return gray
}

// NormalizeIllumination reduces shadows and uneven lighting by dividing the
// grayscale image by a heavily blurred estimate of its background.
func NormalizeIllumination(img image.Image) *image.Gray {
	gray := imaging.Grayscale(img)
	b := gray.Bounds()
	w, h := b.Dx(), b.Dy()
	if w == 0 || h == 0 {
		return image.NewGray(image.Rect(0, 0, 0, 0))
	}

	smallW := 100
	if w < smallW {
		smallW = w
	}
	small := imaging.Resize(gray, smallW, 0, imaging.Box)
	small = imaging.Blur(small, 3)
	bg := imaging.Resize(small, w, h, imaging.Linear)

	out := image.NewGray(image.Rect(0, 0, w, h))
	bgBounds := bg.Bounds()
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			src := int(gray.Pix[gray.PixOffset(b.Min.X+x, b.Min.Y+y)])
			bgv := int(bg.Pix[bg.PixOffset(bgBounds.Min.X+x, bgBounds.Min.Y+y)])
			if bgv < 1 {
				bgv = 1
			}
			v := src * 255 / bgv
			if v > 255 {
				v = 255
			}
			out.Pix[out.PixOffset(x, y)] = uint8(v)
		}
	}
	return out
}

// NormalizeIlluminationColor reduce sombras e iluminación despareja sin perder
// el color: estima el fondo desenfocando una versión reducida de la luminancia
// y escala los tres canales RGB por el mismo factor (255 / fondo).
func NormalizeIlluminationColor(img image.Image) *image.RGBA {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	out := image.NewRGBA(image.Rect(0, 0, w, h))
	if w == 0 || h == 0 {
		return out
	}
	src := image.NewRGBA(out.Rect)
	draw.Draw(src, src.Bounds(), img, b.Min, draw.Src)

	smallW := 100
	if w < smallW {
		smallW = w
	}
	small := imaging.Resize(imaging.Grayscale(src), smallW, 0, imaging.Box)
	small = imaging.Blur(small, 3)
	bg := imaging.Resize(small, w, h, imaging.Linear)

	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			bgv := int(bg.Pix[bg.PixOffset(x, y)])
			if bgv < 1 {
				bgv = 1
			}
			si := src.PixOffset(x, y)
			di := out.PixOffset(x, y)
			for c := 0; c < 3; c++ {
				v := int(src.Pix[si+c]) * 255 / bgv
				if v > 255 {
					v = 255
				}
				out.Pix[di+c] = uint8(v)
			}
			out.Pix[di+3] = src.Pix[si+3]
		}
	}
	return out
}

// Sauvola aplica umbralización adaptativa de Sauvola sobre una imagen en gris.
// radius es el radio de la ventana local y k el parámetro de Sauvola (0.2 típico).
func Sauvola(img image.Image, radius int, k float64) *image.Gray {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w == 0 || h == 0 {
		return image.NewGray(image.Rect(0, 0, 0, 0))
	}
	gray := image.NewGray(image.Rect(0, 0, w, h))
	draw.Draw(gray, gray.Bounds(), img, b.Min, draw.Src)

	if radius < 1 {
		radius = 1
	}

	// Imágenes integrales de intensidad y de intensidad al cuadrado.
	stride := w + 1
	sum := make([]float64, stride*(h+1))
	sumSq := make([]float64, stride*(h+1))
	for y := 0; y < h; y++ {
		var rowSum, rowSq float64
		for x := 0; x < w; x++ {
			v := float64(gray.Pix[y*w+x])
			rowSum += v
			rowSq += v * v
			sum[(y+1)*stride+x+1] = sum[y*stride+x+1] + rowSum
			sumSq[(y+1)*stride+x+1] = sumSq[y*stride+x+1] + rowSq
		}
	}

	rectSum := func(integral []float64, x0, y0, x1, y1 int) float64 {
		return integral[y1*stride+x1] - integral[y0*stride+x1] - integral[y1*stride+x0] + integral[y0*stride+x0]
	}

	out := image.NewGray(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		y0, y1 := y-radius, y+radius+1
		if y0 < 0 {
			y0 = 0
		}
		if y1 > h {
			y1 = h
		}
		for x := 0; x < w; x++ {
			x0, x1 := x-radius, x+radius+1
			if x0 < 0 {
				x0 = 0
			}
			if x1 > w {
				x1 = w
			}
			count := float64((x1 - x0) * (y1 - y0))
			mean := rectSum(sum, x0, y0, x1, y1) / count
			meanSq := rectSum(sumSq, x0, y0, x1, y1) / count
			variance := meanSq - mean*mean
			if variance < 0 {
				variance = 0
			}
			std := math.Sqrt(variance)
			threshold := mean * (1 + k*(std/128-1))
			if float64(gray.Pix[y*w+x]) > threshold {
				out.Pix[y*w+x] = 255
			} else {
				out.Pix[y*w+x] = 0
			}
		}
	}
	return out
}
