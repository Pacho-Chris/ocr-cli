package cedula

import (
	"image"
	"strings"
	"testing"
)

func TestParseSpanishDate(t *testing.T) {
	cases := []struct {
		in   string
		want string
		ok   bool
	}{
		{"01 SEP 2000", "2000-09-01", true},
		{"02 JUL 1990", "1990-07-02", true},
		{"O2 JUL I990", "1990-07-02", true},
		{"01 ENE 2030", "2030-01-01", true},
		{"71 SEP 2004", "", false},
		{"31 FEB 2020", "", false},
		{"texto sin fecha", "", false},
	}
	for _, c := range cases {
		got, ok := ParseSpanishDate(c.in)
		if ok != c.ok || got != c.want {
			t.Errorf("ParseSpanishDate(%q) = %q, %v; quiero %q, %v", c.in, got, ok, c.want, c.ok)
		}
	}
}

func TestSplitPlaceDate(t *testing.T) {
	place, iso, ok := SplitPlaceDate("CUENCA 01 ENE 2020")
	if !ok || place != "CUENCA" || iso != "2020-01-01" {
		t.Fatalf("SplitPlaceDate = %q, %q, %v", place, iso, ok)
	}
	place, iso, ok = SplitPlaceDate("QUEVEDO 2010-03-01")
	if !ok || place != "QUEVEDO" || iso != "2010-03-01" {
		t.Fatalf("SplitPlaceDate ISO = %q, %q, %v", place, iso, ok)
	}
}

func TestParseISODate(t *testing.T) {
	cases := map[string]string{
		"1980-01-01": "1980-01-01",
		"2000-10-01": "2000-10-01",
		"20100301":   "2010-03-01",
	}
	for in, want := range cases {
		got, ok := ParseISODate(in)
		if !ok || got != want {
			t.Errorf("ParseISODate(%q) = %q, %v; quiero %q", in, got, ok, want)
		}
	}
	if _, ok := ParseISODate("31-02-2020"); ok {
		t.Error("31-02-2020 no debería ser una fecha ISO válida")
	}
}

func TestNormalizeDactilar(t *testing.T) {
	valid := []struct{ in, want string }{
		{"A1234B5678", "A1234B5678"},
		{"E0000I0X00", "E0000I0X00"},
		{"£1234B5678", "E1234B5678"},
		{"a1234b5678", "A1234B5678"},
	}
	for _, c := range valid {
		got, ok := NormalizeDactilar(c.in)
		if !ok || got != c.want {
			t.Errorf("NormalizeDactilar(%q) = %q, %v; quiero %q", c.in, got, ok, c.want)
		}
	}
	for _, bad := range []string{"", "A1234B567", "1234567890"} {
		if _, ok := NormalizeDactilar(bad); ok {
			t.Errorf("NormalizeDactilar(%q) debería ser inválido", bad)
		}
	}
}

func TestNormalizeBloodType(t *testing.T) {
	cases := map[string]string{"O+": "O+", "0 +": "O+", "AB-": "AB-", "RE 0+": "O+"}
	for in, want := range cases {
		got, ok := NormalizeBloodType(in)
		if !ok || got != want {
			t.Errorf("NormalizeBloodType(%q) = %q, %v; quiero %q", in, got, ok, want)
		}
	}
	if _, ok := NormalizeBloodType("XYZ"); ok {
		t.Error("NormalizeBloodType(XYZ) debería ser inválido")
	}
}

func TestNormalizeDonante(t *testing.T) {
	cases := map[string]string{
		"No donante": "NO DONANTE",
		"NODONANTE":  "NO DONANTE",
		"No dongmés": "NO DONANTE",
		"Ne donante": "NO DONANTE",
		"lo donante": "NO DONANTE",
		"Si":         "DONANTE",
		"Donante":    "DONANTE",
		"otra cosa":  "",
	}
	for in, want := range cases {
		if got := NormalizeDonante(in); got != want {
			t.Errorf("NormalizeDonante(%q) = %q; quiero %q", in, got, want)
		}
	}
}

func buildFakeMRZ(doc, dob, exp string, valid bool) string {
	docCheck := icaoCheckDigit(doc)
	if !valid {
		docCheck = (docCheck + 1) % 10
	}
	l1 := "I<ECU" + doc + itoa(docCheck) + "<<<<<" + "0102030405"
	l2 := dob + itoa(icaoCheckDigit(dob)) + "M" + exp + itoa(icaoCheckDigit(exp)) + "ECU" + "<NO<DONANTE" + "5"
	if len(l1) != 30 || len(l2) != 30 {
		panic("MRZ de prueba mal formada")
	}
	l3 := "PEREZ<<JUAN<CARLOS"
	return l1 + "\n" + l2 + "\n" + l3
}

func itoa(d int) string { return string(rune('0' + d)) }

func TestParseMRZ(t *testing.T) {
	text := "ruido\n" + buildFakeMRZ("123456789", "900201", "300315", true) + "\notra línea\n"
	data, _, checks := ParseMRZFromText(text)
	if data == nil {
		t.Fatal("no se parseó la MRZ")
	}
	if checks != 3 || data.Checks != 3 {
		t.Fatalf("checks=%d data.Checks=%d, quiero 3 (avisos: %v)", checks, data.Checks, data)
	}
	if data.Documento != "123456789" || data.NUI != "0102030405" {
		t.Errorf("documento/NUI inesperados: %+v", data)
	}
	if data.FechaNacimiento != "1990-02-01" || data.FechaVencimiento != "2030-03-15" {
		t.Errorf("fechas inesperadas: %+v", data)
	}
	if data.Sexo != "HOMBRE" || data.Nacionalidad != "ECU" {
		t.Errorf("sexo/nacionalidad inesperados: %+v", data)
	}
	if data.Apellidos != "PEREZ" || data.Nombres != "JUAN CARLOS" {
		t.Errorf("nombres inesperados: %+v", data)
	}
}

func TestParseMRZCheckInvalido(t *testing.T) {
	text := buildFakeMRZ("123456789", "900201", "300315", false)
	data, _, checks := ParseMRZFromText(text)
	if data == nil {
		t.Fatal("no se parseó la MRZ")
	}
	if checks >= 3 {
		t.Fatalf("no debería tener 3 dígitos verificadores válidos (checks=%d)", checks)
	}
}

func w(text string, x, y, width int) Word {
	if width == 0 {
		width = len([]rune(text)) * 8
	}
	return Word{Text: text, Box: image.Rect(x, y, x+width, y+12), Conf: 90}
}

func TestParseAnversoLayout(t *testing.T) {
	words := []Word{
		w("APELLIDOS", 100, 100, 70), w("PEREZ", 100, 120, 50),
		w("NOMBRES", 100, 140, 70), w("JUAN", 100, 160, 40), w("CARLOS", 160, 160, 60),
		w("NACIONALIDAD", 100, 180, 90), w("ECUATORIANA", 100, 200, 100),
		w("FECHA", 100, 220, 40), w("DE", 148, 220, 20), w("NACIMIENTO", 176, 220, 80),
		w("01", 100, 240, 20), w("FEB", 128, 240, 30), w("1990", 166, 240, 35),
		w("LUGAR", 100, 260, 40), w("DE", 148, 260, 20), w("NACIMIENTO", 176, 260, 80),
		w("QUITO", 100, 280, 45),
		w("FIRMA", 100, 300, 45), w("DEL", 152, 300, 25), w("TITULAR", 184, 300, 60),
		w("SEXO", 600, 220, 40), w("HOMBRE", 600, 240, 60),
		w("No.", 600, 260, 25), w("DOCUMENTO", 632, 260, 80), w("123456789", 600, 280, 80),
		w("FECHA", 600, 300, 40), w("DE", 648, 300, 20), w("VENCIMIENTO", 676, 300, 95),
		w("15", 600, 320, 20), w("MAR", 628, 320, 30), w("2030", 666, 320, 35),
		w("NUI.0102030405", 50, 380, 140),
	}
	specs := []LabelSpec{
		{Field: "apellidos", Label: "APELLIDOS"},
		{Field: "nombres", Label: "NOMBRES"},
		{Field: "nacionalidad", Label: "NACIONALIDAD"},
		{Field: "fecha_nacimiento", Label: "FECHA DE NACIMIENTO"},
		{Field: "lugar_nacimiento", Label: "LUGAR DE NACIMIENTO"},
		{Field: "sexo", Label: "SEXO"},
		{Field: "numero_documento", Label: "NO. DOCUMENTO"},
		{Field: "fecha_vencimiento", Label: "FECHA DE VENCIMIENTO"},
		{Field: "numero_documento", Label: "DOCUMENTO"},
		{Field: "nui", Label: "NUI", Inline: true},
		{Field: "nat_can", Label: "NAT/CAN"},
		{Stop: true, Label: "CONDICIÓN CIUDADANÍA"},
		{Stop: true, Label: "FIRMA DEL TITULAR"},
	}
	data, _, avisos := ParseAnverso(words, 1000, 500, specs)
	if data.Apellidos != "PEREZ" {
		t.Errorf("apellidos=%q (avisos=%v)", data.Apellidos, avisos)
	}
	if data.Nombres != "JUAN CARLOS" {
		t.Errorf("nombres=%q", data.Nombres)
	}
	if data.Nacionalidad != "ECUATORIANA" || data.LugarNacimiento != "QUITO" {
		t.Errorf("nacionalidad/lugar=%q/%q", data.Nacionalidad, data.LugarNacimiento)
	}
	if data.FechaNacimiento != "1990-02-01" {
		t.Errorf("fecha_nacimiento=%q (avisos=%v)", data.FechaNacimiento, avisos)
	}
	if data.FechaVencimiento != "2030-03-15" {
		t.Errorf("fecha_vencimiento=%q", data.FechaVencimiento)
	}
	if data.Sexo != "HOMBRE" || data.NumeroDocumento != "123456789" {
		t.Errorf("sexo/documento=%q/%q", data.Sexo, data.NumeroDocumento)
	}
	if data.NUI != "0102030405" {
		t.Errorf("nui=%q", data.NUI)
	}
	for _, a := range avisos {
		if strings.Contains(a, "campo no detectado") {
			t.Errorf("aviso inesperado: %s", a)
		}
	}
}

func TestNormalizePlace(t *testing.T) {
	cases := map[string]string{
		"GUNYAS ULAGRO MILAGRO":            "GUAYAS MILAGRO",
		"VSMERAL DAS QUMNINDE ROGA ZARATE": "ESMERALDAS QUININDE ROGA ZARATE",
		"PICHINCHA QUITO SAN BLAS":         "PICHINCHA QUITO SAN BLAS",
		"AZUAY CUERNCA":                    "AZUAY CUENCA",
		"GR":                               "",
		"ORELLANA FCO DE ORELLANA EL COCA": "ORELLANA FCO DE ORELLANA EL COCA",
		"CATAMBE":                          "CAYAMBE",
	}
	for in, want := range cases {
		if got := NormalizePlace(in); got != want {
			t.Errorf("NormalizePlace(%q) = %q; quiero %q", in, got, want)
		}
	}
}

func TestNormalizeNacionalidad(t *testing.T) {
	for _, in := range []string{"ECUA YCIRIANA", "ECUAYCIRIANA", "ecuatoriana"} {
		if got := NormalizeNacionalidad(in); got != "ECUATORIANA" {
			t.Errorf("NormalizeNacionalidad(%q) = %q", in, got)
		}
	}
}

func TestPlausibleDate(t *testing.T) {
	if !PlausibleDate("fecha_emision", "2024-07-16") {
		t.Error("2024 debería ser plausible")
	}
	if PlausibleDate("fecha_emision", "2076-07-16") {
		t.Error("2076 no debería ser plausible para emisión")
	}
	if PlausibleDate("fecha_nacimiento", "2999-01-01") {
		t.Error("una fecha de nacimiento futura no es plausible")
	}
}

func TestValidateNUI(t *testing.T) {
	// Serie sintética con dígitos verificadores calculados para estas pruebas.
	valid := []string{
		"3090000013", "3090000021", "3090000039", "3090000047",
		"3090000054", "3090000062", "3090000070",
	}
	for _, n := range valid {
		if !ValidateNUI(n) {
			t.Errorf("ValidateNUI(%q) = false, quiero true", n)
		}
	}
	invalid := []string{
		"", "309000001", "3090000014", "9990000013", "0090000013",
		"2500000000", "abcdefghij", "309000001a",
	}
	for _, n := range invalid {
		if ValidateNUI(n) {
			t.Errorf("ValidateNUI(%q) = true, quiero false", n)
		}
	}
}

func TestParseMRZGuayaquil(t *testing.T) {
	const nui, dob, exp = "3090000047", "900201", "300315"
	text := "IDECU" + nui[:9] + "<" + nui[9:] + itoa(icaoCheckDigit(nui)) + "<<<<<<<<<<<<<\n" +
		dob + itoa(icaoCheckDigit(dob)) + "<" + exp + itoa(icaoCheckDigit(exp)) + "ECU<<<<<<<<<<<8\n" +
		"PEREZ<LOPEZ<<JUAN<CARLOS<<<<<<"
	data, _, checks := ParseMRZFromText(text)
	if data == nil {
		t.Fatal("no se pudo parsear la MRZ de Guayaquil")
	}
	if data.NUI != nui {
		t.Errorf("NUI=%q, quiero %s", data.NUI, nui)
	}
	if data.Documento != nui[:9] {
		t.Errorf("Documento=%q", data.Documento)
	}
	if data.FechaNacimiento != "1990-02-01" || data.FechaVencimiento != "2030-03-15" {
		t.Errorf("fechas inesperadas: nac=%q venc=%q", data.FechaNacimiento, data.FechaVencimiento)
	}
	if data.Apellidos != "PEREZ LOPEZ" || data.Nombres != "JUAN CARLOS" {
		t.Errorf("nombres inesperados: %q / %q", data.Apellidos, data.Nombres)
	}
	if checks != 3 {
		t.Errorf("checks=%d, quiero 3", checks)
	}
}
