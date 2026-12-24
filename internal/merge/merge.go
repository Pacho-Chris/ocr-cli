// Package merge consolida los datos extraídos del anverso, reverso, MRZ y la
// consulta web del QR en una estructura común para los tres diseños de cédula.
//
// La prioridad de valores es: QR/web (cuando está disponible) > OCR > MRZ.
// No se calcula un estado de verificación: solo se informan las posibles
// discrepancias entre las fuentes disponibles.
package merge

import (
	"strings"
	"time"

	"ocr-cli/internal/cedula"
	"ocr-cli/internal/quality"
	"ocr-cli/internal/webcheck"
)

// Discrepancia describe un campo con valores distintos entre fuentes.
type Discrepancia struct {
	Campo       string
	FuenteUsada string
	ValorUsado  string
	Valores     map[string]string
}

// CedulaFinal es la cédula consolidada con los campos comunes a los tres
// formatos.
type CedulaFinal struct {
	NumeroCedula     string
	Nombres          string
	Apellidos        string
	Sexo             string
	Nacionalidad     string
	FechaNacimiento  string
	LugarNacimiento  string
	EstadoCivil      string
	Padre            string
	Madre            string
	Conyuge          string
	LugarEmision     string
	FechaEmision     string
	FechaVencimiento string
	CodigoDactilar   string
	Instruccion      string
}

// AIInfo resume la ejecución del OCR local opcional para el diagnóstico.
type AIInfo struct {
	Modo         string   `json:"modo,omitempty"`
	Modelo       string   `json:"modelo,omitempty"`
	Ejecutado    bool     `json:"ejecutado"`
	Omitido      string   `json:"omitido,omitempty"`
	Receta       string   `json:"receta,omitempty"`
	Campos       []string `json:"campos,omitempty"`
	DuracionMS   int64    `json:"duracion_ms,omitempty"`
	PromptTokens int      `json:"prompt_tokens,omitempty"`
	EvalTokens   int      `json:"eval_tokens,omitempty"`
	PromptMS     int64    `json:"prompt_ms,omitempty"`
	EvalMS       int64    `json:"eval_ms,omitempty"`
	Error        string   `json:"error,omitempty"`
}

// Resultado es el resultado interno del comando `cedula-<formato>`.
type Resultado struct {
	Cedula        CedulaFinal
	Discrepancias []Discrepancia
	// Información de diagnóstico para el modo detallado.
	Procedencia  map[string]string
	ConfianzaOCR map[string]map[string]float64
	Calidad      map[string]quality.Metrics
	Web          *webcheck.Result
	MRZChecks    int
	Mensajes     []string
	IA           *AIInfo
}

// Entrada agrupa todos los datos antes de consolidar.
type Entrada struct {
	Anverso   *cedula.Anverso
	Reverso   *cedula.Reverso
	Web       *webcheck.Result
	AIAnverso map[string]string
	AIReverso map[string]string
	IA        *AIInfo
	Calidad   map[string]quality.Metrics
	Policy    Policy   // se conserva por compatibilidad con los perfiles
	Avisos    []string // mensajes internos para diagnóstico
	Ahora     time.Time
}

// FieldRule indica si un campo se espera para un formato. Se conserva para
// los perfiles de formato aunque la salida común ya no calcula estados.
type FieldRule struct {
	Key      string
	Critical bool
}

// Policy describe reglas de un perfil de formato.
type Policy struct {
	Fields         []FieldRule
	RequireMRZ     bool
	RequireWeb     bool
	WarnMissingMRZ bool
	WarnMissingWeb bool
}

// DefaultPolicy es la política de la cédula azul.
var DefaultPolicy = Policy{
	Fields: []FieldRule{
		{Key: "numero_cedula", Critical: true},
		{Key: "nombres", Critical: true},
		{Key: "apellidos", Critical: true},
		{Key: "fecha_nacimiento", Critical: true},
		{Key: "sexo", Critical: true},
		{Key: "nacionalidad"},
		{Key: "lugar_nacimiento"},
		{Key: "estado_civil"},
		{Key: "lugar_emision"},
		{Key: "fecha_emision"},
		{Key: "fecha_vencimiento"},
		{Key: "codigo_dactilar"},
		{Key: "padre"},
		{Key: "madre"},
		{Key: "conyuge"},
		{Key: "instruccion"},
	},
	RequireMRZ:     true,
	RequireWeb:     true,
	WarnMissingMRZ: true,
	WarnMissingWeb: true,
}

var fieldOrder = []string{
	"numero_cedula", "nombres", "apellidos", "sexo", "nacionalidad",
	"fecha_nacimiento", "lugar_nacimiento", "estado_civil", "padre", "madre", "conyuge",
	"lugar_emision", "fecha_emision", "fecha_vencimiento", "codigo_dactilar",
	"instruccion",
}

type candidate struct {
	source string
	value  string
	norm   string
}

func sourceRank(source string, mrzValid bool) int {
	switch source {
	case "qr":
		return 4
	case "ia":
		return 3
	case "ocr":
		if mrzValid {
			return 1
		}
		return 2
	case "mrz":
		if mrzValid {
			return 2
		}
		return 1
	}
	return 0
}

func candidateScore(field string, c candidate, mrzValid bool) int {
	score := sourceRank(c.source, mrzValid) * 100
	if field == "numero_cedula" && cedula.ValidateNUI(c.norm) {
		score += 250
	}
	return score
}

func mrzNameValuePlausible(v string) bool {
	v = strings.TrimSpace(v)
	if v == "" {
		return false
	}
	for _, tok := range strings.Fields(strings.ToUpper(v)) {
		if len(tok) < 2 {
			return false
		}
		for _, r := range tok {
			if r < 'A' || r > 'Z' {
				return false
			}
		}
		for i := 2; i < len(tok); i++ {
			if tok[i] == tok[i-1] && tok[i] == tok[i-2] {
				return false
			}
		}
	}
	return true
}

// Build consolida los datos y arma la lista de discrepancias.
func Build(in Entrada) Resultado {
	anv := in.Anverso
	if anv == nil {
		anv = &cedula.Anverso{}
	}
	rev := in.Reverso
	if rev == nil {
		rev = &cedula.Reverso{}
	}
	var wd *webcheck.Data
	if in.Web != nil && in.Web.OK && in.Web.Datos != nil {
		wd = in.Web.Datos
	}
	var mrz *cedula.MRZData
	if rev.MRZ != nil {
		mrz = rev.MRZ
	}
	mrzChecks := 0
	mrzValid := false
	if mrz != nil {
		mrzChecks = mrz.Checks
		mrzValid = mrz.Checks >= 3
	}

	fields := make(map[string][]candidate)
	add := func(field, source, value string, norm func(string) string) {
		value = strings.TrimSpace(value)
		if value == "" {
			return
		}
		n := norm(value)
		if n == "" {
			return
		}
		for _, c := range fields[field] {
			if c.source == source {
				return
			}
		}
		fields[field] = append(fields[field], candidate{source: source, value: value, norm: n})
	}

	ocrNumero := anv.NumeroCedula
	if ocrNumero == "" {
		ocrNumero = anv.NUI
	}
	add("numero_cedula", "ocr", ocrNumero, normDigits)
	if mrz != nil {
		add("numero_cedula", "mrz", mrz.NUI, normDigits)
	}

	if wd != nil {
		add("nombres", "qr", wd.Nombres, normName)
	}
	add("nombres", "ocr", anv.Nombres, normName)
	if mrz != nil && mrzNameValuePlausible(mrz.Nombres) {
		add("nombres", "mrz", mrz.Nombres, normName)
	}

	if wd != nil {
		add("apellidos", "qr", wd.Apellidos, normName)
	}
	add("apellidos", "ocr", anv.Apellidos, normName)
	if mrz != nil && mrzNameValuePlausible(mrz.Apellidos) {
		add("apellidos", "mrz", mrz.Apellidos, normName)
	}

	add("sexo", "ocr", anv.Sexo, normSex)
	if mrz != nil {
		add("sexo", "mrz", mrz.Sexo, normSex)
	}

	add("nacionalidad", "ocr", anv.Nacionalidad, normNac)
	if mrz != nil {
		add("nacionalidad", "mrz", mrz.Nacionalidad, normNac)
	}

	if wd != nil {
		add("fecha_nacimiento", "qr", wd.FechaNacimiento, normDate)
	}
	add("fecha_nacimiento", "ocr", anv.FechaNacimiento, normDate)
	if mrz != nil {
		add("fecha_nacimiento", "mrz", mrz.FechaNacimiento, normDate)
	}

	add("lugar_nacimiento", "ocr", anv.LugarNacimiento, normPlace)

	estadoCivil := rev.EstadoCivil
	if estadoCivil == "" {
		estadoCivil = anv.EstadoCivil
	}
	add("estado_civil", "ocr", estadoCivil, normName)
	add("padre", "ocr", rev.Padre, normName)
	add("madre", "ocr", rev.Madre, normName)
	add("conyuge", "ocr", rev.Conyuge, normName)

	if wd != nil {
		add("lugar_emision", "qr", wd.LugarExpedicion, normPlace)
	}
	add("lugar_emision", "ocr", rev.LugarEmision, normPlace)

	if wd != nil {
		add("fecha_emision", "qr", wd.FechaExpedicion, normDate)
	}
	add("fecha_emision", "ocr", rev.FechaEmision, normDate)

	vencimiento := anv.FechaVencimiento
	if vencimiento == "" {
		vencimiento = rev.FechaVencimiento
	}
	add("fecha_vencimiento", "ocr", vencimiento, normDate)
	if mrz != nil {
		add("fecha_vencimiento", "mrz", mrz.FechaVencimiento, normDate)
	}

	add("codigo_dactilar", "ocr", rev.CodigoDactilar, normCode)
	add("instruccion", "ocr", rev.Instruccion, normName)

	aiValue := func(m map[string]string, keys ...string) string {
		for _, k := range keys {
			if v := strings.TrimSpace(m[k]); v != "" {
				return v
			}
		}
		return ""
	}
	if v := aiValue(in.AIAnverso, "numero_cedula", "nui"); v != "" {
		add("numero_cedula", "ia", v, normDigits)
	}
	if v := aiValue(in.AIAnverso, "nombres"); v != "" {
		add("nombres", "ia", v, normName)
	}
	if v := aiValue(in.AIAnverso, "apellidos"); v != "" {
		add("apellidos", "ia", v, normName)
	}
	if v := aiValue(in.AIAnverso, "sexo"); v != "" {
		add("sexo", "ia", v, normSex)
	}
	if v := aiValue(in.AIAnverso, "nacionalidad"); v != "" {
		add("nacionalidad", "ia", v, normNac)
	}
	if v := aiValue(in.AIAnverso, "fecha_nacimiento"); v != "" {
		add("fecha_nacimiento", "ia", v, normDate)
	}
	if v := aiValue(in.AIAnverso, "lugar_nacimiento"); v != "" {
		add("lugar_nacimiento", "ia", v, normPlace)
	}
	if v := aiValue(in.AIReverso, "estado_civil"); v != "" {
		add("estado_civil", "ia", v, normName)
	} else if v := aiValue(in.AIAnverso, "estado_civil"); v != "" {
		add("estado_civil", "ia", v, normName)
	}
	if v := aiValue(in.AIReverso, "padre"); v != "" {
		add("padre", "ia", v, normName)
	}
	if v := aiValue(in.AIReverso, "madre"); v != "" {
		add("madre", "ia", v, normName)
	}
	if v := aiValue(in.AIReverso, "conyuge"); v != "" {
		add("conyuge", "ia", v, normName)
	} else if v := aiValue(in.AIAnverso, "conyuge"); v != "" {
		add("conyuge", "ia", v, normName)
	}
	if v := aiValue(in.AIReverso, "lugar_emision"); v != "" {
		add("lugar_emision", "ia", v, normPlace)
	}
	if v := aiValue(in.AIReverso, "fecha_emision"); v != "" {
		add("fecha_emision", "ia", v, normDate)
	}
	if v := aiValue(in.AIAnverso, "fecha_vencimiento"); v != "" {
		add("fecha_vencimiento", "ia", v, normDate)
	} else if v := aiValue(in.AIReverso, "fecha_vencimiento"); v != "" {
		add("fecha_vencimiento", "ia", v, normDate)
	}
	if v := aiValue(in.AIReverso, "codigo_dactilar"); v != "" {
		add("codigo_dactilar", "ia", v, normCode)
	}
	if v := aiValue(in.AIReverso, "instruccion"); v != "" {
		add("instruccion", "ia", v, normName)
	}

	// Una MRZ truncada a 30 caracteres no es una discrepancia real si es
	// prefijo del nombre completo del OCR o del QR.
	for _, field := range []string{"nombres", "apellidos"} {
		fields[field] = dropTruncatedMRZ(fields[field])
	}

	chosen := make(map[string]string)
	procedencia := make(map[string]string)
	discrepancias := make([]Discrepancia, 0)

	for _, field := range fieldOrder {
		cands := fields[field]
		if len(cands) == 0 {
			continue
		}
		best := cands[0]
		bestScore := candidateScore(field, best, mrzValid)
		for _, c := range cands[1:] {
			if sc := candidateScore(field, c, mrzValid); sc > bestScore {
				best, bestScore = c, sc
			}
		}
		chosen[field] = best.norm
		procedencia[field] = best.source

		valores := make(map[string]string, len(cands))
		distinct := make(map[string]bool)
		for _, c := range cands {
			valores[c.source] = c.norm
			distinct[c.norm] = true
		}
		if len(distinct) > 1 {
			discrepancias = append(discrepancias, Discrepancia{
				Campo:       field,
				FuenteUsada: best.source,
				ValorUsado:  best.norm,
				Valores:     valores,
			})
		}
	}

	final := CedulaFinal{
		NumeroCedula:     chosen["numero_cedula"],
		Nombres:          chosen["nombres"],
		Apellidos:        chosen["apellidos"],
		Sexo:             chosen["sexo"],
		Nacionalidad:     chosen["nacionalidad"],
		FechaNacimiento:  chosen["fecha_nacimiento"],
		LugarNacimiento:  chosen["lugar_nacimiento"],
		EstadoCivil:      chosen["estado_civil"],
		Padre:            chosen["padre"],
		Madre:            chosen["madre"],
		Conyuge:          chosen["conyuge"],
		LugarEmision:     chosen["lugar_emision"],
		FechaEmision:     chosen["fecha_emision"],
		FechaVencimiento: chosen["fecha_vencimiento"],
		CodigoDactilar:   chosen["codigo_dactilar"],
		Instruccion:      chosen["instruccion"],
	}
	if final.EstadoCivil != "" {
		final.EstadoCivil = cedula.NormalizeEstadoCivil(final.EstadoCivil, final.Sexo)
	}

	mensajes := make([]string, 0, len(in.Avisos))
	if final.FechaVencimiento != "" && final.FechaEmision >= final.FechaVencimiento {
		mensajes = append(mensajes, "revisar fechas: el vencimiento debe ser posterior a la emisión")
		// Conservar la fecha oficial de emisión cuando exista. Si el
		// vencimiento está verificado en la MRZ, revisar la emisión OCR.
		if procedencia["fecha_vencimiento"] == "mrz" && mrzValid && procedencia["fecha_emision"] == "ocr" {
			final.FechaEmision = ""
			delete(procedencia, "fecha_emision")
		} else {
			final.FechaVencimiento = ""
			delete(procedencia, "fecha_vencimiento")
		}
	}
	seenMsg := map[string]bool{}
	for _, m := range in.Avisos {
		m = strings.TrimSpace(m)
		if m == "" || seenMsg[m] {
			continue
		}
		seenMsg[m] = true
		mensajes = append(mensajes, m)
	}

	return Resultado{
		Cedula:        final,
		Discrepancias: discrepancias,
		Procedencia:   procedencia,
		Calidad:       in.Calidad,
		Web:           in.Web,
		MRZChecks:     mrzChecks,
		Mensajes:      mensajes,
		IA:            in.IA,
	}
}

func dropTruncatedMRZ(cands []candidate) []candidate {
	mrzIdx := -1
	for i, c := range cands {
		if c.source == "mrz" {
			mrzIdx = i
			break
		}
	}
	if mrzIdx < 0 {
		return cands
	}
	mrzNorm := strings.ReplaceAll(cands[mrzIdx].norm, " ", "")
	for _, c := range cands {
		if c.source == "mrz" {
			continue
		}
		other := strings.ReplaceAll(c.norm, " ", "")
		if len(mrzNorm) > 0 && len(other) > len(mrzNorm) && strings.HasPrefix(other, mrzNorm) {
			out := make([]candidate, 0, len(cands)-1)
			for i, cc := range cands {
				if i != mrzIdx {
					out = append(out, cc)
				}
			}
			return out
		}
	}
	return cands
}

func normName(s string) string {
	s = strings.ToUpper(strings.TrimSpace(s))
	repl := strings.NewReplacer(
		"Á", "A", "À", "A", "Ä", "A", "Â", "A", "Ã", "A",
		"É", "E", "È", "E", "Ë", "E", "Ê", "E",
		"Í", "I", "Ì", "I", "Ï", "I", "Î", "I",
		"Ó", "O", "Ò", "O", "Ö", "O", "Ô", "O", "Õ", "O",
		"Ú", "U", "Ù", "U", "Ü", "U", "Û", "U",
		"Ñ", "N", "Ç", "C",
		".", " ", ",", " ", "-", " ", "/", " ", "'", "",
	)
	s = repl.Replace(s)
	return strings.Join(strings.Fields(s), " ")
}

func normPlace(s string) string {
	return normName(s)
}

func normDigits(s string) string {
	var sb strings.Builder
	for _, r := range strings.ToUpper(s) {
		switch {
		case r >= '0' && r <= '9':
			sb.WriteRune(r)
		case r == 'O' || r == 'Q' || r == 'D':
			sb.WriteByte('0')
		case r == 'I' || r == 'L':
			sb.WriteByte('1')
		case r == 'S':
			sb.WriteByte('5')
		case r == 'B':
			sb.WriteByte('8')
		}
	}
	return sb.String()
}

func normDate(s string) string {
	return strings.TrimSpace(s)
}

func normSex(s string) string {
	c := strings.ToUpper(strings.Join(strings.Fields(s), " "))
	switch c {
	case "M", "H", "MASCULINO", "HOMBRE":
		return "HOMBRE"
	case "F", "MUJER", "FEMENINO":
		return "MUJER"
	}
	return c
}

func normNac(s string) string {
	c := strings.ToUpper(strings.TrimSpace(s))
	if c == "" {
		return ""
	}
	if c == "ECU" || strings.HasPrefix(c, "ECUATORIAN") {
		return "ECUATORIANA"
	}
	return strings.Join(strings.Fields(c), " ")
}

func normCode(s string) string {
	return strings.ToUpper(strings.Join(strings.Fields(s), ""))
}
