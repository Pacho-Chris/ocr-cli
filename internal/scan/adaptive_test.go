package scan

import (
	"image"
	"testing"

	"ocr-cli/internal/card"
	"ocr-cli/internal/cedula"
	"ocr-cli/internal/ocr"
)

func TestCardFrameMatches(t *testing.T) {
	if !cardFrameMatches(image.Rect(0, 0, 2104, 1331)) || !cardFrameMatches(image.Rect(0, 0, 2162, 1365)) {
		t.Fatal("reconocimientos de tarjeta alineada rechazados")
	}
	if cardFrameMatches(image.Rect(0, 0, 1600, 1200)) || cardFrameMatches(image.Rect(0, 0, 1000, 1331)) {
		t.Fatal("imágenes que no son card-frame aceptadas")
	}
}

func TestAlignedCrop(t *testing.T) {
	b := image.Rect(0, 0, 1280, 800)
	flat := card.Quad{{10, 8}, {1270, 9}, {1270, 790}, {10, 790}}
	if !alignedCrop(flat, b) {
		t.Fatal("se remuestrearía un recorte pequeño ya alineado")
	}
	tilted := flat
	tilted[1].Y += 48
	if alignedCrop(tilted, b) || alignedCrop(flat, image.Rect(0, 0, 1600, 1000)) {
		t.Fatal("una imagen con perspectiva o margen necesita rectificación")
	}
}

func TestReadableRequiresDistinctWords(t *testing.T) {
	var words []ocr.Word
	for _, s := range []string{"CEDULA", "ECUADOR", "APELLIDOS", "ECUADOR", "12345", "<<<"} {
		words = append(words, ocr.Word{Text: s, Confidence: 92})
	}
	words = append(words, ocr.Word{Text: "NOMBRES", Confidence: 42})
	if readable(words) {
		t.Fatal("el ruido no debería habilitar una foto borrosa")
	}
	words[len(words)-1].Confidence = 92
	if !readable(words) {
		t.Fatal("no detectó el texto del documento")
	}
}

func TestRetryByFormat(t *testing.T) {
	a := &cedula.Anverso{Nombres: "ANA MARIA", Apellidos: "LOPEZ PEREZ"}
	retry := frontRetry(a, map[string]float64{"nombres": 92, "apellidos": 55}, "azul")
	if retry["nombres"] || !retry["apellidos"] || !retry["nui"] || retry["estado_civil"] {
		t.Fatalf("reintentos inesperados: %v", retry)
	}
	retryUnconfirmedName(retry, "nombres", "ANA MARIA", 83, []string{"ANA MARIA"})
	if !retry["nombres"] {
		t.Fatal("debe contrastar una lectura aislada")
	}
	r := &cedula.Reverso{FechaEmision: "2018-05-01", FechaVencimiento: "2018-05-01"}
	back := backRetry(r, map[string]float64{"fecha_emision": 99, "fecha_vencimiento": 99}, "guayaquil")
	if !back["fecha_emision"] || !back["fecha_vencimiento"] || back["codigo_dactilar"] {
		t.Fatalf("reintentos inesperados: %v", back)
	}
}

func TestMergeObservedDatePairs(t *testing.T) {
	passes := []reversoPassResult{
		{data: &cedula.Reverso{FechaEmision: "2018-05-01", FechaVencimiento: "2018-05-01"}, conf: map[string]float64{"fecha_emision": 95, "fecha_vencimiento": 96}},
		{data: &cedula.Reverso{FechaVencimiento: "2028-05-01"}, conf: map[string]float64{"fecha_vencimiento": 80}},
	}
	r, conf := mergeReversoPasses(passes, "")
	if r.FechaVencimiento != "2028-05-01" || conf["fecha_vencimiento"] != 80 {
		t.Fatal("debe usar el vencimiento coherente observado")
	}
	r, _ = mergeReversoPasses(passes[:1], "")
	if r.FechaVencimiento == "2028-05-01" {
		t.Fatal("no se debe inferir un vencimiento")
	}
}
