# Dominio Técnico: Acústica Musical y Estimación de Tono

## 1. El Concepto de Pitch frente a Frecuencia
* **Frecuencia Fundamental ($f_0$):** Propiedad física objetiva; la tasa de repetición periódica de la forma de onda acústica en Hz.
* **Pitch (Tono):** Percepción psicoacústica subjetiva de la altura de un sonido.
* **Problema del Tono Faltante (Missing Fundamental):** Muchos instrumentos acústicos (pianos en registros graves, guitarras) generan armónicos superiores ($2f_0, 3f_0, 4f_0$) con mayor energía que la fundamental $f_0$. Un detector de picos simple confundirá la fundamental con el segundo armónico.

## 2. Harmonic Product Spectrum (HPS)
El algoritmo HPS refuerza la frecuencia fundamental multiplicando la magnitud espectral por sus versiones comprimidas o diezmadas por factores enteros:
$$P[k] = \prod_{r=1}^{R} \vert{}X[r \cdot k]\vert{}$$
Donde $R$ es el número de armónicos considerados (típicamente $R \in [3, 5]$). Los armónicos secundarios se alinean y amplifican el bin correspondiente a la frecuencia fundamental común.

## 3. Interpolación Parabólica para Refinamiento de Picos
Dado el espaciamiento discreto de los bins de la FFT ($\Delta f = f_s / N$), el pico real rara vez cae exactamente sobre un bin entero. Ajustando una parábola sobre el bin pico $k$ y sus vecinos contiguos ($k-1, k+1$):
$$\delta = \frac{1}{2} \cdot \frac{\alpha - \gamma}{\alpha - 2\beta + \gamma}$$
Donde:
* $\alpha = 20 \log_{10} \vert{}X[k-1]\vert{}$
* $\beta = 20 \log_{10} \vert{}X[k]\vert{}$
* $\gamma = 20 \log_{10} \vert{}X[k+1]\vert{}$

Frecuencia corregida:
$$f_{\text{refinada}} = (k + \delta) \cdot \frac{f_s}{N}$$

## 4. Contrato de estimación y confianza
Los estimadores implementan `domain.PitchDetector` y devuelven frecuencia en Hz,
magnitud espectral, confianza y estado (`silence`, `unvoiced` o `valid`). La
confianza actual es una heurística normalizada: compara la magnitud acumulada
cerca de los bins fundamentales/armónicos esperados con la magnitud positiva
total del espectro. Está acotada a $[0,1]$, pero no es una probabilidad
calibrada; sus umbrales deben validarse con señales de referencia y ruido.

## 5. Afinación Temperada y Conversión Musical
Bajo el sistema temperado de 12 tonos estándar con afinación de concierto ($A_4 = 440\text{ Hz}$):
* **Frecuencia a Número MIDI:**
  $$m = 69 + 12 \cdot \log_2\left(\frac{f}{440}\right)$$
* **Número MIDI a Nombre de Nota:**
  $$\text{Índice} = m \pmod{12} \implies [\text{C, C\#, D, D\#, E, F, F\#, G, G\#, A, A\#, B}]$$
  $$\text{Octava} = \lfloor m / 12 \rfloor - 1$$
* **Desviación en Cents:**
  $$\Delta\text{cents} = 1200 \cdot \log_2\left(\frac{f_{\text{detectada}}}{f_{\text{nominal}}}\right)$$