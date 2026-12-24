package cedula

import "strconv"

// ValidateNUI valida un número de cédula/NUI ecuatoriano de 10 dígitos:
// código de provincia válido (01-24 o 30) y dígito verificador módulo 10 con
// coeficientes 2,1,2,1,2,1,2,1,2.
func ValidateNUI(s string) bool {
	if len(s) != 10 {
		return false
	}
	for i := 0; i < 10; i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	prov, err := strconv.Atoi(s[:2])
	if err != nil {
		return false
	}
	if !((prov >= 1 && prov <= 24) || prov == 30) {
		return false
	}
	coeffs := [9]int{2, 1, 2, 1, 2, 1, 2, 1, 2}
	sum := 0
	for i := 0; i < 9; i++ {
		v := int(s[i]-'0') * coeffs[i]
		if v >= 10 {
			v -= 9
		}
		sum += v
	}
	check := (10 - sum%10) % 10
	return int(s[9]-'0') == check
}
