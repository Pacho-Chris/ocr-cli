package card

import (
	"image"
	"math"

	"github.com/disintegration/imaging"
)

// maxEdgeQuadScore limita cuán imperfecto puede ser el cuadrilátero hallado
// por segmentación de bordes para aceptarlo como tarjeta.
const maxEdgeQuadScore = 2.0

// DetectRobust intenta localizar la tarjeta combinando la detección por brillo
// de Detect con una segmentación por bordes (relleno desde el borde de la
// imagen). La segunda variante rescata fotos con sombras fuertes donde el
// umbral global de brillo recorta parte de la tarjeta.
func DetectRobust(img image.Image) (Quad, bool) {
	b := img.Bounds()
	W, H := b.Dx(), b.Dy()
	if W < 32 || H < 32 {
		return Quad{}, false
	}

	base, baseOK := Detect(img)
	if baseOK {
		// Si la tarjeta ya ocupa casi todo el cuadro, no hay nada que recortar.
		if polygonArea([]image.Point{base[0], base[1], base[2], base[3]})/float64(W*H) >= 0.85 {
			return base, true
		}
	}

	edgeQ, edgeOK, edgeScore := edgeQuad(img, W, H)
	if baseOK {
		baseScore := quadScore(base, W, H)
		if edgeOK && edgeScore <= maxEdgeQuadScore && edgeScore < baseScore {
			return edgeQ, true
		}
		return base, true
	}
	if edgeOK && edgeScore <= maxEdgeQuadScore {
		return edgeQ, true
	}
	return Quad{}, false
}

// edgeQuad busca la región interior más grande delimitada por bordes fuertes:
// rellena desde el borde de la imagen a través de zonas de bajo gradiente y
// prueba varios umbrales quedándose con el cuadrilátero que mejor puntúa.
func edgeQuad(img image.Image, W, H int) (Quad, bool, float64) {
	const workW = 600
	workH := int(math.Round(float64(H) * workW / float64(W)))
	if workH < 1 {
		workH = 1
	}

	small := imaging.Resize(img, workW, workH, imaging.Lanczos)
	small = imaging.Blur(small, 1.0)
	gray := make([]float64, workW*workH)
	for y := 0; y < workH; y++ {
		for x := 0; x < workW; x++ {
			r, g, bl, _ := small.At(x, y).RGBA()
			gray[y*workW+x] = (299*float64(r>>8) + 587*float64(g>>8) + 114*float64(bl>>8)) / 1000
		}
	}

	grad := make([]float64, workW*workH)
	for y := 1; y < workH-1; y++ {
		for x := 1; x < workW-1; x++ {
			i := y*workW + x
			gx := -gray[i-workW-1] + gray[i-workW+1] -
				2*gray[i-1] + 2*gray[i+1] -
				gray[i+workW-1] + gray[i+workW+1]
			gy := -gray[i-workW-1] - 2*gray[i-workW] - gray[i-workW+1] +
				gray[i+workW-1] + 2*gray[i+workW] + gray[i+workW+1]
			grad[i] = math.Hypot(gx/4, gy/4)
		}
	}

	var bestQ Quad
	bestOK := false
	bestScore := math.Inf(1)
	for thr := 6.0; thr <= 40.0; thr += 2.0 {
		q, ok := quadFromFlood(grad, workW, workH, thr)
		if !ok {
			continue
		}
		score := quadScore(q, workW, workH)
		if score < bestScore {
			bestScore = score
			bestQ = scaleAndExpand(q, W, H, workW, workH)
			bestOK = true
		}
	}
	if !bestOK {
		return Quad{}, false, math.Inf(1)
	}
	return bestQ, true, bestScore
}

func quadFromFlood(grad []float64, w, h int, threshold float64) (Quad, bool) {
	outside := make([]bool, len(grad))
	queue := make([]int, 0, len(grad))
	push := func(x, y int) {
		i := y*w + x
		if outside[i] || grad[i] >= threshold {
			return
		}
		outside[i] = true
		queue = append(queue, i)
	}
	for x := 0; x < w; x++ {
		push(x, 0)
		push(x, h-1)
	}
	for y := 0; y < h; y++ {
		push(0, y)
		push(w-1, y)
	}
	for len(queue) > 0 {
		idx := queue[len(queue)-1]
		queue = queue[:len(queue)-1]
		x, y := idx%w, idx/w
		if x > 0 {
			push(x-1, y)
		}
		if x < w-1 {
			push(x+1, y)
		}
		if y > 0 {
			push(x, y-1)
		}
		if y < h-1 {
			push(x, y+1)
		}
	}

	mask := make([]bool, len(grad))
	for i := range mask {
		mask[i] = !outside[i]
	}
	comp, _ := largestComponent(mask, w, h)
	if len(comp) < w*h/12 {
		return Quad{}, false
	}
	hull := convexHull(comp)
	if len(hull) < 4 {
		return Quad{}, false
	}

	tl, tr, br, bl := hull[0], hull[0], hull[0], hull[0]
	for _, p := range hull {
		if p.X+p.Y < tl.X+tl.Y {
			tl = p
		}
		if p.X+p.Y > br.X+br.Y {
			br = p
		}
		if p.X-p.Y > tr.X-tr.Y {
			tr = p
		}
		if p.Y-p.X > bl.Y-bl.X {
			bl = p
		}
	}
	pts := []image.Point{tl, tr, br, bl}
	for i := 0; i < 4; i++ {
		for j := i + 1; j < 4; j++ {
			if pts[i] == pts[j] {
				return Quad{}, false
			}
		}
	}
	if !isConvex(pts) {
		return Quad{}, false
	}
	return Quad{pts[0], pts[1], pts[2], pts[3]}, true
}
