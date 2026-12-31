// web/builder/history.js — undo/redo snapshots, selection reset and autosave.
//
// Loaded by web/builder/main.js as an ES module in browsers, and by the classic
// fallback script.js (for jsdom and older browsers) in the same order. The
// original editor's globals stay reachable through the live properties below:
// tests and the other concerns use the same public surface.

// Top-level functions are published before this module's own statements.
globalThis.createGlobalTooltip = function createGlobalTooltip() {
  globalTooltip = document.createElement('div');
  globalTooltip.className = 'variable-tooltip';
  globalTooltip.style.display = 'none';
  document.body.appendChild(globalTooltip);
};
globalThis.serializeScenes = function serializeScenes() {
  const out = {};
  for (const name of Object.keys(scenes)) out[name] = scenes[name].map(el => el.outerHTML);
  return out;
};
globalThis.captureWorkspace = function captureWorkspace(label) {
  // The live canvas is the source of truth while editing; scenes[] only catches
  // up when something saves them. Capture without this saved a stale snapshot of
  // the element positions a drag had just changed.
  saveCurrentScene();
  return {
    label: label || 'edit',
    // outerHTML strings are immutable, so the map needs no deep copy.
    scenes: serializeScenes(),
    currentScene,
    variables: JSON.parse(JSON.stringify(variables)),
    title: document.getElementById('title')?.value || '',
    author: document.getElementById('author')?.value || '',
    description: document.getElementById('description')?.value || '',
    canvasWidth,
    canvasHeight,
    backgroundPath,
    deviceBackground: canvas.style.backgroundColor,
    fontSizes: {
      title: document.getElementById('titleSize')?.value ?? '',
      big: document.getElementById('bigSize')?.value ?? '',
      medium: document.getElementById('mediumSize')?.value ?? '',
      small: document.getElementById('smallSize')?.value ?? ''
    },
    importedConfig: JSON.parse(JSON.stringify(importedConfig))
  };
};
globalThis.pushUndo = function pushUndo(label) {
  undoStack.push(captureWorkspace(label));
  if (undoStack.length > MAX_UNDO) undoStack.shift();
  redoStack.length = 0;
  refreshHistoryControls();
};
globalThis.commitUndoSnapshot = function commitUndoSnapshot(before) {
  if (!before) return;
  const now = captureWorkspace(before.label);
  const comparable = state => JSON.stringify(Object.assign({}, state, { label: '' }));
  if (comparable(now) === comparable(before)) return;
  undoStack.push(before);
  if (undoStack.length > MAX_UNDO) undoStack.shift();
  redoStack.length = 0;
  refreshHistoryControls();
  scheduleValidationRefresh();
};
globalThis.refreshHistoryControls = function refreshHistoryControls() {
  const undoBtn = document.getElementById('undoBtn');
  const redoBtn = document.getElementById('redoBtn');
  if (undoBtn) {
    undoBtn.disabled = undoStack.length === 0;
    const label = undoStack.length ? undoStack[undoStack.length - 1].label : '';
    undoBtn.title = label ? `Undo ${label} (Ctrl+Z)` : 'Nothing to undo (Ctrl+Z)';
    undoBtn.setAttribute('aria-label', label ? `Undo ${label}` : 'Undo');
  }
  if (redoBtn) {
    redoBtn.disabled = redoStack.length === 0;
    const label = redoStack.length ? redoStack[redoStack.length - 1].label : '';
    redoBtn.title = label ? `Redo ${label} (Ctrl+Shift+Z)` : 'Nothing to redo (Ctrl+Shift+Z)';
    redoBtn.setAttribute('aria-label', label ? `Redo ${label}` : 'Redo');
  }
};
globalThis.clearSelectionState = function clearSelectionState() {
  currentElement = null;
  document.querySelectorAll('.element.selected').forEach(el => el.classList.remove('selected'));
  document.body.classList.remove('element-selected');
  const noSelection = document.getElementById('noSelection');
  if (noSelection) noSelection.style.display = '';
  switchTab('app-properties');
};
globalThis.parseSavedElement = function parseSavedElement(html) {
  const tmp = document.createElement('div');
  tmp.innerHTML = html;
  const node = tmp.firstChild;
  if (node && node.classList) {
    node.classList.remove('selected');
  }
  return node;
};
globalThis.restoreSnapshot = function restoreSnapshot(snapshot) {
  // Restore scenes from HTML strings
  scenes = {};
  const sceneSelectorEl = document.getElementById('sceneSelector');
  sceneSelectorEl.innerHTML = '';

  for (const [name, htmlArr] of Object.entries(snapshot.scenes)) {
    scenes[name] = htmlArr.map(parseSavedElement);
    const option = document.createElement('option');
    option.value = name;
    option.textContent = name;
    sceneSelectorEl.appendChild(option);
  }

  currentScene = snapshot.currentScene || Object.keys(scenes)[0] || 'Scene 1';
  sceneSelectorEl.value = currentScene;
  variables = JSON.parse(JSON.stringify(snapshot.variables || {}));
  document.getElementById('title').value = snapshot.title || '';
  document.getElementById('author').value = snapshot.author || '';
  document.getElementById('description').value = snapshot.description || '';

  // Canvas geometry, background and font sizes are part of the design too.
  canvasWidth = Number(snapshot.canvasWidth) || 1280;
  canvasHeight = Number(snapshot.canvasHeight) || 720;
  canvas.style.width = `${canvasWidth}px`;
  canvas.style.height = `${canvasHeight}px`;
  backgroundPath = snapshot.backgroundPath || '';
  canvas.style.backgroundImage = backgroundPath ? `url(${backgroundPath})` : '';
  canvas.style.backgroundSize = backgroundPath ? 'cover' : '';
  canvas.style.backgroundColor = snapshot.deviceBackground || '';
  // The Background field is its own control (ai-prompts.js syncs it on load and
  // on Clear All): without this, Undo after a clear kept an empty field while
  // the canvas showed the restored picture.
  const bgField = document.getElementById('backgroundPathInput');
  if (bgField) bgField.value = backgroundPath && !backgroundPath.startsWith('data:') ? backgroundPath : '';
  syncCanvasSizeControls();
  const sizes = snapshot.fontSizes || {};
  ['title', 'big', 'medium', 'small'].forEach(role => {
    const input = document.getElementById(role + 'Size');
    if (input && sizes[role] !== undefined && sizes[role] !== '') input.value = sizes[role];
  });
  updateAllFontSizes();
  importedConfig = snapshot.importedConfig || { top: {}, variables: {}, scenes: {} };
  currentElement = null;
  document.querySelectorAll('.element').forEach(el => el.classList.remove('selected'));
  document.body.classList.remove('element-selected');
  const noSelection = document.getElementById('noSelection');
  if (noSelection) noSelection.style.display = '';

  // Rebuild variables UI
  variablesList.innerHTML = '';
  scrubSettingVariables(variables);
  for (const [key, val] of Object.entries(variables)) {
    if (isSettingVariableKey(key)) continue;
    appendVariableItem(key, val);
  }

  loadScene(currentScene);
  updateSceneBadge();
  updateSceneChangeSelector();
  updateVariableChangeSelector();
  updateAllMenuSceneButtons();
  updateAllStoredMenus();
  updateCanvasReadout();
  refreshHistoryControls();
  scheduleValidationRefresh();
};
globalThis.undo = function undo() {
  if (undoStack.length === 0) return;
  redoStack.push(captureWorkspace(undoStack[undoStack.length - 1].label || 'edit'));
  const snapshot = undoStack.pop();
  restoreSnapshot(snapshot);
  showToast('Undone: ' + (snapshot.label || 'action'), 'info');
};
globalThis.redo = function redo() {
  if (redoStack.length === 0) return;
  const snapshot = redoStack.pop();
  undoStack.push(captureWorkspace(snapshot.label || 'edit'));
  restoreSnapshot(snapshot);
  showToast('Redone: ' + (snapshot.label || 'action'), 'info');
};
globalThis.closeExportDropdowns = function closeExportDropdowns() {
  let closed = false;
  EXPORT_DROPDOWNS.forEach(({ btn, dd }) => {
    const ddEl = document.getElementById(dd);
    if (!ddEl || !ddEl.classList.contains('open')) return;
    const btnEl = document.getElementById(btn);
    const hadFocus = ddEl.contains(document.activeElement);
    ddEl.classList.remove('open');
    if (btnEl) {
      btnEl.setAttribute('aria-expanded', 'false');
      if (hadFocus) btnEl.focus();
    }
    closed = true;
  });
  return closed;
};
globalThis.setupExportDropdowns = function setupExportDropdowns() {
  EXPORT_DROPDOWNS.forEach(({ btn, dd }) => {
    const btnEl = document.getElementById(btn);
    const ddEl = document.getElementById(dd);
    if (!btnEl || !ddEl) return;
    btnEl.setAttribute('aria-expanded', 'false');
    btnEl.addEventListener('click', (e) => {
      e.stopPropagation();
      const opening = !ddEl.classList.contains('open');
      closeExportDropdowns();
      if (opening) {
        ddEl.classList.add('open');
        btnEl.setAttribute('aria-expanded', 'true');
      }
    });
  });
  // Close dropdowns when clicking outside (a choice inside also closes them)
  document.addEventListener('click', closeExportDropdowns);
};
globalThis.setupContextMenu = function setupContextMenu() {
  const menu = document.getElementById('contextMenu');
  if (!menu) return;

  // One opener for the mouse and the keyboard: Bring to Front / Send to Back
  // live only here, so a keyboard user had no way to change an element's
  // stacking order at all.
  const showContextMenuFor = (el, x, y) => {
    contextMenuTarget = el;
    menu.style.left = Math.min(x, window.innerWidth - 200) + 'px';
    menu.style.top = Math.min(y, window.innerHeight - 240) + 'px';
    menu.style.display = 'flex';
    menu.style.flexDirection = 'column';
  };

  canvas.addEventListener('contextmenu', (e) => {
    const el = e.target.closest('.element');
    if (!el || isMenuElement(el) || previewMode) return;
    e.preventDefault();
    showContextMenuFor(el, e.clientX, e.clientY);
  });

  // Shift+F10 and the Menu key are how a keyboard asks for a context menu: open
  // it for the focused element and move the focus onto its first item, so the
  // menu is usable rather than just visible.
  document.addEventListener('keydown', (e) => {
    if (e.key !== 'ContextMenu' && !(e.shiftKey && e.key === 'F10')) return;
    const focused = document.activeElement;
    const el = focused && focused.closest ? focused.closest('.element') : null;
    if (!el || !canvas.contains(el) || isMenuElement(el) || previewMode) return;
    e.preventDefault();
    const rect = el.getBoundingClientRect();
    showContextMenuFor(el, rect.left + 8, rect.top + 8);
    menu.querySelector('button[data-action]')?.focus();
  });

  document.addEventListener('click', () => {
    menu.style.display = 'none';
    contextMenuTarget = null;
  });

  menu.querySelectorAll('button[data-action]').forEach(btn => {
    btn.addEventListener('click', () => {
      const target = contextMenuTarget;
      menu.style.display = 'none';
      contextMenuTarget = null;
      if (!target) return;
      const action = btn.getAttribute('data-action');

      if (action === 'duplicate') {
        pushUndo('duplicate');
        duplicateElement(target);
      } else if (action === 'delete') {
        // Same path as the Delete key, so the inspector lets go of the element.
        deleteCanvasElement(target);
        showToast('Element deleted', 'info');
      } else if (action === 'bring-front') {
        pushUndo('bring to front');
        target.style.zIndex = '50';
        showToast('Brought to front', 'info');
      } else if (action === 'send-back') {
        pushUndo('send to back');
        target.style.zIndex = '0';
        showToast('Sent to back', 'info');
      } else if (action === 'edit-text') {
        editElementText(target);
      }
    });
  });
};
globalThis.editElementText = async function editElementText(el) {
  const type = el && el.getAttribute('data-type');
  if (!['button', 'label', 'video'].includes(type)) return;
  const textSpan = el.querySelector('.text-content');
  if (!textSpan) return;
  // Double-clicking a element is the most common edit in the builder, and it
  // used to open a native prompt that swallowed the canvas until dismissed.
  const newText = await openAskDialog({
    title: 'Edit text',
    label: 'Text',
    value: textSpan.textContent,
    confirmText: 'Save text',
  });
  if (newText === null || newText === textSpan.textContent) return;
  pushUndo('edit text');
  textSpan.textContent = newText;
  processTextForVariables(textSpan);
  scheduleValidationRefresh();
};
globalThis.duplicateElement = function duplicateElement(el) {
  const clone = el.cloneNode(true);
  // The copy must not arrive wearing the original's selection outline.
  clone.classList.remove('selected');
  const x = (parseInt(el.getAttribute('data-x'), 10) || 0) + 20;
  const y = (parseInt(el.getAttribute('data-y'), 10) || 0) + 20;
  clone.style.left = x + 'px';
  clone.style.top = y + 'px';
  clone.setAttribute('data-x', x);
  clone.setAttribute('data-y', y);
  canvas.appendChild(clone);
  setupElementEvents(clone);
  if (!scenes[currentScene]) scenes[currentScene] = [];
  scenes[currentScene].push(clone);
  showToast('Element duplicated', 'success');
};
globalThis.copyElementToClipboard = function copyElementToClipboard(el) {
  if (!el || isMenuElement(el)) return false;
  elementClipboard = JSON.parse(JSON.stringify(elementToConfig(el)));
  pasteCount = 0;
  showToast('Element copied', 'success');
  return true;
};
globalThis.pasteElementFromClipboard = function pasteElementFromClipboard() {
  if (!elementClipboard) return null;
  const data = normalizeElement(JSON.parse(JSON.stringify(elementClipboard)));
  if (!data) return null;
  // Each paste steps further from the original so copies do not stack, and the
  // result is kept on the device.
  pasteCount += 1;
  const shift = 20 * pasteCount;
  const room = (size, fallback) => Math.max(0, size - (parseInt(fallback, 10) || 20));
  data.x = Math.min(data.x + shift, room(canvasWidth, data.width));
  data.y = Math.min(data.y + shift, room(canvasHeight, data.height));

  pushUndo('paste');
  const el = createElementFromData(data, sceneLayout(currentScene));
  if (!el) return null;
  canvas.appendChild(el);
  if (!scenes[currentScene]) scenes[currentScene] = [];
  scenes[currentScene].push(el);
  setupElementEvents(el);
  const textSpan = el.querySelector('.text-content');
  if (textSpan) processTextForVariables(textSpan);
  el.click(); // select it the way a click does
  scheduleAutoSave();
  showToast('Element pasted', 'success');
  return el;
};
globalThis.persistAutoSave = function persistAutoSave() {
  autoSaveTimer = null;
  saveCurrentScene();
  const data = {
    scenes: serializeScenes(),
    currentScene,
    variables,
    canvasWidth,
    canvasHeight,
    backgroundPath,
    title: document.getElementById('title')?.value || '',
    author: document.getElementById('author')?.value || '',
    description: document.getElementById('description')?.value || '',
    titleSize: titleSizeInput?.value || 48,
    bigSize: bigSizeInput?.value || 36,
    mediumSize: mediumSizeInput?.value || 24,
    smallSize: smallSizeInput?.value || 18,
    // Imported metadata (theme colours, font paths, player settings) has to
    // survive a reload too, otherwise $labelColor loses its source and the
    // preview cannot match the device after the first autosave. It is
    // serialised right below, so it needs no defensive copy.
    importedConfig
  };
  try {
    localStorage.setItem('jukahub-autosave', JSON.stringify(data));
    autoSaveFailureShown = false;
  } catch (e) {
    // Storage is full or blocked (private window, site data disabled). Say so
    // once: silently dropping the save means a reload loses the design.
    if (!autoSaveFailureShown) {
      autoSaveFailureShown = true;
      showToast('Your browser is not letting this page save, so edits will not survive a reload. Use Export to keep your design.', 'warning');
    }
  }
};
globalThis.scheduleAutoSave = function scheduleAutoSave() {
  if (autoSaveTimer) clearTimeout(autoSaveTimer);
  autoSaveTimer = setTimeout(persistAutoSave, 500);
  // The live builder listens for edits so it can push them to a paired device.
  // It debounces separately and is a no-op unless auto-push is enabled.
  if (window.JukaLiveBuilder && typeof window.JukaLiveBuilder.noteEdit === 'function') {
    window.JukaLiveBuilder.noteEdit();
  }
};
globalThis.flushAutoSave = function flushAutoSave() {
  if (autoSaveTimer) {
    clearTimeout(autoSaveTimer);
    persistAutoSave();
  }
};
globalThis.setupAutoSaveTracking = function setupAutoSaveTracking() {
  const scheduleForEditorChange = event => {
    if (event.target.closest('#aiPanel') || event.target.id === 'loadFile') return;
    scheduleAutoSave();
  };
  document.addEventListener('input', scheduleForEditorChange);
  document.addEventListener('change', scheduleForEditorChange);

  if (typeof MutationObserver === 'function') {
    // Class changes on the canvas are UI state (selection, preview focus, the
    // variable hint), never design data, so selecting an element does not
    // re-serialise the whole project.
    const observer = new MutationObserver(records => {
      if (records.some(r => r.type !== 'attributes' || r.attributeName !== 'class')) scheduleAutoSave();
    });
    observer.observe(canvas, { subtree: true, childList: true, characterData: true, attributes: true });
    observer.observe(variablesList, { subtree: true, childList: true, characterData: true });
  }

  window.addEventListener('pagehide', flushAutoSave);
};
// The state that follows a design into the workspace: its own device
// Background painted on the canvas, the Background field showing its path, and
// the Check badge counting it. `loadJukaApp` did these and `loadAutoSave` did
// not, so a reload — which loads the auto-save — dropped the paint, the field
// and the count. One function, called by both loaders and by Clear All.
globalThis.applyLoadedDesignState = function applyLoadedDesignState() {
  applyDeviceBackground(importedConfig.top || {});
  const field = document.getElementById('backgroundPathInput');
  if (field) field.value = backgroundPath && !backgroundPath.startsWith('data:') ? backgroundPath : '';
  scheduleValidationRefresh();
};
globalThis.loadAutoSave = function loadAutoSave() {
  try {
    const raw = localStorage.getItem('jukahub-autosave');
    if (!raw) return false;
    const data = JSON.parse(raw);
    if (!data.scenes) return false;

    // Restore scenes
    scenes = {};
    const sceneSelectorEl = document.getElementById('sceneSelector');
    sceneSelectorEl.innerHTML = '';

    for (const [name, htmlArr] of Object.entries(data.scenes)) {
      scenes[name] = htmlArr.map(parseSavedElement);
      const option = document.createElement('option');
      option.value = name;
      option.textContent = name;
      sceneSelectorEl.appendChild(option);
    }

    currentScene = data.currentScene || Object.keys(scenes)[0];
    sceneSelectorEl.value = currentScene;
    variables = data.variables || {};
    importedConfig = data.importedConfig || { top: {}, variables: {}, scenes: {} };
    canvasWidth = data.canvasWidth || 1280;
    canvasHeight = data.canvasHeight || 720;
    backgroundPath = data.backgroundPath || '';

    document.getElementById('title').value = data.title || '';
    document.getElementById('author').value = data.author || '';
    document.getElementById('description').value = data.description || '';
    if (data.titleSize) titleSizeInput.value = data.titleSize;
    if (data.bigSize) bigSizeInput.value = data.bigSize;
    if (data.mediumSize) mediumSizeInput.value = data.mediumSize;
    if (data.smallSize) smallSizeInput.value = data.smallSize;

    if (backgroundPath) {
      canvas.style.backgroundImage = `url(${backgroundPath})`;
      canvas.style.backgroundSize = 'cover';
    }

    syncCanvasSizeControls();
    updateCanvasSize();
    loadScene(currentScene);

    // Rebuild variables UI
    variablesList.innerHTML = '';
    scrubSettingVariables(variables);
    for (const [key, val] of Object.entries(variables)) {
      if (isSettingVariableKey(key)) continue;
      appendVariableItem(key, val);
    }

    updateSceneBadge();
    updateSceneChangeSelector();
    updateVariableChangeSelector();
    updateAllMenuSceneButtons();
    updateAllStoredMenus();
    // A reload is a load: it has to leave the design's paint, its Background
    // path and its Check count behind like every other one.
    applyLoadedDesignState();
    return true;
  } catch (e) {
    console.error('Failed to load auto-save:', e);
    return false;
  }
};

// createGlobalTooltip is published by the function prelude above.


// ---

const undoStack = [];

// Keep the original global binding live for the other concerns and tests.
Object.defineProperty(globalThis, "undoStack", {
  configurable: true,
  enumerable: true,
  get: () => undoStack,
  set: (value) => { undoStack = value; },
});

const redoStack = [];

// Keep the original global binding live for the other concerns and tests.
Object.defineProperty(globalThis, "redoStack", {
  configurable: true,
  enumerable: true,
  get: () => redoStack,
  set: (value) => { redoStack = value; },
});

const MAX_UNDO = 60;

// Keep the original global binding live for the other concerns and tests.
Object.defineProperty(globalThis, "MAX_UNDO", {
  configurable: true,
  enumerable: true,
  get: () => MAX_UNDO,
  set: (value) => { MAX_UNDO = value; },
});


// Every scene as an array of element markup, the form undo snapshots and the
// autosave both store. Callers sync the live canvas first (saveCurrentScene).
// serializeScenes is published by the function prelude above.


// The complete editor state an undo step must restore. Scenes alone were not
// enough: canvas size, background, font sizes and the imported metadata were
// left behind, so undoing an edit could bring back elements on the wrong
// canvas. Kept as one function so every history path captures the same shape.
// captureWorkspace is published by the function prelude above.


// pushUndo is published by the function prelude above.


// Commit a snapshot taken before a continuous gesture (drag, resize, typing in
// an inspector field). Only records a step when the state actually changed, so
// a click that never moved an element does not fill the history with no-ops.
// commitUndoSnapshot is published by the function prelude above.


// refreshHistoryControls is published by the function prelude above.


// One place that drops the selection: the element reference, the highlight, the
// inspector mode and the "nothing selected" hint. Deleting, undoing and loading
// each used to clear only part of it, which left the inspector editing an
// element that was no longer on the canvas.
// clearSelectionState is published by the function prelude above.


// Snapshots and autosaves are serialised from the live DOM, so a selected
// element is saved carrying its "selected" class. Restoring that as-is shows a
// highlighted element the editor does not consider selected, and Escape cannot
// clear it.
// parseSavedElement is published by the function prelude above.


// restoreSnapshot is published by the function prelude above.


// undo is published by the function prelude above.


// redo is published by the function prelude above.


// ---

const EXPORT_DROPDOWNS = [
  { btn: 'headerExportBtn', dd: 'headerExportDropdown' },
  { btn: 'canvasExportBtn', dd: 'canvasExportDropdown' },
  // The phone overflow menu shares the same open/close, outside-click and
  // aria-expanded behaviour as the two Export menus.
  { btn: 'mobileMoreBtn', dd: 'mobileMoreMenu' }
];

// Keep the original global binding live for the other concerns and tests.
Object.defineProperty(globalThis, "EXPORT_DROPDOWNS", {
  configurable: true,
  enumerable: true,
  get: () => EXPORT_DROPDOWNS,
  set: (value) => { EXPORT_DROPDOWNS = value; },
});


// Closes every Export dropdown and keeps aria-expanded in step. Returns
// whether one was open; focus inside a closing dropdown goes back to its button.
// closeExportDropdowns is published by the function prelude above.


// setupExportDropdowns is published by the function prelude above.


// ---

let contextMenuTarget = null;

// Keep the original global binding live for the other concerns and tests.
Object.defineProperty(globalThis, "contextMenuTarget", {
  configurable: true,
  enumerable: true,
  get: () => contextMenuTarget,
  set: (value) => { contextMenuTarget = value; },
});


// setupContextMenu is published by the function prelude above.


// Text editing shared by double-click, double-tap and the context menu. A
// cancelled or unchanged prompt records no undo step.
// editElementText is published by the function prelude above.


// duplicateElement is published by the function prelude above.


// Copy and paste for canvas elements. The clipboard lives in memory (an element
// is config, not text), so it survives a scene switch: copy a tile, open another
// scene, paste it there.
let elementClipboard = null;

// Keep the original global binding live for the other concerns and tests.
Object.defineProperty(globalThis, "elementClipboard", {
  configurable: true,
  enumerable: true,
  get: () => elementClipboard,
  set: (value) => { elementClipboard = value; },
});

let pasteCount = 0;

// Keep the original global binding live for the other concerns and tests.
Object.defineProperty(globalThis, "pasteCount", {
  configurable: true,
  enumerable: true,
  get: () => pasteCount,
  set: (value) => { pasteCount = value; },
});


// copyElementToClipboard is published by the function prelude above.


// pasteElementFromClipboard is published by the function prelude above.


// ---

let autoSaveTimer = null;

// Keep the original global binding live for the other concerns and tests.
Object.defineProperty(globalThis, "autoSaveTimer", {
  configurable: true,
  enumerable: true,
  get: () => autoSaveTimer,
  set: (value) => { autoSaveTimer = value; },
});


// persistAutoSave is published by the function prelude above.


// One warning per run of failures; a later successful save re-arms it.
let autoSaveFailureShown = false;

// Keep the original global binding live for the other concerns and tests.
Object.defineProperty(globalThis, "autoSaveFailureShown", {
  configurable: true,
  enumerable: true,
  get: () => autoSaveFailureShown,
  set: (value) => { autoSaveFailureShown = value; },
});


// scheduleAutoSave is published by the function prelude above.


// flushAutoSave is published by the function prelude above.


// setupAutoSaveTracking is published by the function prelude above.


// loadAutoSave is published by the function prelude above.
