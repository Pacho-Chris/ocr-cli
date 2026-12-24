// Package output define el contrato público JSON común de las cédulas y los
// presentadores para los modos estándar, detallado, solo-datos y texto.
package output

import (
	"strings"

	"ocr-cli/internal/merge"
	"ocr-cli/internal/quality"
)

const (
	// Version es la versión del contrato JSON, independiente de la versión del CLI.
	Version = 1
	// TipoCedula identifica documentos de cédula de identidad ecuatoriana.
	TipoCedula = "cedula"
)

// Datos contiene los campos comunes de la cédula. Todas las claves están
// siempre presentes; los datos desconocidos se representan con null.
type Datos struct {
	NumeroCedula     *string `json:"numero_cedula"`
	Nombres          *string `json:"nombres"`
	Apellidos        *string `json:"apellidos"`
	Sexo             *string `json:"sexo"`
	Nacionalidad     *string `json:"nacionalidad"`
	FechaNacimiento  *string `json:"fecha_nacimiento"`
	LugarNacimiento  *string `json:"lugar_nacimiento"`
	EstadoCivil      *string `json:"estado_civil"`
	Padre            *string `json:"padre"`
	Madre            *string `json:"madre"`
	Conyuge          *string `json:"conyuge"`
	LugarEmision     *string `json:"lugar_emision"`
	FechaEmision     *string `json:"fecha_emision"`
	FechaVencimiento *string `json:"fecha_vencimiento"`
	CodigoDactilar   *string `json:"codigo_dactilar"`
	Instruccion      *string `json:"instruccion"`
}

// Discrepancia es una diferencia de valores entre fuentes disponibles.
type Discrepancia struct {
	Campo       string            `json:"campo"`
	FuenteUsada string            `json:"fuente_usada"`
	ValorUsado  string            `json:"valor_usado"`
	Valores     map[string]string `json:"valores"`
}

// Cedula es la salida estándar por defecto.
type Cedula struct {
	Version       int            `json:"version"`
	Tipo          string         `json:"tipo"`
	Datos         Datos          `json:"datos"`
	Discrepancias []Discrepancia `json:"discrepancias"`
}

// SoloDatos es la salida de -salida datos: envelope mínimo sin discrepancias.
type SoloDatos struct {
	Version int    `json:"version"`
	Tipo    string `json:"tipo"`
	Datos   Datos  `json:"datos"`
}

// Detallada es la salida de -salida detallado: contrato estándar más diagnóstico.
type Detallada struct {
	Version       int            `json:"version"`
	Tipo          string         `json:"tipo"`
	Datos         Datos          `json:"datos"`
	Discrepancias []Discrepancia `json:"discrepancias"`
	Diagnostico   Diagnostico    `json:"diagnostico"`
}

// Diagnostico expone información interna útil para depuración y auditoría.
type Diagnostico struct {
	Calidad      map[string]quality.Metrics    `json:"calidad"`
	Procedencia  map[string]string             `json:"procedencia"`
	ConfianzaOCR map[string]map[string]float64 `json:"confianza_ocr,omitempty"`
	Web          *WebDiagnostico               `json:"web"`
	MRZChecks    int                           `json:"mrz_checks"`
	IA           *merge.AIInfo                 `json:"ia,omitempty"`
	Mensajes     []string                      `json:"mensajes"`
}

// WebDiagnostico es el resultado crudo de la consulta web, sin la URL del QR.
type WebDiagnostico struct {
	Consultado bool      `json:"consultado"`
	OK         bool      `json:"ok"`
	Codigo     string    `json:"codigo,omitempty"`
	Error      string    `json:"error,omitempty"`
	Datos      *WebDatos `json:"datos"`
}

// WebDatos son los campos oficiales leídos de la página, con nomenclatura
// unificada y sin la URL ni el booleano redundante de vigencia.
type WebDatos struct {
	Nombres         string `json:"nombres,omitempty"`
	Apellidos       string `json:"apellidos,omitempty"`
	FechaNacimiento string `json:"fecha_nacimiento,omitempty"`
	Condicion       string `json:"condicion,omitempty"`
	LugarEmision    string `json:"lugar_emision,omitempty"`
	FechaEmision    string `json:"fecha_emision,omitempty"`
	Documento       string `json:"documento,omitempty"`
	EstadoDocumento string `json:"estado_documento,omitempty"`
}

// Estandar construye la salida estándar compacta.
func Estandar(r merge.Resultado) Cedula {
	return Cedula{
		Version:       Version,
		Tipo:          TipoCedula,
		Datos:         datosDesde(r.Cedula),
		Discrepancias: discrepanciasDesde(r.Discrepancias),
	}
}

// SoloDatosDe construye el envelope mínimo con solo los datos extraídos.
func SoloDatosDe(r merge.Resultado) SoloDatos {
	return SoloDatos{
		Version: Version,
		Tipo:    TipoCedula,
		Datos:   datosDesde(r.Cedula),
	}
}

// Detallado construye la salida con el contrato estándar más diagnóstico.
func Detallado(r merge.Resultado) Detallada {
	diag := Diagnostico{
		Calidad:      r.Calidad,
		Procedencia:  r.Procedencia,
		ConfianzaOCR: r.ConfianzaOCR,
		MRZChecks:    r.MRZChecks,
		IA:           r.IA,
		Mensajes:     append([]string{}, r.Mensajes...),
	}
	if diag.Calidad == nil {
		diag.Calidad = map[string]quality.Metrics{}
	}
	if diag.Procedencia == nil {
		diag.Procedencia = map[string]string{}
	}
	if diag.Mensajes == nil {
		diag.Mensajes = []string{}
	}
	if r.Web != nil {
		wd := &WebDiagnostico{
			Consultado: r.Web.Consultado,
			OK:         r.Web.OK,
			Codigo:     r.Web.Codigo,
			Error:      r.Web.Error,
		}
		if r.Web.Datos != nil {
			d := r.Web.Datos
			wd.Datos = &WebDatos{
				Nombres:         d.Nombres,
				Apellidos:       d.Apellidos,
				FechaNacimiento: d.FechaNacimiento,
				Condicion:       d.Condicion,
				LugarEmision:    d.LugarExpedicion,
				FechaEmision:    d.FechaExpedicion,
				Documento:       d.Documento,
				EstadoDocumento: d.EstadoDocumento,
			}
		}
		diag.Web = wd
	}
	return Detallada{
		Version:       Version,
		Tipo:          TipoCedula,
		Datos:         datosDesde(r.Cedula),
		Discrepancias: discrepanciasDesde(r.Discrepancias),
		Diagnostico:   diag,
	}
}

func datosDesde(c merge.CedulaFinal) Datos {
	return Datos{
		NumeroCedula:     textoONull(c.NumeroCedula),
		Nombres:          textoONull(c.Nombres),
		Apellidos:        textoONull(c.Apellidos),
		Sexo:             textoONull(c.Sexo),
		Nacionalidad:     textoONull(c.Nacionalidad),
		FechaNacimiento:  textoONull(c.FechaNacimiento),
		LugarNacimiento:  textoONull(c.LugarNacimiento),
		EstadoCivil:      textoONull(c.EstadoCivil),
		Padre:            textoONull(c.Padre),
		Madre:            textoONull(c.Madre),
		Conyuge:          textoONull(c.Conyuge),
		LugarEmision:     textoONull(c.LugarEmision),
		FechaEmision:     textoONull(c.FechaEmision),
		FechaVencimiento: textoONull(c.FechaVencimiento),
		CodigoDactilar:   textoONull(c.CodigoDactilar),
		Instruccion:      textoONull(c.Instruccion),
	}
}

func textoONull(s string) *string {
	if strings.TrimSpace(s) == "" {
		return nil
	}
	v := s
	return &v
}

func discrepanciasDesde(in []merge.Discrepancia) []Discrepancia {
	out := make([]Discrepancia, 0, len(in))
	for _, d := range in {
		valores := make(map[string]string, len(d.Valores))
		for k, v := range d.Valores {
			valores[k] = v
		}
		out = append(out, Discrepancia{
			Campo:       d.Campo,
			FuenteUsada: d.FuenteUsada,
			ValorUsado:  d.ValorUsado,
			Valores:     valores,
		})
	}
	return out
}
