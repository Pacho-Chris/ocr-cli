package ocr

import "testing"

func TestParseLanguageList(t *testing.T) {
	langs := parseLanguageList("List of available languages in \"/usr/share/tessdata/\" (4):\neng\nosd\nspa\nocrb\n")
	for _, want := range []string{"eng", "osd", "spa", "ocrb"} {
		if !langs[want] {
			t.Errorf("falta idioma %q en %v", want, langs)
		}
	}
	if langs["list"] {
		t.Errorf("no debe interpretar el encabezado como idioma: %v", langs)
	}
}
