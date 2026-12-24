package preprocess

import (
	"image"
	"image/color"
	"math"
	"testing"
)

func TestOtsuThresholdBimodal(t *testing.T) {
	hist := make([]int, 256)
	for i := 0; i < 50; i++ {
		hist[30]++
		hist[220]++
	}
	got := OtsuThreshold(hist)
	if got < 30 || got >= 220 {
		t.Fatalf("umbral esperado entre 30 y 219, obtenido %d", got)
	}
}

func TestOtsuThresholdEmpty(t *testing.T) {
	if got := OtsuThreshold(make([]int, 256)); got != 127 {
		t.Fatalf("umbral esperado 127, obtenido %d", got)
	}
}

func TestBinarizeOtsu(t *testing.T) {
	img := image.NewGray(image.Rect(0, 0, 2, 1))
	img.SetGray(0, 0, color.Gray{Y: 20})
	img.SetGray(1, 0, color.Gray{Y: 230})

	out := BinarizeOtsu(img)
	if out.Pix[0] != 0 {
		t.Errorf("píxel oscuro debería ser 0, obtenido %d", out.Pix[0])
	}
	if out.Pix[1] != 255 {
		t.Errorf("píxel claro debería ser 255, obtenido %d", out.Pix[1])
	}
}

func TestApplyDisabled(t *testing.T) {
	img := image.NewGray(image.Rect(0, 0, 10, 10))
	opt := DefaultOptions()
	opt.Enabled = false
	if got := Apply(img, opt); got != img {
		t.Fatal("con Enabled=false debería devolver la misma imagen")
	}
}

func TestNormalizeIlluminationColor(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 100, 50))
	for y := 0; y < 50; y++ {
		for x := 0; x < 100; x++ {
			c := color.RGBA{200, 100, 50, 255}
			if x < 50 {
				c = color.RGBA{80, 40, 20, 255}
			}
			img.SetRGBA(x, y, c)
		}
	}
	out := NormalizeIlluminationColor(img)
	lr, lg, lb, _ := out.At(20, 25).RGBA()
	rr, rg, rb, _ := out.At(80, 25).RGBA()
	if !(lr > lg && lg > lb) || !(rr > rg && rg > rb) {
		t.Fatalf("se perdió el orden de color: izquierda (%d,%d,%d) derecha (%d,%d,%d)",
			lr>>8, lg>>8, lb>>8, rr>>8, rg>>8, rb>>8)
	}
	diff := math.Abs(float64(lr>>8)-float64(rr>>8)) + math.Abs(float64(lg>>8)-float64(rg>>8)) + math.Abs(float64(lb>>8)-float64(rb>>8))
	if diff > 90 {
		t.Fatalf("la iluminación no se emparejó: izquierda (%d,%d,%d) derecha (%d,%d,%d)",
			lr>>8, lg>>8, lb>>8, rr>>8, rg>>8, rb>>8)
	}
}

func TestApplyResize(t *testing.T) {
	img := image.NewGray(image.Rect(0, 0, 100, 50))
	opt := DefaultOptions()
	opt.MinWidth = 400
	opt.MaxWidth = 2400
	opt.Binarize = false
	got := Apply(img, opt)
	if got.Bounds().Dx() != 400 {
		t.Fatalf("ancho esperado 400, obtenido %d", got.Bounds().Dx())
	}
	if got.Bounds().Dy() != 200 {
		t.Fatalf("alto esperado 200 (aspecto conservado), obtenido %d", got.Bounds().Dy())
	}

	big := image.NewGray(image.Rect(0, 0, 5000, 1000))
	got = Apply(big, opt)
	if got.Bounds().Dx() != 2400 {
		t.Fatalf("ancho esperado 2400, obtenido %d", got.Bounds().Dx())
	}
}
