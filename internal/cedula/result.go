package cedula

// Result es la salida JSON común para anverso y reverso.
type Result struct {
	Lado      string             `json:"lado"`
	Datos     any                `json:"datos"`
	Confianza map[string]float64 `json:"confianza"`
	Avisos    []string           `json:"avisos"`
}

// Anverso contiene los campos extraídos del frente de la cédula.
type Anverso struct {
	Apellidos        string `json:"apellidos,omitempty"`
	Nombres          string `json:"nombres,omitempty"`
	Nacionalidad     string `json:"nacionalidad,omitempty"`
	FechaNacimiento  string `json:"fecha_nacimiento,omitempty"`
	LugarNacimiento  string `json:"lugar_nacimiento,omitempty"`
	Sexo             string `json:"sexo,omitempty"`
	NumeroDocumento  string `json:"numero_documento,omitempty"`
	NumeroCedula     string `json:"numero_cedula,omitempty"`
	FechaVencimiento string `json:"fecha_vencimiento,omitempty"`
	EstadoCivil      string `json:"estado_civil,omitempty"`
	NUI              string `json:"nui,omitempty"`
	NatCan           string `json:"nat_can,omitempty"`
}

// MRZData contiene los campos decodificados de la zona MRZ.
type MRZData struct {
	Documento        string `json:"documento,omitempty"`
	NUI              string `json:"nui,omitempty"`
	FechaNacimiento  string `json:"fecha_nacimiento,omitempty"`
	Sexo             string `json:"sexo,omitempty"`
	FechaVencimiento string `json:"fecha_vencimiento,omitempty"`
	Nacionalidad     string `json:"nacionalidad,omitempty"`
	Apellidos        string `json:"apellidos,omitempty"`
	Nombres          string `json:"nombres,omitempty"`
	// Checks es la cantidad de dígitos verificadores ICAO válidos (0 a 3).
	// Se calcula al parsear la MRZ; 3 indica MRZ válida.
	Checks int `json:"checks,omitempty"`
}

// Reverso contiene los campos extraídos del dorso de la cédula.
type Reverso struct {
	Padre            string   `json:"padre,omitempty"`
	Madre            string   `json:"madre,omitempty"`
	Conyuge          string   `json:"conyuge,omitempty"`
	EstadoCivil      string   `json:"estado_civil,omitempty"`
	LugarEmision     string   `json:"lugar_emision,omitempty"`
	FechaEmision     string   `json:"fecha_emision,omitempty"`
	FechaVencimiento string   `json:"fecha_vencimiento,omitempty"`
	CodigoDactilar   string   `json:"codigo_dactilar,omitempty"`
	TipoSangre       string   `json:"tipo_sangre,omitempty"`
	Donante          string   `json:"donante,omitempty"`
	Instruccion      string   `json:"instruccion,omitempty"`
	Profesion        string   `json:"profesion,omitempty"`
	CodigoBarras     string   `json:"codigo_barras,omitempty"`
	QR               string   `json:"qr,omitempty"`
	MRZ              *MRZData `json:"mrz,omitempty"`
}
