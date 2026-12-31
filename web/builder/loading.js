// web/builder/loading.js — XML/JSON conversion, clear, scene saving and config loading.
//
// Loaded by web/builder/main.js as an ES module in browsers, and by the classic
// fallback script.js (for jsdom and older browsers) in the same order. The
// original editor's globals stay reachable through the live properties below:
// tests and the other concerns use the same public surface.

// Top-level functions are published before this module's own statements.
globalThis.exportConfigXml = function exportConfigXml(force) {
  if (!force && !exportWithValidation('xml')) return;
  const config = buildEditorConfig();

  const xmlStr = configToXml(config);
  const dataStr = 'data:application/xml;charset=utf-8,' + encodeURIComponent(xmlStr);
  const downloadAnchorNode = document.createElement('a');
  downloadAnchorNode.href = dataStr;
  downloadAnchorNode.download = 'jukaconfig.xml';
  document.body.appendChild(downloadAnchorNode);
  downloadAnchorNode.click();
  downloadAnchorNode.remove();
  showToast('Exported jukaconfig.xml', 'success');
};
globalThis.escapeXml = function escapeXml(str) {
  if (str == null) return '';
  return String(str)
    .replace(/&/g, '&amp;')
    .replace(/</g, '&lt;')
    .replace(/>/g, '&gt;')
    .replace(/"/g, '&quot;')
    .replace(/'/g, '&apos;');
};
globalThis.xmlEscapeKey = function xmlEscapeKey(key) {
  return key.replace(/[^a-zA-Z0-9_-]/g, '_');
};
globalThis.xmlAttrs = function xmlAttrs(pairs) {
  return pairs
    .filter(pair => pair[1] !== undefined && pair[1] !== null && pair[1] !== '')
    .map(pair => ' ' + pair[0] + '="' + escapeXml(pair[1]) + '"')
    .join('');
};
globalThis.variablesToXml = function variablesToXml(vars, indent) {
  let xml = '';
  for (const [key, val] of Object.entries(vars || {})) {
    const tag = xmlEscapeKey(key);
    if (val !== null && typeof val === 'object') {
      // An empty block carries no information - and XML cannot express the
      // difference between an empty string and an empty map - so it is skipped.
      if (Object.keys(val).length === 0) continue;
      xml += indent + '<' + tag + '>\n' + variablesToXml(val, indent + '  ') + indent + '</' + tag + '>\n';
    } else {
      xml += indent + '<' + tag + '>' + escapeXml(val) + '</' + tag + '>\n';
    }
  }
  return xml;
};
globalThis.configToXml = function configToXml(config) {
  let xml = '<?xml version="1.0" encoding="UTF-8"?>\n<jukaconfig>\n';

  // Top-level metadata
  xml += '  <title>' + escapeXml(config.title) + '</title>\n';
  xml += '  <author>' + escapeXml(config.author) + '</author>\n';
  xml += '  <description>' + escapeXml(config.description) + '</description>\n';

  // Player metadata the builder does not edit, but must not drop: without these
  // an XML export lost the app name, canvas size, background, font and the
  // channel profile that the player needs.
  if (config.AppName) xml += '  <appName>' + escapeXml(config.AppName) + '</appName>\n';
  if (config.Version) xml += '  <version>' + escapeXml(config.Version) + '</version>\n';
  if (config.Width) xml += '  <width>' + escapeXml(config.Width) + '</width>\n';
  if (config.Height) xml += '  <height>' + escapeXml(config.Height) + '</height>\n';
  if (config.Background) xml += '  <background>' + escapeXml(config.Background) + '</background>\n';
  if (config.FontPath) xml += '  <fontPath>' + escapeXml(config.FontPath) + '</fontPath>\n';
  if (config.channel_profile) {
    xml += '  <channelProfile channelId="' + escapeXml(config.channel_profile.channel_id || '') +
      '" token="' + escapeXml(config.channel_profile.token || '') + '" />\n';
  }

  // Variables
  if (config.variables) {
    xml += '  <variables>\n' + variablesToXml(config.variables, '    ') + '  </variables>\n';
  }

  // Scenes
  if (config.scenes) {
    xml += '  <scenes>\n';
    for (const scene of config.scenes) {
      xml += '    <scene' + xmlAttrs([
        ['name', scene.name],
        ['icon', scene.icon],
        ['description', scene.description],
        ['background', scene.background],
        ['layout', scene.layout],
        ['focusOrder', Array.isArray(scene.focusOrder) ? scene.focusOrder.join(',') : '']
      ]) + '>\n';

      for (const el of scene.elements) {
        const attrs = xmlAttrs(XML_ELEMENT_ATTRS.map(name => [name, el[name]]));
        if (el.text !== undefined && el.text !== null && el.text !== '') {
          xml += '      <element' + attrs + '>' + escapeXml(el.text) + '</element>\n';
        } else {
          xml += '      <element' + attrs + ' />\n';
        }
      }
      xml += '    </scene>\n';
    }
    xml += '  </scenes>\n';
  }

  xml += '</jukaconfig>';
  return xml;
};
globalThis.coerceXmlValue = function coerceXmlValue(text) {
  const raw = String(text);
  const trimmed = raw.trim();
  if (/^(true|false)$/i.test(trimmed)) return trimmed.toLowerCase() === 'true';
  if (/^[+-]?\d+$/.test(trimmed)) {
    const n = parseInt(trimmed, 10);
    if (String(n) === trimmed) return n;
  }
  if (/^[+-]?(\d+\.\d*|\.\d+)([eE][+-]?\d+)?$/.test(trimmed)) {
    const f = parseFloat(trimmed);
    if (!Number.isNaN(f)) return f;
  }
  return raw;
};
globalThis.xmlVariablesToObject = function xmlVariablesToObject(el) {
  const out = {};
  for (const child of el.children) {
    if (child.children.length > 0) out[child.tagName] = xmlVariablesToObject(child);
    else out[child.tagName] = coerceXmlValue(child.textContent);
  }
  return out;
};
globalThis.xmlToJson = function xmlToJson(xmlStr) {
  const parser = new DOMParser();
  const doc = parser.parseFromString(xmlStr, 'application/xml');
  const parseError = doc.querySelector('parsererror');
  if (parseError) {
    throw new Error('Invalid XML: ' + parseError.textContent.substring(0, 120));
  }

  const root = doc.querySelector('jukaconfig');
  if (!root) throw new Error('Root element <jukaconfig> not found');

  function getText(el) { return el ? el.textContent : ''; }

  const config = {
    title: getText(root.querySelector(':scope > title')),
    author: getText(root.querySelector(':scope > author')),
    description: getText(root.querySelector(':scope > description')),
    variables: {},
    scenes: []
  };

  // Optional player metadata (only present when exported by a builder/player
  // that supports it) is read back so a round trip keeps it.
  const metaText = (tag) => {
    const el = root.querySelector(':scope > ' + tag);
    return el ? getText(el) : '';
  };
  const metaInt = (tag) => {
    const value = parseInt(metaText(tag), 10);
    return Number.isNaN(value) ? '' : value;
  };
  const appName = metaText('appName');
  if (appName) config.AppName = appName;
  const version = metaText('version');
  if (version) config.Version = version;
  const width = metaInt('width');
  if (width !== '') config.Width = width;
  const height = metaInt('height');
  if (height !== '') config.Height = height;
  const background = metaText('background');
  if (background) config.Background = background;
  const fontPath = metaText('fontPath');
  if (fontPath) config.FontPath = fontPath;
  const channel = root.querySelector(':scope > channelProfile');
  if (channel) {
    config.channel_profile = {
      channel_id: channel.getAttribute('channelId') || '',
      token: channel.getAttribute('token') || ''
    };
  }

  // Parse <variables> (recursively: values may be nested blocks)
  const varsEl = root.querySelector(':scope > variables');
  if (varsEl) config.variables = xmlVariablesToObject(varsEl);

  // Parse <scenes>
  const scenesEl = root.querySelector(':scope > scenes');
  if (scenesEl) {
    for (const sceneEl of scenesEl.querySelectorAll(':scope > scene')) {
      const scene = { name: sceneEl.getAttribute('name') || '', elements: [] };
      ['icon', 'description', 'background', 'layout'].forEach(key => {
        if (sceneEl.getAttribute(key)) scene[key] = sceneEl.getAttribute(key);
      });

      for (const el of sceneEl.querySelectorAll(':scope > element')) {
        const element = {
          type: el.getAttribute('type') || '',
          x: parseInt(el.getAttribute('x'), 10) || 0,
          y: parseInt(el.getAttribute('y'), 10) || 0
        };
// Only keep sizes the element actually declares; an omitted/empty size
// means the player sizes the element itself. An explicit zero stays explicit —
// the player treats "0" as a real size, not "leave it out".
        if (el.hasAttribute('width') && el.getAttribute('width') !== '') element.width = parseInt(el.getAttribute('width'), 10);
        if (el.hasAttribute('height') && el.getAttribute('height') !== '') element.height = parseInt(el.getAttribute('height'), 10);

        XML_ELEMENT_ATTRS.forEach(name => {
          if (name === 'type' || name === 'x' || name === 'y' || name === 'width' || name === 'height') return;
          if (!el.hasAttribute(name)) return;
          const value = el.getAttribute(name);
          if (value === '') return;
          if (name === 'opacity') element.opacity = parseFloat(value);
          else if (name === 'columns' || name === 'rows') element[name] = parseInt(value, 10);
          else if (name === 'autoRefresh') element.autoRefresh = value === 'true';
          else element[name] = value;
        });

        const text = getText(el);
        if (text) element.text = text;
        scene.elements.push(element);
      }
      config.scenes.push(scene);
    }
  }

  return config;
};
globalThis.clearAll = async function clearAll() {
  // In-app confirm: window.confirm stopped the page and its wording could not
  // be announced by the app. Cancelling returns before anything is touched.
  const confirmed = await openAskDialog({
    kind: 'confirm',
    title: 'Clear the whole project?',
    message: 'Every scene, element and variable goes. Undo brings the whole project back.',
    confirmText: 'Clear project',
    danger: true,
  });
  if (confirmed) {
    pushUndo('clear project');
    // The inspector would otherwise keep editing an element that is gone.
    clearSelectionState();
    scenes = { 'Scene 1': [] };
    currentScene = 'Scene 1';
    variables = {};
    canvas.innerHTML = '';
    sceneSelector.innerHTML = '';
    variablesList.innerHTML = '';

    const option = document.createElement('option');
    option.value = 'Scene 1';
    option.textContent = 'Scene 1';
    sceneSelector.appendChild(option);
    sceneSelector.value = 'Scene 1';

    document.getElementById('title').value = '';
    document.getElementById('author').value = '';
    document.getElementById('description').value = '';
    titleSizeInput.value = 48;
    bigSizeInput.value = 36;
    mediumSizeInput.value = 24;
    smallSizeInput.value = 18;

    canvas.style.backgroundImage = '';
    canvas.style.backgroundSize = '';
    backgroundPath = '';
    // Everything the previous config carried that the builder does not model (theme
    // colours, font paths, player settings, per-scene extras) is kept and written
    // back on export, and only an import reset it — so a cleared project used to
    // export the last website's metadata.
    resetImportedConfig({});
    // The Check panel's "Imported: …" line described the project that just went.
    lastImportReport = null;

    updateCanvasSize();
    // Part of the clear, not a step of its own: one Undo must bring the whole
    // project back, as the toast below promises (it used to only remove this
    // menu and leave an empty scene).
    addElement('menu', 0, canvasHeight - 50, false);
    updateSceneBadge();

    document.querySelectorAll('.menu').forEach(menu => {
      updateMenuSceneButtons(menu);
    });

    updateSceneChangeSelector();
    updateVariableChangeSelector();
    // The cleared design is what the workspace has to show, exactly as a loaded
    // one would: no device Background, no Background path, and a Check badge
    // counting the cleared project rather than the one that just went.
    applyLoadedDesignState();
    // The snapshot pushed above is what makes Clear All recoverable, so the
    // history is deliberately kept: the button's own tooltip promises Undo. The
    // clear also has to be what the next open restores (core.js loads the
    // auto-save first), so save it here rather than removing the save it had
    // already written — a removed save let the shipped design come back.
    scheduleAutoSave();
    showToast('Project cleared — Undo restores it', 'success');
  }
};
globalThis.saveCurrentScene = function saveCurrentScene() {
  // Preview rewrites $variables on the canvas in place, so while it is active
  // the copy taken on entering preview is the design. Capturing the canvas here
  // let the autosave, which preview's own repaint triggers, replace "$name"
  // with its resolved value for good half a second into any preview.
  if (previewMode) return;
  scenes[currentScene] = Array.from(canvas.children).map(el => el.cloneNode(true));
  renderFocusOrder();
};
globalThis.renameScene = async function renameScene() {
  const asked = await openAskDialog({
    title: 'Rename scene',
    message: 'Buttons and triggers that point at this scene follow the new name.',
    label: 'Scene name',
    value: currentScene,
    confirmText: 'Rename',
  });
  if (asked === null) return; // cancelled: nothing touched
  const newName = String(asked).trim();
  if (!newName || newName === currentScene) return;
  // Renaming onto an existing scene used to return without a word, so the
  // name was typed, confirmed and quietly dropped.
  if (sceneExists(newName)) {
    showToast(`A scene named "${newName}" already exists`, 'warning');
    return;
  }
  pushUndo('rename scene');
  const oldName = currentScene;

  // Update scenes object
  scenes[newName] = scenes[currentScene];
  delete scenes[currentScene];

  // Update scene selector
  const option = findSceneOption(oldName);
  if (option) {
    option.value = newName;
    option.textContent = newName;
  }

  currentScene = newName;
  retargetSceneLinks(oldName, newName);
  sceneSelector.value = newName;
  updateSceneBadge();

  // Update all menu scene buttons
  updateAllMenuSceneButtons();
  updateAllStoredMenus();

  // Update scene change selector
  updateSceneChangeSelector();
  scheduleAutoSave();
  showToast(`Scene renamed to "${newName}"`, 'success');
};
globalThis.deleteScene = async function deleteScene() {
  if (Object.keys(scenes).length <= 1) {
    // A toast, not a native alert: every other refusal in the builder is
    // non-blocking and announced through the toast container, and a modal
    // alert here interrupted the scene bar under the clicking pointer.
    showToast('Cannot delete the only scene.', 'warning');
    return;
  }

  // The in-app confirm leaves the scene untouched on cancel, as the native one
  // did, without stopping the page.
  const confirmed = await openAskDialog({
    kind: 'confirm',
    title: `Delete "${currentScene}"?`,
    message: 'Its elements go with it. Undo brings the scene back.',
    confirmText: 'Delete scene',
    danger: true,
  });
  if (confirmed) {
    pushUndo('delete scene');
    const removedScene = currentScene;
    // Find next scene to show
    const sceneNames = Object.keys(scenes);
    const currentIndex = sceneNames.indexOf(currentScene);
    const nextScene = currentIndex > 0 ? sceneNames[currentIndex - 1] : sceneNames[1];

    // Delete scene
    delete scenes[currentScene];

    // Remove from selector
    const option = findSceneOption(currentScene);
    if (option) option.remove();

    // Switch to next scene
    currentScene = nextScene;
    sceneSelector.value = nextScene;
    loadScene(nextScene);
    updateSceneBadge();

    // Update all menu scene buttons
    updateAllMenuSceneButtons();
    updateAllStoredMenus();

    // Update scene change selector
    updateSceneChangeSelector();
    scheduleAutoSave();
    showToast(`Scene "${removedScene}" deleted`, 'success');
  }
};
globalThis.loadDefaultConfig = function loadDefaultConfig(onFailure) {
  fetch('player/jukaconfig.json')
    .then(response => {
      if (!response.ok) {
        throw new Error('jukaconfig.json not found');
      }
      return response.json();
    })
    .then(config => {
      loadJukaApp(config);
    })
    .catch(error => {
      console.warn('Could not load player/jukaconfig.json, falling back to the autosave:', error.message);
      if (onFailure) onFailure();
    });
};
globalThis.loadJukaApp = function loadJukaApp(input) {
  // Normalise before touching any builder state: one malformed element must not
  // leave the workspace half-loaded. The report is shown by the Check panel.
  const normalized = normalizeImportedConfig(input);
  const data = normalized.config;
  lastImportReport = normalized.report;

  // Remember everything the builder does not model, so the export keeps it.
  resetImportedConfig(data);

  // The config's logical canvas is the design's canvas, not whatever size the
  // previous project used.
  canvasWidth = data.Width || DEFAULT_SCENE_WIDTH;
  canvasHeight = data.Height || DEFAULT_SCENE_HEIGHT;
  syncCanvasSizeControls();

  // Clear existing elements
  const variableChangeSelectorEl = document.getElementById('variableChangeSelector');
  if (variableChangeSelectorEl) variableChangeSelectorEl.innerHTML = '';
  canvas.innerHTML = '';

  // Load app info
  document.getElementById('title').value = data.title || '';
  document.getElementById('author').value = data.author || '';
  document.getElementById('description').value = data.description || '';

  // Load font sizes, falling back to defaults when absent in the imported file.
  const fontSizes = (data.variables && data.variables.fontSizes) || {};
  document.getElementById('titleSize').value = fontSizes.title ?? 48;
  document.getElementById('bigSize').value = fontSizes.big ?? 36;
  document.getElementById('mediumSize').value = fontSizes.medium ?? 24;
  document.getElementById('smallSize').value = fontSizes.small ?? 18;

  // Load background and clear a previous config's background if absent.
  backgroundPath = (data.variables && data.variables.backgroundImage) || '';
  canvas.style.backgroundImage = backgroundPath ? `url(${backgroundPath})` : '';
  canvas.style.backgroundSize = backgroundPath ? 'cover' : '';
  // Its device Background, its Background path and its Check count: the same
  // state a reload has to leave behind (history.js).
  applyLoadedDesignState();
  // Clear existing scenes and variables
  scenes = {};
  variables = {};
  variablesList.innerHTML = '';

  // Load variables. Keys the panel edits through dedicated controls stay out
  // of the flat list, but their values still round-trip: the settings controls
  // carry the device-resolved values on import and write changes back, so the
  // export always produces what the player would read.
  if (data.variables) {
    for (const key in data.variables) {
      if (!isSettingVariableKey(key)) {
        variables[key] = data.variables[key];

        // Add variable to UI
        appendVariableItem(key, data.variables[key]);
      }
    }
    // A working copy of the config's Custom object (colour refs, theme_preset,
    // nested blocks?) feeds the effective-value lookups and export write-backs.
    variables.Custom = JSON.parse(JSON.stringify(
      (typeof data.variables.Custom === 'object' && data.variables.Custom) ? data.variables.Custom : {}));
  }
  if (!variables.Custom) variables.Custom = {};

  // Settings section of the App Info panel <- the values the device resolves
  // (Custom keys beat typed fields, exactly like cfg syncVariableOverrides).
  applyConfigSettingsToControls();

  // Load scenes
  const sceneSelector = document.getElementById('sceneSelector');
  sceneSelector.innerHTML = '';
  scenes = {};

  data.scenes.forEach(scene => {
    scenes[scene.name] = [];

    // Add scene to selector
    const option = document.createElement('option');
    option.value = scene.name;
    option.textContent = scene.name;
    sceneSelector.appendChild(option);

    // Load scene elements. They are stored, not drawn: loadScene() below puts
    // the current scene on the canvas (and wires it). Appending every element
    // of every scene to the live canvas first, wiring each one, then clearing
    // it again only cost time on import.
    scene.elements.forEach((elementData, index) => {
      const el = createElementFromData(elementData, String(scene.layout || '').trim().toLowerCase());
      if (!el) return;
      const rank = Array.isArray(scene.focusOrder) ? scene.focusOrder.indexOf(index) : -1;
      if (rank >= 0) el.setAttribute('data-focus-order', String(rank));
      scenes[scene.name].push(el);
    });
  });

  // Set current scene
  if (data.scenes.length > 0) {
    currentScene = data.scenes[0].name;
    sceneSelector.value = currentScene;
    loadScene(currentScene);
  }

  // Update UI
  updateSceneChangeSelector();
  updateVariableChangeSelector();

  // Update all menu scene buttons
  updateAllMenuSceneButtons();
  updateSceneBadge();
  updateCanvasReadout();

  // Paint $buttonColor-style colour refs the way the player draws them (after
  // the canvas holds the loaded scenes).
  applyEditorVariablePaint();
};

// exportConfigXml is published by the function prelude above.


// ---

// escapeXml is published by the function prelude above.


// xmlEscapeKey is published by the function prelude above.


// Serialises attribute pairs, dropping the ones that are not set so an omitted
// size stays omitted (the player reads that as "size it yourself").
// xmlAttrs is published by the function prelude above.


// Variables nest: the builder groups settings under <Custom> and colours can be
// {r,g,b} objects. Recursing keeps every entry instead of writing the useless
// "[object Object]" the flat writer produced for nested values.
// variablesToXml is published by the function prelude above.


const XML_ELEMENT_ATTRS = [
  'type', 'x', 'y', 'width', 'height', 'color', 'bgColor', 'font', 'opacity',
  'trigger', 'triggerValue', 'sceneChange', 'externalAppPath', 'externalAppReturn',
  'variableChange', 'variableChangeValue', 'mediaVariable', 'videoVariable', 'video',
  'command', 'variable', 'listVariable', 'columns', 'rows', 'placeholder', 'style',
  'icon', 'source', 'jsonPath', 'autoRefresh', 'image'
];

// Keep the original global binding live for the other concerns and tests.
Object.defineProperty(globalThis, "XML_ELEMENT_ATTRS", {
  configurable: true,
  enumerable: true,
  get: () => XML_ELEMENT_ATTRS,
  set: (value) => { XML_ELEMENT_ATTRS = value; },
});


// configToXml is published by the function prelude above.


// ---

// coerces a raw XML text node into the typed value the player's XML loader
// would produce, so the browser's XML path uses the same decoder as the Go
// player. Numbers accept the same forms (including leading zeros like "08" are
// kept as strings), booleans are lower-cased, empties stay as the original
// text, and anything else is returned verbatim.
// coerceXmlValue is published by the function prelude above.


// xmlVariablesToObject is published by the function prelude above.


// xmlToJson is published by the function prelude above.

// clearAll is published by the function prelude above.


// saveCurrentScene is published by the function prelude above.


// Scene management functions
// renameScene is published by the function prelude above.


// deleteScene is published by the function prelude above.


// loadDefaultConfig is published by the function prelude above.



// loadJukaApp is published by the function prelude above.


// --- Settings <-> jukaconfig.json sync ---------------------------------------
// The App Info panel's settings section edits exactly the values the player
// resolves out of jukaconfig.json: variables.Custom first (case-insensitive,
// strings win — customValueJs mirrors customValue in player/core.go), then the
// typed fields. Import fills the controls with those effective values and edits
// write them back, so the export contains what the device would read.

const SETTING_CONTROLS = [
  { key: 'fullscreen', id: 'fullscreenToggle', kind: 'bool' },
  { key: 'screenWidth', id: 'screenWidthInput', kind: 'int' },
  { key: 'screenHeight', id: 'screenHeightInput', kind: 'int' },
  { key: 'tools_path', id: 'toolsPath', kind: 'string' },
  { key: 'fileExplorerRoot', id: 'fileExplorerRoot', kind: 'string' },
  { key: 'weatherUnit', id: 'weatherUnit', kind: 'select' }
];

// Keep the original global binding live for the other concerns and tests.
Object.defineProperty(globalThis, "SETTING_CONTROLS", {
  configurable: true,
  enumerable: true,
  get: () => SETTING_CONTROLS,
  set: (value) => { SETTING_CONTROLS = value; },
});
