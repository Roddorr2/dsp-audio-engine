# Audio DSP Engine

Motor de análisis de audio en Go sin dependencias externas para decodificar
archivos WAV PCM de 16 bits, estimar frecuencias fundamentales (HPS e
interpolación parabólica de picos), estabilizar eventos musicales con STFT de
asignaciones $O(1)$ y evaluar precisión con señales sintéticas deterministas.

## Arquitectura

```text
WAV PCM / Señal Sintética (internal/generator)
  │
  ├── cmd/dsp-engine  (CLI: flags, errores y salida JSON)
  ├── cmd/dsp-web     (Monitor web local: WAV, Synth, Config y Benchmark)
  └── internal/benchmark (Métricas MAE/cents/P95/SNR y benchmarks Go)
        │
        ▼
  internal/decoder    (RIFF/WAVE → AudioBuffer mono normalizado float32)
        │
        ▼
  internal/service    (AnalysisConfig, STFT, filtro temporal y agrupación)
        │
        ├── internal/dsp (Hann/Hamming/Blackman, FFT Radix-2, sync.Pool)
        └── domain.PitchDetector
              └── internal/dsp (HPSDetector / PeakDetector → PitchEstimate)
```

`internal/domain` e `internal/dsp` dependen únicamente de la biblioteca estándar
de Go (verificado automáticamente en pruebas de arquitectura). Las muestras se
almacenan normalizadas como `float32` y se promueven a `float64`/`complex128`
en los cálculos espectrales usando buffers reutilizados mediante `sync.Pool`.

## Requisitos

- Go 1.23 o posterior.
- Entrada WAV RIFF/WAVE con PCM lineal de 16 bits little-endian.
- Cero dependencias Go externas (`CGO_ENABLED=0` soportado en Linux, macOS y Windows).

## CLI (`cmd/dsp-engine`)

Desde la raíz del repositorio:

```sh
go run ./cmd/dsp-engine analyze \
  --input /ruta/a/tu-audio.wav \
  --method hps \
  --format json
```

Opciones disponibles:

```text
--input, --output, --format
--window-size, --hop-size, --window (hann|hamming|blackman)
--method (hps|peak), --harmonics
--min-freq, --max-freq, --min-magnitude, --min-confidence
--min-note-frames, --max-gap-frames
```

Ejemplo con detector de picos y parámetros explícitos:

```sh
go run ./cmd/dsp-engine analyze \
  --input /ruta/a/tu-audio.wav \
  --method peak \
  --window-size 4096 \
  --hop-size 2048 \
  --min-freq 65 \
  --max-freq 2000 \
  --min-note-frames 2 \
  --max-gap-frames 1
```

## Monitor web local (`cmd/dsp-web`)

```sh
go run ./cmd/dsp-web
```

Abre `http://localhost:8080` para:

- Cargar y reproducir archivos WAV PCM de 16 bits en memoria visualizando forma de onda, piano roll y telemetría de tono/confianza.
- **SYNTH:** sintetizar y reproducir señales de referencia en memoria (seno, serie armónica, barrido *chirp*, ruido blanco y mezcla SNR) sin necesitar grabaciones locales.
- **CONFIG:** ajustar método, ventana, tamaño de ventana/salto, rango frecuencial y filtro temporal y re-analizar al instante.
- **BENCH:** ejecutar suites deterministas de `internal/benchmark` comparando HPS vs. Peak y robustez ante ruido.

## Verificación y benchmarks

```sh
gofmt -l .
go vet ./...
golangci-lint run
go test -race -cover ./...
CGO_ENABLED=0 go test ./...
go test -run=^$ -bench=. -benchmem ./internal/benchmark
go test -fuzz=FuzzDecodeWAV -fuzztime=60s ./internal/decoder
```

### Resultados verificados (`darwin/arm64`, Apple M1 Pro)

- **Precisión (`RNF-05`):** barrido limpio `100–2000 Hz` con `PeakDetector`: máx. `2.98 cents` (`N=4096`) y `1.39 cents` (`N=8192`), dentro de `±5 cents`.
- **Rendimiento (`RNF-01`):** `60 s` de audio `44.1 kHz` en un hilo en `~120 ms` (`~500x` tiempo real; objetivo `≥ 5x`).
- **Memoria (`RNF-02`):** `0 allocs/op` por ventana en `PeakDetector`/`HPSDetector` y asignaciones $O(1)$ constantes al escalar duración (`2 allocs/op` tanto en `5 s` como en `20 s`).
- **Cobertura (`RNF-07`):** `domain 100%`, `decoder 97.7%`, `service 94.8%`, `generator 92.4%`, `dsp 90.6%`, `benchmark 89.4%`, `cmd/dsp-engine 87.5%`.
- **CI (`.github/workflows/ci.yml`):** automatiza `gofmt`, `go vet`, `golangci-lint`, `-race`, puerta de cobertura `≥ 85%`, matriz `CGO_ENABLED=0` (Linux/macOS/Windows), benchmarks y fuzzing del decodificador WAV.

## Documentación

- [Requerimientos funcionales](docs/requirements/functional-requirements.md)
- [Requerimientos no funcionales](docs/requirements/non-functional-requirements.md)
- [Historias de usuario](docs/requirements/user-stories.md)
- [Catálogo completo de pruebas](docs/testing/test-cases.md)
- [Fundamentos DSP](docs/domain/01-dsp-fundamentals.md)
- [Acústica y estimación de tono](docs/domain/02-musical-acoustics.md)
