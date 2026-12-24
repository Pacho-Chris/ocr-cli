package decode

import (
	"context"
	"os/exec"
	"strings"
	"time"
)

// External intenta decodificar QR y Code128 usando el binario zbarimg si está
// disponible en PATH. Es un respaldo opcional para imágenes degradadas donde
// gozxing no logra leer el código. Si zbarimg no está instalado devuelve vacío.
func External(path string) Result {
	cli, err := exec.LookPath("zbarimg")
	if err != nil {
		return Result{}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, cli, "-q", path).Output()
	if err != nil && len(out) == 0 {
		return Result{}
	}
	var res Result
	for _, raw := range strings.Split(string(out), "\n") {
		line := strings.TrimSpace(raw)
		switch {
		case strings.HasPrefix(line, "QR-Code:") && res.QR == "":
			res.QR = strings.TrimSpace(strings.TrimPrefix(line, "QR-Code:"))
		case strings.HasPrefix(line, "CODE-128:") && res.Code128 == "":
			res.Code128 = strings.TrimSpace(strings.TrimPrefix(line, "CODE-128:"))
		}
	}
	return res
}
