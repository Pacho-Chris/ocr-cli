package ai

import (
	"context"
	"image"
	"sort"
	"strings"
	"time"

	"github.com/disintegration/imaging"

	"ocr-cli/internal/cedula"
)

var namesFields = []string{"apellidos", "nombres", "lugar_nacimiento", "padre", "madre"}

var frontFields = []string{
	"apellidos", "nombres", "nacionalidad", "fecha_nacimiento", "lugar_nacimiento",
	"sexo", "numero_documento", "numero_cedula", "fecha_vencimiento", "nat_can", "nui",
}

var reverseFields = []string{
	"padre", "madre", "conyuge", "estado_civil", "codigo_dactilar", "tipo_sangre",
	"donante", "lugar_fecha_emision", "instruccion", "profesion",
}

func allFieldOrder() []string {
	out := append([]string{}, frontFields...)
	out = append(out, reverseFields...)
	return out
}

func namesGroup() []string {
	return append([]string{}, namesFields...)
}

func frontFieldValue(a *cedula.Anverso, field string) (string, float64) {
	if a == nil {
		return "", 0
	}
	switch field {
	case "apellidos":
		return a.Apellidos, 0
	case "nombres":
		return a.Nombres, 0
	case "nacionalidad":
		return a.Nacionalidad, 0
	case "fecha_nacimiento":
		return a.FechaNacimiento, 0
	case "lugar_nacimiento":
		return a.LugarNacimiento, 0
	case "sexo":
		return a.Sexo, 0
	case "numero_documento":
		return a.NumeroDocumento, 0
	case "fecha_vencimiento":
		return a.FechaVencimiento, 0
	case "nat_can":
		return a.NatCan, 0
	case "nui":
		if a.NUI != "" {
			return a.NUI, 0
		}
		return a.NumeroCedula, 0
	}
	return "", 0
}

func reverseFieldValue(r *cedula.Reverso, field string) (string, float64) {
	if r == nil {
		return "", 0
	}
	switch field {
	case "padre":
		return r.Padre, 0
	case "madre":
		return r.Madre, 0
	case "estado_civil":
		return r.EstadoCivil, 0
	case "codigo_dactilar":
		return r.CodigoDactilar, 0
	case "tipo_sangre":
		return r.TipoSangre, 0
	case "donante":
		return r.Donante, 0
	case "lugar_fecha_emision":
		if r.LugarEmision != "" && r.FechaEmision != "" {
			return r.LugarEmision + " " + r.FechaEmision, 0
		}
		return "", 0
	case "instruccion":
		return r.Instruccion, 0
	case "profesion":
		return r.Profesion, 0
	}
	return "", 0
}

func neededForAuto(req Request) []string {
	var need []string
	for _, field := range namesFields {
		var value string
		if field == "padre" || field == "madre" {
			value, _ = reverseFieldValue(req.Reverso, field)
		} else {
			value, _ = frontFieldValue(req.Anverso, field)
		}
		conf := req.ConfianzaAnverso[field]
		if field == "padre" || field == "madre" {
			conf = req.ConfianzaReverso[field]
		}
		if strings.TrimSpace(value) == "" || conf < 75 {
			need = append(need, field)
		}
	}
	return need
}

func fieldsForMode(mode string, req Request) []string {
	switch mode {
	case ModeNombres:
		return namesGroup()
	case ModeTodos:
		return allFieldOrder()
	case ModeAuto:
		need := neededForAuto(req)
		if len(need) == 0 {
			return nil
		}
		return namesGroup()
	default:
		return nil
	}
}

func hasRegions(sources []Source) bool {
	for _, s := range sources {
		if len(s.Regions) > 0 {
			return true
		}
	}
	return false
}

func digitsOnly(s string) string {
	var sb strings.Builder
	for _, r := range strings.ToUpper(s) {
		switch {
		case r >= '0' && r <= '9':
			sb.WriteRune(r)
		case r == 'O' || r == 'Q' || r == 'D':
			sb.WriteByte('0')
		case r == 'I' || r == 'L':
			sb.WriteByte('1')
		case r == 'Z':
			sb.WriteByte('2')
		case r == 'S':
			sb.WriteByte('5')
		case r == 'B' || r == 'G':
			sb.WriteByte('8')
		}
	}
	return sb.String()
}

func normalizedName(raw string) string {
	return strings.Join(strings.Fields(cedula.NormalizeText(raw)), " ")
}

var aiLabelNoiseTokens = map[string]bool{
	"APELLIDOS": true, "NOMBRES": true, "PROFESION": true, "OCUPACION": true,
	"INSTRUCCION": true, "NACIONALIDAD": true, "DACTILAR": true, "CEDULA": true,
	"DOCUMENTO": true, "ESTADO": true, "CIVIL": true, "FIRMA": true,
	"DIRECTOR": true, "FECHA": true, "LUGAR": true, "EXPEDICION": true,
	"VENCIMIENTO": true, "EXPIRACION": true, "NACIMIENTO": true, "SEXO": true,
	"EMISION": true, "GENERAL": true, "PADRE": true, "MADRE": true,
	"CODIGO": true,
}

func hasAIDigit(s string) bool {
	for _, r := range s {
		if r >= '0' && r <= '9' {
			return true
		}
	}
	return false
}

func hasAILabelNoise(s string) bool {
	for _, tok := range strings.Fields(s) {
		if aiLabelNoiseTokens[tok] {
			return true
		}
	}
	return false
}

func trimAINameBoundaryNoise(value string) string {
	tokens := strings.Fields(value)
	for len(tokens) > 0 && (tokens[0] == "SI" || tokens[0] == "NO" || tokens[0] == "DONANTE") {
		tokens = tokens[1:]
	}
	for len(tokens) > 0 && (tokens[len(tokens)-1] == "SI" || tokens[len(tokens)-1] == "NO" || tokens[len(tokens)-1] == "DONANTE") {
		tokens = tokens[:len(tokens)-1]
	}
	return strings.Join(tokens, " ")
}

func validPersonName(value string) bool {
	if len([]rune(value)) < 2 || hasAIDigit(value) || hasAILabelNoise(value) {
		return false
	}
	return true
}

func validPlaceValue(value string) bool {
	if value == "" || hasAIDigit(value) || hasAILabelNoise(value) {
		return false
	}
	return true
}

var instructionLevels = []string{
	"EDUCACION SUPERIOR", "EDUCACION SECUNDARIA", "EDUCACION BASICA", "EDUCACION MEDIA",
	"BACHILLERATO", "UNIVERSITARIO", "UNIVERSITARIA", "ALFABETIZACION",
	"POSTGRADO", "MAESTRIA", "DOCTORADO", "TECNOLOGO", "SECUNDARIA",
	"PREESCOLAR", "SUPERIOR", "PRIMARIA", "TECNICO", "TECNICA",
	"BACHILLER", "NINGUNA", "BASICA", "MEDIA",
}

func extractInstructionValue(value string) (string, bool) {
	padded := " " + value + " "
	for _, level := range instructionLevels {
		if strings.Contains(padded, " "+level+" ") {
			return level, true
		}
	}
	if validInstructionValue(value) {
		return value, true
	}
	return "", false
}

func validInstructionValue(value string) bool {
	if len([]rune(value)) < 2 || len([]rune(value)) > 40 || hasAIDigit(value) || hasAILabelNoise(value) {
		return false
	}
	tokens := strings.Fields(value)
	if len(tokens) == 0 || len(tokens) > 4 {
		return false
	}
	for _, r := range value {
		if r != ' ' && (r < 'A' || r > 'Z') {
			return false
		}
	}
	return true
}

func normalizeAIField(field, raw string) map[string]string {
	if field == "tipo_sangre" {
		if v, ok := cedula.NormalizeBloodType(strings.TrimSpace(raw)); ok {
			return map[string]string{field: v}
		}
		return nil
	}
	value := strings.Join(strings.Fields(cedula.NormalizeText(raw)), " ")
	if value == "" {
		return nil
	}
	switch field {
	case "apellidos", "nombres", "padre", "madre", "conyuge", "profesion":
		value = trimAINameBoundaryNoise(value)
		if !validPersonName(value) {
			return nil
		}
		return map[string]string{field: normalizedName(value)}
	case "instruccion":
		v, ok := extractInstructionValue(value)
		if !ok {
			return nil
		}
		return map[string]string{field: v}
	case "lugar_nacimiento", "lugar_emision":
		if !validPlaceValue(value) {
			return nil
		}
		v := cedula.NormalizePlace(value)
		if v == "" {
			return nil
		}
		return map[string]string{field: v}
	case "nacionalidad":
		if !validPlaceValue(value) {
			return nil
		}
		v := cedula.NormalizeNacionalidad(value)
		if v == "" {
			v = value
		}
		if len([]rune(v)) < 4 {
			return nil
		}
		return map[string]string{field: v}
	case "fecha_nacimiento", "fecha_vencimiento", "fecha_emision":
		iso, ok := cedula.ParseAnyDate(value)
		if !ok || !cedula.PlausibleDate(field, iso) {
			return nil
		}
		return map[string]string{field: iso}
	case "sexo":
		switch value {
		case "HOMBRE", "M", "MASCULINO":
			return map[string]string{field: "HOMBRE"}
		case "MUJER", "F", "FEMENINO":
			return map[string]string{field: "MUJER"}
		}
		return nil
	case "estado_civil":
		v, ok := cedula.NormalizeEstadoCivilExact(value)
		if !ok {
			return nil
		}
		return map[string]string{field: v}
	case "numero_documento", "numero_cedula", "nui", "nat_can":
		numeric := value
		if field == "nui" || field == "numero_cedula" {
			up := strings.ToUpper(value)
			for _, prefix := range []string{"NUI", "NUL"} {
				if i := strings.Index(up, prefix); i >= 0 {
					numeric = up[i+len(prefix):]
					break
				}
			}
		}
		digits := digitsOnly(numeric)
		if field == "numero_cedula" || field == "nui" {
			if len(digits) != 10 || !cedula.ValidateNUI(digits) {
				return nil
			}
		}
		if len(digits) < 4 {
			return nil
		}
		return map[string]string{field: digits}
	case "codigo_dactilar":
		if v, ok := cedula.NormalizeDactilar(value); ok {
			return map[string]string{field: v}
		}
		return nil
	case "tipo_sangre":
		if v, ok := cedula.NormalizeBloodType(value); ok {
			return map[string]string{field: v}
		}
		return nil
	case "donante":
		if v := cedula.NormalizeDonante(value); v != "" {
			return map[string]string{field: v}
		}
		return nil
	case "lugar_fecha_emision":
		place, iso, ok := cedula.SplitPlaceDate(value)
		if !ok || place == "" || !validPlaceValue(place) || !cedula.PlausibleDate("fecha_emision", iso) {
			return nil
		}
		place = cedula.NormalizePlace(place)
		if place == "" {
			return nil
		}
		return map[string]string{"lugar_emision": place, "fecha_emision": iso}
	}
	return nil
}

func alignEstadoCivilWithSex(value, sex string) string {
	up := strings.ToUpper(strings.TrimSpace(sex))
	mujer := up == "MUJER" || up == "F" || up == "FEMENINO"
	hombre := up == "HOMBRE" || up == "M" || up == "MASCULINO"
	if !mujer && !hombre {
		return value
	}
	pairs := map[string][2]string{
		"SOLTERO":    {"SOLTERO", "SOLTERA"},
		"CASADO":     {"CASADO", "CASADA"},
		"VIUDO":      {"VIUDO", "VIUDA"},
		"DIVORCIADO": {"DIVORCIADO", "DIVORCIADA"},
		"SEPARADO":   {"SEPARADO", "SEPARADA"},
	}
	for _, pair := range pairs {
		if value != pair[0] && value != pair[1] {
			continue
		}
		if mujer {
			return pair[1]
		}
		return pair[0]
	}
	return value
}

// reconcileAIEstadoCivil ajusta únicamente valores producidos por IA usando
// el sexo ya conocido (IA u OCR), sin tocar la normalización del OCR.
func reconcileAIEstadoCivil(out *Outcome, req Request) {
	sex := ""
	if out.Anverso != nil {
		sex = out.Anverso["sexo"]
	}
	if sex == "" && req.Anverso != nil {
		sex = req.Anverso.Sexo
	}
	if sex == "" {
		return
	}
	for _, fields := range []map[string]string{out.Anverso, out.Reverso} {
		if fields == nil {
			continue
		}
		if v, ok := fields["estado_civil"]; ok {
			fields["estado_civil"] = alignEstadoCivilWithSex(v, sex)
		}
	}
}

func isFrontField(field string) bool {
	for _, f := range frontFields {
		if f == field {
			return true
		}
	}
	return false
}

// Enhance decide, compone los recortes y llama al modelo local solo cuando
// corresponde. Un error de Ollama nunca invalida el resultado de Tesseract.
func Enhance(ctx context.Context, req Request) Outcome {
	opts := req.Options.withDefaults()
	mode, ok := NormalizeMode(opts.Mode)
	info := Info{Modo: mode, Modelo: opts.Model}
	if !ok {
		info.Error = "modo de IA inválido"
		return Outcome{Info: info, Avisos: []string{"IA local desactivada: modo inválido"}}
	}
	if mode == ModeOff {
		info.Omitido = "desactivada"
		return Outcome{Info: info}
	}
	if mode == ModeMotor {
		return enhanceMotor(ctx, opts, req, info)
	}
	if !hasRegions(req.Sources) {
		info.Omitido = "formato sin regiones de IA"
		return Outcome{Info: info}
	}
	fields := fieldsForMode(mode, req)
	if len(fields) == 0 {
		info.Omitido = "campos suficientes"
		return Outcome{Info: info}
	}
	composed, _, err := Compose(req.Sources, fields)
	if err != nil {
		info.Error = err.Error()
		return Outcome{Info: info, Avisos: []string{"IA local omitida: " + err.Error()}}
	}
	info.Receta = recipeVersion
	start := time.Now()
	res, err := NewClient(opts).Recognize(ctx, composed)
	if err != nil {
		info.Error = err.Error()
		return Outcome{Info: info, Avisos: []string{"IA local no disponible, se conserva el OCR: " + err.Error()}}
	}
	if opts.Debugf != nil {
		opts.Debugf("IA %s texto=%q", mode, res.Text)
	}
	info.Ejecutado = true
	info.DuracionMS = time.Since(start).Milliseconds()
	info.PromptTokens = res.PromptTokens
	info.EvalTokens = res.EvalTokens
	info.PromptMS = res.PromptDuration / int64(time.Millisecond)
	info.EvalMS = res.EvalDuration / int64(time.Millisecond)

	parsed := Parse(res.Text)
	apply := map[string]bool{}
	switch mode {
	case ModeNombres:
		for _, f := range namesFields {
			apply[f] = true
		}
	case ModeTodos:
		for _, f := range allFieldOrder() {
			apply[f] = true
		}
	case ModeAuto:
		for _, f := range neededForAuto(req) {
			apply[f] = true
		}
	}
	out := Outcome{Info: info}
	for rawField, rawValue := range parsed {
		normalized := normalizeAIField(rawField, rawValue)
		if len(normalized) == 0 {
			continue
		}
		for field, value := range normalized {
			allowed := apply[field]
			if rawField == "lugar_fecha_emision" &&
				(apply["lugar_fecha_emision"] || apply["lugar_emision"] || apply["fecha_emision"]) {
				allowed = true
			}
			if !allowed {
				continue
			}
			if isFrontField(field) {
				if out.Anverso == nil {
					out.Anverso = make(map[string]string)
				}
				out.Anverso[field] = value
			} else {
				if out.Reverso == nil {
					out.Reverso = make(map[string]string)
				}
				out.Reverso[field] = value
			}
		}
	}
	reconcileAIEstadoCivil(&out, req)
	if len(out.Anverso) == 0 && len(out.Reverso) == 0 {
		out.Info.Error = "IA no devolvió campos reconocibles"
		out.Avisos = []string{"IA local no reconoció campos; se conserva el OCR"}
		return out
	}
	var fieldsApplied []string
	for f := range out.Anverso {
		fieldsApplied = append(fieldsApplied, f)
	}
	for f := range out.Reverso {
		fieldsApplied = append(fieldsApplied, f)
	}
	sort.Strings(fieldsApplied)
	out.Info.Campos = fieldsApplied
	return out
}

const (
	motorCompositeRecipe = "campos-todos-v2"
	motorFullRecipe      = "tarjeta-completa-v1"
	motorMaxWidth        = 1400
)

func sourceExpectedFields(src Source) []string {
	if len(src.ExpectedFields) > 0 {
		return src.ExpectedFields
	}
	out := make([]string, 0, len(src.Regions))
	for _, r := range src.Regions {
		out = append(out, r.Field)
	}
	return out
}

func motorImage(img image.Image) image.Image {
	if img == nil {
		return nil
	}
	if img.Bounds().Dx() > motorMaxWidth {
		return imaging.Resize(img, motorMaxWidth, 0, imaging.Lanczos)
	}
	return img
}

func assignFront(side, field string) bool {
	switch side {
	case "anverso":
		return true
	case "reverso":
		return false
	}
	return isFrontField(field)
}

func addParsedAIFields(out *Outcome, parsed map[string]string, side string) {
	for rawField, rawValue := range parsed {
		normalized := normalizeAIField(rawField, rawValue)
		for field, value := range normalized {
			if assignFront(side, field) {
				if out.Anverso == nil {
					out.Anverso = make(map[string]string)
				}
				out.Anverso[field] = value
			} else {
				if out.Reverso == nil {
					out.Reverso = make(map[string]string)
				}
				out.Reverso[field] = value
			}
		}
	}
}

func finishMotorOutcome(out Outcome, start time.Time) Outcome {
	out.Info.DuracionMS = time.Since(start).Milliseconds()
	if len(out.Anverso) == 0 && len(out.Reverso) == 0 {
		out.Info.Error = "IA no devolvió campos reconocibles"
		out.Avisos = append(out.Avisos, "IA local no reconoció campos; se conserva el OCR")
		return out
	}
	var fieldsApplied []string
	for f := range out.Anverso {
		fieldsApplied = append(fieldsApplied, f)
	}
	for f := range out.Reverso {
		fieldsApplied = append(fieldsApplied, f)
	}
	sort.Strings(fieldsApplied)
	out.Info.Campos = fieldsApplied
	return out
}

func canonicalAIField(field string) string {
	switch field {
	case "lugar_emision", "fecha_emision":
		return "lugar_fecha_emision"
	}
	return field
}

func aiOutcomeFieldCount(out Outcome) int {
	seen := make(map[string]bool)
	for _, fields := range []map[string]string{out.Anverso, out.Reverso} {
		for field := range fields {
			seen[canonicalAIField(field)] = true
		}
	}
	return len(seen)
}

func compactInsufficient(out Outcome, expected int) bool {
	return expected <= 0 || aiOutcomeFieldCount(out)*3 < expected*2
}

// runFullCard es el respaldo para fotos de baja calidad o cuando los recortes
// no alcanzan a cubrir los campos esperados. Usa la tarjeta rectificada
// completa de cada lado y valida el texto con el mismo parser estricto.
func runFullCard(ctx context.Context, opts Options, req Request, info Info, sources []Source) Outcome {
	out := Outcome{Info: info}
	out.Info.Receta = motorFullRecipe
	client := NewClient(opts)
	start := time.Now()
	attempts, successes := 0, 0
	var lastErr error
	for _, src := range sources {
		if src.Image == nil {
			continue
		}
		attempts++
		res, err := client.Recognize(ctx, motorImage(src.Image))
		if err != nil {
			lastErr = err
			side := src.Side
			if side == "" {
				side = "cédula"
			}
			out.Avisos = append(out.Avisos, "IA local no pudo leer el "+side+": "+err.Error())
			continue
		}
		if opts.Debugf != nil {
			opts.Debugf("IA motor %s texto=%q", src.Side, res.Text)
		}
		successes++
		out.Info.Ejecutado = true
		out.Info.PromptTokens += res.PromptTokens
		out.Info.EvalTokens += res.EvalTokens
		out.Info.PromptMS += res.PromptDuration / int64(time.Millisecond)
		out.Info.EvalMS += res.EvalDuration / int64(time.Millisecond)
		addParsedAIFields(&out, Parse(res.Text), src.Side)
	}
	out.Info.DuracionMS = time.Since(start).Milliseconds()
	if attempts == 0 {
		out.Info.Error = "no hay imágenes preparadas para el modo motor"
		return out
	}
	if successes == 0 {
		if lastErr != nil {
			out.Info.Error = lastErr.Error()
		} else {
			out.Info.Error = "IA local no respondió"
		}
		return out
	}
	reconcileAIEstadoCivil(&out, req)
	return finishMotorOutcome(out, start)
}

// enhanceMotor usa GLM-OCR como motor principal. Para fotos normales envía una
// sola imagen compacta con los recortes etiquetados de cada campo. Para fotos
// de baja calidad, o si los recortes devuelven muy pocos campos válidos,
// vuelve a la tarjeta completa como respaldo y conserva la validación estricta.
func enhanceMotor(ctx context.Context, opts Options, req Request, info Info) Outcome {
	out := Outcome{Info: info}
	var sources []Source
	lowQuality := false
	for _, src := range req.Sources {
		if src.Image == nil {
			continue
		}
		sources = append(sources, src)
		if src.LowQuality {
			lowQuality = true
		}
	}
	if len(sources) == 0 {
		out.Info.Error = "no hay imágenes preparadas para el modo motor"
		return out
	}
	if lowQuality {
		return runFullCard(ctx, opts, req, info, sources)
	}

	var fields, missing []string
	seen := make(map[string]bool)
	for _, src := range sources {
		have := make(map[string]bool, len(src.Regions))
		for _, r := range src.Regions {
			have[r.Field] = true
		}
		for _, field := range sourceExpectedFields(src) {
			if !have[field] {
				missing = append(missing, field)
				continue
			}
			if !seen[field] {
				seen[field] = true
				fields = append(fields, field)
			}
		}
	}
	if len(missing) > 0 || len(fields) == 0 {
		full := runFullCard(ctx, opts, req, info, sources)
		full.Avisos = append(full.Avisos, "IA por recortes incompleta; se intentó con tarjeta completa")
		return full
	}

	composed, present, err := Compose(sources, fields)
	if err != nil || len(present) != len(fields) {
		full := runFullCard(ctx, opts, req, info, sources)
		full.Avisos = append(full.Avisos, "IA por recortes inválida; se intentó con tarjeta completa")
		return full
	}
	composed = motorImage(composed)

	start := time.Now()
	out.Info.Receta = motorCompositeRecipe
	res, err := NewClient(opts).Recognize(ctx, composed)
	if err != nil {
		out.Info.DuracionMS = time.Since(start).Milliseconds()
		out.Info.Error = err.Error()
		out.Avisos = append(out.Avisos, "IA local no disponible, se conserva el OCR: "+err.Error())
		return out
	}
	if opts.Debugf != nil {
		opts.Debugf("IA motor compuesta texto=%q", res.Text)
	}
	out.Info.Ejecutado = true
	out.Info.PromptTokens = res.PromptTokens
	out.Info.EvalTokens = res.EvalTokens
	out.Info.PromptMS = res.PromptDuration / int64(time.Millisecond)
	out.Info.EvalMS = res.EvalDuration / int64(time.Millisecond)
	addParsedAIFields(&out, Parse(res.Text), "")
	reconcileAIEstadoCivil(&out, req)

	if compactInsufficient(out, len(fields)) {
		full := runFullCard(ctx, opts, req, info, sources)
		full.Avisos = append(full.Avisos, "IA por recortes insuficiente; se usó tarjeta completa")
		return full
	}
	return finishMotorOutcome(out, start)
}
