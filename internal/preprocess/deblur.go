package preprocess

import (
	"image"
	"image/draw"
	"math"
)

// Deblur aplica deconvolución de Richardson-Lucy asumiendo un desenfoque
// gaussiano de desviación sigma (en píxeles). Funciona bien sobre recortes
// pequeños (campos de la cédula) para fotos ligeramente desenfocadas.
func Deblur(img image.Image, sigma float64, iters int) *image.Gray {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	gray := image.NewGray(image.Rect(0, 0, w, h))
	draw.Draw(gray, gray.Bounds(), img, b.Min, draw.Src)
	if w == 0 || h == 0 || sigma <= 0 || iters <= 0 {
		return gray
	}

	rad := int(math.Ceil(3 * sigma))
	if rad > 24 {
		rad = 24
	}
	kernel := make([]float64, 2*rad+1)
	sum := 0.0
	for i := -rad; i <= rad; i++ {
		v := math.Exp(-float64(i*i) / (2 * sigma * sigma))
		kernel[i+rad] = v
		sum += v
	}
	for i := range kernel {
		kernel[i] /= sum
	}

	n := w * h
	g := make([]float64, n)
	u := make([]float64, n)
	for i, v := range gray.Pix {
		f := float64(v) / 255
		g[i] = f
		u[i] = f
	}
	tmp := make([]float64, n)
	blurred := make([]float64, n)
	ratio := make([]float64, n)
	corr := make([]float64, n)

	// blur separa en dos pasadas (horizontal y vertical) con bordes replicados.
	padded := make([]float64, w+2*rad)
	blur := func(src, dst []float64) {
		for y := 0; y < h; y++ {
			row := src[y*w : (y+1)*w]
			out := tmp[y*w : (y+1)*w]
			copy(padded[rad:], row)
			for i := 0; i < rad; i++ {
				padded[i], padded[rad+w+i] = row[0], row[w-1]
			}
			clear(out)
			for k, weight := range kernel {
				in := padded[k : k+w]
				for x, v := range in {
					out[x] += v * weight
				}
			}
		}
		// Acumular por filas contiguas conserva el orden de suma de cada
		// píxel y evita recalcular los bordes dentro del bucle más frecuente.
		for y := 0; y < h; y++ {
			out := dst[y*w : (y+1)*w]
			clear(out)
			for k, weight := range kernel {
				yy := max(0, min(h-1, y+k-rad))
				in := tmp[yy*w : (yy+1)*w]
				for x, v := range in {
					out[x] += v * weight
				}
			}
		}
	}

	for it := 0; it < iters; it++ {
		blur(u, blurred)
		for i := range ratio {
			den := blurred[i]
			if den < 1e-4 {
				den = 1e-4
			}
			r := g[i] / den
			if r > 10 {
				r = 10
			}
			ratio[i] = r
		}
		blur(ratio, corr)
		for i := range u {
			u[i] *= corr[i]
			if u[i] > 2 {
				u[i] = 2
			} else if u[i] < 0 {
				u[i] = 0
			}
		}
	}

	out := image.NewGray(image.Rect(0, 0, w, h))
	for i, v := range u {
		if v > 1 {
			v = 1
		} else if v < 0 {
			v = 0
		}
		out.Pix[i] = uint8(math.Round(v * 255))
	}
	return out
}
