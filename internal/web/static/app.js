(function () {
  var fullQuad = [[0, 0], [1, 0], [1, 1], [0, 1]];
  var crops = {
    anverso: { file: null, url: null, autoQuad: null, autoInfo: null, quad: null, qualityRejected: false, qualityPromise: null },
    reverso: { file: null, url: null, autoQuad: null, autoInfo: null, quad: null, qualityRejected: false, qualityPromise: null }
  };
  var previews = {};
  var overlays = {};
  var detectStatus = {};
  var cropButtons = {};
  document.querySelectorAll('[data-crop]').forEach(function (btn) {
    cropButtons[btn.getAttribute('data-crop')] = btn;
  });

  function cloneQuad(q) {
    return q.map(function (p) { return [p[0], p[1]]; });
  }
  function hiddenInput(side) {
    return document.getElementById(side + '_quad');
  }

  function setDetectionStatus(side, info) {
    var el = detectStatus[side];
    if (!el) return;
    if (!info) {
      el.textContent = '';
      el.classList.remove('warn');
      return;
    }
    if (info.detectada !== false && info.quad && info.quad.length === 4) {
      el.textContent = 'Esquinas detectadas automáticamente. Revisá el encuadre.';
      el.classList.remove('warn');
      return;
    }
    var msg = info.avisos && info.avisos.length ? info.avisos[0] : 'No se detectó la tarjeta automáticamente; revisá o ajustá las esquinas.';
    el.textContent = msg;
    el.classList.add('warn');
  }

  function renderAutoOverlay(side) {
    var st = crops[side];
    var img = previews[side];
    var overlay = overlays[side];
    if (!img || !overlay) return;
    var q = st.quad || st.autoQuad;
    if (!st.file || !st.url || !q || q.length !== 4) {
      overlay.style.display = 'none';
      return;
    }
    var slot = img.parentElement;
    var rect = slot.getBoundingClientRect();
    if (!img.naturalWidth || !img.naturalHeight || rect.width <= 0 || rect.height <= 0) return;
    var scale = Math.min(rect.width / img.naturalWidth, rect.height / img.naturalHeight);
    var w = img.naturalWidth * scale;
    var h = img.naturalHeight * scale;
    var left = (rect.width - w) / 2;
    var top = (rect.height - h) / 2;
    overlay.style.display = 'block';
    overlay.style.left = left + 'px';
    overlay.style.top = top + 'px';
    overlay.style.width = w + 'px';
    overlay.style.height = h + 'px';
    var polygon = overlay.querySelector('polygon');
    if (polygon) {
      polygon.setAttribute('points', q.map(function (p) {
        return (p[0] * 100).toFixed(2) + ',' + (p[1] * 100).toFixed(2);
      }).join(' '));
    }
    overlay.classList.toggle('warn', !st.quad && !!(st.autoInfo && st.autoInfo.detectada === false));
  }

  document.querySelectorAll('[data-slot]').forEach(function (slot) {
    var input = slot.querySelector('input[type="file"]');
    var img = slot.querySelector('.slot-preview');
    var side = input.name;
    var status = document.getElementById('calidad-' + side);
    const remove = slot.parentNode.querySelector('[data-remove]');
    const st = crops[side];
    previews[side] = img;
    overlays[side] = slot.querySelector('.slot-quad');
    detectStatus[side] = document.getElementById('deteccion-' + side);
    function update() {
      clearResult();
      st.request?.abort();
      if (st.url) URL.revokeObjectURL(st.url);
      status.replaceChildren();
      const file = input.files[0];
      st.file = file;
      st.url = null;
      st.quad = st.autoQuad = st.autoInfo = null;
      st.qualityRejected = false;
      st.qualityPromise = null;
      const confirmInput = document.getElementById('continuar-calidad');
      if (confirmInput) confirmInput.value = '';
      hiddenInput(side).value = '';
      const btn = cropButtons[side];
      btn.classList.remove('is-custom');
      btn.textContent = 'Ajustar recorte';
      btn.disabled = remove.hidden = !file;
      slot.classList.toggle('has-image', !!file);
      img.removeAttribute('src');
      setDetectionStatus(side, null);
      renderAutoOverlay(side);
      if (!file) return;
      st.url = URL.createObjectURL(file);
      img.src = st.url;
      img.onload = function () { renderAutoOverlay(side); };
      st.qualityPromise = review(side);
      const fd = new FormData();
      fd.append('archivo', file);
      fetch('/detectar', { method: 'POST', body: fd })
        .then(r => r.ok ? r.json() : null)
        .then(data => {
          if (st.file !== file) return;
          st.autoInfo = data || null;
          const ok = !!(data && data.detectada !== false && data.quad && data.quad.length === 4);
          st.autoQuad = ok ? data.quad : null;
          setDetectionStatus(side, data || { detectada: false, avisos: ['No se pudo comprobar el encuadre automáticamente.'] });
          renderAutoOverlay(side);
        }).catch(() => {
          if (st.file !== file) return;
          st.autoInfo = null;
          st.autoQuad = null;
          setDetectionStatus(side, { detectada: false, avisos: ['No se pudo comprobar el encuadre automáticamente.'] });
          renderAutoOverlay(side);
        });
    }
    input.addEventListener('change', update);
    remove.addEventListener('click', () => {
      input.value = '';
      update();
      input.focus();
    });
    slot.addEventListener('dragover', e => {
      e.preventDefault();
      slot.classList.add('dragging');
    });
    slot.addEventListener('dragleave', () => slot.classList.remove('dragging'));
    slot.addEventListener('drop', e => {
      e.preventDefault();
      slot.classList.remove('dragging');
      const files = e.dataTransfer.files;
      if (files.length !== 1 || !files[0].type.startsWith('image/')) {
        status.textContent = 'Arrastrá una sola imagen por lado.';
        return;
      }
      input.files = files;
      update();
    });
  });

  async function review(side) {
    const st = crops[side];
    st.request?.abort();
    st.request = new AbortController();
    const target = document.getElementById('calidad-' + side);
    target.textContent = 'Revisando calidad…';
    const data = new FormData();
    data.append('archivo', st.file);
    if (st.quad) data.append('quad', JSON.stringify(st.quad));
    try {
      const response = await fetch('/calidad?lado=' + side, {
        method: 'POST', body: data, signal: st.request.signal
      });
      if (!response.ok) throw new Error();
      target.innerHTML = await response.text();
      st.qualityRejected = !!target.querySelector('.quality-rechazada');
    } catch (error) {
      if (error.name !== 'AbortError') {
        target.textContent = 'No se pudo revisar la foto. Volvé a cargarla.';
        st.qualityRejected = false;
      }
    }
  }

  // --- Editor de recorte manual ---
  var dialog = document.getElementById('crop-modal');
  var stage = document.getElementById('crop-stage');
  var cropImg = document.getElementById('crop-image');
  var polygon = document.getElementById('crop-polygon');
  var handles = Array.prototype.slice.call(document.querySelectorAll('.crop-handle'));
  var cropTitle = document.getElementById('crop-title');
  var cropStatus = document.getElementById('crop-status');
  var currentSide = null;
  var editorQuad = cloneQuad(fullQuad);
  var editorMode = 'auto';

  function renderCrop() {
    polygon.setAttribute('points', editorQuad.map(function (p) {
      return (p[0] * 100).toFixed(2) + ',' + (p[1] * 100).toFixed(2);
    }).join(' '));
    handles.forEach(function (h, i) {
      h.style.left = (editorQuad[i][0] * 100) + '%';
      h.style.top = (editorQuad[i][1] * 100) + '%';
    });
  }

  function setCropStatus(text, warn) {
    cropStatus.textContent = text || '';
    cropStatus.classList.toggle('warn', !!warn);
  }

  function openCrop(side) {
    var st = crops[side];
    if (!st.file || !st.url) return;
    currentSide = side;
    cropTitle.textContent = 'Ajustar recorte — ' + (side === 'anverso' ? 'Anverso' : 'Reverso');
    cropImg.src = st.url;
    if (st.quad) {
      editorQuad = cloneQuad(st.quad);
      editorMode = 'manual';
      setCropStatus('Recorte manual aplicado.', false);
    } else if (st.autoQuad) {
      editorQuad = cloneQuad(st.autoQuad);
      editorMode = 'auto';
      setCropStatus('Esquinas detectadas automáticamente. Arrastralas si no coinciden con la tarjeta.', false);
    } else {
      editorQuad = cloneQuad(fullQuad);
      editorMode = 'manual';
      setCropStatus('No se detectó la tarjeta automáticamente. Ajustá las esquinas o usá la imagen completa.', true);
    }
    renderCrop();
    if (typeof dialog.showModal === 'function') dialog.showModal();
    else dialog.setAttribute('open', '');
  }

  function closeCrop() {
    if (typeof dialog.close === 'function') dialog.close();
    else dialog.removeAttribute('open');
    currentSide = null;
  }

  Object.keys(cropButtons).forEach(function (side) {
    cropButtons[side].addEventListener('click', function () { openCrop(side); });
  });

  handles.forEach(function (handle, idx) {
    handle.addEventListener('keydown', e => {
      const step = e.shiftKey ? .05 : .005;
      const delta = { ArrowLeft: [-step, 0], ArrowRight: [step, 0], ArrowUp: [0, -step], ArrowDown: [0, step] }[e.key];
      if (!delta) return;
      e.preventDefault();
      editorQuad[idx] = editorQuad[idx].map((v, i) => Math.max(0, Math.min(1, v + delta[i])));
      editorMode = 'manual';
      setCropStatus('Recorte manual.', false);
      renderCrop();
    });
    handle.addEventListener('pointerdown', function (ev) {
      ev.preventDefault();
      handle.setPointerCapture(ev.pointerId);
      function move(e) {
        var rect = stage.getBoundingClientRect();
        if (rect.width <= 0 || rect.height <= 0) return;
        var x = (e.clientX - rect.left) / rect.width;
        var y = (e.clientY - rect.top) / rect.height;
        x = Math.max(0, Math.min(1, x));
        y = Math.max(0, Math.min(1, y));
        editorQuad[idx] = [x, y];
        editorMode = 'manual';
        renderCrop();
        setCropStatus('Recorte manual: arrastrá las esquinas hasta los bordes de la cédula.', false);
      }
      function up() {
        window.removeEventListener('pointermove', move);
        window.removeEventListener('pointerup', up);
        window.removeEventListener('pointercancel', up);
      }
      window.addEventListener('pointermove', move);
      window.addEventListener('pointerup', up);
      window.addEventListener('pointercancel', up);
    });
  });

  document.getElementById('crop-auto').addEventListener('click', function () {
    if (!currentSide) return;
    var st = crops[currentSide];
    if (st.autoQuad) {
      editorQuad = cloneQuad(st.autoQuad);
      editorMode = 'auto';
      setCropStatus('Esquinas detectadas automáticamente.', false);
    } else {
      editorQuad = cloneQuad(fullQuad);
      editorMode = 'manual';
      setCropStatus('No se detectó la tarjeta automáticamente; ajustá las esquinas manualmente.', true);
    }
    renderCrop();
  });

  document.getElementById('crop-full').addEventListener('click', function () {
    editorQuad = cloneQuad(fullQuad);
    editorMode = 'manual';
    setCropStatus('Se usará la imagen completa sin recortar.', false);
    renderCrop();
  });

  document.getElementById('crop-cancel').addEventListener('click', closeCrop);
  dialog.addEventListener('cancel', function () { currentSide = null; });

  document.getElementById('crop-apply').addEventListener('click', function () {
    if (!currentSide) return;
    var side = currentSide;
    var st = crops[side];
    var hi = hiddenInput(side);
    if (editorMode === 'manual') {
      st.quad = cloneQuad(editorQuad);
      if (hi) hi.value = JSON.stringify(st.quad);
    } else {
      st.quad = null;
      if (hi) hi.value = '';
    }
    var btn = cropButtons[side];
    if (btn) {
      if (st.quad) {
        btn.classList.add('is-custom');
        btn.textContent = 'Recorte ajustado';
      } else {
        btn.classList.remove('is-custom');
        btn.textContent = 'Ajustar recorte';
      }
    }
    if (st.quad) {
      var statusEl = detectStatus[side];
      if (statusEl) {
        statusEl.textContent = 'Recorte manual aplicado.';
        statusEl.classList.remove('warn');
      }
    } else {
      setDetectionStatus(side, st.autoInfo);
    }
    renderAutoOverlay(side);
    closeCrop();
    clearResult();
    st.qualityPromise = review(side);
  });

  window.addEventListener('resize', function () {
    ['anverso', 'reverso'].forEach(renderAutoOverlay);
  });

  const form = document.getElementById('form-cedula');
  const empty = document.getElementById('empty');
  const result = document.getElementById('resultado');
  const reset = document.getElementById('reset');
  const title = empty.querySelector('h3');
  const hint = empty.querySelector('p');
  const submit = form.querySelector('.primary span');
  const controls = form.elements;

  function requiredSides() {
    const select = form.querySelector('[name=lado]');
    const value = select ? select.value : 'ambos';
    if (value === 'anverso') return ['anverso'];
    if (value === 'reverso') return ['reverso'];
    return ['anverso', 'reverso'];
  }

  function syncOptions() {
    const sides = requiredSides();
    form.querySelectorAll('[data-side]').forEach(function (wrapper) {
      const side = wrapper.getAttribute('data-side');
      const visible = sides.indexOf(side) >= 0;
      wrapper.hidden = !visible;
      const input = wrapper.querySelector('input[type="file"]');
      if (input) {
        input.required = visible;
        input.disabled = !visible;
      }
    });
    const confirmInput = document.getElementById('continuar-calidad');
    if (confirmInput) confirmInput.value = '';
  }

  function clearResult() {
    result.replaceChildren();
    empty.hidden = false;
    const sides = requiredSides();
    const count = sides.filter(side => crops[side].file).length;
    reset.hidden = !count;
    if (sides.length === 1) {
      const side = sides[0];
      title.textContent = count ? 'Foto cargada' : 'Esperando la foto';
      hint.textContent = count
        ? 'Revisá la foto y seleccioná «Extraer datos» para iniciar la lectura.'
        : `Subí la foto del ${side} de la cédula para continuar.`;
      return;
    }
    title.textContent = ['Esperando las fotos', 'Falta una foto', 'Fotos cargadas'][count];
    hint.textContent = [
      'Subí el anverso y el reverso de la cédula para ver los datos extraídos acá.',
      `Subí el ${crops.anverso.file ? 'reverso' : 'anverso'} de la cédula para continuar.`,
      'Revisá las fotos y seleccioná «Extraer datos» para iniciar la lectura.'
    ][count];
  }

  document.body.addEventListener('htmx:confirm', function (evt) {
    if (!form.contains(evt.target)) return;
    const hidden = document.getElementById('continuar-calidad');
    if (hidden && hidden.value === '1') return;
    const sides = requiredSides();
    const pending = sides.map(side => crops[side].qualityPromise).filter(Boolean);
    evt.preventDefault();
    Promise.all(pending).then(function () {
      const rejected = sides.filter(side => crops[side].file && crops[side].qualityRejected);
      if (!rejected.length) {
        evt.detail.issueRequest(true);
        return;
      }
      const names = rejected.join(' y ');
      const message = 'La foto del ' + names + ' no cumple el control de calidad.\n¿Continuar de todos modos?';
      if (!window.confirm(message)) return;
      if (hidden) hidden.value = '1';
      evt.detail.issueRequest(true);
    });
  });

  reset.addEventListener('click', () => {
    form.reset();
    for (const input of form.querySelectorAll('input[type=file]')) input.dispatchEvent(new Event('change'));
    syncOptions();
    clearResult();
    controls.anverso.focus();
  });
  form.addEventListener('change', () => {
    syncOptions();
    clearResult();
  });
  syncOptions();
  form.addEventListener('htmx:beforeRequest', () => {
    form.inert = true;
    reset.disabled = true;
    empty.hidden = true;
    submit.textContent = 'Leyendo cédula…';
    result.textContent = 'Leyendo la cédula… La consulta al Registro Civil puede tardar.';
  });
  form.addEventListener('htmx:afterRequest', e => {
    form.inert = false;
    reset.disabled = false;
    submit.textContent = 'Extraer datos';
    const hidden = document.getElementById('continuar-calidad');
    if (hidden) hidden.value = '';
    if (!e.detail.successful) result.textContent = 'No se pudo procesar la cédula. Verificá la conexión con el servidor y volvé a intentarlo.';
    if (matchMedia('(max-width: 900px)').matches) {
      result.focus({preventScroll: true});
      result.parentNode.scrollIntoView({block: 'start'});
    }
  });
  result.addEventListener('click', async e => {
    const button = e.target.closest('[data-copy], [data-download]');
    if (!button) return;
    const json = document.getElementById('json-salida').textContent;
    if (button.hasAttribute('data-copy')) {
      try {
        await navigator.clipboard.writeText(json);
        button.textContent = 'Copiado';
      } catch {
        button.textContent = 'No se pudo copiar';
        result.querySelector('.json').open = true;
      }
      setTimeout(() => button.textContent = 'Copiar JSON', 2000);
    } else {
      const link = document.createElement('a');
      link.href = URL.createObjectURL(new Blob([json], {type:'application/json'}));
      link.download = 'cedula.json';
      link.click();
      setTimeout(() => URL.revokeObjectURL(link.href), 1000);
    }
  });
})();
