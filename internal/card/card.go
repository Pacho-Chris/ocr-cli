// Package card detecta la tarjeta dentro de una foto y corrige la perspectiva.
package card

import (
	"image"
	"image/draw"
	"math"
	"sort"
)

// Quad son las 4 esquinas de la tarjeta en orden TL, TR, BR, BL.
type Quad [4]image.Point

// AspectRatio de una tarjeta ID-1 (85.6 x 54 mm).
const AspectRatio = 85.6 / 54.0

// Detect intenta localizar la tarjeta (región clara más grande sobre fondo
// oscuro) y devuelve sus 4 esquinas en coordenadas de la imagen original.
func Detect(img image.Image) (Quad, bool) {
	b := img.Bounds()
	W, H := b.Dx(), b.Dy()
	if W < 32 || H < 32 {
		return Quad{}, false
	}

	const workW = 600
	workH := int(math.Round(float64(H) * workW / float64(W)))
	if workH < 1 {
		workH = 1
	}

	// Muestra de luminancia de la imagen reducida.
	lum := make([]uint8, workW*workH)
	hist := make([]int, 256)
	stepX := float64(W) / float64(workW)
	stepY := float64(H) / float64(workH)
	for y := 0; y < workH; y++ {
		sy := b.Min.Y + int(float64(y)*stepY)
		for x := 0; x < workW; x++ {
			sx := b.Min.X + int(float64(x)*stepX)
			r, g, bl, _ := img.At(sx, sy).RGBA()
			v := uint8((299*(r>>8) + 587*(g>>8) + 114*(bl>>8)) / 1000)
			lum[y*workW+x] = v
			hist[v]++
		}
	}

	otsuVal := otsu(hist)
	// El fondo (mesa gris, madera) puede quedar cerca del umbral de Otsu y
	// unirse a la tarjeta en la máscara. Evaluamos varios umbrales y nos
	// quedamos con el cuadrilátero que mejor se parece a una tarjeta
	// (proporción ID-1, lados opuestos paralelos y esquinas rectas).
	start := otsuVal + int(float64(255-otsuVal)*0.10)
	if start < 105 {
		start = 105
	}
	bestScore := math.Inf(1)
	var best Quad
	found := false
	for threshold := start; threshold <= 235; threshold += 8 {
		quad, touchesBorder, ok := detectAtThreshold(lum, workW, workH, threshold)
		if !ok {
			continue
		}
		score := quadScore(quad, workW, workH)
		if touchesBorder {
			score += 0.35
		}
		if score < bestScore {
			bestScore = score
			best = scaleAndExpand(quad, W, H, workW, workH)
			found = true
		}
	}
	if found {
		return best, true
	}
	return Quad{}, false
}

// quadScore mide qué tan parecido es un cuadrilátero a una tarjeta ID-1 vista
// de frente: proporción 1.585, lados opuestos paralelos y ángulos rectos.
func quadScore(q Quad, workW, workH int) float64 {
	dist := func(a, b image.Point) float64 {
		return math.Hypot(float64(a.X-b.X), float64(a.Y-b.Y))
	}
	wt, wb := dist(q[0], q[1]), dist(q[3], q[2])
	hl, hr := dist(q[0], q[3]), dist(q[1], q[2])
	avgW, avgH := (wt+wb)/2, (hl+hr)/2
	if avgW < 1 || avgH < 1 {
		return math.Inf(1)
	}
	aspect := avgW / avgH
	penalty := 2.5 * math.Abs(math.Log(aspect/AspectRatio))
	penalty += 2.5 * (math.Abs(wt-wb)/avgW + math.Abs(hl-hr)/avgH)

	// Ángulos: coseno medio de las 4 esquinas (0 = rectos).
	cosSum := 0.0
	for i := 0; i < 4; i++ {
		prev := q[(i+3)%4]
		cur := q[i]
		next := q[(i+1)%4]
		v1x, v1y := float64(prev.X-cur.X), float64(prev.Y-cur.Y)
		v2x, v2y := float64(next.X-cur.X), float64(next.Y-cur.Y)
		n1 := math.Hypot(v1x, v1y)
		n2 := math.Hypot(v2x, v2y)
		if n1 < 1 || n2 < 1 {
			return math.Inf(1)
		}
		cosSum += math.Abs((v1x*v2x + v1y*v2y) / (n1 * n2))
	}
	penalty += 1.5 * (cosSum / 4)

	area := polygonArea([]image.Point{q[0], q[1], q[2], q[3]})
	frac := area / float64(workW*workH)
	if frac < 0.15 {
		return math.Inf(1)
	}
	if frac > 0.85 {
		penalty += 3 * (frac - 0.85)
	}
	return penalty
}

// detectAtThreshold construye la máscara de brillo y busca el componente más
// grande con forma de cuadrilátero. Devuelve la caja en coordenadas de trabajo.
func detectAtThreshold(lum []uint8, workW, workH, threshold int) (Quad, bool, bool) {
	mask := make([]bool, len(lum))
	for i, v := range lum {
		mask[i] = int(v) > threshold
	}

	// Limpieza morfológica: cerrar huecos (texto, foto) y quitar ruido.
	mask = dilate(mask, workW, workH, 2)
	mask = erode(mask, workW, workH, 2)
	mask = erode(mask, workW, workH, 1)
	mask = dilate(mask, workW, workH, 1)

	comp, touchesBorder := largestComponent(mask, workW, workH)
	if len(comp) < workW*workH/10 {
		return Quad{}, false, false
	}

	hull := convexHull(comp)
	if len(hull) < 4 {
		return Quad{}, false, false
	}

	// Esquinas extremas del casco convexo.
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
				return Quad{}, false, false
			}
		}
	}

	// Validaciones geométricas.
	area := polygonArea(pts)
	if area < 0.12*float64(workW*workH) {
		return Quad{}, false, false
	}
	for i := 0; i < 4; i++ {
		a, c := pts[i], pts[(i+1)%4]
		d := math.Hypot(float64(a.X-c.X), float64(a.Y-c.Y))
		if d < 0.08*float64(workW) {
			return Quad{}, false, false
		}
	}
	// El cuadrilátero debe ser convexo en orden TL,TR,BR,BL.
	if !isConvex(pts) {
		return Quad{}, false, false
	}
	return Quad{tl, tr, br, bl}, touchesBorder, true
}

// scaleAndExpand lleva la caja a coordenadas originales y la agranda un poco
// desde el centro para no perder los bordes redondeados de la tarjeta.
func scaleAndExpand(q Quad, W, H, workW, workH int) Quad {
	sx := float64(W) / float64(workW)
	sy := float64(H) / float64(workH)
	var out Quad
	cx, cy := 0.0, 0.0
	for i, p := range q {
		x := float64(p.X) * sx
		y := float64(p.Y) * sy
		out[i] = image.Pt(int(math.Round(x)), int(math.Round(y)))
		cx += x
		cy += y
	}
	cx /= 4
	cy /= 4
	const expand = 1.012
	for i, p := range out {
		x := cx + (float64(p.X)-cx)*expand
		y := cy + (float64(p.Y)-cy)*expand
		out[i] = image.Pt(clampInt(int(math.Round(x)), 0, W-1), clampInt(int(math.Round(y)), 0, H-1))
	}
	return out
}

func clampInt(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func otsu(hist []int) int {
	total := 0
	sumAll := 0.0
	for level, count := range hist {
		total += count
		sumAll += float64(level) * float64(count)
	}
	if total == 0 {
		return 128
	}
	var sumB, weightB float64
	maxVar := -1.0
	threshold := 128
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
		mB := sumB / weightB
		mF := (sumAll - sumB) / weightF
		between := weightB * weightF * (mB - mF) * (mB - mF)
		if between > maxVar {
			maxVar = between
			threshold = level
		}
	}
	return threshold
}

func dilate(mask []bool, w, h, r int) []bool {
	out := make([]bool, len(mask))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			if !mask[y*w+x] {
				continue
			}
			for dy := -r; dy <= r; dy++ {
				ny := y + dy
				if ny < 0 || ny >= h {
					continue
				}
				for dx := -r; dx <= r; dx++ {
					nx := x + dx
					if nx < 0 || nx >= w {
						continue
					}
					out[ny*w+nx] = true
				}
			}
		}
	}
	return out
}

func erode(mask []bool, w, h, r int) []bool {
	out := make([]bool, len(mask))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			if !mask[y*w+x] {
				continue
			}
			ok := true
			for dy := -r; dy <= r && ok; dy++ {
				ny := y + dy
				if ny < 0 || ny >= h {
					ok = false
					break
				}
				for dx := -r; dx <= r; dx++ {
					nx := x + dx
					if nx < 0 || nx >= w || !mask[ny*w+nx] {
						ok = false
						break
					}
				}
			}
			out[y*w+x] = ok
		}
	}
	return out
}

func largestComponent(mask []bool, w, h int) ([]image.Point, bool) {
	visited := make([]bool, len(mask))
	best := []image.Point(nil)
	bestTouches := false
	queue := make([]int, 0, 1024)
	for start := 0; start < len(mask); start++ {
		if !mask[start] || visited[start] {
			continue
		}
		visited[start] = true
		queue = queue[:0]
		queue = append(queue, start)
		comp := make([]image.Point, 0, 1024)
		touches := false
		for len(queue) > 0 {
			idx := queue[len(queue)-1]
			queue = queue[:len(queue)-1]
			x, y := idx%w, idx/w
			if x == 0 || y == 0 || x == w-1 || y == h-1 {
				touches = true
			}
			comp = append(comp, image.Pt(x, y))
			if x > 0 && mask[idx-1] && !visited[idx-1] {
				visited[idx-1] = true
				queue = append(queue, idx-1)
			}
			if x < w-1 && mask[idx+1] && !visited[idx+1] {
				visited[idx+1] = true
				queue = append(queue, idx+1)
			}
			if y > 0 && mask[idx-w] && !visited[idx-w] {
				visited[idx-w] = true
				queue = append(queue, idx-w)
			}
			if y < h-1 && mask[idx+w] && !visited[idx+w] {
				visited[idx+w] = true
				queue = append(queue, idx+w)
			}
		}
		if len(comp) > len(best) {
			best = comp
			bestTouches = touches
		}
	}
	return best, bestTouches
}

func convexHull(points []image.Point) []image.Point {
	pts := make([]image.Point, len(points))
	copy(pts, points)
	sort.Slice(pts, func(i, j int) bool {
		if pts[i].X != pts[j].X {
			return pts[i].X < pts[j].X
		}
		return pts[i].Y < pts[j].Y
	})
	// Eliminar duplicados.
	uniq := pts[:0]
	for i, p := range pts {
		if i == 0 || p != pts[i-1] {
			uniq = append(uniq, p)
		}
	}
	pts = uniq
	if len(pts) < 3 {
		return pts
	}
	cross := func(o, a, b image.Point) int {
		return (a.X-o.X)*(b.Y-o.Y) - (a.Y-o.Y)*(b.X-o.X)
	}
	lower := make([]image.Point, 0, len(pts))
	for _, p := range pts {
		for len(lower) >= 2 && cross(lower[len(lower)-2], lower[len(lower)-1], p) <= 0 {
			lower = lower[:len(lower)-1]
		}
		lower = append(lower, p)
	}
	upper := make([]image.Point, 0, len(pts))
	for i := len(pts) - 1; i >= 0; i-- {
		p := pts[i]
		for len(upper) >= 2 && cross(upper[len(upper)-2], upper[len(upper)-1], p) <= 0 {
			upper = upper[:len(upper)-1]
		}
		upper = append(upper, p)
	}
	hull := append(lower[:len(lower)-1], upper[:len(upper)-1]...)
	return hull
}

func polygonArea(pts []image.Point) float64 {
	area := 0.0
	for i := range pts {
		j := (i + 1) % len(pts)
		area += float64(pts[i].X*pts[j].Y - pts[j].X*pts[i].Y)
	}
	return math.Abs(area) / 2
}

func isConvex(pts []image.Point) bool {
	sign := 0
	for i := 0; i < 4; i++ {
		o, a, b := pts[i], pts[(i+1)%4], pts[(i+2)%4]
		c := (a.X-o.X)*(b.Y-o.Y) - (a.Y-o.Y)*(b.X-o.X)
		if c == 0 {
			return false
		}
		if sign == 0 {
			if c > 0 {
				sign = 1
			} else {
				sign = -1
			}
		} else if (c > 0 && sign < 0) || (c < 0 && sign > 0) {
			return false
		}
	}
	return true
}

// Warp aplica una homografía para llevar el cuadrilátero de la tarjeta a un
// rectángulo rectificado de tamaño dstW x dstH.
func Warp(img image.Image, q Quad, dstW, dstH int) *image.RGBA {
	src := toRGBA(img)
	dstCorners := [4][2]float64{
		{0, 0}, {float64(dstW), 0}, {float64(dstW), float64(dstH)}, {0, float64(dstH)},
	}
	srcCorners := [4][2]float64{
		{float64(q[0].X), float64(q[0].Y)},
		{float64(q[1].X), float64(q[1].Y)},
		{float64(q[2].X), float64(q[2].Y)},
		{float64(q[3].X), float64(q[3].Y)},
	}
	h, ok := homography(dstCorners, srcCorners)
	if !ok {
		return image.NewRGBA(image.Rect(0, 0, dstW, dstH))
	}

	out := image.NewRGBA(image.Rect(0, 0, dstW, dstH))
	sb := src.Bounds()
	sw, sh := sb.Dx(), sb.Dy()
	for y := 0; y < dstH; y++ {
		for x := 0; x < dstW; x++ {
			fx, fy := float64(x), float64(y)
			den := h[6]*fx + h[7]*fy + h[8]
			if den == 0 {
				continue
			}
			sx := (h[0]*fx + h[1]*fy + h[2]) / den
			sy := (h[3]*fx + h[4]*fy + h[5]) / den
			sx -= float64(sb.Min.X)
			sy -= float64(sb.Min.Y)
			sampleBilinear(src, sx, sy, sw, sh, out.Pix[(y*dstW+x)*4:])
		}
	}
	return out
}

func toRGBA(img image.Image) *image.RGBA {
	if r, ok := img.(*image.RGBA); ok {
		return r
	}
	b := img.Bounds()
	r := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	draw.Draw(r, r.Bounds(), img, b.Min, draw.Src)
	return r
}

func sampleBilinear(src *image.RGBA, x, y float64, w, h int, dst []uint8) {
	if x < 0 {
		x = 0
	}
	if y < 0 {
		y = 0
	}
	if x > float64(w-1) {
		x = float64(w - 1)
	}
	if y > float64(h-1) {
		y = float64(h - 1)
	}
	x0, y0 := int(x), int(y)
	x1, y1 := x0+1, y0+1
	if x1 > w-1 {
		x1 = w - 1
	}
	if y1 > h-1 {
		y1 = h - 1
	}
	dx := x - float64(x0)
	dy := y - float64(y0)
	idx := func(px, py int) int { return (py*w + px) * 4 }
	i00, i10, i01, i11 := idx(x0, y0), idx(x1, y0), idx(x0, y1), idx(x1, y1)
	for c := 0; c < 4; c++ {
		v := float64(src.Pix[i00+c])*(1-dx)*(1-dy) +
			float64(src.Pix[i10+c])*dx*(1-dy) +
			float64(src.Pix[i01+c])*(1-dx)*dy +
			float64(src.Pix[i11+c])*dx*dy
		dst[c] = uint8(math.Round(v))
	}
}

// homography resuelve la matriz H (3x3, h33=1) tal que to = H * from.
func homography(from, to [4][2]float64) ([9]float64, bool) {
	var a [8][9]float64
	for i := 0; i < 4; i++ {
		x, y := from[i][0], from[i][1]
		u, v := to[i][0], to[i][1]
		a[2*i] = [9]float64{x, y, 1, 0, 0, 0, -u * x, -u * y, u}
		a[2*i+1] = [9]float64{0, 0, 0, x, y, 1, -v * x, -v * y, v}
	}
	for col := 0; col < 8; col++ {
		pivot := col
		for r := col + 1; r < 8; r++ {
			if math.Abs(a[r][col]) > math.Abs(a[pivot][col]) {
				pivot = r
			}
		}
		if math.Abs(a[pivot][col]) < 1e-12 {
			return [9]float64{}, false
		}
		a[col], a[pivot] = a[pivot], a[col]
		pv := a[col][col]
		for c := col; c < 9; c++ {
			a[col][c] /= pv
		}
		for r := 0; r < 8; r++ {
			if r == col {
				continue
			}
			f := a[r][col]
			if f == 0 {
				continue
			}
			for c := col; c < 9; c++ {
				a[r][c] -= f * a[col][c]
			}
		}
	}
	h := [9]float64{a[0][8], a[1][8], a[2][8], a[3][8], a[4][8], a[5][8], a[6][8], a[7][8], 1}
	return h, true
}
