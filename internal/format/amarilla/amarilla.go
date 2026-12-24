// Package amarilla contiene el perfil de la cédula de ciudadanía anterior
// (denominada popularmente "cédula amarilla").
package amarilla

import (
	"ocr-cli/internal/cedula"
	"ocr-cli/internal/format"
	"ocr-cli/internal/format/clasica"
	"ocr-cli/internal/merge"
)

// Profile describe el diseño de la cédula amarilla.
var Profile = format.Profile{
	ID:    "amarilla",
	Name:  "Cédula de ciudadanía (amarilla)",
	Years: "anterior a 2021",

	// Este diseño no tiene MRZ ni QR; el código de barras está en el anverso y
	// no se usa para completar el contrato.
	HasMRZ:       false,
	HasQR:        false,
	HasCode128:   false,
	ParseAnverso: clasica.ParseAnverso,
	ParseReverso: clasica.ParseReverso,

	AnversoSpecs: []cedula.LabelSpec{
		{Field: "numero_documento", Label: "No.", Inline: true},
		{Field: "numero_documento", Label: "N°", Inline: true},
		{Field: "numero_documento", Label: "Nro.", Inline: true},
		{Field: "apellidos_nombres", Label: "APELLIDOS Y NOMBRES"},
		{Field: "lugar_nacimiento", Label: "LUGAR DE NACIMIENTO"},
		{Field: "fecha_nacimiento", Label: "FECHA DE NACIMIENTO", Inline: true},
		{Field: "nacionalidad", Label: "NACIONALIDAD", Inline: true},
		{Field: "sexo", Label: "SEXO", Inline: true},
		{Field: "estado_civil", Label: "ESTADO CIVIL", Inline: true},
	},

	ReversoSpecs: []cedula.LabelSpec{
		{Field: "padre", Label: "APELLIDOS Y NOMBRES DEL PADRE"},
		{Field: "madre", Label: "APELLIDOS Y NOMBRES DE LA MADRE"},
		{Field: "lugar_fecha_emision", Label: "LUGAR Y FECHA DE EXPEDICIÓN"},
		{Field: "fecha_vencimiento", Label: "FECHA DE EXPIRACIÓN", Inline: true},
		{Field: "codigo_dactilar", Label: "CÓDIGO DACTILAR", Inline: true},
	},

	// El código dactilar puede estar impreso sin etiqueta legible arriba a la
	// derecha; se intenta por recorte además del parser de texto.
	ReversoTemplates: []format.TemplateField{
		{Field: "codigo_dactilar", Kind: "dactilar", Rect: [4]float64{0.68, 0.03, 0.97, 0.15}},
	},

	// Regiones calibradas sobre la tarjeta rectificada para el OCR local.
	AnversoAIRegions: []format.AIRegion{
		{Field: "numero_cedula", Rect: [4]float64{0.700, 0.195, 0.945, 0.265}},
		{Field: "apellidos", Rect: [4]float64{0.355, 0.363, 0.642, 0.407}},
		{Field: "nombres", Rect: [4]float64{0.355, 0.414, 0.545, 0.462}},
		{Field: "lugar_nacimiento", Rect: [4]float64{0.360, 0.515, 0.610, 0.647}},
		{Field: "fecha_nacimiento", Rect: [4]float64{0.600, 0.640, 0.745, 0.700}},
		{Field: "nacionalidad", Rect: [4]float64{0.525, 0.705, 0.715, 0.755}},
		{Field: "sexo", Rect: [4]float64{0.415, 0.765, 0.580, 0.820}},
		{Field: "estado_civil", Rect: [4]float64{0.508, 0.820, 0.630, 0.880}},
	},
	ReversoAIRegions: []format.AIRegion{
		{Field: "instruccion", Rect: [4]float64{0.070, 0.088, 0.225, 0.140}},
		{Field: "padre", Rect: [4]float64{0.070, 0.218, 0.400, 0.268}},
		{Field: "madre", Rect: [4]float64{0.070, 0.315, 0.545, 0.370}},
		{Field: "lugar_fecha_emision", Rect: [4]float64{0.070, 0.415, 0.280, 0.510}},
		{Field: "fecha_vencimiento", Rect: [4]float64{0.070, 0.555, 0.250, 0.610}},
		{Field: "codigo_dactilar", Rect: [4]float64{0.720, 0.070, 0.905, 0.130}},
	},
	AnversoAIFields: []string{
		"numero_cedula", "apellidos", "nombres", "lugar_nacimiento",
		"fecha_nacimiento", "nacionalidad", "sexo", "estado_civil",
	},
	ReversoAIFields: []string{
		"instruccion", "padre", "madre", "lugar_fecha_emision",
		"fecha_vencimiento", "codigo_dactilar",
	},

	// Sin web oficial ni MRZ el estado máximo es parcialmente_verificado,
	// pero no se avisa por fuentes que este formato directamente no tiene.
	Policy: merge.Policy{
		Fields: []merge.FieldRule{
			{Key: "numero_cedula", Critical: true},
			{Key: "apellidos", Critical: true},
			{Key: "nombres", Critical: true},
			{Key: "fecha_nacimiento", Critical: true},
			{Key: "sexo", Critical: true},
			{Key: "nacionalidad"},
			{Key: "lugar_nacimiento"},
			{Key: "estado_civil"},
			{Key: "padre"},
			{Key: "madre"},
			{Key: "lugar_emision"},
			{Key: "fecha_emision"},
			{Key: "fecha_vencimiento"},
			{Key: "codigo_dactilar"},
			{Key: "instruccion"},
		},
		RequireMRZ:     true,
		RequireWeb:     true,
		WarnMissingMRZ: false,
		WarnMissingWeb: false,
	},
}
