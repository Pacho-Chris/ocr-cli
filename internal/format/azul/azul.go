// Package azul contiene el perfil de la cédula de identidad actual
// (denominada popularmente "cédula azul").
package azul

import (
	"ocr-cli/internal/cedula"
	"ocr-cli/internal/format"
	"ocr-cli/internal/merge"
)

// Profile describe el diseño azul vigente desde 2021.
var Profile = format.Profile{
	ID:    "azul",
	Name:  "Cédula de identidad (azul)",
	Years: "2021–presente",

	HasMRZ:     true,
	HasQR:      true,
	HasCode128: true,
	Policy:     merge.DefaultPolicy,

	AnversoSpecs: []cedula.LabelSpec{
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
	},

	ReversoSpecs: []cedula.LabelSpec{
		{Field: "padre", Label: "APELLIDOS Y NOMBRES DEL PADRE"},
		{Field: "madre", Label: "APELLIDOS Y NOMBRES DE LA MADRE"},
		{Field: "estado_civil", Label: "ESTADO CIVIL"},
		{Field: "conyuge", Label: "APELLIDOS Y NOMBRES DEL CÓNYUGE O CONVIVIENTE"},
		{Field: "lugar_fecha_emision", Label: "LUGAR Y FECHA DE EMISIÓN"},
		{Field: "codigo_dactilar", Label: "CÓDIGO DACTILAR"},
		{Field: "tipo_sangre", Label: "TIPO SANGRE", Inline: true},
		{Field: "donante", Label: "DONANTE"},
		{Stop: true, Label: "DIRECTOR GENERAL"},
		{Stop: true, Label: "FIRMA DEL DIRECTOR GENERAL"},
	},

	AnversoTemplates: []format.TemplateField{
		{Field: "apellidos", Kind: "letters", Rect: [4]float64{0.315, 0.178, 0.630, 0.288}, Multi: true},
		{Field: "nombres", Kind: "letters", Rect: [4]float64{0.315, 0.322, 0.660, 0.385}},
		{Field: "nacionalidad", Kind: "nacionalidad", Rect: [4]float64{0.312, 0.442, 0.580, 0.500}},
		{Field: "fecha_nacimiento", Kind: "date", Rect: [4]float64{0.312, 0.545, 0.550, 0.602}},
		{Field: "lugar_nacimiento", Kind: "place", Rect: [4]float64{0.312, 0.648, 0.730, 0.757}, Multi: true},
		{Field: "sexo", Kind: "sex", Rect: [4]float64{0.700, 0.550, 0.900, 0.604}},
		{Field: "numero_documento", Kind: "digits", Rect: [4]float64{0.700, 0.642, 0.890, 0.706}},
		{Field: "fecha_vencimiento", Kind: "date", Rect: [4]float64{0.700, 0.756, 0.890, 0.818}},
		{Field: "nat_can", Kind: "digits", Rect: [4]float64{0.700, 0.880, 0.880, 0.950}},
		{Field: "nui", Kind: "nui", Rect: [4]float64{0.035, 0.862, 0.330, 0.947}},
	},

	ReversoTemplates: []format.TemplateField{
		{Field: "padre", Kind: "letters", Rect: [4]float64{0.085, 0.093, 0.620, 0.173}, BlueFirst: true},
		{Field: "madre", Kind: "letters", Rect: [4]float64{0.085, 0.200, 0.600, 0.290}, BlueFirst: true},
		{Field: "estado_civil", Kind: "civil", Rect: [4]float64{0.090, 0.322, 0.400, 0.380}, BlueFirst: true},
		{Field: "lugar_fecha_emision", Kind: "placeDate", Rect: [4]float64{0.085, 0.545, 0.600, 0.602}, BlueFirst: true},
		{Field: "codigo_dactilar", Kind: "dactilar", Rect: [4]float64{0.740, 0.108, 0.965, 0.165}, BlueFirst: true},
		{Field: "tipo_sangre", Kind: "blood", Rect: [4]float64{0.910, 0.145, 1.000, 0.225}, BlueFirst: true},
		{Field: "donante", Kind: "donor", Rect: [4]float64{0.720, 0.360, 0.940, 0.435}, BlueFirst: true},
	},

	// Recortes de valores para GLM-OCR local. Incluyen un margen sobre el
	// texto impreso y excluyen las etiquetas; ai dibuja sus propias etiquetas.
	AnversoAIRegions: []format.AIRegion{
		{Field: "apellidos", Rect: [4]float64{0.314, 0.197, 0.505, 0.290}},
		{Field: "nombres", Rect: [4]float64{0.314, 0.337, 0.560, 0.392}},
		{Field: "nacionalidad", Rect: [4]float64{0.310, 0.452, 0.500, 0.498}},
		{Field: "fecha_nacimiento", Rect: [4]float64{0.312, 0.550, 0.475, 0.603}},
		{Field: "lugar_nacimiento", Rect: [4]float64{0.310, 0.648, 0.565, 0.755}},
		{Field: "sexo", Rect: [4]float64{0.705, 0.550, 0.860, 0.606}},
		{Field: "numero_documento", Rect: [4]float64{0.700, 0.650, 0.860, 0.710}},
		{Field: "fecha_vencimiento", Rect: [4]float64{0.700, 0.754, 0.900, 0.823}},
		{Field: "nat_can", Rect: [4]float64{0.700, 0.875, 0.840, 0.945}},
		{Field: "nui", Rect: [4]float64{0.035, 0.850, 0.350, 0.947}},
	},
	ReversoAIRegions: []format.AIRegion{
		{Field: "padre", Rect: [4]float64{0.090, 0.115, 0.570, 0.180}},
		{Field: "madre", Rect: [4]float64{0.090, 0.215, 0.570, 0.285}},
		{Field: "estado_civil", Rect: [4]float64{0.095, 0.315, 0.260, 0.375}},
		{Field: "conyuge", Rect: [4]float64{0.090, 0.445, 0.580, 0.520}},
		{Field: "codigo_dactilar", Rect: [4]float64{0.790, 0.115, 0.980, 0.175}},
		{Field: "tipo_sangre", Rect: [4]float64{0.920, 0.175, 0.995, 0.225}},
		{Field: "donante", Rect: [4]float64{0.745, 0.375, 0.910, 0.430}},
		{Field: "lugar_fecha_emision", Rect: [4]float64{0.090, 0.535, 0.570, 0.600}},
	},
}
