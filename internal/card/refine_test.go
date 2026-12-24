package card

import (
	"image"
	"image/color"
	"math"
	"testing"
)

func pointInQuad(p image.Point, q [4]image.Point) bool {
	inside := false
	for i, j := 0, len(q)-1; i < len(q); j, i = i, i+1 {
		a, b := q[i], q[j]
		if (a.Y > p.Y) != (b.Y > p.Y) &&
			float64(p.X) < float64(b.X-a.X)*float64(p.Y-a.Y)/float64(b.Y-a.Y)+float64(a.X) {
			inside = !inside
		}
	}
	return inside
}

// syntheticShadowedCard dibuja una tarjeta clara sobre fondo oscuro con una
// sombra fuerte en la mitad inferior para probar la segmentación por bordes.
func syntheticShadowedCard() (*image.RGBA, [4]image.Point) {
	img := image.NewRGBA(image.Rect(0, 0, 800, 600))
	bg := color.RGBA{45, 32, 22, 255}
	for y := 0; y < 600; y++ {
		for x := 0; x < 800; x++ {
			img.SetRGBA(x, y, bg)
		}
	}
	q := [4]image.Point{{140, 120}, {660, 110}, {670, 440}, {130, 450}}
	for y := 0; y < 600; y++ {
		for x := 0; x < 800; x++ {
			if !pointInQuad(image.Pt(x, y), q) {
				continue
			}
			c := color.RGBA{235, 232, 225, 255}
			if y > 320 {
				c = color.RGBA{90, 88, 84, 255}
			}
			img.SetRGBA(x, y, c)
		}
	}
	return img, q
}

func TestDetectRobustShadowedCard(t *testing.T) {
	img, want := syntheticShadowedCard()
	got, ok := DetectRobust(img)
	if !ok {
		t.Fatal("DetectRobust no detectó la tarjeta sintética")
	}
	for i := 0; i < 4; i++ {
		d := math.Hypot(float64(got[i].X-want[i].X), float64(got[i].Y-want[i].Y))
		if d > 35 {
			t.Errorf("esquina %d: obtenida %v, esperada %v (distancia %.1f)", i, got[i], want[i], d)
		}
	}
}

func TestDetectRobustBlank(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 400, 300))
	for i := range img.Pix {
		img.Pix[i] = 0
	}
	if _, ok := DetectRobust(img); ok {
		t.Fatal("DetectRobust no debería detectar tarjeta en una imagen negra")
	}
}
