# Product Backlog: User Stories y Criterios de Aceptación (Scrum)

## EPIC 1: Núcleo DSP y Estimación de Frecuencia Fundamental

### US-01: Decodificación Robusta de Archivos WAV
* **Como:** Desarrollador que utiliza el motor DSP  
* **Quiero:** Decodificar archivos de audio en formato RIFF/WAV estándar de 16 bits sin usar librerías de C  
* **Para:** Obtener un buffer normalizado de muestras en memoria de forma portable y segura  

#### Criterios de Aceptación (Gherkin)
* **Escenario 1: Archivo WAV estéreo válido**
  * **Dado** un stream WAV de 2 canales, 44100 Hz y 16 bits PCM lineal,
  * **Cuando** se invoca `decoder.DecodeWAV(reader)`,
  * **Entonces** retorna un puntero a `AudioBuffer` con `SampleRate = 44100`, `Channels = 1` (tras downmix), muestras normalizadas en $[-1.0, 1.0]$ y ningún error devuelto.
* **Escenario 2: Cabecera truncada o archivo malformado**
  * **Dado** un stream con bytes incompletos o identificadores que no correspondan a "RIFF" / "WAVE",
  * **Cuando** se invoca `decoder.DecodeWAV(reader)`,
  * **Entonces** el sistema retorna `ErrInvalidHeader` de forma limpia y la aplicación no hace panic.
* **Escenario 3: Prueba de Fuzzing**
  * **Dado** un target de prueba `FuzzDecodeWAV`,
  * **Cuando** se ejecuta durante 60 segundos con entradas aleatorias,
  * **Entonces** el 100% de las fallas deben corresponder a errores controlados devueltos por el paquete.

---

### US-02: Generación Sintética de Señales de Referencia
* **Como:** Investigador o ingeniero de pruebas  
* **Quiero:** Generar señales digitales sintéticas puras y combinadas en código  
* **Para:** Verificar la exactitud matemática de los algoritmos sin depender de grabaciones externas variables  

#### Criterios de Aceptación (Gherkin)
* **Escenario 1: Síntesis de onda senoidal de frecuencia exacta**
  * **Dado** una frecuencia de 440.0 Hz, una tasa de muestreo de 44100 Hz y una duración de 2.0 segundos,
  * **Cuando** se llama al método `generator.SineWave(440.0, 44100, 2.0, 0.8)`,
  * **Entonces** retorna un `AudioBuffer` de 88200 muestras, donde ningún valor sobrepasa $[-0.8, 0.8]$.
* **Escenario 2: Síntesis con armónicos controlados**
  * **Dado** un tono base de 200 Hz y una lista de pesos armónicos $[1.0, 0.5, 0.25]$,
  * **Cuando** se sintetiza la onda periódica,
  * **Entonces** la señal resultante presenta la periodicidad del tono fundamental sin saturación ($\vert{}\text{amplitud}\vert{} \le 1.0$).

---

### US-03: Implementación de Ventaneo Matemático
* **Como:** Desarrollador del motor DSP  
* **Quiero:** Aplicar ventanas de Hann, Hamming y Blackman sobre bloques de muestras  
* **Para:** Minimizar el ensanchamiento espectral (*spectral leakage*) antes de calcular la FFT  

#### Criterios de Aceptación (Gherkin)
* **Escenario 1: Propiedades de frontera de la ventana de Hann**
  * **Dado** un bloque de muestras idénticas a $1.0$ de longitud $N = 1024$,
  * **Cuando** se procesa con la función `dsp.ApplyWindow(samples, dsp.WindowHann)`,
  * **Entonces** la muestra inicial $w[0]$ y final $w[N-1]$ deben ser numéricamente próximas a cero ($< 10^{-6}$), y el valor central $w[N/2]$ debe ser $1.0$.
* **Escenario 2: Selección de ventana configurable**
  * **Dado** un parámetro `WindowType` establecido en `WindowBlackman`,
  * **Cuando** se invoca el cálculo sobre el vector de entrada,
  * **Entonces** se aplican los coeficientes de atenuación exactos ($\alpha_0=0.42, \alpha_1=0.5, \alpha_2=0.08$).

---

### US-04: Implementación de FFT Radix-2 Optimizada
* **Como:** Desarrollador del motor DSP  
* **Quiero:** Computar la Transformada Rápida de Fourier mediante Cooley-Tukey Radix-2  
* **Para:** Convertir un bloque de audio del dominio temporal al dominio frecuencial con complejidad $O(N \log N)$  

#### Criterios de Aceptación (Gherkin)
* **Escenario 1: Transformación de una señal continua constante (DC)**
  * **Dado** un buffer de $N = 1024$ muestras con valor constante $1.0$,
  * **Cuando** se ejecuta `dsp.FFT(buffer)`,
  * **Entonces** el bin 0 contiene la energía total y los bins $1$ a $1023$ tienen magnitud cercana a cero ($< 10^{-5}$).
* **Escenario 2: Rechazo de dimensiones incompatibles**
  * **Dado** un slice cuya longitud no sea una potencia exacta de dos (ej. $N = 1000$),
  * **Cuando** se intenta invocar `dsp.FFT(buffer)`,
  * **Entonces** la función retorna un error `ErrNonPowerOfTwo` sin mutar el buffer.

---

### US-05: Estimador de Pitch por Harmonic Product Spectrum (HPS)
* **Como:** Desarrollador de herramientas musicales  
* **Quiero:** Detectar la frecuencia fundamental mediante HPS con número de armónicos configurable  
* **Para:** Identificar la nota interpretada por instrumentos ricos en armónicos (guitarras, pianos)  

#### Criterios de Aceptación (Gherkin)
* **Escenario 1: Tono con presencia marcada de armónicos**
  * **Dado** un espectro correspondiente a un tono de 110.0 Hz (A2) con segundo y tercer armónico de mayor energía que la fundamental,
  * **Cuando** se procesa con `DetectPitchHPS(spectrum, sampleRate, 3)`,
  * **Entonces** la frecuencia identificada es $110.0 \pm 2.0\text{ Hz}$ en lugar de caer en el segundo armónico (220 Hz).
* **Escenario 2: Silencio o ruido de baja energía**
  * **Dado** un espectro cuya energía promedio cae por debajo del umbral de detección,
  * **Cuando** se procesa con `DetectPitchHPS`,
  * **Entonces** el método retorna un indicador de confianza igual a $0.0$ y el estado `StatusUnvoiced`.

---

### US-06: Estimador de Pitch por Interpolación de Picos
* **Como:** Investigador de DSP  
* **Quiero:** Refinar la ubicación del pico espectral mediante ajuste parabólico inter-bin  
* **Para:** Superar la limitación física de resolución espectral ($\Delta f = \text{SampleRate} / N$)  

#### Criterios de Aceptación (Gherkin)
* **Escenario 1: Tono ubicado entre dos bins discretos**
  * **Dado** una FFT con resolución de $43.06\text{ Hz}$ por bin y una señal de entrada exacta de $450.0\text{ Hz}$,
  * **Cuando** se aplica interpolación parabólica sobre los tres bins contiguos al pico local,
  * **Entonces** la frecuencia estimada se aproxima a los $450.0\text{ Hz}$ con un error menor al $30\%$ del ancho de un bin discreto.

---

## EPIC 2: Pipeline de Configuración y Transcripción Monofónica

### US-07: Configuración Tipada y Validación Previa
* **Como:** Desarrollador que integra el motor  
* **Quiero:** Pasar una estructura `AnalysisConfig` explícita con validación preventiva  
* **Para:** Garantizar que los cálculos no fallen a mitad de procesamiento por parámetros ilógicos  

#### Criterios de Aceptación (Gherkin)
* **Escenario 1: Configuración válida y consistente**
  * **Dado** un struct con `WindowSize: 2048`, `HopSize: 1024`, `MinFreq: 50.0`, `MaxFreq: 4000.0` y `Method: "HPS"`,
  * **Cuando** se ejecuta `config.Validate()`,
  * **Entonces** retorna `nil` y permite la creación del servicio analizador.
* **Escenario 2: Rango frecuencial inconsistente**
  * **Dado** un struct con `MinFreq: 1000.0` y `MaxFreq: 500.0`,
  * **Cuando** se ejecuta `config.Validate()`,
  * **Entonces** retorna `ErrInvalidFrequencyRange` indicando la discrepancia.

---

### US-08: Orquestación STFT con Reutilización de Buffers
* **Como:** Arquitecto de software  
* **Quiero:** Que el motor aplique STFT reutilizando slices mediante `sync.Pool`  
* **Para:** Eliminar la presión innecesaria sobre el Garbage Collector de Go en archivos largos  

#### Criterios de Aceptación (Gherkin)
* **Escenario 1: Análisis por bloques de un flujo largo**
  * **Dado** un `AudioBuffer` de 10 minutos de duración,
  * **Cuando** se procesa mediante `service.AnalyzeStream`,
  * **Entonces** el consumo de memoria residente (RSS) se mantiene plano durante toda la ejecución.
* **Escenario 2: Coincidencia temporal estricta**
  * **Dado** un hop size $H = 2048$ a $44100\text{ Hz}$,
  * **Cuando** se emiten los resultados temporales,
  * **Entonces** cada ventana $k$ debe tener asignado exactamente el timestamp $t_k = (k \cdot H) / 44100.0\text{ s}$.

---

### US-09: Segmentación y Mapeo a Eventos de Nota Musical
* **Como:** Músico o desarrollador de transcripción  
* **Quiero:** Agrupar bloques contiguos con frecuencias similares en eventos discretos de notas  
* **Para:** Obtener una representación musical limpia compuesta de nota, inicio, duración y velocidad  

#### Criterios de Aceptación (Gherkin)
* **Escenario 1: Tono continuo y sostenido**
  * **Dado** una señal de 1 segundo compuesta enteramente por un tono A4 (440 Hz),
  * **Cuando** el segmentador temporal procesa los 40 bloques resultantes,
  * **Entonces** genera un **único** `NoteEvent` con `NoteName: "A4"`, `StartTime: 0.0s`, `Duration: 1.0s` en lugar de 40 eventos fragmentados.
* **Escenario 2: Detección de silencios intermedios**
  * **Dado** un tono de 500ms seguido de 300ms de silencio y otro tono de 500ms,
  * **Cuando** se realiza la segmentación,
  * **Entonces** el sistema emite dos `NoteEvent` separados delimitando correctamente la ventana de silencio.

---

## EPIC 3: Harness de Benchmarking e Interfaces de Integración

### US-10: Suite de Métricas Analíticas y Benchmarking
* **Como:** Ingeniero evaluador de algoritmos  
* **Quiero:** Ejecutar una batería de pruebas de exactitud y consumo sobre señales de referencia conocidas  
* **Para:** Comparar objetivamente el desempeño de HPS vs. otros estimadores con datos reproducibles  

#### Criterios de Aceptación (Gherkin)
* **Escenario 1: Medición de desviación en cents**
  * **Dado** un dataset de 50 tonos puros entre 80 Hz y 1000 Hz,
  * **Cuando** se ejecuta el benchmark del estimador,
  * **Entonces** se genera un reporte estructurado que incluye el error medio y percentil 95 en cents, allocs/op y tiempo medio por ventana ($\mu\text{s/op}$).
* **Escenario 2: Comportamiento ante ruido gaussiano**
  * **Dado** un tono de referencia mezclado con ruido blanco con relación señal-ruido (SNR) de 10 dB,
  * **Cuando** se ejecuta la evaluación,
  * **Entonces** el reporte indica la tasa porcentual de aciertos frente a la señal limpia.

---

### US-11: Interfaz de Línea de Comandos (CLI) con Salida JSON
* **Como:** Usuario técnico en terminal  
* **Quiero:** Ejecutar el analizador especificando parámetros de entrada y ruta de salida  
* **Para:** Integrar fácilmente el motor en pipelines bash y evaluar archivos WAV locales  

#### Criterios de Aceptación (Gherkin)
* **Escenario 1: Ejecución completa desde terminal**
  * **Dado** un archivo de audio `./testdata/piano_c4.wav`,
  * **Cuando** se ejecuta:  
    `dsp-engine analyze --input ./testdata/piano_c4.wav --method hps --format json`,
  * **Entonces** el comando finaliza con código de salida `0` e imprime en `stdout` un JSON válido que contiene el array de `NoteEvent` y los metadatos de configuración aplicados.
* **Escenario 2: Archivo inexistente o no legible**
  * **Dado** una ruta hacia un archivo que no existe,
  * **Cuando** se lanza el comando `dsp-engine analyze`,
  * **Entonces** imprime el mensaje de error correspondiente en `stderr` y finaliza con código de salida `1`.

---

## EPIC 4: Interfaz Web de Monitoreo y Experimentación (`cmd/dsp-web`)

### US-12: Monitor Web de Forma de Onda y Piano Roll (RF-15)
* **Como:** Músico o investigador que evalúa grabaciones locales  
* **Quiero:** Cargar un archivo WAV PCM de 16 bits en una interfaz web local y reproducirlo junto a su forma de onda y piano roll  
* **Para:** Inspeccionar visualmente las notas detectadas, su frecuencia, MIDI y confianza en tiempo real sin guardar archivos en disco  

#### Criterios de Aceptación (Gherkin)
* **Escenario 1: Carga y análisis exitoso en memoria**
  * **Dado** un archivo WAV PCM de 16 bits válido menor al límite configurado (32 MB),
  * **Cuando** se sube mediante `POST /api/analyze`,
  * **Entonces** el servidor responde `200 OK` con `Cache-Control: no-store`, metadatos, puntos de forma de onda y `NoteEvent`s sin persistir el archivo en disco.
* **Escenario 2: Rechazo de formato o tamaño inválido**
  * **Dado** un archivo que no es `.wav`, está corrupto o excede 32 MB,
  * **Cuando** se envía a `POST /api/analyze`,
  * **Entonces** el servidor responde con código HTTP `415`, `422` o `413` y un JSON de error claro en la interfaz.

---

### US-13: Generador de Señales Sintéticas y Configuración en UI (RF-16, RF-18)
* **Como:** Ingeniero de DSP que prueba el motor en el navegador  
* **Quiero:** Sintetizar señales de referencia (seno, serie armónica, *chirp* o tono con ruido SNR) y elegir los parámetros de análisis (`method`, `window`, `window_size`, `hop_size`, filtro temporal) desde la interfaz web  
* **Para:** Verificar y escuchar el comportamiento del detector inmediatamente sin depender de archivos WAV externos  

#### Criterios de Aceptación (Gherkin)
* **Escenario 1: Síntesis y visualización inmediata**
  * **Dado** una solicitud válida a `POST /api/generate` (ej. seno o serie armónica de 440 Hz),
  * **Cuando** el servidor sintetiza la señal con `internal/generator` y la analiza con `service.AudioService`,
  * **Entonces** retorna audio WAV reproducible en memoria junto con la forma de onda y los `NoteEvent`s detectados para renderizarlos en el monitor.
* **Escenario 2: Configuración inválida en UI**
  * **Dado** parámetros de análisis inconsistentes (ej. `min_freq >= max_freq` o ventana no potencia de dos),
  * **Cuando** se envían al endpoint HTTP,
  * **Entonces** la validación de `AnalysisConfig` rechaza la petición con `400 Bad Request` o `422 Unprocessable Entity` y un mensaje descriptivo.

---

### US-14: Panel Interactivo de Benchmarking en UI (RF-17)
* **Como:** Evaluador de algoritmos de estimación de tono  
* **Quiero:** Ejecutar las suites de evaluación deterministas (`internal/benchmark`) desde un panel de la interfaz web  
* **Para:** Comparar visualmente HPS vs. Peak ($\text{MAE}_{\text{Hz}}$, desviación media/P95/máxima en cents y tasa de acierto a 10 dB SNR) sobre los mismos datasets  

#### Criterios de Aceptación (Gherkin)
* **Escenario 1: Comparación reproducible desde navegador**
  * **Dado** la selección de una suite de referencia (50 tonos puros, armónicos fuertes o robustez a 10 dB SNR) con semilla fija,
  * **Cuando** se invoca `POST /api/benchmark`,
  * **Entonces** el servidor devuelve el reporte estructurado de `internal/benchmark` y la interfaz presenta métricas comparativas de ambos detectores y el entorno de ejecución.

---

## Definition of Done (DoD)

1. **Arquitectura:** Código desacoplado; capa de dominio sin dependencias externas al estándar de Go.
2. **Formato y Linter:** Valida sin advertencias bajo `golangci-lint run` y formateado con `gofmt`.
3. **Pruebas:** Cobertura de tests unitarios $\ge 85\%$ en paquetes de dominio y DSP.
4. **Concurrencia:** Verificado mediante `go test -race ./...`.
5. **Rendimiento:** Benchmark documentado con `go test -bench=. -benchmem` asegurando cero fugas de memoria.
6. **Documentación:** Comentarios estilo GoDoc en funciones exportadas y supuestos matemáticos explicitados.