package cedula

import (
	"strings"
	"unicode"
)

// NormalizeText deja el texto en mayúsculas, sin acentos, separando por un
// espacio todo lo que no sea letra o dígito.
func NormalizeText(s string) string {
	var sb strings.Builder
	lastSpace := true
	for _, r := range s {
		r = foldAccent(r)
		if r == 'º' || r == 'ª' {
			if !lastSpace {
				sb.WriteByte(' ')
				lastSpace = true
			}
			continue
		}
		switch {
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			sb.WriteRune(unicode.ToUpper(r))
			lastSpace = false
		default:
			if !lastSpace {
				sb.WriteByte(' ')
				lastSpace = true
			}
		}
	}
	return strings.TrimSpace(sb.String())
}

// Compact devuelve el texto normalizado sin espacios.
func Compact(s string) string {
	return strings.ReplaceAll(NormalizeText(s), " ", "")
}

func foldAccent(r rune) rune {
	switch r {
	case 'á', 'à', 'ä', 'â', 'ã', 'Á', 'À', 'Ä', 'Â', 'Ã':
		return 'A'
	case 'é', 'è', 'ë', 'ê', 'É', 'È', 'Ë', 'Ê':
		return 'E'
	case 'í', 'ì', 'ï', 'î', 'Í', 'Ì', 'Ï', 'Î':
		return 'I'
	case 'ó', 'ò', 'ö', 'ô', 'õ', 'Ó', 'Ò', 'Ö', 'Ô', 'Õ':
		return 'O'
	case 'ú', 'ù', 'ü', 'û', 'Ú', 'Ù', 'Ü', 'Û':
		return 'U'
	case 'ñ', 'Ñ':
		return 'N'
	case 'ç', 'Ç':
		return 'C'
	}
	return r
}

// labelToken normaliza una palabra para comparar etiquetas: además de
// mayúsculas sin acentos, corrige confusiones típicas dígito→letra.
func labelToken(s string) string {
	norm := Compact(s)
	var sb strings.Builder
	for _, r := range norm {
		switch r {
		case '0':
			sb.WriteByte('O')
		case '1':
			sb.WriteByte('I')
		case '2':
			sb.WriteByte('Z')
		case '3':
			sb.WriteByte('E')
		case '4':
			sb.WriteByte('A')
		case '5':
			sb.WriteByte('S')
		case '6':
			sb.WriteByte('G')
		case '7':
			sb.WriteByte('T')
		case '8':
			sb.WriteByte('B')
		default:
			sb.WriteRune(r)
		}
	}
	return sb.String()
}

// digitsOnly convierte caracteres confundibles a dígitos y descarta el resto.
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
		case r == 'G' || r == 'B':
			sb.WriteByte('8')
		}
	}
	return sb.String()
}

func levenshtein(a, b string) int {
	ar, br := []rune(a), []rune(b)
	if len(ar) == 0 {
		return len(br)
	}
	if len(br) == 0 {
		return len(ar)
	}
	prev := make([]int, len(br)+1)
	curr := make([]int, len(br)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(ar); i++ {
		curr[0] = i
		for j := 1; j <= len(br); j++ {
			cost := 1
			if ar[i-1] == br[j-1] {
				cost = 0
			}
			m := prev[j] + 1
			if curr[j-1]+1 < m {
				m = curr[j-1] + 1
			}
			if prev[j-1]+cost < m {
				m = prev[j-1] + cost
			}
			curr[j] = m
		}
		prev, curr = curr, prev
	}
	return prev[len(br)]
}

func cleanSpaces(s string) string {
	return strings.Join(strings.Fields(s), " ")
}
