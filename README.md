# OCR CLI · Lectura de cédulas ecuatorianas

Herramienta en Go para pasar los datos de una cédula a un formulario o sistema
de gestión. Desde la terminal o una interfaz web local, recibe fotos del
anverso o reverso, corrige la perspectiva y devuelve los campos en JSON.
Si dos fuentes discrepan, indica qué valor eligió y conserva las alternativas
para que una persona pueda revisarlas.

Admite tres formatos: **azul, amarilla y variante de Guayaquil**.
El reconocimiento de texto usa Tesseract o, de forma opcional, GLM-OCR con Ollama.

> **Privacidad:** al procesar el reverso de una cédula azul con un QR oficial
> legible, la herramienta intenta abrir el enlace del Registro Civil. Esta
> consulta sale del equipo. Usa documentos autorizados y revisa las
> [precauciones de uso](#privacidad-y-límites) antes de procesarlos.

## Demostración con datos ficticios

En este [ejemplo de salida](internal/output/testdata/cedula_v1.json), el OCR
confundió la letra `O` con un cero. La respuesta simulada del QR aporta otra
lectura. Así se registra la diferencia dentro de `discrepancias`:

```json
{
  "campo": "nombres",
  "fuente_usada": "qr",
  "valor_usado": "NOMBRES DE EJEMPLO",
  "valores": {
    "ocr": "NOMBRES DE EJEMPL0",
    "mrz": "NOMBRES DE EJEMPLO",
    "qr": "NOMBRES DE EJEMPLO"
  }
}
```

Con Go y las dependencias del módulo instaladas, puedes probar la comparación
de fuentes y el formato de salida sin fotos ni consultas al Registro Civil:

```bash
go test -v ./internal/merge ./internal/output -run 'TestBuildUsaQRYRegistraDiscrepancias|TestEstandarContratoGolden'
```

Estas pruebas usan lecturas simuladas. No miden la precisión del OCR sobre fotografías.

## Cómo funciona

```mermaid
flowchart TD
    A["Fotos desde la terminal o la web"] --> B["Evaluación de calidad y corrección de perspectiva"]
    B --> C["Texto: Tesseract o GLM-OCR"]
    B --> D["Reverso: zona de lectura mecánica y códigos"]
    D -->|QR oficial de cédula azul| E["Consulta externa al Registro Civil"]
    C --> F["Validación y comparación por campo"]
    D --> F
    E --> F
    F --> G["Datos y discrepancias en JSON o texto"]
```

## Privacidad y límites

- Para una demostración, usa los ejemplos sintéticos. Evita publicar fotos,
  enlaces QR, diagnósticos o resultados reales en incidencias, registros o capturas.
- Para leer solo el anverso sin consultar el QR, usa `-lado anverso` con el
  motor `ocr`. Si eliges `ia`, verifica la dirección de Ollama: el servidor
  configurado recibe recortes y, en ciertos casos, la imagen completa.
- Revisa los campos antes de incorporarlos a otro sistema. Una lectura correcta
  del texto no acredita la identidad del titular ni la autenticidad del documento.
- Este proyecto es independiente del Registro Civil del Ecuador.

## Requisitos

- Go (versión indicada en [`go.mod`](go.mod)) con CGO habilitado y compilador C/C++.
- Tesseract instalado (binario, librerías y datos de idioma):

  ```bash
  # Arch / CachyOS
  sudo pacman -S tesseract tesseract-data-spa tesseract-data-eng

  # Debian / Ubuntu
  sudo apt install tesseract-ocr libtesseract-dev libleptonica-dev \
    tesseract-ocr-spa tesseract-ocr-eng
  ```

- Opcional: `zbarimg` (`zbar-tools`) para mejorar QR/códigos en fotos degradadas.
- Opcional: `ocrb.traineddata` para leer la MRZ con la fuente OCR-B.
- Opcional para la consulta web: `playwright-cli` con Chromium.

- Opcional para `-motor ia`: Ollama y el modelo `glm-ocr:latest`.

## Compilar

```bash
go build -o ocr-cli .
```

## Uso principal

```bash
# Anverso y reverso, en ese orden
./ocr-cli -formato azul anverso.jpg reverso.jpg

# IA local como motor principal
./ocr-cli -formato azul -motor ia anverso.jpg reverso.jpg

# Solo un lado
./ocr-cli -formato azul -lado anverso anverso.jpg
./ocr-cli -formato azul -lado reverso reverso.jpg

# Otros formatos
./ocr-cli -formato amarilla anverso.jpg reverso.jpg
./ocr-cli -formato guayaquil anverso.jpg reverso.jpg

# Salida de texto legible o archivo
./ocr-cli -formato azul -salida texto anverso.jpg reverso.jpg
./ocr-cli -formato azul -o resultado.json anverso.jpg reverso.jpg
```

### Opciones

| Flag | Default | Descripción |
| --- | --- | --- |
| `-formato` | obligatorio | `azul`, `amarilla` o `guayaquil`. |
| `-motor` | `ocr` | `ocr` (Tesseract) o `ia` (GLM-OCR local como motor principal). |
| `-lado` | `ambos` | `ambos`, `anverso` o `reverso`. |
| `-salida` | `json` | `json`, `datos`, `detallado` o `texto`. |
| `-o` | — | Archivo de salida con permisos `0600`. |
| `-h`, `-help` | — | Muestra la ayuda. |

Con `-lado ambos` se requieren exactamente **2 imágenes**: la primera es el
anverso y la segunda el reverso. Con `-lado anverso` o `-lado reverso` se pasa
exactamente **1 imagen**.

Si una foto no cumple el control de calidad, el CLI muestra el problema y
pregunta:

```text
¿Continuar de todos modos? [s/N]:
```

No existe una opción `-forzar` en la interfaz normal.

### Fuentes automáticas

No hay flags para activar o desactivar QR, MRZ, Code128 o consulta web:

- En la cédula azul, si el reverso contiene un QR oficial, la consulta al
  Registro Civil se intenta automáticamente.
- Si la consulta web falla o no hay red, se conserva el resultado de OCR/IA y
  se informa el aviso.
- La consulta web y los códigos se omiten cuando se leyó solo el anverso.

### Modo IA local

`-motor ocr` usa Tesseract como motor de texto. `-motor ia` usa GLM-OCR local
como motor principal y conserva Tesseract como validación y respaldo.

La conexión con Ollama se configura por entorno:

```bash
OCR_AI_URL=http://127.0.0.1:11434
OCR_AI_MODEL=glm-ocr:latest
```

Preparación recomendada:

```bash
ollama serve
ollama pull glm-ocr:latest
./ocr-cli ia doctor
```

En condiciones normales la IA recibe una sola imagen compacta con los
recortes etiquetados de los campos del anverso y del reverso. Si la foto es
de baja calidad o los recortes no cubren suficientes campos, el modo IA
reintenta con la tarjeta completa y conserva el resultado solo para campos
validados. Los valores devueltos se validan antes de fusionarse: un estado
civil contaminado, una instrucción con ruido o un número que no supera el
módulo 10 se descartan.

Si Ollama no está disponible, el resultado se conserva mediante Tesseract con
un aviso en el diagnóstico.

### Modos de salida

- `-salida json` (default): contrato público `{version, tipo, datos, discrepancias}`.
- `-salida datos`: `{version, tipo, datos}`.
- `-salida detallado`: incluye `diagnostico` (calidad, procedencia, confianza,
  IA, MRZ y web).
- `-salida texto`: resumen legible con los campos y discrepancias.

El contrato JSON está documentado en [`schema/cedula-v1.schema.json`](schema/cedula-v1.schema.json).

## Utilidades

### Revisar calidad

```bash
./ocr-cli calidad anverso.jpg reverso.jpg
./ocr-cli calidad anverso.jpg -texto
```

Evalúa resolución, nitidez, brillo, exposición y detección de tarjeta sin
ejecutar OCR. Devuelve un JSON propio con `apto`, `estado`, `metricas` y
`problemas`. Códigos de salida: `0` todas aptas, `1` alguna no cumple, `2` uso.

### Recortar y mejorar una foto

```bash
# Recorta la tarjeta, corrige perspectiva y mejora luz/contraste/nitidez
./ocr-cli mejorar anverso.jpg

# Salida específica o varias fotos a un directorio
./ocr-cli mejorar anverso.jpg -o anverso-limpio.png -ancho 1800
./ocr-cli mejorar *.jpg -dir limpios

# Escala de grises o blanco y negro
./ocr-cli mejorar reverso.jpg -gris -o reverso-gris.png
./ocr-cli mejorar anverso.jpg -bn -o anverso-bn.png
```

Otras opciones: `-contraste`, `-calidad`, `-sin-iluminacion`, `-sin-nitidez`,
`-sin-mejora`, `-sin-recorte`, `-forzar`. No ejecuta OCR ni necesita Tesseract.

## Interfaz web local

```bash
./ocr-cli serve                        # http://127.0.0.1:8080
./ocr-cli serve -addr 127.0.0.1:9000   # otro puerto
```

La interfaz web permite elegir formato, lado (`ambos`, `anverso` o `reverso`) y
motor (`ocr` o `ia`), subir las fotos requeridas, revisar la calidad y ajustar
manualmente las esquinas detectadas. Al seleccionar una foto muestra
automáticamente el contorno de las esquinas detectadas. La consulta web por QR
es automática para la cédula azul. Si una foto no cumple el control de calidad,
al extraer se pide confirmación antes de continuar.

## Docker

```bash
# Imagen liviana (sin consulta web)
docker build --target slim -t ocr-cli .

# Imagen completa con Chromium para consulta web
docker build --target full -t ocr-cli-full .
```

Ejemplo con IA local mediante Compose:

```bash
docker compose -f compose.ai.yml up -d ollama
docker compose -f compose.ai.yml exec ollama ollama pull glm-ocr:latest
docker compose -f compose.ai.yml run --rm ocr-cli \
  -formato azul -motor ia /data/cedulasAzules/anverso1.jpg /data/cedulasAzules/reverso1.jpg
```

## Pruebas y soporte

Usa solo datos sintéticos en pruebas, comentarios y ejemplos. Guarda las
fotos de prueba en `cedulas_prueba/` y los resultados en `privado/`
(por ejemplo, `-o privado/resultado.json`, tras crear el directorio).
Ambos directorios están excluidos de Git y del contexto de Docker.

```bash
go test ./...
go vet ./...
```

Comandos de soporte:

```bash
./ocr-cli ia doctor
./ocr-cli benchmark casos.example.json [-motor ocr|ia]
./ocr-cli formatos
```

`benchmark` evalúa el OCR sobre casos locales y genera estadísticas por campo
sin escribir las fotos en el repositorio. Las pruebas de integración con fotos
privadas se ejecutan con `OCR_TEST_PDF=1`.

Para medir el tiempo por cédula azul con las seis parejas de fotos locales,
incluyendo MRZ, QR y Code128, sin consultar al Registro Civil:

```bash
go test ./internal/pipeline -run '^$' -bench '^BenchmarkAzul$' -benchtime=1x
```

La medición continúa aunque la calidad sea baja y omite los casos sin fotos.
No evalúa la exactitud de los campos.

## Estructura

```text
main.go                    CLI: extracción, ayuda y utilidades
internal/ai/               cliente Ollama, composición de recortes, parser y modos IA
internal/card/             detección de tarjeta y homografía
internal/scan/             preparación, preprocesado, OCR, MRZ y códigos
internal/cedula/           parser de cédula y validaciones
internal/format/           perfiles azul, amarilla y guayaquil
internal/merge/            fusión de fuentes y discrepancias
internal/output/           contrato JSON y presentadores
internal/quality/          métricas y control de calidad
internal/web/              interfaz web local
internal/photo/            recorte y mejora de fotos
```

## Licencia

El código original de Christian Pacho se distribuye bajo la [licencia MIT](LICENSE).
Los recursos de terceros conservan sus propias licencias:
[Archivo](internal/web/static/archivo-license.txt),
[Plex](internal/web/static/plex-license.txt) y
[htmx 2.0.4](https://github.com/bigskysoftware/htmx/blob/v2.0.4/LICENSE).
