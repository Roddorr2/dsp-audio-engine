# Dominio Técnico: Fundamentos de DSP para Audio

Este documento recopila los conceptos matemáticos y de procesamiento digital de señales aplicados en el motor.

## 1. Discretización y Cuantización
* **Teorema de Muestreo de Nyquist-Shannon:** Para muestrear una señal continua sin pérdida de información frecuencial (evitando el fenómeno de *aliasing*), la tasa de muestreo $f_s$ debe ser al menos el doble de la frecuencia máxima contenida en la señal ($f_s \ge 2 \cdot f_{\max}$).
* **PCM 16-bit:** Las muestras se almacenan como enteros con signo en complemento a dos en el rango $[-32768, 32767]$.
* **Normalización y representación:** Las muestras PCM se convierten al rango normalizado $[-1.0, 1.0]$ y se almacenan como `float32` en `AudioBuffer`. Al aplicar ventanas, el DSP convierte cada muestra a `float64` y usa `complex128` para los cálculos de FFT:
  $$s_{\text{norm}}[n] = \frac{s_{\text{raw}}[n]}{32768.0}$$
  La cuantización PCM de 16 bits es la precisión efectiva de la entrada; la representación `float32` conserva esa resolución con margen suficiente para la estimación de frecuencia. RNF-05 se verifica midiendo el error del detector en cents, no suponiendo que cambiar el almacenamiento a `float64` garantice por sí solo esa precisión.

## 2. Ventaneo Espectral (Windowing)
La Transformada Discreta de Fourier asume que el bloque de $N$ muestras se repite infinitamente de forma periódica. Si los extremos del bloque no coinciden en amplitud y fase, se generan discontinuidades abruptas que producen dispersión espectral (*spectral leakage*).

Para mitigar esto, se multiplica el bloque temporal por una ventana simétrica $w[n]$ antes de calcular la FFT:
$$x_w[n] = x[n] \cdot w[n], \quad 0 \le n < N$$

### Ventanas Implementadas
1. **Hann:**
   $$w[n] = 0.5 \cdot \left(1 - \cos\left(\frac{2\pi n}{N-1}\right)\right)$$
   Excelente atenuación de lóbulos laterales con buen compromiso de ancho de lóbulo principal.
2. **Hamming:**
   $$w[n] = 0.54 - 0.46 \cdot \cos\left(\frac{2\pi n}{N-1}\right)$$
   Optimiza la cancelación del primer lóbulo lateral.
3. **Blackman:**
   $$w[n] = 0.42 - 0.5 \cdot \cos\left(\frac{2\pi n}{N-1}\right) + 0.08 \cdot \cos\left(\frac{4\pi n}{N-1}\right)$$
   Atenuación severa de lóbulos laterales a costa de un lóbulo principal más ancho.

## 3. Fast Fourier Transform (FFT)
La FFT calcula la Transformada Discreta de Fourier (DFT) en $O(N \log N)$ operaciones frente al $O(N^2)$ de la DFT directa:
$$X[k] = \sum_{n=0}^{N-1} x[n] \cdot e^{-j \frac{2\pi}{N} k n}, \quad k = 0, \dots, N-1$$

* **Algoritmo Radix-2 (Cooley-Tukey):** Divide recursivamente la DFT en partes pares e impares. Requiere que la longitud del vector de entrada sea una potencia estricta de dos ($N = 2^m$).
* **Magnitud del espectro:**
  $$\vert{}X[k]\vert{} = \sqrt{\text{Re}(X[k])^2 + \text{Im}(X[k])^2}$$

## 4. Short-Time Fourier Transform (STFT)
Para analizar señales no estacionarias (como la música, cuyas notas cambian con el tiempo), la señal se divide en bloques superpuestos:
* **Window Size ($N$):** Cantidad de muestras analizadas en cada cálculo. Define la resolución frecuencial.
* **Hop Size ($H$):** Desplazamiento temporal entre ventanas consecutivas. Define la resolución temporal.