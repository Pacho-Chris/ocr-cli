// Package guayaquil contiene el perfil de la cédula de ciudadanía emitida
// por la Corporación Registro Civil de Guayaquil, con chip y MRZ.
package guayaquil

import (
	"ocr-cli/internal/cedula"
	"ocr-cli/internal/format"
	"ocr-cli/internal/format/clasica"
	"ocr-cli/internal/merge"
)

// Profile describe el diseño de la cédula de Guayaquil.
var Profile = format.Profile{
	ID:    "guayaquil",
	Name:  "Cédula de ciudadanía (Guayaquil)",
	Years: "variante Guayaquil",

	HasMRZ:       true,
	HasQR:        false,
	HasCode128:   false,
	ParseAnverso: clasica.ParseAnverso,
	ParseReverso: clasica.ParseReverso,

	AnversoSpecs: []cedula.LabelSpec{
		{Field: "numero_cedula", Label: "NUI", Inline: true},
		{Field: "apellidos_nombres", Label: "APELLIDOS Y NOMBRES"},
		{Field: "lugar_nacimiento", Label: "LUGAR DE NACIMIENTO"},
		{Field: "fecha_nacimiento", Label: "FECHA DE NACIMIENTO", Inline: true},
		{Field: "nacionalidad", Label: "NACIONALIDAD", Inline: true},
		{Field: "sexo", Label: "SEXO", Inline: true},
		{Field: "estado_civil", Label: "ESTADO CIVIL", Inline: true},
	},

	ReversoSpecs: []cedula.LabelSpec{
		{Field: "instruccion", Label: "INSTRUCCIÓN"},
		{Field: "profesion", Label: "PROFESIÓN"},
		{Field: "padre", Label: "APELLIDOS Y NOMBRES DEL PADRE"},
		{Field: "madre", Label: "APELLIDOS Y NOMBRES DE LA MADRE"},
		{Field: "lugar_fecha_emision", Label: "LUGAR Y FECHA DE EXPEDICIÓN"},
		{Field: "fecha_vencimiento", Label: "FECHA DE EXPIRACIÓN", Inline: true},
	},

	// Regiones calibradas sobre la tarjeta rectificada para el OCR local.
	AnversoAIRegions: []format.AIRegion{
		{Field: "numero_cedula", Rect: [4]float64{0.720, 0.200, 0.980, 0.275}},
		{Field: "apellidos", Rect: [4]float64{0.295, 0.330, 0.550, 0.382}},
		{Field: "nombres", Rect: [4]float64{0.295, 0.387, 0.480, 0.442}},
		{Field: "lugar_nacimiento", Rect: [4]float64{0.295, 0.485, 0.600, 0.660}},
		{Field: "fecha_nacimiento", Rect: [4]float64{0.540, 0.672, 0.720, 0.723}},
		{Field: "nacionalidad", Rect: [4]float64{0.465, 0.720, 0.680, 0.765}},
		{Field: "sexo", Rect: [4]float64{0.418, 0.785, 0.550, 0.830}},
		{Field: "estado_civil", Rect: [4]float64{0.455, 0.834, 0.590, 0.880}},
	},
	ReversoAIRegions: []format.AIRegion{
		{Field: "instruccion", Rect: [4]float64{0.045, 0.086, 0.210, 0.140}},
		{Field: "padre", Rect: [4]float64{0.040, 0.195, 0.550, 0.250}},
		{Field: "madre", Rect: [4]float64{0.035, 0.303, 0.490, 0.360}},
		{Field: "lugar_fecha_emision", Rect: [4]float64{0.035, 0.410, 0.220, 0.515}},
		{Field: "fecha_vencimiento", Rect: [4]float64{0.035, 0.575, 0.200, 0.620}},
		{Field: "codigo_dactilar", Rect: [4]float64{0.765, 0.045, 0.900, 0.105}},
	},
	AnversoAIFields: []string{
		"numero_cedula", "apellidos", "nombres", "lugar_nacimiento",
		"fecha_nacimiento", "nacionalidad", "sexo", "estado_civil",
	},
	ReversoAIFields: []string{
		"instruccion", "padre", "madre", "lugar_fecha_emision",
		"fecha_vencimiento", "codigo_dactilar",
	},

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
			{Key: "instruccion"},
		},
		RequireMRZ:     true,
		RequireWeb:     false,
		WarnMissingMRZ: false,
		WarnMissingWeb: false,
	},
}
