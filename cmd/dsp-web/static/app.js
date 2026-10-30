(() => {
  const $ = (selector) => document.querySelector(selector);
  const fileInput = $("#fileInput");
  const dropZone = $("#editor");
  const chooseButton = $("#chooseButton");
  const audio = $("#audioPlayer");
  const message = $("#message");
  const engineState = $("#engineState");
  const timeRuler = $("#timeRuler");
  const rulerContext = timeRuler.getContext("2d");
  const waveform = $("#waveform");
  const waveContext = waveform.getContext("2d");
  const pianoRoll = $("#pianoRoll");
  const rollContext = pianoRoll.getContext("2d");
  const waveArea = $("#waveArea");
  const rollArea = $("#rollArea");
  const playhead = $("#playhead");
  const state = {
    waveform: [], events: [], duration: 0, sampleRate: 0, channels: 0,
    midiMin: 48, midiMax: 84, objectURL: "", frame: 0, scrubbing: false,
    confidence: 0, isDragging: false
  };
  const pitchClass = ["C", "C♯", "D", "D♯", "E", "F", "F♯", "G", "G♯", "A", "A♯", "B"];
  const plotGutter = 42;
  const plotRightGutter = 16;

  for (let i = 0; i < 16; i++) {
    const led = document.createElement("i");
    led.className = "led";
    $("#confidenceMeter").append(led);
  }

  function setEngine(status) {
    const label = engineState.querySelector("span");
    label.textContent = status;
    engineState.classList.toggle("busy", status === "ANALYZING");
    engineState.classList.toggle("error", status === "ERROR");
  }

  function showMessage(text, info = false) {
    message.textContent = text;
    message.classList.toggle("info", info);
    message.classList.add("visible");
  }

  function clearMessage() {
    message.textContent = "";
    message.classList.remove("visible", "info");
  }

  function formatTime(seconds) {
    const totalMilliseconds = Math.max(0, Math.floor((Number(seconds) || 0) * 1000));
    const minutes = Math.floor(totalMilliseconds / 60000);
    const remainder = totalMilliseconds - minutes * 60000;
    const wholeSeconds = Math.floor(remainder / 1000);
    const milliseconds = remainder % 1000;
    return `${String(minutes).padStart(2, "0")}:${String(wholeSeconds).padStart(2, "0")}.${String(milliseconds).padStart(3, "0")}`;
  }

  function setupCanvas(canvas, context, height) {
    const width = Math.max(1, canvas.clientWidth);
    const ratio = Math.max(1, window.devicePixelRatio || 1);
    const pixelWidth = Math.round(width * ratio);
    const pixelHeight = Math.round(height * ratio);
    if (canvas.width !== pixelWidth || canvas.height !== pixelHeight) {
      canvas.width = pixelWidth;
      canvas.height = pixelHeight;
      context.setTransform(ratio, 0, 0, ratio, 0, 0);
    }
    return { width, height };
  }

  function visiblePlotWidth(canvas) {
    return Math.max(1, canvas.clientWidth - plotGutter - plotRightGutter);
  }

  function getRulerStep(plotWidth) {
    if (!state.duration) return 1;
    const desiredTicks = Math.max(2, Math.floor(plotWidth / 82));
    const rawStep = state.duration / desiredTicks;
    const magnitude = Math.pow(10, Math.floor(Math.log10(rawStep)));
    const normalized = rawStep / magnitude;
    return (normalized <= 1 ? 1 : normalized <= 2 ? 2 : normalized <= 5 ? 5 : 10) * magnitude;
  }

  function drawRuler() {
    const { width, height } = setupCanvas(timeRuler, rulerContext, 42);
    const ctx = rulerContext;
    ctx.clearRect(0, 0, width, height);
    ctx.fillStyle = "#1e2024";
    ctx.fillRect(0, 0, width, height);
    const startX = plotGutter;
    const plotWidth = visiblePlotWidth(timeRuler);
    if (state.duration > 0) {
      const step = getRulerStep(plotWidth);
      ctx.font = "9px ui-monospace, monospace";
      ctx.textBaseline = "top";
      for (let time = 0; time <= state.duration + step * 0.01; time += step) {
        const x = startX + time / state.duration * plotWidth;
        const major = Math.abs(time / step - Math.round(time / step)) < 0.001;
        ctx.strokeStyle = major ? "#545961" : "#343840";
        ctx.beginPath();
        ctx.moveTo(Math.round(x) + .5, 22);
        ctx.lineTo(Math.round(x) + .5, major ? 33 : 29);
        ctx.stroke();
        if (major) {
          ctx.fillStyle = "#a0a5ad";
          ctx.textAlign = time === 0 ? "left" : time >= state.duration - step * 0.01 ? "right" : "center";
          ctx.fillText(time.toFixed(step < 1 ? 2 : 1), x, 6);
        }
      }
      const progressX = startX + Math.min(1, audio.currentTime / state.duration) * plotWidth;
      ctx.fillStyle = "#f59e0b24";
      ctx.fillRect(startX, 36, Math.max(0, progressX - startX), 3);
      ctx.fillStyle = "#f59e0b";
      ctx.fillRect(progressX - 2, 33, 4, 9);
    } else {
      ctx.fillStyle = "#686d76";
      ctx.font = "9px ui-monospace, monospace";
      ctx.textBaseline = "top";
      ctx.textAlign = "left";
      ctx.fillText("00:00.000", startX, 8);
    }
  }

  function drawWaveform() {
    const { width, height } = setupCanvas(waveform, waveContext, 132);
    const ctx = waveContext;
    ctx.clearRect(0, 0, width, height);
    ctx.fillStyle = "#15171a";
    ctx.fillRect(0, 0, width, height);
    const left = plotGutter, right = width - plotRightGutter, top = 10, bottom = height - 10;
    const center = (top + bottom) / 2;
    const amplitude = (bottom - top) / 2;
    ctx.strokeStyle = "#2a2d34";
    ctx.lineWidth = 1;
    for (let level = -1; level <= 1; level += .5) {
      const y = center - level * amplitude;
      ctx.beginPath(); ctx.moveTo(left, y + .5); ctx.lineTo(right, y + .5); ctx.stroke();
    }
    if (state.waveform.length && state.duration > 0) {
      const step = visiblePlotWidth(waveform) / state.waveform.length;
      ctx.strokeStyle = "#9bb9bd";
      ctx.lineWidth = Math.max(1, Math.min(1.5, step));
      ctx.beginPath();
      for (let i = 0; i < state.waveform.length; i++) {
        const x = left + i * step + step / 2;
        ctx.moveTo(x, center - state.waveform[i].max * amplitude);
        ctx.lineTo(x, center - state.waveform[i].min * amplitude);
      }
      ctx.stroke();
    }
  }

  function midiLabel(midi) {
    return `${pitchClass[((midi % 12) + 12) % 12]}${Math.floor(midi / 12) - 1}`;
  }

  function drawPianoRoll() {
    const rowHeight = 24;
    const rows = state.midiMax - state.midiMin + 1;
    const height = Math.max(192, rows * rowHeight);
    pianoRoll.style.height = `${height}px`;
    const { width } = setupCanvas(pianoRoll, rollContext, height);
    const ctx = rollContext;
    ctx.clearRect(0, 0, width, height);
    ctx.fillStyle = "#15171a";
    ctx.fillRect(0, 0, width, height);
    const left = plotGutter, right = width - plotRightGutter;
    const plotWidth = Math.max(1, right - left);
    ctx.font = "9px ui-monospace, monospace";
    ctx.textBaseline = "middle";

    for (let midi = state.midiMin; midi <= state.midiMax; midi++) {
      const y = (state.midiMax - midi) * rowHeight;
      const isC = midi % 12 === 0;
      ctx.fillStyle = isC ? "#202227" : "#191b1f";
      ctx.fillRect(left, y, plotWidth, rowHeight);
      ctx.strokeStyle = isC ? "#41454d" : "#2a2d34";
      ctx.beginPath(); ctx.moveTo(left, y + rowHeight + .5); ctx.lineTo(right, y + rowHeight + .5); ctx.stroke();
      ctx.fillStyle = isC ? "#c4c8ce" : "#747982";
      ctx.textAlign = "right";
      ctx.fillText(midiLabel(midi), left - 7, y + rowHeight / 2);
      ctx.save();
      ctx.setLineDash(isC ? [3, 3] : [1, 4]);
      ctx.strokeStyle = isC ? "#50545c" : "#343840";
      ctx.beginPath();
      ctx.moveTo(left, y + rowHeight / 2 + .5);
      ctx.lineTo(right, y + rowHeight / 2 + .5);
      ctx.stroke();
      ctx.restore();
    }

    if (state.duration > 0) {
      const step = getRulerStep(plotWidth);
      for (let time = 0; time <= state.duration + step * 0.01; time += step) {
        const x = left + time / state.duration * plotWidth;
        ctx.strokeStyle = "#353941";
        ctx.beginPath(); ctx.moveTo(x, 0); ctx.lineTo(x, height); ctx.stroke();
      }
    }

    for (const event of state.events) {
      const y = (state.midiMax - event.midi_key) * rowHeight + 5;
      const x = left + event.start_time / state.duration * plotWidth;
      const barWidth = Math.max(2, event.duration / state.duration * plotWidth - 2);
      const active = !audio.paused && !audio.ended &&
        audio.currentTime >= event.start_time && audio.currentTime < event.start_time + event.duration;
      ctx.fillStyle = active ? "#f5a623" : "#738783";
      ctx.fillRect(x, y, Math.max(0, Math.min(barWidth, right - x)), rowHeight - 9);
      if (barWidth > 35) {
        ctx.fillStyle = active ? "#171717" : "#151817";
        ctx.textAlign = "left";
        ctx.fillText(event.note_name, x + 5, y + (rowHeight - 9) / 2);
      }
    }
  }

  function renderPlayhead() {
    const editor = $("#editor");
    const editorRect = editor.getBoundingClientRect();
    const trackRect = waveArea.getBoundingClientRect();
    const trackLeft = trackRect.left - editorRect.left - editor.clientLeft;
    const plotWidth = visiblePlotWidth(waveform);
    const progress = state.duration > 0 ? Math.min(1, Math.max(0, audio.currentTime / state.duration)) : 0;
    const x = trackLeft + plotGutter + progress * plotWidth;
    playhead.style.left = `${x}px`;
    $("#timeReadout").textContent = formatTime(audio.currentTime);
  }

  function updateTelemetry(event) {
    const note = $("#activeNote");
    const isActive = Boolean(event && !audio.paused && !audio.ended);
    if (isActive) {
      note.textContent = `[ ${event.note_name} ]`;
      note.classList.remove("empty");
      $("#activeFrequency").textContent = `${event.frequency.toFixed(1)} Hz`;
      $("#activeMIDI").textContent = `#${event.midi_key}`;
      state.confidence = Math.max(0, Math.min(1, event.confidence || 0));
      $("#confidenceValue").textContent = `${Math.round(state.confidence * 100)}%`;
    } else {
      note.textContent = "[ — ]";
      note.classList.add("empty");
      $("#activeFrequency").textContent = "— Hz";
      $("#activeMIDI").textContent = "#—";
      state.confidence = 0;
      $("#confidenceValue").textContent = "—";
    }
    const activeLeds = Math.round(state.confidence * 16);
    [...$("#confidenceMeter").children].forEach((led, index) => {
      led.classList.toggle("on", index < activeLeds);
      led.classList.toggle("high", index < activeLeds && index >= 12);
    });
  }

  function renderFrame() {
    renderPlayhead();
    const currentEvent = state.events.find((event) =>
      audio.currentTime >= event.start_time && audio.currentTime < event.start_time + event.duration);
    updateTelemetry(currentEvent);
    drawPianoRoll();
    drawRuler();
    if (!audio.paused && !audio.ended) {
      state.frame = requestAnimationFrame(renderFrame);
    } else {
      state.frame = 0;
    }
  }

  function renderStatic() {
    drawRuler();
    drawWaveform();
    drawPianoRoll();
    renderPlayhead();
    updateTelemetry();
  }

  function setAnalysis(data) {
    state.waveform = data.waveform || [];
    state.events = data.events || [];
    state.duration = data.duration || 0;
    state.sampleRate = data.sampleRate || 0;
    state.channels = data.channels || 1;
    if (state.events.length) {
      const midis = state.events.map((event) => event.midi_key);
      state.midiMin = Math.max(0, Math.min(...midis) - 2);
      state.midiMax = Math.min(127, Math.max(...midis) + 2);
      if (state.midiMax - state.midiMin < 12) {
        const center = (state.midiMin + state.midiMax) / 2;
        state.midiMin = Math.max(0, Math.floor(center - 6));
        state.midiMax = Math.min(127, state.midiMin + 12);
      }
    } else {
      state.midiMin = 48;
      state.midiMax = 72;
    }
    $("#fileName").textContent = data.fileName;
    $("#sampleRate").textContent = `${data.sampleRate.toLocaleString("es")} Hz`;
    $("#durationDisplay").textContent = formatTime(data.duration);
    $("#channelCount").textContent = `${state.channels} MONO`;
    $("#noteCount").textContent = `${state.events.length} ${state.events.length === 1 ? "NOTE" : "NOTES"}`;
    $("#playButton").disabled = false;
    waveArea.classList.add("ready");
    rollArea.classList.add("ready");
    renderStatic();
  }

  async function analyzeFile(file) {
    clearMessage();
    if (!file || !/\.wav$/i.test(file.name)) {
      showMessage("Formato no compatible. Selecciona un archivo .wav.");
      return;
    }
    if (file.size > 32 * 1024 * 1024) {
      showMessage("El archivo excede el límite de 32 MB.");
      return;
    }
    if (state.objectURL) URL.revokeObjectURL(state.objectURL);
    state.objectURL = URL.createObjectURL(file);
    audio.src = state.objectURL;
    audio.load();
    audio.pause();
    state.events = [];
    state.waveform = [];
    state.duration = 0;
    $("#playButton").disabled = true;
    $("#fileName").textContent = file.name;
    $("#sampleRate").textContent = "—";
    $("#durationDisplay").textContent = "—";
    $("#channelCount").textContent = "—";
    $("#noteCount").textContent = "ANALYZING";
    setEngine("ANALYZING");
    showMessage("Analizando WAV…", true);
    renderStatic();

    try {
      const form = new FormData();
      form.append("audio", file);
      const response = await fetch("/api/analyze", { method: "POST", body: form });
      const data = await response.json();
      if (!response.ok) throw new Error(data.error || "No se pudo analizar el archivo.");
      setAnalysis(data);
      setEngine("READY");
      clearMessage();
    } catch (error) {
      audio.removeAttribute("src");
      audio.load();
      $("#fileName").textContent = "—";
      $("#noteCount").textContent = "0 NOTES";
      setEngine("ERROR");
      showMessage(error.message || "No se pudo analizar el archivo.");
    }
  }

  function setPlaybackState() {
    const playing = !audio.paused && !audio.ended;
    $("#playIcon").textContent = playing ? "Ⅱ" : "▶";
    $("#playLabel").textContent = playing ? "PAUSE" : "PLAY";
    $("#playButton").setAttribute("aria-label", playing ? "Pausar" : "Reproducir");
    if (playing && !state.frame) state.frame = requestAnimationFrame(renderFrame);
    if (!playing) renderFrame();
  }

  function seekFromPointer(event) {
    if (!state.duration) return;
    const rect = timeRuler.getBoundingClientRect();
    const localX = event.clientX - rect.left - plotGutter;
    const ratio = Math.max(0, Math.min(1, localX / visiblePlotWidth(timeRuler)));
    audio.currentTime = ratio * state.duration;
    renderFrame();
  }

  chooseButton.addEventListener("click", () => fileInput.click());
  fileInput.addEventListener("change", () => {
    if (fileInput.files.length) analyzeFile(fileInput.files[0]);
    fileInput.value = "";
  });
  dropZone.addEventListener("dragover", (event) => {
    event.preventDefault();
    dropZone.classList.add("dragging");
  });
  dropZone.addEventListener("dragleave", () => dropZone.classList.remove("dragging"));
  dropZone.addEventListener("drop", (event) => {
    event.preventDefault();
    dropZone.classList.remove("dragging");
    if (event.dataTransfer.files[0]) analyzeFile(event.dataTransfer.files[0]);
  });

  $("#playButton").addEventListener("click", async () => {
    if (audio.paused) {
      try {
        await audio.play();
      } catch {
        showMessage("El navegador no pudo iniciar la reproducción del archivo.");
      }
    } else {
      audio.pause();
    }
  });
  audio.addEventListener("play", setPlaybackState);
  audio.addEventListener("pause", setPlaybackState);
  audio.addEventListener("ended", setPlaybackState);
  audio.addEventListener("seeked", renderFrame);
  audio.addEventListener("timeupdate", () => {
    if (audio.paused) renderFrame();
  });

  timeRuler.addEventListener("pointerdown", (event) => {
    if (!state.duration) return;
    state.scrubbing = true;
    timeRuler.setPointerCapture(event.pointerId);
    seekFromPointer(event);
  });
  timeRuler.addEventListener("pointermove", (event) => {
    if (state.scrubbing) seekFromPointer(event);
  });
  timeRuler.addEventListener("pointerup", (event) => {
    state.scrubbing = false;
    if (timeRuler.hasPointerCapture(event.pointerId)) timeRuler.releasePointerCapture(event.pointerId);
  });
  timeRuler.addEventListener("pointercancel", () => { state.scrubbing = false; });

  window.addEventListener("resize", renderStatic);
  window.addEventListener("beforeunload", () => {
    if (state.objectURL) URL.revokeObjectURL(state.objectURL);
  });
  renderStatic();
})();
