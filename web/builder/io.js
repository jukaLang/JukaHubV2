// web/builder/io.js — config import/export, element attributes and JSON loading.
//
// Loaded by web/builder/main.js as an ES module in browsers, and by the classic
// fallback script.js (for jsdom and older browsers) in the same order. The
// original editor's globals stay reachable through the live properties below:
// tests and the other concerns use the same public surface.

// Top-level functions are published before this module's own statements.
globalThis.refreshReloadButtonState = function refreshReloadButtonState() {
  const btn = document.getElementById('reloadConfigBtn');
  if (!btn) return;
  const canReload = Boolean(importedConfigSnapshot);
  btn.disabled = !canReload;
  btn.setAttribute('aria-disabled', String(!canReload));
};
globalThis.exportFontSizes = function exportFontSizes() {
  const imported = (importedConfig.variables && importedConfig.variables.fontSizes) || {};
  const out = {};
  for (const role of Object.keys(DEFAULT_FONT_SIZES)) {
    const input = document.getElementById(role + 'Size');
    if (!input) continue;
    const value = parseInt(input.value, 10);
    if (Number.isNaN(value)) continue;
    if (imported[role] !== undefined || value !== DEFAULT_FONT_SIZES[role]) out[role] = value;
  }
  return out;
};
globalThis.resetImportedConfig = function resetImportedConfig(data) {
  importedConfig = { top: {}, variables: {}, scenes: {} };
  if (!data || typeof data !== 'object') return;
  IMPORTED_TOP_KEYS.forEach(key => {
    if (data[key] !== undefined) importedConfig.top[key] = data[key];
  });
  if (data.variables && typeof data.variables === 'object') {
    importedConfig.variables = JSON.parse(JSON.stringify(data.variables));
  }
  (data.scenes || []).forEach(scene => {
    const extras = {};
    Object.keys(scene || {}).forEach(key => {
      if (key !== 'name' && key !== 'elements') extras[key] = scene[key];
    });
    importedConfig.scenes[scene.name] = extras;
  });
};
globalThis.preservedVariables = function preservedVariables() {
  const out = {};
  const imported = importedConfig.variables || {};
  for (const key of Object.keys(imported)) {
    if (EDITOR_OWNED_VARIABLES.includes(key)) continue;
    const val = imported[key];
    // Mirror the player's flattenCustomBlocks: nested <Custom>...</Custom>
    // blocks the web builder emits get merged at save time so the exported
    // JSON has the same shape the player's Variables loader produces.
    if (val && typeof val === 'object' && !Array.isArray(val) && !(val instanceof HTMLElement)) {
      if (Object.keys(val).length > 0) {
        out[key] = val;
        continue;
      }
    }
    out[key] = val;
  }
  return out;
};
globalThis.elementRawData = function elementRawData(el) {
  const raw = el.getAttribute(RAW_ELEMENT_ATTR);
  if (!raw) return {};
  try { return JSON.parse(decodeURIComponent(raw)) || {}; } catch (e) { return {}; }
};
globalThis.setElementRawData = function setElementRawData(el, data) {
  try {
    el.setAttribute(RAW_ELEMENT_ATTR, encodeURIComponent(JSON.stringify(data || {})));
  } catch (e) { /* ignore oversized/unserialisable payloads */ }
};
globalThis.textBrowserSource = function textBrowserSource(source) {
  return Object.prototype.hasOwnProperty.call(TEXT_BROWSER_SOURCES, source)
    ? TEXT_BROWSER_SOURCES[source]
    : { name: 'Text Browser', icon: 'globe' };
};
globalThis.setTextBrowserLabel = function setTextBrowserLabel(el, source) {
  const entry = textBrowserSource(source);
  const textSpan = el.querySelector('.text-content');
  if (!textSpan) return;
  textSpan.textContent = entry.name;
  const icon = createIcon(entry.icon, 'tb-source-icon');
  const previous = el.querySelector('.tb-source-icon');
  if (previous) previous.replaceWith(icon);
  else textSpan.before(icon);
};
globalThis.synthesizedTextFor = function synthesizedTextFor(el) {
  const type = (el.getAttribute('data-type') || '').toLowerCase();
  if (type === 'textbrowser') return textBrowserSource(el.getAttribute('data-source') || 'system').name;
  return type ? type.charAt(0).toUpperCase() + type.slice(1) : '';
};
globalThis.elementToConfig = function elementToConfig(el) {
  // Decoded once: every export, design check and live-builder hash walks all
  // elements, and this used to URI-decode and JSON-parse the same payload up
  // to five times per element. `element` is a shallow copy, so `raw` keeps the
  // imported values the checks below compare against.
  const raw = elementRawData(el);
  const element = Object.assign({}, raw);
  const type = (el.getAttribute('data-type') || '').toLowerCase();
  const attr = (name) => el.getAttribute(name);
  const assign = (key, value) => {
    if (value === null || value === undefined || value === '') delete element[key];
    else element[key] = value;
  };
  const assignInt = (key, raw) => {
    if (raw === null || raw === undefined || raw === '') { delete element[key]; return; }
    const n = parseInt(raw, 10);
    if (Number.isNaN(n)) delete element[key]; else element[key] = n;
  };

  assign('type', attr('data-type'));
  if (attr('data-x') !== null) assignInt('x', attr('data-x'));
  if (attr('data-y') !== null) assignInt('y', attr('data-y'));
  // An empty data-width/height means "let the player size it", which is how a
  // config that omits the size is represented.
  if (el.hasAttribute('data-width')) assignInt('width', attr('data-width'));
  if (el.hasAttribute('data-height')) assignInt('height', attr('data-height'));
  assign('color', attr('data-color'));
  assign('bgColor', attr('data-bg-color'));
  // The font-role control defaults to "medium", and the player sizes an element
  // with no role from its own default instead; the two agree only while the
  // config defines no "medium" size, so a role the import never declared is not
  // written back out.
  const rawFont = raw.font;
  if (attr('data-font') !== null && (rawFont !== undefined || attr('data-font') !== 'medium')) {
    assign('font', attr('data-font'));
  }

  // Opacity: the canvas always carries a value, so an untouched default (100%)
  // is not a design decision and is left out - the player reads an absent
  // opacity as fully opaque, exactly like 1.
  const rawOpacity = raw.opacity;
  const opacity = attr('data-opacity');
  if (opacity !== null && opacity !== '' && !(rawOpacity === undefined && opacity === '100')) {
    element.opacity = parseInt(opacity, 10) / 100;
  }

  assign('trigger', attr('data-trigger'));
  // A scene link can be stored either as trigger "change_scene" plus a
  // sceneChange target, or as the "change_scene:Target" shorthand the shipped
  // config uses. Keep the target whether or not the trigger dropdown happens to
  // be set, otherwise an imported sceneChange was silently dropped on export.
  assign('sceneChange', attr('data-scene-change'));
  if (element.trigger === 'external_app') {
    assign('externalAppPath', attr('data-external-app-path'));
    assign('externalAppReturn', attr('data-external-app-return'));
  } else if (element.trigger === 'set_variable') {
    assign('variableChange', attr('data-variable-change'));
    assign('variableChangeValue', attr('data-variable-change-value'));
  } else if (element.trigger === 'play_video' || element.trigger === 'play_image') {
    assign('mediaVariable', attr('data-media-variable'));
  }

  assign('triggerValue', attr('data-trigger-value'));
  // Target of youtube_search (command override), play_video_from_var (variable
  // name) and other trigger payloads; the player decodes it per trigger.
  assign('triggerTarget', attr('data-trigger-target'));
  assign('variable', attr('data-variable'));
  assign('command', attr('data-command'));
  assign('listVariable', attr('data-list-variable'));
  assign('placeholder', attr('data-placeholder'));
  assign('style', attr('data-style'));
  assign('icon', attr('data-icon'));
  // A text browser's source control defaults to "system", which is what the
  // player uses when the field is absent; only a declared or changed source is
  // part of the design.
  const rawSource = raw.source;
  if (attr('data-source') !== null && (rawSource !== undefined || attr('data-source') !== 'system')) {
    assign('source', attr('data-source'));
  }
  assign('jsonPath', attr('data-json-path'));
  assign('video', attr('data-video'));
  assign('videoVariable', attr('data-video-variable'));
  assign('mediaVariable', attr('data-media-variable'));
  if (attr('data-auto-refresh') !== null) element.autoRefresh = attr('data-auto-refresh') === 'true';
  if (attr('data-columns') !== null) assignInt('columns', attr('data-columns'));
  if (attr('data-rows') !== null) assignInt('rows', attr('data-rows'));

  // Text: a label the canvas synthesized is not part of the design.
  if (type === 'input') {
    const input = el.querySelector('.element-input');
    if (input) assign('text', input.value);
  } else {
    const textSpan = el.querySelector('.text-content');
    if (textSpan) {
      const synthesized = el.getAttribute('data-text-auto') === '1' &&
        textSpan.textContent === synthesizedTextFor(el);
      if (synthesized) assign('text', raw.text || '');
      else assign('text', textSpan.textContent);
    }
  }

  if (type === 'image') {
    const img = el.querySelector('.element-image');
    if (img && img.src) element.image = img.src;
  }

  return element;
};
globalThis.applyElementConfigAttributes = function applyElementConfigAttributes(el, data) {
  const set = (name, value) => {
    if (value === null || value === undefined) return;
    if (value === '') { el.removeAttribute(name); return; }
    el.setAttribute(name, String(value));
  };

  set('data-trigger', data.trigger);
  set('data-trigger-value', data.triggerValue);
  set('data-trigger-target', data.triggerTarget);
  set('data-scene-change', data.sceneChange);
  set('data-external-app-path', data.externalAppPath);
  set('data-external-app-return', data.externalAppReturn);
  set('data-variable-change', data.variableChange);
  set('data-variable-change-value', data.variableChangeValue);
  set('data-media-variable', data.mediaVariable);
  set('data-video-variable', data.videoVariable);
  set('data-video', data.video);
  set('data-media-variable', data.mediaVariable);
  set('data-variable', data.variable);
  set('data-list-variable', data.listVariable);
  set('data-command', data.command);
  set('data-placeholder', data.placeholder);
  set('data-style', data.style);
  set('data-icon', data.icon);
  set('data-source', data.source);
  set('data-json-path', data.jsonPath);
  set('data-image', data.image);
  if (data.autoRefresh !== undefined) set('data-auto-refresh', data.autoRefresh ? 'true' : 'false');
  if (data.columns !== undefined) set('data-columns', data.columns);
  if (data.rows !== undefined) set('data-rows', data.rows);

  // Colours/fonts were previously only kept for buttons and labels, so every
  // other element type lost them on export.
  set('data-color', data.color);
  set('data-bg-color', data.bgColor);
  set('data-font', data.font);

  if (data.color) el.style.color = data.color;
  if (data.bgColor) el.style.background = data.bgColor;
  if (data.font) el.style.fontSize = getFontSize(data.font) + 'px';
};
globalThis.buildEditorConfig = function buildEditorConfig() {
  // Export must reflect the live canvas: scenes[] only holds snapshots taken by
  // undo/autosave/scene operations, so sync before serialising.
  saveCurrentScene();
  // Variables the panel owns are merged last so its current state wins; the
  // rest comes back from the import unchanged.
  const exportedVariables = Object.assign({}, preservedVariables(), variables);
  if (backgroundPath) exportedVariables.backgroundImage = backgroundPath;
  const fontSizes = exportFontSizes();
  if (Object.keys(fontSizes).length > 0) exportedVariables.fontSizes = fontSizes;

  return Object.assign({}, importedConfig.top, {
    // Stamp the config schema version the player checks on load. Without this a
    // builder export carried no version, so the player could not tell how old
    // the file was and the migration path had nothing to key off. 1 is the
    // current format (player/config_schema.go ConfigSchemaVersion); it is copied
    // from an imported file when one already carries a version so re-exporting
    // an older design does not silently downgrade its stamp.
    schemaVersion: importedConfig.top && importedConfig.top.schemaVersion || CONFIG_SCHEMA_VERSION,
    // The player reads Width/Height for its logical canvas. The builder's size
    // controls therefore have to be written here, not only applied to the CSS
    // canvas, or a design authored at 1024x768 still loaded as 1280x720.
    Width: canvasWidth,
    Height: canvasHeight,
    title: document.getElementById('title').value,
    author: document.getElementById('author').value,
    description: document.getElementById('description').value,
    variables: exportedVariables,
    scenes: Object.keys(scenes).map(sceneName => Object.assign({}, importedConfig.scenes[sceneName] || {}, {
      name: sceneName,
      elements: scenes[sceneName].map(el => elementToConfig(el)),
      focusOrder: focusOrderForScene(sceneName)
    }))
  });
};
globalThis.toIntOrNull = function toIntOrNull(value) {
  if (value === null || value === undefined || value === '') return null;
  if (typeof value === 'number') return Number.isFinite(value) ? Math.round(value) : null;
  const text = String(value).trim().replace(/px$/i, '');
  if (text === '') return null;
  const n = Number(text);
  return Number.isFinite(n) ? Math.round(n) : null;
};
globalThis.toNumberOrNull = function toNumberOrNull(value) {
  if (value === null || value === undefined || value === '') return null;
  const n = Number(value);
  return Number.isFinite(n) ? n : null;
};
globalThis.uniqueSceneName = function uniqueSceneName(name, taken) {
  const base = String(name || '').trim() || 'Scene';
  if (!taken.has(base)) return base;
  let index = 2;
  while (taken.has(`${base} (${index})`)) index += 1;
  return `${base} (${index})`;
};
globalThis.normalizeElement = function normalizeElement(raw) {
  if (!raw || typeof raw !== 'object' || Array.isArray(raw)) return null;
  const type = String(raw.type || '').trim().toLowerCase();
  if (!type) return null;
  const element = Object.assign({}, raw);
  element.type = type === 'menu-element' ? 'menu' : type;
  element.x = toIntOrNull(raw.x) ?? 0;
  element.y = toIntOrNull(raw.y) ?? 0;
  // null means "the player decides the size", which is different from 0.
  element.width = toIntOrNull(raw.width);
  element.height = toIntOrNull(raw.height);
  if (typeof raw.text === 'number' || typeof raw.text === 'boolean') element.text = String(raw.text);
  const opacity = toNumberOrNull(raw.opacity);
  if (opacity === null) delete element.opacity;
  else element.opacity = Math.min(1, Math.max(0, opacity));
  if (raw.columns !== undefined) element.columns = toIntOrNull(raw.columns) ?? undefined;
  if (raw.rows !== undefined) element.rows = toIntOrNull(raw.rows) ?? undefined;
  if (element.columns === undefined) delete element.columns;
  if (element.rows === undefined) delete element.rows;
  if (raw.autoRefresh !== undefined) element.autoRefresh = raw.autoRefresh === true || raw.autoRefresh === 'true';
  return element;
};
globalThis.normalizeImportedConfig = function normalizeImportedConfig(raw) {
  if (!raw || typeof raw !== 'object' || Array.isArray(raw)) {
    throw new Error('The file does not contain a JukaHub config object.');
  }
  // Some files wrap the config in <jukaconfig> when they were converted badly.
  const source = (raw.jukaconfig && typeof raw.jukaconfig === 'object' && !Array.isArray(raw.jukaconfig))
    ? raw.jukaconfig : raw;

  let scenesInput = source.scenes;
  if (!scenesInput) throw new Error('This config has no "scenes". Is it a JukaHub config?');
  if (!Array.isArray(scenesInput)) {
    // A map of {sceneName: {elements: [...]}} is what older exports produced.
    if (typeof scenesInput === 'object') {
      scenesInput = Object.entries(scenesInput).map(([name, scene]) =>
        Object.assign({}, scene && typeof scene === 'object' ? scene : {}, { name }));
    } else {
      throw new Error('This config\'s "scenes" is not a list or an object.');
    }
  }

  const report = {
    scenes: 0,
    elements: 0,
    skippedElements: 0,
    renamedScenes: [],
    fixedFields: 0,
    warnings: []
  };
  const takenNames = new Set();
  const scenes = [];

  scenesInput.forEach((rawScene, index) => {
    if (!rawScene || typeof rawScene !== 'object') {
      report.warnings.push(`Scene ${index + 1} is not an object and was skipped.`);
      return;
    }
    const requested = typeof rawScene.name === 'string' ? rawScene.name.trim() : '';
    const name = uniqueSceneName(requested || `Scene ${index + 1}`, takenNames);
    // Words, not an arrow: the vendored Inter subset has no U+2192, so an arrow
    // would come out in a fallback font.
    if (requested && name !== requested) report.renamedScenes.push(`${requested} as ${name}`);
    takenNames.add(name);

    const elementsInput = Array.isArray(rawScene.elements) ? rawScene.elements : [];
    const elements = [];
    elementsInput.forEach(rawElement => {
      const element = normalizeElement(rawElement);
      if (!element) {
        report.skippedElements += 1;
        return;
      }
      // Numeric strings are valid to the Go loader ("x": "30"), so converting
      // them is not a repair and should not inflate the import report. Only a
      // value that could not be a number is counted.
      ['x', 'y', 'width', 'height', 'columns', 'rows'].forEach(key => {
        const value = rawElement[key];
        if (value === undefined || value === null || value === '') return;
        if (toIntOrNull(value) === null) report.fixedFields += 1;
      });
      elements.push(element);
    });

    scenes.push(Object.assign({}, rawScene, { name, elements }));
    report.scenes += 1;
    report.elements += elements.length;
  });

  if (scenes.length === 0) throw new Error('This config has no usable scenes.');

  const variables = (source.variables && typeof source.variables === 'object' && !Array.isArray(source.variables))
    ? JSON.parse(JSON.stringify(source.variables))
    : {};

  const width = toIntOrNull(source.Width ?? source.width ?? source.canvasWidth);
  const height = toIntOrNull(source.Height ?? source.height ?? source.canvasHeight);

  return {
    config: Object.assign({}, source, {
      scenes,
      variables,
      Width: width && width > 0 ? width : DEFAULT_SCENE_WIDTH,
      Height: height && height > 0 ? height : DEFAULT_SCENE_HEIGHT
    }),
    report
  };
};
globalThis.importReportMessage = function importReportMessage(report) {
  const parts = [`${report.scenes} scene${report.scenes === 1 ? '' : 's'}`, `${report.elements} element${report.elements === 1 ? '' : 's'} imported`];
  if (report.skippedElements) parts.push(`${report.skippedElements} invalid element${report.skippedElements === 1 ? '' : 's'} skipped`);
  if (report.fixedFields) parts.push(`${report.fixedFields} field${report.fixedFields === 1 ? '' : 's'} repaired`);
  if (report.renamedScenes.length) parts.push(`renamed: ${report.renamedScenes.join(', ')}`);
  return parts.join(' · ');
};
globalThis.parseConfigText = function parseConfigText(text, fileName) {
  const trimmed = String(text || '').trim();
  if (!trimmed) throw new Error('The file is empty.');
  const looksXml = /\.xml$/i.test(fileName || '') || trimmed.startsWith('<?xml') || trimmed.startsWith('<');
  if (looksXml) return xmlToJson(text);
  try {
    return JSON.parse(text);
  } catch (e) {
    throw new Error('JSON could not be parsed — ' + e.message);
  }
};
globalThis.importConfigFile = function importConfigFile(file) {
  if (!file) return;
  if (file.size > MAX_CONFIG_BYTES) {
    const mb = (file.size / (1024 * 1024)).toFixed(1);
    showToast(`That file is ${mb} MB, too large for a JukaHub config (limit 5 MB)`, 'error');
    announce('Import failed: file too large');
    return;
  }
  const reader = new FileReader();
  reader.onerror = () => showToast('Could not read that file', 'error');
  reader.onload = event => {
    try {
      const parsed = parseConfigText(String(event.target.result || ''), file.name || '');
      const { config, report } = normalizeImportedConfig(parsed);
      if (autoSaveTimer) {
        clearTimeout(autoSaveTimer);
        autoSaveTimer = null;
      }
      importedConfigSnapshot = JSON.parse(JSON.stringify(config));
      loadJukaApp(config);
      scheduleAutoSave();
      refreshReloadButtonState();
      scheduleValidationRefresh();

      const repaired = report.skippedElements > 0 || report.renamedScenes.length > 0 || report.warnings.length > 0;
      showToast(importReportMessage(report), repaired ? 'info' : 'success');
      if (report.warnings.length) showToast(report.warnings[0], 'warning');
      announce(`Imported ${file.name || 'config'}: ${importReportMessage(report)}.`);
    } catch (error) {
      showToast('Error loading config: ' + error.message, 'error');
      announce('Import failed: ' + error.message);
    }
  };
  reader.readAsText(file);
};
// A theme JSON from --theme-from-image carries the 18 colour roles. The
// builder applies the three typed colours and the background it can actually
// preview, and keeps the full palette in Custom so it survives an export.
globalThis.themePatchFromImport = function themePatchFromImport(theme) {
  if (!theme || typeof theme !== 'object' || Array.isArray(theme)) {
    throw new Error('That is not a theme object');
  }
  const roles = ['background', 'buttonColor', 'labelColor', 'inputColor',
    'surface', 'surfaceAlt', 'surfaceRaised', 'textPrimary', 'textSecondary',
    'textTertiary', 'borderSubtle', 'borderDefault', 'borderFocus',
    'success', 'warning', 'danger', 'info', 'overlay'];
  const colour = /^#[0-9a-f]{6}([0-9a-f]{2})?$/i;
  const patch = {};
  for (const role of roles) {
    const value = theme[role];
    if (typeof value !== 'string' || !colour.test(value.trim())) {
      throw new Error(`Theme is missing a valid ${role} colour`);
    }
    patch[role] = value.trim().toLowerCase();
  }
  const name = typeof theme.name === 'string' ? theme.name.trim() : '';
  if (!name) throw new Error('Theme has no name');
  return {
    buttonColor: patch.buttonColor,
    labelColor: patch.labelColor,
    inputColor: patch.inputColor,
    background: patch.background,
    theme_import: { name, colours: patch },
  };
};
globalThis.importThemeFile = function importThemeFile(file) {
  if (!file) return;
  if (file.size > MAX_CONFIG_BYTES) {
    showToast('That theme file is too large', 'error');
    return;
  }
  const reader = new FileReader();
  reader.onerror = () => showToast('Could not read that theme', 'error');
  reader.onload = event => {
    try {
      const patch = themePatchFromImport(JSON.parse(String(event.target.result || '')));
      if (typeof pushUndo === 'function') pushUndo('import theme');
      if (!globalThis.variables || typeof globalThis.variables !== 'object') globalThis.variables = {};
      if (!globalThis.variables.Custom || typeof globalThis.variables.Custom !== 'object') globalThis.variables.Custom = {};
      Object.assign(globalThis.variables, patch);
      Object.assign(globalThis.variables.Custom, patch);
      if (typeof applyPreviewVariables === 'function') applyPreviewVariables();
      if (typeof renderCanvas === 'function') renderCanvas();
      if (typeof scheduleAutoSave === 'function') scheduleAutoSave();
      showToast(`Theme "${patch.theme_import.name}" applied`, 'success');
      announce(`Imported theme ${patch.theme_import.name}.`);
    } catch (error) {
      showToast('Theme import failed: ' + error.message, 'error');
    }
  };
  reader.readAsText(file);
};
globalThis.setupConfigDrop = function setupConfigDrop() {
  const dropZone = document.getElementById('canvasWrapper') || canvas;
  if (!dropZone) return;
  const acceptsFiles = event => Array.from(event.dataTransfer?.types || []).includes('Files');
  dropZone.addEventListener('dragover', event => {
    if (!acceptsFiles(event)) return;
    event.preventDefault();
    event.dataTransfer.dropEffect = 'copy';
    dropZone.classList.add('config-drop-active');
  });
  dropZone.addEventListener('dragleave', event => {
    if (event.target === dropZone) dropZone.classList.remove('config-drop-active');
  });
  dropZone.addEventListener('drop', event => {
    if (!acceptsFiles(event)) return;
    event.preventDefault();
    dropZone.classList.remove('config-drop-active');
    const file = event.dataTransfer.files && event.dataTransfer.files[0];
    if (file) importConfigFile(file);
  });
};

const RAW_ELEMENT_ATTR = 'data-raw';

// Keep the original global binding live for the other concerns and tests.
Object.defineProperty(globalThis, "RAW_ELEMENT_ATTR", {
  configurable: true,
  enumerable: true,
  get: () => RAW_ELEMENT_ATTR,
  set: (value) => { RAW_ELEMENT_ATTR = value; },
});

let importedConfig = { top: {}, variables: {}, scenes: {} };

// Keep the original global binding live for the other concerns and tests.
Object.defineProperty(globalThis, "importedConfig", {
  configurable: true,
  enumerable: true,
  get: () => importedConfig,
  set: (value) => { importedConfig = value; },
});

let importedConfigSnapshot = null;

// Keep the original global binding live for the other concerns and tests.
Object.defineProperty(globalThis, "importedConfigSnapshot", {
  configurable: true,
  enumerable: true,
  get: () => importedConfigSnapshot,
  set: (value) => { importedConfigSnapshot = value; },
});


// refreshReloadButtonState is published by the function prelude above.


const IMPORTED_TOP_KEYS = ['AppName', 'Version', 'Width', 'Height', 'Background', 'FontPath', 'channel_profile'];

// Keep the original global binding live for the other concerns and tests.
Object.defineProperty(globalThis, "IMPORTED_TOP_KEYS", {
  configurable: true,
  enumerable: true,
  get: () => IMPORTED_TOP_KEYS,
  set: (value) => { IMPORTED_TOP_KEYS = value; },
});

// Variables the builder edits through its own controls (background picker and
// the font-size inputs). Every other imported variable is written back out
// untouched: a fixed allow-list here used to drop settings the panel never
// showed - inputColor, weatherUnit, screenWidth, fileExplorerRoot, and the
// colour half of a config whose colours live under variables.Custom.
const EDITOR_OWNED_VARIABLES = ['backgroundImage', 'fontSizes'];

// Keep the original global binding live for the other concerns and tests.
Object.defineProperty(globalThis, "EDITOR_OWNED_VARIABLES", {
  configurable: true,
  enumerable: true,
  get: () => EDITOR_OWNED_VARIABLES,
  set: (value) => { EDITOR_OWNED_VARIABLES = value; },
});


// The control default each font role starts with, so an untouched control is
// not mistaken for a design decision.
const DEFAULT_FONT_SIZES = { title: 48, big: 36, medium: 24, small: 18 };

// Keep the original global binding live for the other concerns and tests.
Object.defineProperty(globalThis, "DEFAULT_FONT_SIZES", {
  configurable: true,
  enumerable: true,
  get: () => DEFAULT_FONT_SIZES,
  set: (value) => { DEFAULT_FONT_SIZES = value; },
});


// Font sizes the design actually sets: a role is exported when the import had
// it (the user may have edited the value since) or when the input no longer
// holds the default. Writing all four unconditionally invented settings for a
// config that never specified them.
// exportFontSizes is published by the function prelude above.


// resetImportedConfig is published by the function prelude above.


// preservedVariables is published by the function prelude above.


// elementRawData is published by the function prelude above.


// setElementRawData is published by the function prelude above.


// A Text Browser on the canvas names its data source. The label used to start
// with an emoji (a desktop computer before "System"), which Inter does not
// draw, so it came out in the platform's emoji font; the source is a drawn icon
// beside the name now.
const TEXT_BROWSER_SOURCES = {
  system: { name: 'System', icon: 'monitor' },
  zeroconf: { name: 'Zeroconf', icon: 'search' },
  json: { name: 'JSON', icon: 'clipboard' }
};

// Keep the original global binding live for the other concerns and tests.
Object.defineProperty(globalThis, "TEXT_BROWSER_SOURCES", {
  configurable: true,
  enumerable: true,
  get: () => TEXT_BROWSER_SOURCES,
  set: (value) => { TEXT_BROWSER_SOURCES = value; },
});


// textBrowserSource is published by the function prelude above.


// setTextBrowserLabel shows `source` on a canvas Text Browser. The icon sits
// beside .text-content rather than inside it, so the text that the export and
// the variable highlighter read is the bare name.
// setTextBrowserLabel is published by the function prelude above.


// The label the canvas paints for an element that carries no text of its own.
// synthesizedTextFor is published by the function prelude above.


// One config element built from the live DOM, starting from whatever the import
// preserved so fields the builder does not model survive a round trip.
// elementToConfig is published by the function prelude above.


// Every element attribute the builder owns, applied from the imported config.
// This is the mirror of elementToConfig: whatever the builder writes to the DOM
// on import must survive a round trip back to the same config shape, so the
// export path and the import path are kept in sync by hand and by the harness.
// applyElementConfigAttributes is published by the function prelude above.


// The single source of truth for both exporters, so the JSON and XML exports can
// never drift apart again. The config the browser serialises is the same shape
// the player's loaders accept, including the metadata fields they both read.
// CONFIG_SCHEMA_VERSION is the config format the player checks on load
// (player/config_schema.go ConfigSchemaVersion, currently 1). The builder stamps
// every export with it so the player can tell how old a file is and migrate
// forward; a file from the future is refused rather than half-read.
const CONFIG_SCHEMA_VERSION = 1;

// Keep the original global binding live for the other concerns and tests.
Object.defineProperty(globalThis, "CONFIG_SCHEMA_VERSION", {
  configurable: true,
  enumerable: true,
  get: () => CONFIG_SCHEMA_VERSION,
  set: (value) => { CONFIG_SCHEMA_VERSION = value; },
});


// buildEditorConfig is published by the function prelude above.


// ============================================================================
// Import normalisation and design validation
// ============================================================================
// A jukaconfig.json in the wild is not always the exact shape the builder writes:
// the Go player accepts numeric strings, the XML path emits strings, older files
// omit Width/Height, and hand-edited files can repeat a scene name. Import used
// to trust the file completely, so a single bad element aborted the whole load
// with "Cannot read properties of undefined". This normalises first and reports
// what it changed.

// Every type the Go renderer draws (player/core.go), plus "menu", which is the
// builder's own scene bar. Keeping this list in sync matters: a config that uses
// a feature tile the builder does not expose is still valid on the device.
const PLAYER_ELEMENT_TYPES = [
  'button', 'label', 'image', 'input', 'menu', 'video', 'dynamiclist',
  'textlog', 'textbrowser', 'searchresults', 'piechart', 'favorites',
  'unitconverter', 'chat', 'shortslist', 'canvas', 'packagelist', 'recent',
  'themegallery', 'toggle'
];

// Keep the original global binding live for the other concerns and tests.
Object.defineProperty(globalThis, "PLAYER_ELEMENT_TYPES", {
  configurable: true,
  enumerable: true,
  get: () => PLAYER_ELEMENT_TYPES,
  set: (value) => { PLAYER_ELEMENT_TYPES = value; },
});

const FONT_ROLES = ['title', 'big', 'medium', 'small'];

// Keep the original global binding live for the other concerns and tests.
Object.defineProperty(globalThis, "FONT_ROLES", {
  configurable: true,
  enumerable: true,
  get: () => FONT_ROLES,
  set: (value) => { FONT_ROLES = value; },
});


// Scenes the Go player builds UI for at runtime (registerScene in about.go,
// calculator.go, dashboard.go, …). A config ships them as menu targets with an
// empty elements list on purpose, so an empty scene is not a mistake for these.
// Keep this in sync with the registerScene init() calls in player/*.go.
const PLAYER_BUILT_SCENES = [
  'Alarm', 'Calculator', 'About', 'Dashboard', 'Dictionary', 'Games',
  'JukaLand', 'MusicPlayer', 'Notes', 'Patch', 'Pomodoro', 'PDFReader', 'Terminal'
];

// Keep the original global binding live for the other concerns and tests.
Object.defineProperty(globalThis, "PLAYER_BUILT_SCENES", {
  configurable: true,
  enumerable: true,
  get: () => PLAYER_BUILT_SCENES,
  set: (value) => { PLAYER_BUILT_SCENES = value; },
});


// Element types whose renderer fills its own background and lays out its own
// text, so naive contrast and text-width checks against the scene colours do
// reflect nothing the player actually draws.
const PLAYER_SELF_PAINTING_TYPES = ['textbrowser', 'chat', 'shortslist', 'canvas', 'themegallery'];

// Keep the original global binding live for the other concerns and tests.
Object.defineProperty(globalThis, "PLAYER_SELF_PAINTING_TYPES", {
  configurable: true,
  enumerable: true,
  get: () => PLAYER_SELF_PAINTING_TYPES,
  set: (value) => { PLAYER_SELF_PAINTING_TYPES = value; },
});

const DEFAULT_SCENE_WIDTH = 1280;

// Keep the original global binding live for the other concerns and tests.
Object.defineProperty(globalThis, "DEFAULT_SCENE_WIDTH", {
  configurable: true,
  enumerable: true,
  get: () => DEFAULT_SCENE_WIDTH,
  set: (value) => { DEFAULT_SCENE_WIDTH = value; },
});

const DEFAULT_SCENE_HEIGHT = 720;

// Keep the original global binding live for the other concerns and tests.
Object.defineProperty(globalThis, "DEFAULT_SCENE_HEIGHT", {
  configurable: true,
  enumerable: true,
  get: () => DEFAULT_SCENE_HEIGHT,
  set: (value) => { DEFAULT_SCENE_HEIGHT = value; },
});


// toIntOrNull is published by the function prelude above.


// toNumberOrNull is published by the function prelude above.


// uniqueSceneName is published by the function prelude above.


// normalizeElement is published by the function prelude above.


// Accepts a JSON object (or XML already converted to one) and returns a safe
// config plus a report of everything that had to be repaired.
// normalizeImportedConfig is published by the function prelude above.


// importReportMessage is published by the function prelude above.


let lastImportReport = null;

// Keep the original global binding live for the other concerns and tests.
Object.defineProperty(globalThis, "lastImportReport", {
  configurable: true,
  enumerable: true,
  get: () => lastImportReport,
  set: (value) => { lastImportReport = value; },
});


// parseConfigText is published by the function prelude above.


// One import path for the Load button and for dropping a file on the canvas, so
// a dropped file and a picked file behave identically.
// A real jukaconfig is tens of kilobytes. Reading a huge or wrong file (a video
// dropped on the canvas, say) as text would freeze the tab, so refuse it first.
const MAX_CONFIG_BYTES = 5 * 1024 * 1024;

// Keep the original global binding live for the other concerns and tests.
Object.defineProperty(globalThis, "MAX_CONFIG_BYTES", {
  configurable: true,
  enumerable: true,
  get: () => MAX_CONFIG_BYTES,
  set: (value) => { MAX_CONFIG_BYTES = value; },
});


// importConfigFile is published by the function prelude above.


// setupConfigDrop is published by the function prelude above.


// --- Colour helpers (the player accepts #rrggbb and "r,g,b") -----------------
