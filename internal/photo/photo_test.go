package photo

import (
	"errors"
	"image"
	"image/color"
	"math"
	"testing"
)

func syntheticCard() *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, 800, 600))
	for y := 0; y < 600; y++ {
		for x := 0; x < 800; x++ {
			c := color.RGBA{20, 18, 16, 255}
			if x >= 100 && x < 580 && y >= 120 && y < 423 {
				c = color.RGBA{235, 232, 225, 255}
			}
			img.SetRGBA(x, y, c)
		}
	}
	return img
}

func TestProcessRectificaYMejora(t *testing.T) {
	opt := DefaultOptions()
	opt.Width = 400
	res, err := Process(syntheticCard(), opt)
	if err != nil {
		t.Fatalf("Process: %v", err)
	}
	if !res.Rectified {
		t.Fatal("se esperaba la tarjeta rectificada")
	}
	wantH := int(math.Round(400 / 1.585))
	if res.Width != 400 || res.Height != wantH {
		t.Fatalf("tamaño obtenido %dx%d, esperado 400x%d", res.Width, res.Height, wantH)
	}
	if res.OriginalWidth != 800 || res.OriginalHeight != 600 {
		t.Fatalf("tamaño original inesperado: %dx%d", res.OriginalWidth, res.OriginalHeight)
	}
	r, g, b, _ := res.Image.At(200, 126).RGBA()
	if r>>8 < 180 || g>>8 < 180 || b>>8 < 180 {
		t.Fatalf("el centro debería ser claro, obtenido (%d,%d,%d)", r>>8, g>>8, b>>8)
	}
}

func TestProcessTarjetaNoDetectada(t *testing.T) {
	blank := image.NewRGBA(image.Rect(0, 0, 400, 300))
	if _, err := Process(blank, DefaultOptions()); !errors.Is(err, ErrCardNotFound) {
		t.Fatalf("error esperado ErrCardNotFound, obtenido %v", err)
	}
	opt := DefaultOptions()
	opt.Force = true
	opt.Width = 200
	res, err := Process(blank, opt)
	if err != nil {
		t.Fatalf("Process con Force: %v", err)
	}
	if res.Rectified {
		t.Fatal("con Force no debería marcar Rectified")
	}
	if res.Width != 200 || res.Height != 150 {
		t.Fatalf("tamaño obtenido %dx%d, esperado 200x150", res.Width, res.Height)
	}
}

func TestProcessSinRecorteGrisYBinarizado(t *testing.T) {
	src := image.NewRGBA(image.Rect(0, 0, 120, 80))
	for y := 0; y < 80; y++ {
		for x := 0; x < 120; x++ {
			c := color.RGBA{20, 40, 180, 255}
			if x >= 60 {
				c = color.RGBA{240, 220, 80, 255}
			}
			src.SetRGBA(x, y, c)
		}
	}

	grayOpt := Options{Rectify: false, Grayscale: true}
	res, err := Process(src, grayOpt)
	if err != nil {
		t.Fatalf("Process gris: %v", err)
	}
	r, g, b, _ := res.Image.At(30, 40).RGBA()
	if r != g || g != b {
		t.Fatalf("se esperaba gris, obtenido (%d,%d,%d)", r>>8, g>>8, b>>8)
	}

	binOpt := Options{Rectify: false, Binarize: true}
	res, err = Process(src, binOpt)
	if err != nil {
		t.Fatalf("Process binarizado: %v", err)
	}
	hasBlack, hasWhite := false, false
	gr, ok := res.Image.(*image.Gray)
	if !ok {
		t.Fatalf("se esperaba *image.Gray, obtenido %T", res.Image)
	}
	for _, v := range gr.Pix {
		if v != 0 && v != 255 {
			t.Fatalf("valor no binario en la salida: %d", v)
		}
		if v == 0 {
			hasBlack = true
		} else {
			hasWhite = true
		}
	}
	if !hasBlack || !hasWhite {
		t.Fatalf("se esperaban píxeles negros y blancos (negro=%v blanco=%v)", hasBlack, hasWhite)
	}
}

func TestProcessRedimensionaSinRecortar(t *testing.T) {
	src := image.NewRGBA(image.Rect(0, 0, 100, 60))
	opt := Options{Rectify: false, Width: 200}
	res, err := Process(src, opt)
	if err != nil {
		t.Fatalf("Process: %v", err)
	}
	if res.Rectified {
		t.Fatal("no se pidió rectificar")
	}
	if res.Width != 200 || res.Height != 120 {
		t.Fatalf("tamaño obtenido %dx%d, esperado 200x120", res.Width, res.Height)
	}
}
