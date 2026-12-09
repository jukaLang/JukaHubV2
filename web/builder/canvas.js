// web/builder/canvas.js — canvas fitting, preview mode, zoom, D-pad focus and footer geometry.
//
// Loaded by web/builder/main.js as an ES module in browsers, and by the classic
// fallback script.js (for jsdom and older browsers) in the same order. The
// original editor's globals stay reachable through the live properties below:
// tests and the other concerns use the same public surface.

// Top-level functions are published before this module's own statements.
globalThis.setPreviewButtonLabel = function setPreviewButtonLabel(active) {
  const btn = document.getElementById('previewToggle');
  if (!btn) return;
  btn.classList.toggle('active', active);
  btn.setAttribute('aria-pressed', String(active));
  btn.setAttribute('aria-label', active ? 'Exit preview and return to editor' : 'Preview');
  btn.setAttribute('title', active ? 'Exit preview (Esc)' : 'Preview Mode (Ctrl+P)');
  btn.innerHTML = active
    ? iconSvg('close') + '<span>Exit preview</span>'
    : iconSvg('eye') + '<span>Preview</span>';
};
globalThis.togglePreviewMode = function togglePreviewMode() {
  if (previewMode) {
    exitPreviewMode();
    return;
  }
  enterPreviewMode();
};
globalThis.previewVariableValue = function previewVariableValue(name) {
  let custom;
  if (previewMode && previewVariables[name] !== undefined) {
    custom = previewVariables[name];
  } else {
    // Edit-mode resolution follows the player too: Custom first
    // (case-insensitive, strings win), then the panel's own variables,
    // then the imported top-level fields.
    custom = customValueJs(flattenedConfigCustom(), name);
    if (custom === undefined && variables && variables[name] !== undefined) custom = variables[name];
    if (custom === undefined) custom = (importedConfig.variables || {})[name];
  }
  if (custom === undefined || custom === null) return '';
  if (typeof custom === 'object') {
    if ('r' in custom && 'g' in custom && 'b' in custom) return `${custom.r},${custom.g},${custom.b}`;
    return '';
  }
  return String(custom);
};
globalThis.flattenCustomBlocksJs = function flattenCustomBlocksJs(custom) {
  if (!custom || typeof custom !== 'object' || Array.isArray(custom)) return custom || {};
  const copy = JSON.parse(JSON.stringify(custom));
  for (let depth = 0; depth < 4; depth++) {
    const nested = copy.Custom;
    if (!nested || typeof nested !== 'object' || Array.isArray(nested)) {
      if (typeof nested === 'string' || nested === undefined) delete copy.Custom;
      break;
    }
    for (const key of Object.keys(nested)) {
      if (!(key in copy)) copy[key] = nested[key];
    }
    delete copy.Custom;
  }
  return copy;
};
globalThis.customValueJs = function customValueJs(custom, name) {
  if (!custom || typeof custom !== 'object') return undefined;
  if (name in custom) return custom[name];
  let fallback;
  for (const key of Object.keys(custom)) {
    if (key.toLowerCase() === String(name).toLowerCase()) {
      if (typeof custom[key] === 'string') return custom[key];
      if (fallback === undefined) fallback = custom[key];
    }
  }
  return fallback;
};
globalThis.withConfigCustomMemo = function withConfigCustomMemo(fn) {
  if (configCustomMemo) return fn();
  configCustomMemo = computeFlattenedConfigCustom();
  try {
    return fn();
  } finally {
    configCustomMemo = null;
  }
};
globalThis.flattenedConfigCustom = function flattenedConfigCustom() {
  return configCustomMemo || computeFlattenedConfigCustom();
};
globalThis.computeFlattenedConfigCustom = function computeFlattenedConfigCustom() {
  const imported = importedConfig.variables || {};
  const custom = customValueJs(imported, 'Custom');
  const merged = (typeof custom === 'object' && custom && !Array.isArray(custom) ? JSON.parse(JSON.stringify(custom)) : {});
  // The panel's own Custom copy (colour picker write-backs) wins over the raw
  // import, exactly like a user change should overwrite the stored value.
  const panelCustom = (variables && typeof variables.Custom === 'object' && variables.Custom) ? variables.Custom : {};
  for (const key of Object.keys(panelCustom)) merged[key] = panelCustom[key];
  return flattenCustomBlocksJs(merged);
};
globalThis.effectiveThemeColour = function effectiveThemeColour(name) {
  const key = String(name || '').toLowerCase();
  if (!['buttoncolor', 'labelcolor', 'inputcolor'].includes(key)) return '';
  const custom = flattenedConfigCustom();
  const explicit = customValueJs(custom, key);
  if (typeof explicit === 'string' && colourIsCss(explicit)) return explicit;
  const importedVars = importedConfig.variables || {};
  const rgb = importedVars[camelCaseThemeKey(key)];
  if (rgb && typeof rgb === 'object' && (rgb.r || rgb.g || rgb.b)) {
    return `rgb(${rgb.r},${rgb.g},${rgb.b})`;
  }
  const presetName = String(customValueJs(custom, 'theme_preset') || 'dark').toLowerCase();
  const preset = PLAYER_THEME_PRESETS[presetName] || PLAYER_THEME_PRESETS.dark;
  return preset[key === 'buttoncolor' ? 'buttonColor' : key === 'labelcolor' ? 'labelColor' : 'inputColor'] || '';
};
globalThis.camelCaseThemeKey = function camelCaseThemeKey(key) {
  return key === 'buttoncolor' ? 'buttonColor' : key === 'labelcolor' ? 'labelColor' : key === 'inputcolor' ? 'inputColor' : key;
};
globalThis.effectiveConfigValue = function effectiveConfigValue(name) {
  const typedCasing = String(name || '');
  const importedVars = importedConfig.variables || {};
  const custom = flattenedConfigCustom();
  const customHit = customValueJs(custom, name);
  if (customHit !== undefined && (typeof customHit === 'string' ? customHit.trim() !== '' : true)) return customHit;
  if (variables && variables[name] !== undefined) return variables[name];
  if (importedVars[name] !== undefined) return importedVars[name];
  return importedVars[camelCaseThemeKey(typedCasing)];
};
globalThis.previewThemeColour = function previewThemeColour(name) {
  const key = String(name || '').toLowerCase();
  const camel = key === 'buttoncolor' ? 'buttonColor'
    : key === 'labelcolor' ? 'labelColor'
    : key === 'inputcolor' ? 'inputColor' : key;
  // Preview's set_variable writes go first so a colour variable set at runtime
  // recolours live; then the flattened Custom view, where the panel's own
  // Custom copy (colour-picker write-backs) wins over the raw import.
  if (previewMode && previewVariables[name] !== undefined) {
    const set = String(previewVariables[name]);
    if (colourIsCss(set)) return set;
  }
  const importedVars = importedConfig.variables || {};
  const custom = flattenedConfigCustom();
  const explicit = customValueJs(custom, key) ?? customValueJs(custom, camel);
  if (typeof explicit === 'string' && colourIsCss(explicit)) return explicit;
  const rgb = importedVars[camel] || importedVars[name];
  if (rgb && typeof rgb === 'object' && (rgb.r || rgb.g || rgb.b)) {
    return `rgb(${rgb.r},${rgb.g},${rgb.b})`;
  }
  // Unset theme slots resolve like the player: through the active preset.
  const presetName = String(customValueJs(custom, 'theme_preset') || 'dark').toLowerCase();
  const preset = PREVIEW_THEME_PRESETS[presetName] || PREVIEW_THEME_PRESETS.dark;
  return preset[camel] || '';
};
globalThis.previewColourValue = function previewColourValue(name) {
  const key = String(name || '').toLowerCase();
  if (key === 'buttoncolor' || key === 'labelcolor' || key === 'inputcolor') {
    return previewThemeColour(key);
  }
  const value = previewVariableValue(name).trim();
  if (!value) return '';
  if (/^\d{1,3}\s*,\s*\d{1,3}\s*,\s*\d{1,3}$/.test(value)) return `rgb(${value})`;
  return value;
};
globalThis.resolvePreviewText = function resolvePreviewText(text) {
  return String(text || '').replace(/\$([a-zA-Z_][a-zA-Z0-9_]*)/g, (whole, name) => previewVariableValue(name));
};
globalThis.applyPreviewVariables = function applyPreviewVariables() {
  if (!configCustomMemo) return withConfigCustomMemo(applyPreviewVariables);
  canvas.querySelectorAll('.element').forEach(el => {
    const span = el.querySelector('.text-content');
    if (span) {
      if (el.dataset.previewSourceText === undefined) {
        el.dataset.previewSourceText = span.textContent;
      }
      span.textContent = resolvePreviewText(el.dataset.previewSourceText);
      el.setAttribute('aria-label', `${el.getAttribute('data-type') || 'element'}: ${span.textContent || 'no text'}`);
    }

    // Colours are variable references too. The player resolves them at draw
    // time, so the preview has to, or every tile renders as unstyled text.
    const colourAttrs = [['data-color', 'color'], ['data-bg-color', 'background']];
    colourAttrs.forEach(([attr, styleProp]) => {
      const raw = el.getAttribute(attr);
      if (!raw || !raw.trim().startsWith('$')) return;
      const resolved = previewColourValue(raw.trim().slice(1));
      if (resolved) el.style[styleProp] = resolved;
    });
  });
};
globalThis.previewSceneNames = function previewSceneNames() {
  return Object.keys(scenes);
};
globalThis.previewSceneIndex = function previewSceneIndex() {
  const names = previewSceneNames();
  const index = names.indexOf(currentScene);
  return index < 0 ? 0 : index;
};
globalThis.canvasAvailableSize = function canvasAvailableSize() {
  const host = document.getElementById('canvasWrapper');
  if (!host) return null;
  const hostStyle = window.getComputedStyle(host);
  const padX = parseFloat(hostStyle.paddingLeft) + parseFloat(hostStyle.paddingRight);
  const padY = parseFloat(hostStyle.paddingTop) + parseFloat(hostStyle.paddingBottom);
  return {
    width: Math.max(120, host.clientWidth - padX - 2),
    height: Math.max(90, host.clientHeight - padY - 2),
  };
};
globalThis.applyCanvasScale = function applyCanvasScale(scale) {
  canvasScale = Math.max(CANVAS_MIN_SCALE, Math.min(CANVAS_MAX_SCALE, scale));
  canvas.style.transform = canvasScale === 1 ? '' : `scale(${canvasScale})`;
  // The scaler keeps scrollbars aligned with what is actually on screen.
  const scaler = document.getElementById('canvasScaler');
  if (scaler) {
    scaler.style.width = `${canvasWidth * canvasScale}px`;
    scaler.style.height = `${canvasHeight * canvasScale}px`;
  }
  updateSafeAreaOverlay();
  const percent = `${Math.round(canvasScale * 100)}%`;
  const readout = document.getElementById('zoomReadout');
  if (readout) readout.textContent = percent;
  const fitBtn = document.getElementById('zoomFitBtn');
  if (fitBtn) {
    fitBtn.title = `Canvas at ${percent} — click to fit the device to the window`;
    // Its visible text is just the percentage, which says nothing about what
    // the button does when read out on its own.
    fitBtn.setAttribute('aria-label', `Zoom ${percent}. Fit the device to the window`);
  }
};
globalThis.updateSafeAreaOverlay = function updateSafeAreaOverlay() {
  const overlay = document.getElementById('safeAreaOverlay');
  if (!overlay) return;
  // The guide is specific to the handheld's 1280 × 720 design frame.
  overlay.hidden = !showSafeArea || previewMode || canvasWidth !== 1280 || canvasHeight !== 720;
  const inset = SAFE_AREA_INSET * canvasScale;
  overlay.style.left = `${inset}px`;
  overlay.style.top = `${inset}px`;
  overlay.style.width = `${(canvasWidth - SAFE_AREA_INSET * 2) * canvasScale}px`;
  overlay.style.height = `${(canvasHeight - SAFE_AREA_INSET * 2) * canvasScale}px`;
};
globalThis.fitCanvasToViewport = function fitCanvasToViewport() {
  const size = canvasAvailableSize();
  if (!size) return;
  zoomIsManual = false;
  applyCanvasScale(Math.min(1, size.width / canvasWidth, size.height / canvasHeight));
};
globalThis.zoomCanvas = function zoomCanvas(factor) {
  zoomIsManual = true;
  applyCanvasScale(canvasScale * factor);
};
globalThis.fitPreviewCanvas = function fitPreviewCanvas() {
  if (!previewMode) return;
  const size = canvasAvailableSize();
  if (!size) return;
  previewScale = Math.min(1, size.width / canvasWidth, size.height / canvasHeight);
  applyCanvasScale(previewScale);
  const readout = document.getElementById('previewScale');
  if (readout) readout.textContent = `${Math.round(previewScale * 100)}%`;
};
globalThis.updatePreviewBar = function updatePreviewBar() {
  const names = previewSceneNames();
  const index = previewSceneIndex();
  const label = document.getElementById('previewSceneLabel');
  if (label) label.textContent = `${currentScene} · ${index + 1} / ${names.length}`;
  const device = document.getElementById('previewDevice');
  if (device) device.textContent = `${canvasWidth} × ${canvasHeight}`;
  const prev = document.getElementById('previewPrev');
  const next = document.getElementById('previewNext');
  if (prev) prev.disabled = index <= 0;
  if (next) next.disabled = index >= names.length - 1;
  const readout = document.getElementById('previewScale');
  if (readout) readout.textContent = `${Math.round(previewScale * 100)}%`;
};
globalThis.previewGoTo = function previewGoTo(sceneName) {
  if (!previewMode || !scenes[sceneName]) return;
  sceneSelector.value = sceneName;
  changeScene();
  applyPreviewVariables();
  updatePreviewBar();
  announce(`Preview: ${sceneName}.`);
};
globalThis.previewStep = function previewStep(delta) {
  const names = previewSceneNames();
  const next = previewSceneIndex() + delta;
  if (next < 0 || next >= names.length) return;
  previewGoTo(names[next]);
};
globalThis.previewFocusableElements = function previewFocusableElements() {
  return Array.from(canvas.querySelectorAll('.element')).filter(el => {
    const trigger = (el.getAttribute('data-trigger') || '').trim();
    const target = (el.getAttribute('data-scene-change') || '').trim();
    return trigger !== '' || target !== '';
  });
};
globalThis.previewCenter = function previewCenter(el) {
  const rect = el.getBoundingClientRect();
  return { x: rect.left + rect.width / 2, y: rect.top + rect.height / 2 };
};
globalThis.previewFocusNeighbour = function previewFocusNeighbour(dir) {
  const candidates = previewFocusableElements().filter(el => el !== previewFocusEl);
  if (candidates.length === 0) return null;
  let best = null;
  let bestScore = Infinity;
  for (const el of candidates) {
    const a = previewCenter(previewFocusEl || el);
    const b = previewCenter(el);
    const dx = b.x - a.x;
    const dy = b.y - a.y;
    const axis = dir === 'ArrowLeft' ? -dx : dir === 'ArrowRight' ? dx : dir === 'ArrowUp' ? -dy : dy;
    const cross = dir === 'ArrowLeft' || dir === 'ArrowRight' ? Math.abs(dy) : Math.abs(dx);
    if (axis <= 0) continue;
    const score = cross * 1000 + axis;
    if (score < bestScore) { bestScore = score; best = el; }
  }
  return best;
};
globalThis.previewFocusSet = function previewFocusSet(el) {
  if (previewFocusEl && previewFocusEl !== el) previewFocusEl.classList.remove('preview-focus');
  previewFocusEl = el || null;
  if (previewFocusEl) previewFocusEl.classList.add('preview-focus');
};
globalThis.previewFocusClear = function previewFocusClear() {
  if (previewFocusEl) previewFocusEl.classList.remove('preview-focus');
  previewFocusEl = null;
};
globalThis.previewDpadMove = function previewDpadMove(dir) {
  if (!previewFocusEl) {
    const first = previewFocusableElements()[0];
    if (!first) return false;
    previewFocusSet(first);
    return true;
  }
  const next = previewFocusNeighbour(dir);
  if (next) previewFocusSet(next);
  return true;
};
globalThis.previewFocusReset = function previewFocusReset() {
  previewFocusClear();
  const first = previewFocusableElements()[0];
  if (first) previewFocusSet(first);
};
globalThis.previewGoBack = function previewGoBack() {
  const from = currentScene;
  while (previewSceneHistory.length > 0) {
    const target = previewSceneHistory.pop();
    if (target !== from && scenes[target]) {
      previewGoTo(target);
      return;
    }
  }
  // Nothing behind us: B behaves like an at-home press and stays put.
  showToast('No earlier scene to go back to', 'info');
};
globalThis.enterPreviewMode = function enterPreviewMode() {
  if (previewMode) return;
  if (activeDrag) endElementDrag();
  // Snapshot the live DOM first: preview rewrites $variables in place and must
  // never write those resolved strings back into the design.
  saveCurrentScene();
  previewMode = true;
  previewOriginScene = currentScene;
  previewVariables = JSON.parse(JSON.stringify(variables));
  document.body.classList.add('preview-mode');
  setPreviewButtonLabel(true);

  // Deselect any element and drop the selection styling
  currentElement = null;
  document.querySelectorAll('.element').forEach(el => el.classList.remove('selected'));
  document.body.classList.remove('element-selected');
  const noSelection = document.getElementById('noSelection');
  if (noSelection) noSelection.style.display = '';

  applyPreviewVariables();
  previewSceneHistory.length = 0;
  const bar = document.getElementById('previewBar');
  if (bar) bar.removeAttribute('hidden');
  const toggle = document.getElementById('previewToggle');
  if (toggle) toggle.setAttribute('tabindex', '-1');
  fitPreviewCanvas();
  updatePreviewBar();
  previewFocusReset();
  requestAnimationFrame(() => { fitPreviewCanvas(); previewFocusReset(); });

  // Make the Exit preview control reachable on touch and keyboard once the
  // canvas has been nudged back under it.
  requestAnimationFrame(() => {
    const exit = document.getElementById('previewExit');
    if (exit) exit.focus({ preventScroll: true });
  });

  // Save immediately on entering preview so the latest workspace survives a
  // reload even if the normal debounce timer has not fired yet. This is the
  // regular autosave: a reduced snapshot here used to drop the imported
  // metadata (theme colours, font paths) from the saved copy.
  if (autoSaveTimer) clearTimeout(autoSaveTimer);
  persistAutoSave();

  // A phone has no arrow keys or Esc; name the control that is on screen.
  const touchPreview = window.matchMedia && window.matchMedia('(pointer: coarse)').matches;
  showToast(touchPreview
    ? 'Preview mode — use Back to editor to exit'
    : 'Preview mode — click the scene menu, arrow keys, or Esc to exit', 'info');
  announce('Preview mode. Variables are resolved like the player. Press Escape on a keyboard, or use the Back to editor button, to leave.');
};
globalThis.onPreviewToggleButton = function onPreviewToggleButton() {
  if (previewMode) {
    exitPreviewMode();
  } else {
    enterPreviewMode();
  }
};
globalThis.leavePreviewMode = function leavePreviewMode() {
  if (!previewMode) return;
  previewMode = false;
  previewFocusClear();
  previewSceneHistory.length = 0;
  document.body.classList.remove('preview-mode');
  setPreviewButtonLabel(false);
  const bar = document.getElementById('previewBar');
  if (bar) bar.setAttribute('hidden', '');
  const toggle = document.getElementById('previewToggle');
  if (toggle) toggle.removeAttribute('tabindex');
  previewScale = 1;
  fitCanvasToViewport();

  // Return to the scene the user was editing, rebuilt from the clean snapshot
  // (which never contains resolved variable text).
  if (previewOriginScene && scenes[previewOriginScene]) {
    sceneSelector.value = previewOriginScene;
    changeScene();
  }
  previewOriginScene = null;
  previewVariables = {};
  // Restored design: repaint the $colour references with the edit-mode values.
  applyEditorVariablePaint();

  // Persist the workspace as it stands after preview, without reverting edits.
  scheduleAutoSave();
  showToast('Edit mode', 'info');
  announce('Edit mode.');
};
globalThis.exitPreviewMode = function exitPreviewMode() {
  leavePreviewMode();
};
globalThis.setupPreviewInteractions = function setupPreviewInteractions() {
  if (!canvas) return;
  canvas.addEventListener('click', event => {
    if (!previewMode) return;
    const menuButton = event.target.closest('.menu-scene-button');
    if (menuButton) {
      updatePreviewBar();
      announce(`Preview: ${currentScene}.`);
      return;
    }
    const el = event.target.closest('.element');
    if (!el) return;
    const trigger = (el.getAttribute('data-trigger') || '').trim();
    const sceneTarget = (el.getAttribute('data-scene-change') ||
      (trigger.startsWith('change_scene:') ? trigger.slice('change_scene:'.length) : '')).trim();
    if (sceneTarget && scenes[sceneTarget]) {
      previewGoTo(sceneTarget);
      return;
    }
    if (trigger === 'change_scene') {
      showToast('This element has no target scene', 'warning');
      return;
    }
    if (trigger === 'set_variable') {
      const name = el.getAttribute('data-variable-change');
      if (name) {
        previewVariables[name] = el.getAttribute('data-variable-change-value') || '';
        applyPreviewVariables();
        const span = el.querySelector('.text-content');
        announce(`Set ${name} to ${previewVariables[name]}. ${span ? span.textContent : ''}`.trim());
      }
      return;
    }
    if (trigger) {
      showToast(`“${trigger.replace(/_/g, ' ')}” runs on the device`, 'info');
    }
  });

  const prev = document.getElementById('previewPrev');
  const next = document.getElementById('previewNext');
  if (prev) prev.addEventListener('click', () => previewStep(-1));
  if (next) next.addEventListener('click', () => previewStep(1));
  const exit = document.getElementById('previewExit');
  if (exit) exit.addEventListener('click', exitPreviewMode);
  window.addEventListener('resize', () => { if (previewMode) fitPreviewCanvas(); });
};
globalThis.syncFooterHeight = function syncFooterHeight() {
  const footer = document.querySelector('.app-footer');
  if (!footer) return;
  const height = Math.round(footer.getBoundingClientRect().height);
  document.documentElement.style.setProperty('--footer-height', height + 'px');
};
globalThis.setupFooterHeightTracking = function setupFooterHeightTracking() {
  syncFooterHeight();
  window.addEventListener('resize', syncFooterHeight);
  if (typeof ResizeObserver === 'function') {
    const footer = document.querySelector('.app-footer');
    if (footer && !footerResizeObserver) {
      footerResizeObserver = new ResizeObserver(syncFooterHeight);
      footerResizeObserver.observe(footer);
    }
  }
};
globalThis.setAiPanelOpen = function setAiPanelOpen(open) {
  const panel = document.getElementById('aiPanel');
  const btn = document.getElementById('aiToggleBtn');
  const launcher = document.getElementById('aiLauncher');
  // Whether the panel is about to be hidden out from under the keyboard: a
  // hidden ancestor drops the focus onto the body, so the next Tab started
  // again from the top of the page. Closing the design check returns focus to
  // its button the same way.
  const focusedInside = Boolean(panel && panel.contains(document.activeElement));
  aiPanelOpen = Boolean(open);
  document.body.classList.toggle('ai-open', aiPanelOpen);
  // The stylesheet makes [hidden] beat every author display rule, so the
  // panel's hidden attribute must track visibility itself: flipping only the
  // body class left the panel display:none forever (aria-hidden agreed).
  if (panel) {
    panel.hidden = !aiPanelOpen;
    panel.setAttribute('aria-hidden', String(!aiPanelOpen));
  }
  if (btn) {
    btn.classList.toggle('active', aiPanelOpen);
    btn.setAttribute('aria-expanded', String(aiPanelOpen));
  }
  if (launcher) launcher.setAttribute('aria-expanded', String(aiPanelOpen));
  if (!aiPanelOpen && panel) panel.classList.remove('open');
  if (!aiPanelOpen && focusedInside && btn) btn.focus();
  try {
    localStorage.setItem('jukahub-ai-open', aiPanelOpen ? '1' : '0');
  } catch (e) { /* private mode can deny localStorage */ }
  if (aiPanelOpen) {
    const promptEl = document.getElementById('aiPrompt');
    if (promptEl) setTimeout(() => promptEl.focus(), 30);
  }
};
globalThis.setupAiPanelToggle = function setupAiPanelToggle() {
  const btn = document.getElementById('aiToggleBtn');
  const launcher = document.getElementById('aiLauncher');
  const closeBtn = document.getElementById('aiPanelToggle');
  const panel = document.getElementById('aiPanel');
  if (!panel || (!btn && !launcher)) return;

  let stored = false;
  try { stored = localStorage.getItem('jukahub-ai-open') === '1'; } catch (e) { /* ignore */ }
  setAiPanelOpen(stored);

  if (btn) btn.addEventListener('click', () => setAiPanelOpen(!aiPanelOpen));
  if (launcher) launcher.addEventListener('click', () => setAiPanelOpen(true));
  if (closeBtn) closeBtn.addEventListener('click', () => setAiPanelOpen(false));
};

// ---

// Preview mode is a read-only pass over the current workspace. It hides the
// editor chrome (sidebars, header actions, footer, inspector) and disables
// element selection, but the canvas keeps painting the same scenes/variables so
// the design can be reviewed without switching apps. There is always a visible
// way out: the same eye/pen button now turns into an "Exit preview" control
// while preview is active, plus Esc and Ctrl+P also toggle back.
let previewMode = false;

// Keep the original global binding live for the other concerns and tests.
Object.defineProperty(globalThis, "previewMode", {
  configurable: true,
  enumerable: true,
  get: () => previewMode,
  set: (value) => { previewMode = value; },
});


// setPreviewButtonLabel is published by the function prelude above.


// togglePreviewMode is published by the function prelude above.


// Preview state: a resolved copy of the variables, plus the scene the user was
// editing so exiting returns them where they started. The runtime substitutes
// $variables at draw time; the preview does the same instead of showing the
// literal "$title" the editor uses for reference.
let previewVariables = {};

// Keep the original global binding live for the other concerns and tests.
Object.defineProperty(globalThis, "previewVariables", {
  configurable: true,
  enumerable: true,
  get: () => previewVariables,
  set: (value) => { previewVariables = value; },
});

let previewOriginScene = null;

// Keep the original global binding live for the other concerns and tests.
Object.defineProperty(globalThis, "previewOriginScene", {
  configurable: true,
  enumerable: true,
  get: () => previewOriginScene,
  set: (value) => { previewOriginScene = value; },
});

let previewScale = 1;

// Keep the original global binding live for the other concerns and tests.
Object.defineProperty(globalThis, "previewScale", {
  configurable: true,
  enumerable: true,
  get: () => previewScale,
  set: (value) => { previewScale = value; },
});


// Canvas zoom. The device is 1280x720 while the middle pane is usually around
// 800px wide, so the editor opens fitted to the window. Every pointer delta is
// divided by this scale before it becomes a canvas coordinate.
let canvasScale = 1;

// Keep the original global binding live for the other concerns and tests.
Object.defineProperty(globalThis, "canvasScale", {
  configurable: true,
  enumerable: true,
  get: () => canvasScale,
  set: (value) => { canvasScale = value; },
});

let zoomIsManual = false;

// Keep the original global binding live for the other concerns and tests.
Object.defineProperty(globalThis, "zoomIsManual", {
  configurable: true,
  enumerable: true,
  get: () => zoomIsManual,
  set: (value) => { zoomIsManual = value; },
});

// Fit must be able to go below the old 25% floor: a 320 px phone has about
// 294 px of canvas pane, and an 844×390 landscape window only about 166 px
// high. At 25% the 1280×720 device is still 320×180, so it clipped and forced
// scrollbars instead of fitting. Keep a usable manual zoom-out floor too.
const CANVAS_MIN_SCALE = 0.1;

// Keep the original global binding live for the other concerns and tests.
Object.defineProperty(globalThis, "CANVAS_MIN_SCALE", {
  configurable: true,
  enumerable: true,
  get: () => CANVAS_MIN_SCALE,
  set: (value) => { CANVAS_MIN_SCALE = value; },
});

const CANVAS_MAX_SCALE = 2;

// Keep the original global binding live for the other concerns and tests.
Object.defineProperty(globalThis, "CANVAS_MAX_SCALE", {
  configurable: true,
  enumerable: true,
  get: () => CANVAS_MAX_SCALE,
  set: (value) => { CANVAS_MAX_SCALE = value; },
});


// Mirrors Variables.Get in player/config.go: custom variables first, then the
// known colour names, whose RGB objects the runtime formats as "r,g,b".
// previewVariableValue is published by the function prelude above.


// The three theme slots resolve through the active theme preset in the player
// (player/themes.go: effectiveThemeColor), where zero RGB means "never chosen",
// not black. This is the same colour set the player ships: a config that picks
// "oled" or "sakura" must preview on the website with the exact palette the
// device renders, so keep this table in sync with themePresets in
// player/themes.go (background, buttonColor, labelColor, inputColor).
const PLAYER_THEME_PRESETS = {
  dark: { background: '#0f1115', buttonColor: '#1c2230', labelColor: '#e8eefc', inputColor: '#141a26' },
  light: { background: '#f0f2f5', buttonColor: '#ffffff', labelColor: '#1a1d26', inputColor: '#e8eaef' },
  oled: { background: '#000000', buttonColor: '#0a0a0a', labelColor: '#ffffff', inputColor: '#050505' },
  midnight: { background: '#090b14', buttonColor: '#151927', labelColor: '#f5f7ff', inputColor: '#0f1320' },
  hub: { background: '#070B12', buttonColor: '#2E4061', labelColor: '#F6F8FC', inputColor: '#121A29' },
  ocean: { background: '#0B1526', buttonColor: '#142740', labelColor: '#E8F1FF', inputColor: '#0E1C31' },
  sunset: { background: '#1A0F14', buttonColor: '#2B1A24', labelColor: '#FFF0F3', inputColor: '#201219' },
  highcontrast: { background: '#000000', buttonColor: '#000000', labelColor: '#ffffff', inputColor: '#000000' },
  'cb-deuteranopia': { background: '#0d1117', buttonColor: '#1b2534', labelColor: '#f2f6ff', inputColor: '#131a24' },
  'cb-protanopia': { background: '#0e1116', buttonColor: '#1c2431', labelColor: '#f6f5ec', inputColor: '#141a22' },
  'cb-tritanopia': { background: '#101316', buttonColor: '#1f242a', labelColor: '#f4f6f5', inputColor: '#15191d' },
  red: { background: '#140708', buttonColor: '#241014', labelColor: '#ffecec', inputColor: '#1b0a0c' },
  green: { background: '#07120c', buttonColor: '#0e2418', labelColor: '#e9fff1', inputColor: '#0a1a11' },
  blue: { background: '#071426', buttonColor: '#0f2542', labelColor: '#eaf4ff', inputColor: '#0a1c33' },
  anime: { background: '#12091f', buttonColor: '#2e1d52', labelColor: '#f7ecff', inputColor: '#1a1030' },
  cute: { background: '#fff7fb', buttonColor: '#ffd6e8', labelColor: '#3d2230', inputColor: '#fff0f7' },
  girly: { background: '#fff0f7', buttonColor: '#ffc7df', labelColor: '#3a1226', inputColor: '#ffe6f2' },
  sakura: { background: '#fff6f4', buttonColor: '#ffdcd6', labelColor: '#3b2523', inputColor: '#ffefec' },
  lavender: { background: '#f4f1fb', buttonColor: '#e3daf7', labelColor: '#241a3a', inputColor: '#efe9fa' },
  sand: { background: '#f6efe4', buttonColor: '#e6d6bd', labelColor: '#2f2618', inputColor: '#f0e5d3' },
  nord: { background: '#2e3440', buttonColor: '#434c5e', labelColor: '#eceff4', inputColor: '#3b4252' },
  gruvbox: { background: '#282828', buttonColor: '#3c3836', labelColor: '#fbf1c7', inputColor: '#32302f' },
  dracula: { background: '#282a36', buttonColor: '#44475a', labelColor: '#f8f8f2', inputColor: '#21222c' },
  matrix: { background: '#000600', buttonColor: '#06240c', labelColor: '#b6ffb6', inputColor: '#021004' },
  fallout: { background: '#0d0f07', buttonColor: '#242a12', labelColor: '#ffd27a', inputColor: '#141709' },
  cyberpunk: { background: '#0a0416', buttonColor: '#26164a', labelColor: '#f5f0ff', inputColor: '#120a24' },
  mono: { background: '#101010', buttonColor: '#282828', labelColor: '#f2f2f2', inputColor: '#161616' },
  vaporwave: { background: '#140b26', buttonColor: '#371d66', labelColor: '#ffe9ff', inputColor: '#1e1038' }
};

// Keep the original global binding live for the other concerns and tests.
Object.defineProperty(globalThis, "PLAYER_THEME_PRESETS", {
  configurable: true,
  enumerable: true,
  get: () => PLAYER_THEME_PRESETS,
  set: (value) => { PLAYER_THEME_PRESETS = value; },
});

// Kept as an alias: both the preview theme resolver and the config's effective
// theme colours read this table.
const PREVIEW_THEME_PRESETS = PLAYER_THEME_PRESETS;

// Keep the original global binding live for the other concerns and tests.
Object.defineProperty(globalThis, "PREVIEW_THEME_PRESETS", {
  configurable: true,
  enumerable: true,
  get: () => PREVIEW_THEME_PRESETS,
  set: (value) => { PREVIEW_THEME_PRESETS = value; },
});


// --- Effective config values (the player's resolution order) -----------------
// The player never reads settings straight out of variables.Custom: it first
// flattens nested Custom blocks, then looks a key up case-insensitively with
// string values winning (config.go customValue), and only then falls back to
// the typed fields. Mirroring that order here is what keeps a jukaconfig.json
//"reading" the same on the website as it does on the device.

// Mirror of player/core.go flattenCustomBlocks: nested "Custom" blocks merge
// into their parent one level at a time, and an empty Custom disappears.
// flattenCustomBlocksJs is published by the function prelude above.


// Mirror of player/core.go customValue: exact key first, then case-insensitive
// with a string value winning over a same-named non-string.
// customValueJs is published by the function prelude above.


// The flattened, case-normalised view of a config's variables.Custom.
// A repaint pass resolves every $reference on every element through this, and
// each call deep-copies Custom twice, so a pass computes it once and shares the
// (read-only) result: see withConfigCustomMemo.
let configCustomMemo = null;

// Keep the original global binding live for the other concerns and tests.
Object.defineProperty(globalThis, "configCustomMemo", {
  configurable: true,
  enumerable: true,
  get: () => configCustomMemo,
  set: (value) => { configCustomMemo = value; },
});


// withConfigCustomMemo is published by the function prelude above.


// flattenedConfigCustom is published by the function prelude above.


// computeFlattenedConfigCustom is published by the function prelude above.


// The theme slot colours a config actually resolves to on the player, in the
// same order effectiveThemeColor uses: an explicit string in Custom, then the
// typed RGB struct (zero channels mean "unset"), then the active preset.
// effectiveThemeColour is published by the function prelude above.


// camelCaseThemeKey is published by the function prelude above.


// Effective value for the settings the player keeps as typed fields with
// Custom overrides (screen size, weather, paths, ...): the authoritative
// lookup is Custom (case-insensitive), like the player's syncVariableOverrides.
// effectiveConfigValue is published by the function prelude above.


// previewThemeColour is published by the function prelude above.


// previewColourValue is published by the function prelude above.


// resolvePreviewText is published by the function prelude above.


// applyPreviewVariables is published by the function prelude above.


// previewSceneNames is published by the function prelude above.


// previewSceneIndex is published by the function prelude above.


// Room the device can occupy inside the canvas pane, excluding its padding.
// canvasAvailableSize is published by the function prelude above.


// applyCanvasScale is published by the function prelude above.


// updateSafeAreaOverlay is published by the function prelude above.


// fitCanvasToViewport is published by the function prelude above.


// zoomCanvas is published by the function prelude above.


// fitPreviewCanvas is published by the function prelude above.


// updatePreviewBar is published by the function prelude above.


// previewGoTo is published by the function prelude above.


// previewStep is published by the function prelude above.


// --- D-pad + controller emulation (preview only) -------------------------
// The device shell: arrows move a focus ring, Enter tests “A”, Backspace plays
// “B” (goes back one scene). No focusable elements or user just wants pages:
// Shift+left/right left/right walk the scenes like the device menu did before.
let previewFocusEl = null;

// Keep the original global binding live for the other concerns and tests.
Object.defineProperty(globalThis, "previewFocusEl", {
  configurable: true,
  enumerable: true,
  get: () => previewFocusEl,
  set: (value) => { previewFocusEl = value; },
});

const previewSceneHistory = [];

// Keep the original global binding live for the other concerns and tests.
Object.defineProperty(globalThis, "previewSceneHistory", {
  configurable: true,
  enumerable: true,
  get: () => previewSceneHistory,
  set: (value) => { previewSceneHistory = value; },
});


// previewFocusableElements is published by the function prelude above.


// previewCenter is published by the function prelude above.


// Nearest focusable in the pressed direction, renderer-style: prefer a member
// that has a clear screen-edge in the direction, tie breakers closest to center.
// previewFocusNeighbour is published by the function prelude above.


// previewFocusSet is published by the function prelude above.


// previewFocusClear is published by the function prelude above.


// previewDpadMove is published by the function prelude above.


// Re-focus after a scene loads. The first focusable is highlighted so there is
// always something the room's visitor can press Enter on.
// previewFocusReset is published by the function prelude above.


// previewGoBack is published by the function prelude above.


// History bookkeeping + focus reset wrap the preview scene switch.
const basePreviewGoToForController = previewGoTo;

// Keep the original global binding live for the other concerns and tests.
Object.defineProperty(globalThis, "basePreviewGoToForController", {
  configurable: true,
  enumerable: true,
  get: () => basePreviewGoToForController,
  set: (value) => { basePreviewGoToForController = value; },
});

previewGoTo = function (sceneName) {
  if (currentScene !== sceneName) previewSceneHistory.push(currentScene);
  previewFocusClear();
  basePreviewGoToForController(sceneName);
  previewFocusReset();
};

// enterPreviewMode is published by the function prelude above.


// The preview button remains available as the visible exit control while preview is active.
// onPreviewToggleButton is published by the function prelude above.


// leavePreviewMode is published by the function prelude above.


// exitPreviewMode is published by the function prelude above.


// Preview interactions mirror the runtime: scene links navigate, set_variable
// updates the preview's own variable copy, everything else is a device action.
// setupPreviewInteractions is published by the function prelude above.


// Preview needs to re-resolve after any scene load, including menu navigation
// that calls changeScene() from inside the canvas.

// The chatbox and its launcher float over the workspace, so they have to clear
// the footer band that is pinned to the bottom of the 100dvh shell. How tall
// that band is depends on how the help links wrap, so measure it.
let footerResizeObserver = null;

// Keep the original global binding live for the other concerns and tests.
Object.defineProperty(globalThis, "footerResizeObserver", {
  configurable: true,
  enumerable: true,
  get: () => footerResizeObserver,
  set: (value) => { footerResizeObserver = value; },
});


// syncFooterHeight is published by the function prelude above.


// setupFooterHeightTracking is published by the function prelude above.


// AI assistant chatbox: floats over the workspace (bottom-right) and is opened
// from the app-bar button or its launcher. Closed by default so the editor keeps
// its classic three-column layout and the Inspector keeps its full height.
let aiPanelOpen = false;

// Keep the original global binding live for the other concerns and tests.
Object.defineProperty(globalThis, "aiPanelOpen", {
  configurable: true,
  enumerable: true,
  get: () => aiPanelOpen,
  set: (value) => { aiPanelOpen = value; },
});


// setAiPanelOpen is published by the function prelude above.


// setupAiPanelToggle is published by the function prelude above.
