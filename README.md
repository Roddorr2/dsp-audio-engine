# Audio DSP Engine

Motor de análisis de audio en Go para decodificar archivos WAV PCM de 16 bits,
estimar frecuencias fundamentales y agrupar detecciones consecutivas en notas
musicales. Esta versión alpha es un prototipo del núcleo y de la CLI; el
cumplimiento de todos los objetivos de precisión, rendimiento y memoria sigue
en curso.

## Arquitectura

```text
WAV PCM
  │
  ▼
cmd/dsp-engine (CLI: flags, errores y salida JSON)
  │
  ▼
internal/decoder (RIFF/WAVE → AudioBuffer mono normalizado float32)
  │
  ▼
internal/service (validación de AnalysisConfig y agrupación)
  │
  ├── internal/dsp (Hann/Hamming/Blackman, FFT Radix-2)
  └── domain.PitchDetector
        └── internal/dsp (ventana + FFT + HPS/pico → PitchEstimate)
  │
  ▼
JSON (metadatos, configuración y eventos de nota)
```

La capa de dominio y el DSP no dependen de infraestructura externa. Las
muestras se guardan normalizadas como `float32`; el cálculo espectral convierte
las muestras a `float64`/`complex128`.

## Requisitos

- Go 1.23 o posterior.
- Entrada WAV RIFF/WAVE con PCM lineal de 16 bits little-endian.
- No se requieren dependencias Go externas.

## Compilar y ejecutar

Desde la raíz del repositorio:

```sh
go run ./cmd/dsp-engine analyze \
  --input /ruta/a/tu-audio.wav \
  --method hps \
  --format json
```

Usa una ruta a un WAV PCM de 16 bits; el proyecto no incluye grabaciones de
ejemplo. La CLI valida y decodifica el archivo, lo convierte a mono, analiza
ventanas superpuestas y escribe en `stdout` un JSON con tasa de muestreo,
duración, configuración y eventos detectados. Los errores se informan en
`stderr`; un archivo inexistente o inválido termina con código distinto de
cero.

Opciones disponibles:

```text
--input, --output, --format
--window-size, --hop-size, --window
--method (hps|peak), --harmonics
--min-freq, --max-freq, --min-magnitude, --min-confidence
```

Por ejemplo, para probar el detector de picos con parámetros explícitos:

```sh
go run ./cmd/dsp-engine analyze \
  --input /ruta/a/tu-audio.wav \
  --method peak \
  --window-size 4096 \
  --hop-size 2048 \
  --min-freq 65 \
  --max-freq 2000
```

## Interfaz web

Para probar el motor con una interfaz gráfica local:

```sh
go run ./cmd/dsp-web
```

Abre `http://localhost:8080`, carga un WAV PCM de 16 bits y usa los controles
nativos para reproducirlo mientras exploras la forma de onda y las notas. Los
archivos se analizan en memoria durante la sesión y no se guardan.

## Verificación

```sh
go test ./...
go vet ./...
golangci-lint run
```

Para comprobar la compilación sin CGO:

```sh
CGO_ENABLED=0 go test ./...
```

El detector de carrera se ejecuta por separado, con CGO habilitado:

```sh
go test -race ./...
```

El detector de carrera de Go requiere CGO en las plataformas habituales, por lo
que no se combina con `CGO_ENABLED=0`.

## Estado y documentación

- [Requerimientos funcionales](docs/requirements/functional-requirements.md)
- [Requerimientos no funcionales](docs/requirements/non-functional-requirements.md)
- [Historias de usuario](docs/requirements/user-stories.md)
- [Catálogo completo de pruebas](docs/testing/test-cases.md)
- [Fundamentos DSP](docs/domain/01-dsp-fundamentals.md)
- [Acústica y estimación de tono](docs/domain/02-musical-acoustics.md)

La suite automatizada cubre casos iniciales del decodificador, DSP, servicio y
CLI. Los criterios del catálogo que miden precisión de ±5 cents, rendimiento,
memoria, cobertura y plataformas requieren aún su implementación y/o ejecución
dedicada; pasar las pruebas actuales no certifica por sí solo esos objetivos.
