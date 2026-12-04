// web/builder/core.js — DOM references, editor state and the first-run shell.
//
// Loaded by web/builder/main.js as an ES module in browsers, and by the classic
// fallback script.js (for jsdom and older browsers) in the same order. The
// original editor's globals stay reachable through the live properties below:
// tests and the other concerns use the same public surface.

// Top-level functions are published before this module's own statements.
globalThis.isSettingVariableKey = function isSettingVariableKey(key) {
  return SETTING_VARIABLE_KEYS.includes(key);
};
globalThis.scrubSettingVariables = function scrubSettingVariables(map) {
  if (!map || typeof map !== 'object') return map;
  for (const key of Object.keys(map)) {
    if (isSettingVariableKey(key) && key !== 'Custom') delete map[key];
  }
  if (typeof map.Custom !== 'object' || map.Custom === null) map.Custom = {};
  return map;
};
globalThis.appendVariableItem = function appendVariableItem(key, val) {
  variablesList.appendChild(createVariableItem(key, val));
};
globalThis.renderVariablePanelValue = function renderVariablePanelValue(val) {
  if (val === undefined || val === null) return '';
  if (typeof val === 'object') {
    const json = JSON.stringify(val);
    return json.length > 80 ? json.slice(0, 77) + '…' : json;
  }
  return String(val);
};

// DOM Elements
const canvas = document.getElementById('canvas');

// Keep the original global binding live for the other concerns and tests.
Object.defineProperty(globalThis, "canvas", {
  configurable: true,
  enumerable: true,
  get: () => canvas,
  set: (value) => { canvas = value; },
});

const darkModeToggle = document.getElementById('darkModeToggle');

// Keep the original global binding live for the other concerns and tests.
Object.defineProperty(globalThis, "darkModeToggle", {
  configurable: true,
  enumerable: true,
  get: () => darkModeToggle,
  set: (value) => { darkModeToggle = value; },
});

const sceneSelector = document.getElementById('sceneSelector');

// Keep the original global binding live for the other concerns and tests.
Object.defineProperty(globalThis, "sceneSelector", {
  configurable: true,
  enumerable: true,
  get: () => sceneSelector,
  set: (value) => { sceneSelector = value; },
});

const toggleGuide = document.getElementById('toggleGuide');

// Keep the original global binding live for the other concerns and tests.
Object.defineProperty(globalThis, "toggleGuide", {
  configurable: true,
  enumerable: true,
  get: () => toggleGuide,
  set: (value) => { toggleGuide = value; },
});

const closeGuide = document.getElementById('closeGuide');

// Keep the original global binding live for the other concerns and tests.
Object.defineProperty(globalThis, "closeGuide", {
  configurable: true,
  enumerable: true,
  get: () => closeGuide,
  set: (value) => { closeGuide = value; },
});

const guidePanel = document.getElementById('guidePanel');

// Keep the original global binding live for the other concerns and tests.
Object.defineProperty(globalThis, "guidePanel", {
  configurable: true,
  enumerable: true,
  get: () => guidePanel,
  set: (value) => { guidePanel = value; },
});

const elementProperties = document.getElementById('elementProperties');

// Keep the original global binding live for the other concerns and tests.
Object.defineProperty(globalThis, "elementProperties", {
  configurable: true,
  enumerable: true,
  get: () => elementProperties,
  set: (value) => { elementProperties = value; },
});

const canvasSizeSelect = document.getElementById('canvasSize');

// Keep the original global binding live for the other concerns and tests.
Object.defineProperty(globalThis, "canvasSizeSelect", {
  configurable: true,
  enumerable: true,
  get: () => canvasSizeSelect,
  set: (value) => { canvasSizeSelect = value; },
});

const customWidthInput = document.getElementById('customWidth');

// Keep the original global binding live for the other concerns and tests.
Object.defineProperty(globalThis, "customWidthInput", {
  configurable: true,
  enumerable: true,
  get: () => customWidthInput,
  set: (value) => { customWidthInput = value; },
});

const customHeightInput = document.getElementById('customHeight');

// Keep the original global binding live for the other concerns and tests.
Object.defineProperty(globalThis, "customHeightInput", {
  configurable: true,
  enumerable: true,
  get: () => customHeightInput,
  set: (value) => { customHeightInput = value; },
});

const backgroundFileInput = document.getElementById('backgroundFile');

// Keep the original global binding live for the other concerns and tests.
Object.defineProperty(globalThis, "backgroundFileInput", {
  configurable: true,
  enumerable: true,
  get: () => backgroundFileInput,
  set: (value) => { backgroundFileInput = value; },
});

const titleSizeInput = document.getElementById('titleSize');

// Keep the original global binding live for the other concerns and tests.
Object.defineProperty(globalThis, "titleSizeInput", {
  configurable: true,
  enumerable: true,
  get: () => titleSizeInput,
  set: (value) => { titleSizeInput = value; },
});

const bigSizeInput = document.getElementById('bigSize');

// Keep the original global binding live for the other concerns and tests.
Object.defineProperty(globalThis, "bigSizeInput", {
  configurable: true,
  enumerable: true,
  get: () => bigSizeInput,
  set: (value) => { bigSizeInput = value; },
});

const mediumSizeInput = document.getElementById('mediumSize');

// Keep the original global binding live for the other concerns and tests.
Object.defineProperty(globalThis, "mediumSizeInput", {
  configurable: true,
  enumerable: true,
  get: () => mediumSizeInput,
  set: (value) => { mediumSizeInput = value; },
});

const smallSizeInput = document.getElementById('smallSize');

// Keep the original global binding live for the other concerns and tests.
Object.defineProperty(globalThis, "smallSizeInput", {
  configurable: true,
  enumerable: true,
  get: () => smallSizeInput,
  set: (value) => { smallSizeInput = value; },
});

const addVariableButton = document.getElementById('addVariableButton');

// Keep the original global binding live for the other concerns and tests.
Object.defineProperty(globalThis, "addVariableButton", {
  configurable: true,
  enumerable: true,
  get: () => addVariableButton,
  set: (value) => { addVariableButton = value; },
});

const variablesList = document.getElementById('variablesList');

// Keep the original global binding live for the other concerns and tests.
Object.defineProperty(globalThis, "variablesList", {
  configurable: true,
  enumerable: true,
  get: () => variablesList,
  set: (value) => { variablesList = value; },
});

const loadFileInput = document.getElementById('loadFile');

// Keep the original global binding live for the other concerns and tests.
Object.defineProperty(globalThis, "loadFileInput", {
  configurable: true,
  enumerable: true,
  get: () => loadFileInput,
  set: (value) => { loadFileInput = value; },
});

const clearButton = document.getElementById('clearButton');

// Keep the original global binding live for the other concerns and tests.
Object.defineProperty(globalThis, "clearButton", {
  configurable: true,
  enumerable: true,
  get: () => clearButton,
  set: (value) => { clearButton = value; },
});

const propertiesTabs = document.querySelectorAll('.properties-tab');

// Keep the original global binding live for the other concerns and tests.
Object.defineProperty(globalThis, "propertiesTabs", {
  configurable: true,
  enumerable: true,
  get: () => propertiesTabs,
  set: (value) => { propertiesTabs = value; },
});

const elementPropertiesPanel = document.getElementById('elementPropertiesPanel');

// Keep the original global binding live for the other concerns and tests.
Object.defineProperty(globalThis, "elementPropertiesPanel", {
  configurable: true,
  enumerable: true,
  get: () => elementPropertiesPanel,
  set: (value) => { elementPropertiesPanel = value; },
});

const appInfoPanel = document.getElementById('appInfoPanel');

// Keep the original global binding live for the other concerns and tests.
Object.defineProperty(globalThis, "appInfoPanel", {
  configurable: true,
  enumerable: true,
  get: () => appInfoPanel,
  set: (value) => { appInfoPanel = value; },
});

const focusPropertiesPanel = document.getElementById('focusPropertiesPanel');

// Keep the original global binding live for the other concerns and tests.
Object.defineProperty(globalThis, "focusPropertiesPanel", {
  configurable: true,
  enumerable: true,
  get: () => focusPropertiesPanel,
  set: (value) => { focusPropertiesPanel = value; },
});


// Global State
let backgroundPath = '';

// Keep the original global binding live for the other concerns and tests.
Object.defineProperty(globalThis, "backgroundPath", {
  configurable: true,
  enumerable: true,
  get: () => backgroundPath,
  set: (value) => { backgroundPath = value; },
});

let scenes = { 'Scene 1': [] };

// Keep the original global binding live for the other concerns and tests.
Object.defineProperty(globalThis, "scenes", {
  configurable: true,
  enumerable: true,
  get: () => scenes,
  set: (value) => { scenes = value; },
});

let currentScene = 'Scene 1';

// Keep the original global binding live for the other concerns and tests.
Object.defineProperty(globalThis, "currentScene", {
  configurable: true,
  enumerable: true,
  get: () => currentScene,
  set: (value) => { currentScene = value; },
});

let variables = {};

// Keep the original global binding live for the other concerns and tests.
Object.defineProperty(globalThis, "variables", {
  configurable: true,
  enumerable: true,
  get: () => variables,
  set: (value) => { variables = value; },
});

let currentElement = null;

// Keep the original global binding live for the other concerns and tests.
Object.defineProperty(globalThis, "currentElement", {
  configurable: true,
  enumerable: true,
  get: () => currentElement,
  set: (value) => { currentElement = value; },
});

let canvasWidth = 1280;

// Keep the original global binding live for the other concerns and tests.
Object.defineProperty(globalThis, "canvasWidth", {
  configurable: true,
  enumerable: true,
  get: () => canvasWidth,
  set: (value) => { canvasWidth = value; },
});

let canvasHeight = 720;

// Keep the original global binding live for the other concerns and tests.
Object.defineProperty(globalThis, "canvasHeight", {
  configurable: true,
  enumerable: true,
  get: () => canvasHeight,
  set: (value) => { canvasHeight = value; },
});

let snapToGrid = false;

// Keep the original global binding live for the other concerns and tests.
Object.defineProperty(globalThis, "snapToGrid", {
  configurable: true,
  enumerable: true,
  get: () => snapToGrid,
  set: (value) => { snapToGrid = value; },
});

let showAlignmentGuides = false;

// Keep the original global binding live for the other concerns and tests.
Object.defineProperty(globalThis, "showAlignmentGuides", {
  configurable: true,
  enumerable: true,
  get: () => showAlignmentGuides,
  set: (value) => { showAlignmentGuides = value; },
});

let showSafeArea = false;

// Keep the original global binding live for the other concerns and tests.
Object.defineProperty(globalThis, "showSafeArea", {
  configurable: true,
  enumerable: true,
  get: () => showSafeArea,
  set: (value) => { showSafeArea = value; },
});

const SNAP_GRID_SIZE = 8;

// Keep the original global binding live for the other concerns and tests.
Object.defineProperty(globalThis, "SNAP_GRID_SIZE", {
  configurable: true,
  enumerable: true,
  get: () => SNAP_GRID_SIZE,
  set: (value) => { SNAP_GRID_SIZE = value; },
});

// An advisory layout margin, not a hardware-measured display inset.
const SAFE_AREA_INSET = 32;

// Keep the original global binding live for the other concerns and tests.
Object.defineProperty(globalThis, "SAFE_AREA_INSET", {
  configurable: true,
  enumerable: true,
  get: () => SAFE_AREA_INSET,
  set: (value) => { SAFE_AREA_INSET = value; },
});

let globalTooltip = null;

// Keep the original global binding live for the other concerns and tests.
Object.defineProperty(globalThis, "globalTooltip", {
  configurable: true,
  enumerable: true,
  get: () => globalTooltip,
  set: (value) => { globalTooltip = value; },
});

// Import/init also adds elements; those are not user edits and must not land on
// the undo stack. Set once the editor is fully constructed.
let editorReady = false;

// Keep the original global binding live for the other concerns and tests.
Object.defineProperty(globalThis, "editorReady", {
  configurable: true,
  enumerable: true,
  get: () => editorReady,
  set: (value) => { editorReady = value; },
});


// Settings keys the App Info panel owns. They never show up in the flat
// Variables list — every panel rebuild (import, snapshot restore, auto-save
// load) must filter them out or the panel gets cluttered with entries the
// user cannot meaningfully edit, plus "Custom" whose value is an object.
const SETTING_VARIABLE_KEYS = ['backgroundImage', 'fontSizes', 'buttonColor', 'labelColor', 'fonts',
  'inputColor', 'fullscreen', 'screenWidth', 'screenHeight', 'tools_path',
  'fileExplorerRoot', 'weatherEnabled', 'weatherUnit', 'tspUsername',
  'playbackResolution', 'reducedMotion', 'swapABButtons', 'lowPower', 'Custom'];

// Keep the original global binding live for the other concerns and tests.
Object.defineProperty(globalThis, "SETTING_VARIABLE_KEYS", {
  configurable: true,
  enumerable: true,
  get: () => SETTING_VARIABLE_KEYS,
  set: (value) => { SETTING_VARIABLE_KEYS = value; },
});


// isSettingVariableKey is published by the function prelude above.


// Drop the settings keys the dedicated controls manage from a restored flat
// variables map, keeping their round-trip home in importedConfig untouched.
// "Custom" stays: it is the working copy the effective-value lookups read.
// scrubSettingVariables is published by the function prelude above.


// One shared variable-row builder so the list looks identical whichever path
// filled it. Object values render as compact JSON instead of "[object Object]".
// appendVariableItem is published by the function prelude above.


// renderVariablePanelValue is published by the function prelude above.


// Initialize the editor
document.addEventListener('DOMContentLoaded', () => {
  // Set initial canvas size
  updateCanvasSize();

  // Add initial scene
  const option = document.createElement('option');
  option.value = 'Scene 1';
  option.textContent = 'Scene 1';
  sceneSelector.appendChild(option);

  // Add initial menu
  addElement('menu', 0, canvasHeight - 50);

  // Set up event listeners
  setupEventListeners();
  setupAutoSaveTracking();

  // Initialize properties panel as expanded
  updateSceneChangeSelector();

  // Update variable change selector
  updateVariableChangeSelector();

  // Set active tab to Element Properties by default
  switchTab('app-properties');

  // Set up font size change listeners
  setupFontSizeListeners();

  // Create global tooltip
  createGlobalTooltip();

  // Load saved theme preference
  loadTheme();

  // Update readouts
  updateCanvasReadout();

  // The auto-save is the project the person was editing, a cleared one
  // included, so it wins; the shipped player/jukaconfig.json is the design a
  // first visit (or one whose save is gone) starts from. The other order made
  // the auto-save dead weight: a reload brought the shipped design back over
  // the cleared project, with no Undo left after it.
  if (!loadAutoSave()) loadDefaultConfig();

  // Fit the device once the layout (and the measured footer height) settles.
  fitCanvasToViewport();
  requestAnimationFrame(fitCanvasToViewport);

  // New features
  setupExportDropdowns();
  setupContextMenu();
  setupKeyboardShortcuts();
  setupAiPanelToggle();
  setupFooterHeightTracking();

  // Preview toggle button
  const previewBtn = document.getElementById('previewToggle');
  if (previewBtn) previewBtn.addEventListener('click', onPreviewToggleButton);

  const reloadBtn = document.getElementById('reloadConfigBtn');
  if (reloadBtn) reloadBtn.addEventListener('click', reloadImportedConfig);
  refreshReloadButtonState();

  // Theme/layout sharing: a design can be handed to someone else as a single
  // link, then opened here as a fresh copy with the Remix button.
  setupDesignSharing();
  restoreSharedDesignFromURL();

  // History controls, design check, preview chrome, keyboard editing.
  setupEditorQuality();
  setupPreviewInteractions();
  setupConfigDrop();
  editorReady = true;
  refreshHistoryControls();
  scheduleValidationRefresh();

  setupMobileElementAdding();
  setupMobileCanvasClick();
});

// Create global tooltip element
