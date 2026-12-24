package scan

import (
	"context"
	"image"
	"image/color"
	"reflect"
	"testing"

	"ocr-cli/internal/cedula"
	"ocr-cli/internal/format"
	"ocr-cli/internal/format/azul"
)

func TestBlueChannelStrideAndAlpha(t *testing.T) {
	src := image.NewNRGBA(image.Rect(0, 0, 12, 6))
	crop := src.SubImage(image.Rect(3, 2, 9, 5)).(*image.NRGBA)
	for _, alpha := range []uint8{255, 120} {
		for y := 2; y < 5; y++ {
			for x := 3; x < 9; x++ {
				crop.SetNRGBA(x, y, color.NRGBA{B: uint8(x * y), A: alpha})
			}
		}
		got := blueChannel(crop)
		for y := 2; y < 5; y++ {
			for x := 3; x < 9; x++ {
				_, _, b, _ := crop.At(x, y).RGBA()
				if got.GrayAt(x-3, y-2).Y != uint8(b>>8) {
					t.Fatalf("canal azul distinto en %d,%d con alfa %d", x, y, alpha)
				}
			}
		}
	}
}

func TestBothParallelMatchesSequential(t *testing.T) {
	// Imágenes sintéticas para comprobar ambos motores bajo -race sin fotos
	// privadas ni consultas al Registro Civil.
	makeSide := func(width int) *Prepared {
		img := image.NewGray(image.Rect(0, 0, width, 120))
		for i := range img.Pix {
			img.Pix[i] = 255
		}
		return &Prepared{base: img, origW: width, origH: 120}
	}
	opt := Options{Raw: true, SoloOCR: true, Format: azul.Profile, Lang: "eng"}
	read := func() (*SideResult, *SideResult) {
		a, r, err := Both(context.Background(), makeSide(200), makeSide(240), opt)
		if err != nil {
			t.Fatal(err)
		}
		return a, r
	}
	a, r := read()
	opt.Debug = true
	wantA, wantR := read()
	if a.Calidad.Ancho != 200 || r.Calidad.Ancho != 240 || !reflect.DeepEqual(a, wantA) || !reflect.DeepEqual(r, wantR) {
		t.Fatal("el procesamiento paralelo cambió el resultado")
	}
}

func TestQuadToPixels(t *testing.T) {
	b := image.Rect(0, 0, 1000, 500)
	q := Quad{{0.1, 0.1}, {0.9, 0.1}, {0.9, 0.9}, {0.1, 0.9}}
	px, ok := quadToPixels(q, b)
	if !ok {
		t.Fatal("quad válido rechazado")
	}
	if px[0] != image.Pt(100, 50) || px[2] != image.Pt(900, 450) {
		t.Errorf("esquinas inesperadas: %v", px)
	}
	if _, ok := quadToPixels(Quad{{-0.1, 0}, {1, 0}, {1, 1}, {0, 1}}, b); ok {
		t.Error("quad fuera de rango debería rechazarse")
	}
	if _, ok := quadToPixels(Quad{{0, 0}, {0, 0}, {0, 0}, {0, 0}}, b); ok {
		t.Error("quad degenerado debería rechazarse")
	}
}

func TestCleanNameValue(t *testing.T) {
	cases := map[string]string{
		"ANA LUZ SOL MARIA":                       "ANA LUZ SOL MARIA",
		"ANA Y MARIA NACIONALIDAD":                "ANA Y MARIA",
		"APELLIDODEPRUEBA":                        "APELLIDODEPRUEBA",
		"LOPEZ RUIZ ANA MARIA":                    "LOPEZ RUIZ ANA MARIA",
		"LOPEZ RUIZ ANA MARIA | P Iaia":           "LOPEZ RUIZ ANA MARIA",
		"ROJAS LUNA LUCIA ELENA":                  "ROJAS LUNA LUCIA ELENA",
		"JUAN CARLOS":                             "JUAN CARLOS",
		"LOPEZ RUI Z ANA MARIA RUIZZ ANAMARIA MV": "LOPEZ",
		"LUIS PABLO":                              "LUIS PABLO",
		"UUUSIUILAL ULMO UN JUAN CARLOS":          "",
	}
	for in, want := range cases {
		if got := cleanNameValue(in); got != want {
			t.Errorf("cleanNameValue(%q) = %q; quiero %q", in, got, want)
		}
	}
}

func TestNameRegionExtendsAndPreservesLines(t *testing.T) {
	layout := cedula.NewLayout([]cedula.Word{
		{Text: "MARIA", Box: image.Rect(320, 160, 420, 175), Conf: 95},
		{Text: "FERNANDA", Box: image.Rect(430, 160, 710, 175), Conf: 90},
		{Text: "ISABEL", Box: image.Rect(320, 185, 430, 200), Conf: 94},
	}, 1000, 500)
	anchors := []cedula.LabelAnchor{
		{Field: "nombres", Box: image.Rect(320, 130, 425, 145)},
		{Field: "nacionalidad", LineIdx: 3, Box: image.Rect(320, 210, 450, 225)},
	}
	r, lines := nameRegion(format.TemplateField{Field: "nombres"}, layout, anchors, 0)
	if lines != 2 || r.Max.X < 710 || r.Max.Y >= 210 {
		t.Fatalf("recorte %v, líneas %d", r, lines)
	}
}

func TestNameConsensus(t *testing.T) {
	var front []anversoPassResult
	var back []reversoPassResult
	for i, name := range []string{"MARIA FERNANDA", "MARIA FERNANDA ISABEL", "MARIA FERNANDA ISABEL"} {
		score := []float64{98, 85, 84}[i]
		front = append(front, anversoPassResult{data: &cedula.Anverso{Nombres: name}, conf: map[string]float64{"nombres": score}})
		back = append(back, reversoPassResult{data: &cedula.Reverso{Madre: name}, conf: map[string]float64{"madre": score}})
	}
	a, _ := mergeAnversoPasses(front)
	r, _ := mergeReversoPasses(back, "")
	if a.Nombres != "MARIA FERNANDA ISABEL" || r.Madre != a.Nombres {
		t.Fatalf("consenso: %q, %q", a.Nombres, r.Madre)
	}
}

func TestInvalidNUIIsNotSelected(t *testing.T) {
	a, _ := mergeAnversoPasses([]anversoPassResult{{data: &cedula.Anverso{NUI: "3090000022", NumeroCedula: "9999999999"}}})
	if a.NUI != "" || a.NumeroCedula != "" || !plausibleFieldValue("nui", "3090000021") {
		t.Fatal("selección de identificadores inválida")
	}
}

func TestSoloOCRSkipsDecoding(t *testing.T) {
	got := readCodes(nil, Options{SoloOCR: true}, azul.Profile)
	if got.QR != "" || got.Code128 != "" {
		t.Fatal("se leyeron códigos en modo solo OCR")
	}
}
