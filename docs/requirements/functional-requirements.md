# Especificación de Requerimientos Funcionales (RF)

| ID | Módulo | Descripción |
| :--- | :--- | :--- |
| **RF-01** | Ingesta de Audio | Decodificar streams binarios en formato RIFF/WAVE (PCM sin comprimir, 16-bit little-endian) extrayendo frecuencia de muestreo, cantidad de canales, bits por muestra y longitud total de muestras. |
| **RF-02** | Ingesta de Audio | Realizar downmix determinista a un canal mono promediando las muestras de canales estéreo o multicanal: $s_{\text{mono}}[i] = \frac{1}{C}\sum_{c=1}^C s[i, c]$. |
| **RF-03** | Ingesta de Audio | Normalizar linealmente las amplitudes PCM enteras de 16 bits al rango $[-1.0, 1.0]$ y almacenarlas como `float32`; los cálculos DSP convierten las muestras a `float64`/`complex128` antes de la FFT. |
| **RF-04** | Procesamiento DSP | Aplicar funciones de ventaneo temporal configurables (Hann, Hamming, Blackman) a cada bloque discreto antes de la transformación frecuencial. |
| **RF-05** | Procesamiento DSP | Calcular la FFT mediante una implementación Cooley-Tukey Radix-2 in-place para cualquier bloque cuya longitud cumpla $N = 2^k$. |
| **RF-06** | Procesamiento DSP | Segmentar señales continuas mediante STFT admitiendo un tamaño de ventana ($N$) y un tamaño de salto (*hop size*, $H$) definibles por el cliente. |
| **RF-07** | Estimación de Tono | Proveer un contrato desacoplado (`PitchDetector`) con implementaciones intercambiables para HPS y Detección de Picos con Interpolación Parabólica. |
| **RF-08** | Estimación de Tono | Retornar para cada estimación: frecuencia fundamental ($f_0$ en Hz), índice de confianza normalizado ($[0.0, 1.0]$), magnitud espectral asociada y estado de validación (silencio, voz no periódica, nota válida). |
| **RF-09** | Análisis Temporal | Mapear frecuencias fundamentales válidas ($f_0 \ge 20.0\text{ Hz}$) a nombres de nota estándar (p. ej. "A4", "C#3") y números MIDI ($0$ a $127$) aplicando la relación temperada de 12 tonos. |
| **RF-10** | Análisis Temporal | Estabilizar detecciones consecutivas mediante un filtro de umbral temporal para mitigar fluctuaciones espurias e ignorar bloques con magnitudes inferiores al piso de ruido configurado. |
| **RF-11** | Configuración | Validar preventivamente la estructura `AnalysisConfig`, rechazando ventanas que no sean potencia de dos, rangos de frecuencia inconsistentes ($f_{\min} \ge f_{\max}$) o valores $H > N$ mediante errores tipados descriptivos. |
| **RF-12** | Benchmarking | Generar programáticamente señales de referencia deterministas (ondas senoidales puras, series armónicas complejas, barridos *chirp*, ruido blanco y pausas de silencio) con parámetros controlados. |
| **RF-13** | Benchmarking | Calcular métricas de precisión analítica contra la verdad terreno (*ground truth*): error absoluto medio de frecuencia ($\text{MAE}_{\text{Hz}}$) y desviación en cents. |
| **RF-14** | Adaptador CLI | Exponer comandos de terminal para procesar archivos WAV mediante banderas (`--window-size`, `--hop-size`, `--method`, `--min-freq`, `--max-freq`) y emitir los resultados estructurados en formato JSON. |