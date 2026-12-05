# Plan de pruebas del motor DSP

Este catálogo cubre el backlog vigente completo: RF-01–RF-18, RNF-01–RNF-08 y
US-01–US-14, incluyendo el adaptador web local (`cmd/dsp-web`).

La inclusión de un caso define un criterio de aceptación; no implica que su
automatización ya esté implementada. Los umbrales se deben probar con datos
deterministas y en las plataformas indicadas, no inferir por inspección del
código.

## EPIC 1: Núcleo DSP y estimación de frecuencia

### US-01 / RF-01–RF-03: Decodificación WAV

| ID | Escenario | Resultado esperado |
|---|---|---|
| WAV-01 | Decodificar WAV RIFF/WAVE PCM mono de 16 bits, little-endian, con tasa y número de muestras conocidos. | Buffer con metadatos correctos, muestras en el rango normalizado y duración consistente con el número de frames. |
| WAV-02 | Decodificar estéreo con pares de muestras distintos, incluidos `-32768` y `32767`. | Un frame mono por frame de entrada; cada muestra es el promedio determinista de todos los canales. No se promedian muestras de frames adyacentes. |
| WAV-03 | Decodificar audio de más de dos canales. | Downmix mono según el promedio aritmético definido por RF-02. |
| WAV-04 | Encontrar chunks RIFF adicionales antes de `fmt ` o `data`, incluyendo chunks de tamaño impar con byte de padding. | Se ignoran chunks desconocidos respetando tamaño, padding y límites RIFF. |
| WAV-05 | Variar tamaño de `fmt ` permitido por WAV PCM, orden de chunks y tamaño del payload. | Se decodifican correctamente los campos requeridos; no se asume que `fmt ` siempre es el primer chunk ni que mida exactamente 16 bytes. |
| WAV-06 | Probar firma RIFF o WAVE incorrecta, formato de audio distinto de PCM, profundidad distinta de 16 bits y cero canales/tasa. | Devuelve el error centinela descriptivo correspondiente; no hay panic ni buffer parcial. |
| WAV-07 | Truncar individualmente la cabecera RIFF, una cabecera de chunk, `fmt `, padding y payload de audio. | Devuelve error tipado de entrada truncada; no hay panic ni audio parcial. |
| WAV-08 | Probar tamaños de chunk que exceden el límite RIFF, overflow de byte rate, `blockAlign` inconsistente y data que termina a mitad de frame. | Rechazo controlado por error tipado. |
| WAV-09 | Comparar muestras normalizadas en los extremos y en cero. | `-32768` produce `-1.0`; `32767` produce un valor menor o igual que `1.0`; cero produce cero. La precisión y tipo numérico corresponden al contrato RF-03. |
| WAV-10 | Ejecutar `FuzzDecodeWAV` sobre bytes aleatorios, cabeceras casi válidas y tamaños corruptos durante al menos 60 segundos. | No hay panic, bloqueo ni consumo descontrolado; cada entrada termina con buffer válido o error controlado. |

### US-02 / RF-12: Generación de señales de referencia

| ID | Escenario | Resultado esperado |
|---|---|---|
| GEN-01 | Generar seno de 440 Hz, 44 100 Hz, 2 s y amplitud 0.8. | Exactamente 88 200 muestras; ninguna excede `[-0.8, 0.8]`; parámetros y duración correctos. |
| GEN-02 | Generar suma armónica de 200 Hz con pesos `[1.0, 0.5, 0.25]`. | Fundamental periódica de 200 Hz, amplitud limitada a `[-1.0, 1.0]` y resultado reproducible. |
| GEN-03 | Generar un barrido chirp con parámetros y semilla fijos. | Frecuencia instantánea sigue la trayectoria especificada y dos ejecuciones producen la misma señal. |
| GEN-04 | Generar ruido blanco con semilla fija y silencio. | Ruido reproducible con estadísticas dentro de la tolerancia definida; silencio contiene solo ceros. |
| GEN-05 | Probar frecuencia, sample rate, duración, amplitud y pesos armónicos inválidos o no finitos. | Rechazo explícito mediante error; no hay panic, overflow ni asignaciones desproporcionadas. |

### US-03 / RF-04: Ventanas

| ID | Escenario | Resultado esperado |
|---|---|---|
| WIN-01 | Aplicar Hann a 1024 muestras de valor 1. | Primer y último coeficiente con error absoluto menor que `1e-6`; centro con valor 1 dentro de tolerancia numérica. |
| WIN-02 | Aplicar Hamming a un vector conocido. | Coeficientes de los extremos y del centro coinciden con `0.54 - 0.46 cos(2πn/(N-1))`. |
| WIN-03 | Aplicar Blackman a un vector conocido. | Coeficientes coinciden con `0.42 - 0.5 cos(2πn/(N-1)) + 0.08 cos(4πn/(N-1))`. |
| WIN-04 | Ejecutar cada ventana con longitudes 0, 1, 2 y un vector normal. | Comportamiento definido y sin NaN, división por cero ni panic. |
| WIN-05 | Seleccionar un tipo de ventana inexistente. | Se devuelve un error de configuración, sin ventana silenciosa por defecto. |

### US-04 / RF-05: FFT Radix-2

| ID | Escenario | Resultado esperado |
|---|---|---|
| FFT-01 | Transformar DC constante de 1024 muestras. | El bin 0 contiene la suma de las muestras; los restantes tienen magnitud menor que `1e-5`. |
| FFT-02 | Transformar impulsos, seno alineado a bin y seno entre bins. | Resultados coinciden con DFT de referencia o solución analítica dentro de tolerancia. |
| FFT-03 | Transformar longitudes válidas `N = 1`, `2`, `1024` y otra potencia de dos. | Transformada in-place correcta; no modifica longitud ni accede fuera del slice. |
| FFT-04 | Transformar longitud 0 o no potencia de dos, por ejemplo 1000. | Devuelve `ErrNonPowerOfTwo` y deja el buffer sin mutar. |
| FFT-05 | Comparar salida con una DFT de referencia para vectores deterministas pequeños. | Error relativo máximo queda dentro de la tolerancia definida; se respeta la convención de signo de la transformada. |

### US-05 / RF-07–RF-08: HPS

| ID | Escenario | Resultado esperado |
|---|---|---|
| HPS-01 | Señal de 110 Hz cuya segunda y tercera armónica tienen mayor energía que la fundamental. | HPS estima 110 Hz con error absoluto no mayor que 2 Hz; no confunde el segundo armónico con la fundamental. |
| HPS-02 | Probar tonos dentro de los extremos del rango configurable y con armónicos presentes/ausentes. | Selecciona solo frecuencias permitidas; el número de armónicos configura el cálculo de forma efectiva. |
| HPS-03 | Pasar espectro nulo, silencio, energía bajo el umbral, longitud insuficiente y parámetros inválidos. | Resultado no válido de confianza cero y estado correspondiente, sin panic. |
| HPS-04 | Medir confianza y estado en seno limpio, señal no periódica, ruido y silencio. | Confianza finita y normalizada en `[0,1]`; estado distingue nota válida, no periódica y silencio. |
| HPS-05 | Comparar la implementación HPS con casos de referencia que incluyan el fundamental ausente. | La frecuencia fundamental se identifica conforme al límite de precisión acordado. |

### US-06 / RF-07–RF-08: Pico con interpolación parabólica

| ID | Escenario | Resultado esperado |
|---|---|---|
| PITCH-01 | Tono de 450 Hz con resolución de bin de aproximadamente 43.06 Hz. | Estimación interpolada difiere menos del 30 % de un bin respecto a 450 Hz. |
| PITCH-02 | Barrer senos puros desde 100 hasta 2000 Hz con amplitud y fase controladas. | Error sistemático máximo de afinación no supera ±5 cents bajo las condiciones de RNF-05. |
| PITCH-03 | Pico en el primer o último bin permitido, pico plano y espectro sin energía. | No se accede fuera de rango; devuelve resultado acotado o estado no válido. |
| PITCH-04 | Variar amplitud sin cambiar frecuencia. | La frecuencia detectada se mantiene dentro de la tolerancia y la magnitud cambia de forma consistente. |
| PITCH-05 | Probar configuraciones `hps` y `peak` mediante el mismo contrato detector. | El servicio puede intercambiar detectores sin lógica dependiente de la implementación. |

## EPIC 2: Configuración, STFT y transcripción

### US-07 / RF-11: Configuración tipada

| ID | Escenario | Resultado esperado |
|---|---|---|
| CFG-01 | Validar `N=2048`, `H=1024`, `fmin=50`, `fmax=4000` y método HPS. | `Validate()` retorna nil cuando los restantes parámetros también son válidos. |
| CFG-02 | Probar ventana 0, negativa, 1 o que no sea potencia de dos. | Error tipado `ErrInvalidWindowSize`; no inicia análisis. |
| CFG-03 | Probar hop 0, negativo y `H > N`. | Error tipado `ErrInvalidHopSize`. |
| CFG-04 | Probar `fmin >= fmax`, frecuencia negativa/cero, NaN e infinito. | Error tipado `ErrInvalidFrequencyRange`. |
| CFG-05 | Probar máximo por encima o igual a Nyquist para la tasa del buffer. | Error de rango antes del procesamiento. |
| CFG-06 | Probar método, ventana y número de armónicos no admitidos. | Error descriptivo; no se sustituye silenciosamente por valores predeterminados. |
| CFG-07 | Probar umbral de magnitud negativo, NaN o infinito. | Rechazo tipado y sin inicio de análisis. |

### US-08 / RF-06 y RF-10: STFT y eficiencia

| ID | Escenario | Resultado esperado |
|---|---|---|
| STFT-01 | Analizar señal con `N` y `H` configurables. | Cada bloque usa exactamente N muestras y el siguiente comienza H muestras después. |
| STFT-02 | Usar `H=2048`, sample rate 44 100 Hz y varios bloques. | Timestamp de cada ventana es exactamente `(k*H)/44100.0` segundos. |
| STFT-03 | Probar señal más corta que N, exactamente N y con longitud no múltiplo de H. | Cero ventanas, una ventana y únicamente ventanas completas, respectivamente; comportamiento documentado para cola incompleta. |
| STFT-04 | Procesar un stream largo con perfil de asignaciones. | Asignaciones temporales por ventana no crecen linealmente con duración; se cumple el objetivo de reutilización definido por RNF-02. |
| STFT-05 | Procesar diez minutos mientras se mide RSS y heap antes, durante y después. | Se cumplen los límites acordados para buffers de trabajo. El audio de entrada completo se mide por separado: no se afirma RSS constante si se conserva todo el WAV en memoria. |
| STFT-06 | Analizar bloques con magnitud menor que el piso de ruido y señales con fluctuaciones espurias. | Se filtran bloques bajo el umbral y la estabilización temporal reduce cambios espurios sin borrar notas válidas. |
| STFT-07 | Probar buffer nil, sample rate/canales no positivos, frames incompletos y muestras NaN/Inf. | Error explícito sin panic ni evento con valores no finitos. |

### US-09 / RF-09–RF-10: Eventos de nota

| ID | Escenario | Resultado esperado |
|---|---|---|
| NOTE-01 | Analizar un segundo de A4 sostenido en 40 ventanas. | Un solo evento A4, MIDI 69, inicio 0 s y duración 1 s dentro de la tolerancia temporal definida. |
| NOTE-02 | Analizar dos tonos de 500 ms separados por 300 ms de silencio. | Dos eventos; el silencio no se agrega a la duración de ninguno. |
| NOTE-03 | Cambiar de una nota a otra y volver a la primera. | Se emite un evento por segmento contiguo, sin unir segmentos no contiguos. |
| NOTE-04 | Probar frecuencias patrón para notas cromáticas, incluidos A4=440 Hz, C4 y C#3. | Nombre de nota y MIDI correctos según afinación temperada; MIDI limitado a `[0,127]`. |
| NOTE-05 | Probar frecuencia menor que 20 Hz, cero, negativa, NaN, infinito y sobre el rango MIDI. | No se emiten nombres/MIDI inválidos; se omite o marca el resultado no válido conforme al contrato. |
| NOTE-06 | Medir duración y frecuencia agregada de ventanas consecutivas de una misma nota. | Inicio, fin y frecuencia resumen coinciden con las ventanas aceptadas; cambio de nota o silencio corta el evento. |
| NOTE-07 | Serializar un evento musical completo. | JSON contiene inicio, duración, frecuencia, nota, MIDI y magnitud/campos de salida acordados. |
| NOTE-08 | Analizar audio por debajo del umbral de ruido y audio con cambio de frecuencia breve. | Los falsos positivos se filtran; cambios que superan los criterios temporales generan segmentación estable. |

## EPIC 3: Benchmarking e interfaces de integración

### US-10 / RF-12–RF-13: Métricas y benchmarks

| ID | Escenario | Resultado esperado |
|---|---|---|
| BENCH-01 | Ejecutar dataset determinista de 50 tonos entre 80 y 1000 Hz con ground truth. | Reporta MAE en Hz, desviación en cents, percentil 95, porcentaje de acierto y número de casos evaluados. |
| BENCH-02 | Evaluar HPS y detector de picos con el mismo conjunto de señales. | Reporte permite comparar ambos detectores sobre entradas idénticas. |
| BENCH-03 | Mezclar tonos con ruido blanco a SNR de 10 dB, con semilla fija. | Reporta tasa de aciertos frente al caso limpio y el umbral de acierto aplicado. |
| BENCH-04 | Ejecutar `go test -bench=. -benchmem`. | Se registran duración, `ns/op`, `B/op` y `allocs/op`; no hay regresión respecto al baseline acordado. |
| BENCH-05 | Ejecutar benchmark repetidas veces con la misma versión y entorno. | Dataset, parámetros y semilla son reproducibles; el reporte identifica plataforma y configuración. |

### US-11 / RF-14: CLI

| ID | Escenario | Resultado esperado |
|---|---|---|
| CLI-01 | Ejecutar `dsp-engine analyze --input ./testdata/piano_c4.wav --method hps --format json`. | Código 0 y JSON válido en stdout con eventos y metadatos/configuración aplicada. |
| CLI-02 | Ejecutar con WAV inexistente o sin permisos de lectura. | Código 1, mensaje útil en stderr y stdout sin JSON de éxito. |
| CLI-03 | Ejecutar con WAV corrupto o formato no soportado. | Código 1 y error de decodificación en stderr; no hay panic. |
| CLI-04 | Variar `--window-size`, `--hop-size`, `--method`, `--min-freq` y `--max-freq`. | Cada flag modifica la configuración reportada y el análisis; entradas inválidas se rechazan. |
| CLI-05 | Omitir input, usar formato no soportado, método inválido o flag desconocida. | Código no cero, ayuda/error en stderr y ningún resultado de éxito por stdout. |
| CLI-06 | Escribir resultado con `--output` a ruta válida, existente y no escribible. | Archivo contiene JSON válido; errores de creación/escritura/cierre se reportan y retornan código no cero. |
| CLI-07 | Analizar archivo vacío o más corto que una ventana. | JSON válido con eventos vacíos o error definido por contrato; salida no ambigua y sin panic. |

## EPIC 4: Interfaz Web de Monitoreo y Experimentación (`cmd/dsp-web`)

### US-12–US-14 / RF-15–RF-18: Adaptador Web UI

| ID | Escenario | Resultado esperado |
|---|---|---|
| WEB-01 | Solicitar `GET /` y activos estáticos `/static/style.css` y `/static/app.js`. | Responde `200 OK` con el HTML/CSS/JS embebidos y cabeceras `Content-Type` correctas. |
| WEB-02 | Subir un WAV PCM de 16 bits válido a `POST /api/analyze`. | Responde `200 OK`, `Cache-Control: no-store`, forma de onda reducida, metadatos y `NoteEvent`s correctos sin guardar el archivo en disco. |
| WEB-03 | Enviar método HTTP no permitido, extensión distinta de `.wav`, WAV corrupto o carga > 32 MB. | Responde con `405`, `415`, `422` o `413` y JSON de error estructurado sin panic. |
| WEB-04 | Solicitar síntesis de seno, serie armónica, chirp o señal con ruido SNR vía `POST /api/generate`. | Genera la señal vía `internal/generator`, la analiza y devuelve audio WAV reproducible, forma de onda y eventos consistentes; rechaza parámetros inválidos con error HTTP controlado. |
| WEB-05 | Enviar parámetros `AnalysisConfig` personalizados (método, ventana, rango frecuencial, filtro temporal) a `POST /api/analyze` o `POST /api/generate`. | Se aplican en el análisis y los valores inválidos son rechazados mediante `AnalysisConfig.Validate()`. |
| WEB-06 | Ejecutar evaluación determinista (50 tonos, HPS vs. Peak armónico o 10 dB SNR) vía `POST /api/benchmark`. | Devuelve reporte JSON reproducible de `internal/benchmark` con `mae_hz`, `mean_abs_cents`, `p95_abs_cents`, `hit_rate` y metadatos de plataforma. |

## Verificaciones transversales de RNF y Definition of Done

| ID | Requisito | Procedimiento y criterio de aceptación |
|---|---|---|
| NFR-01 | RNF-01 rendimiento | En x86_64 y ARM64, medir en un solo hilo el pipeline completo sobre WAV de 60 s. Debe terminar en ≤12 s (≥5x tiempo real); registrar hardware, Go, configuración y comando. |
| NFR-02 | RNF-02 memoria | Medir asignaciones y RSS/heap en STFT de duración creciente. Separar memoria del audio retenido de los buffers temporales; verificar que las asignaciones del ciclo por ventanas no crezcan con el número de ventanas. |
| NFR-03 | RNF-03 arquitectura | Revisar imports de `internal/domain` e `internal/dsp`: solo biblioteca estándar permitida; no JSON, codec ni infraestructura. Añadir comprobación automatizada si se incorpora tooling. |
| NFR-04 | RNF-04 portabilidad | Compilar con `CGO_ENABLED=0` para Linux amd64/arm64, macOS arm64 y Windows amd64. Ejecutar tests nativos cuando haya runners; registrar compilación y plataforma. |
| NFR-05 | RNF-05 precisión | Ejecutar barrido de senos limpios de 100–2000 Hz y computar cents con `1200*log2(f_detectada/f_real)`. Ninguna desviación sistemática debe superar ±5 cents bajo el protocolo fijado. |
| NFR-06 | RNF-06 robustez | Ejecutar corpus de WAV truncados/corruptos, muestras no finitas y ataques súbitos, junto con fuzzing. Resultado: error centinela, estado no válido o resultado definido; nunca panic. |
| NFR-07 | RNF-07 cobertura | Ejecutar `go test -coverprofile=coverage.out ./...` y comprobar por paquete que `domain`, `dsp` y `decoder` alcanzan al menos 85 %. Complementar con pruebas analíticas y fuzz de decoder. |
| NFR-08 | RNF-08 mantenibilidad | Ejecutar `gofmt`, `go vet ./...` y `golangci-lint run`; cero advertencias. Verificar GoDoc y complejidad documentada en funciones matemáticas exportadas. |
| DOD-01 | DoD formato y pruebas | `gofmt` y suite `go test ./...` pasan en entorno limpio. |
| DOD-02 | DoD concurrencia | `go test -race ./...` finaliza sin carreras. |
| DOD-03 | DoD rendimiento | `go test -bench=. -benchmem` produce resultados reproducibles y no evidencia asignaciones/retenciones no esperadas. |
| DOD-04 | DoD documentación | Decisiones matemáticas, convenciones de unidades, rangos, errores y complejidad están documentados y corresponden al comportamiento probado. |

## Trazabilidad de requerimientos

| Requerimiento | Casos |
|---|---|
| RF-01–RF-03 | WAV-01–WAV-09 |
| RF-04 | WIN-01–WIN-05 |
| RF-05 | FFT-01–FFT-05 |
| RF-06 | STFT-01–STFT-05 |
| RF-07–RF-08 | HPS-01–HPS-05, PITCH-01–PITCH-05 |
| RF-09 | NOTE-04–NOTE-07 |
| RF-10 | STFT-06, NOTE-08 |
| RF-11 | CFG-01–CFG-07 |
| RF-12 | GEN-01–GEN-05, BENCH-01–BENCH-03 |
| RF-13 | BENCH-01–BENCH-05 |
| RF-14 | CLI-01–CLI-07 |
| RF-15–RF-18 | WEB-01–WEB-06 |
| US-01–US-14 | WAV, GEN, WIN, FFT, HPS, PITCH, CFG, STFT, NOTE, BENCH, CLI y WEB |
| RNF-01–RNF-08 | NFR-01–NFR-08 |
