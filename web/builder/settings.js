// web/builder/settings.js — App Info settings controls and variable painting.
//
// Loaded by web/builder/main.js as an ES module in browsers, and by the classic
// fallback script.js (for jsdom and older browsers) in the same order. The
// original editor's globals stay reachable through the live properties below:
// tests and the other concerns use the same public surface.

// Top-level functions are published before this module's own statements.
globalThis.panelCustomMap = function panelCustomMap() {
  if (!variables || typeof variables !== 'object') variables = {};
  if (typeof variables.Custom !== 'object' || variables.Custom === null || Array.isArray(variables.Custom)) {
    variables.Custom = {};
  }
  return variables.Custom;
};
globalThis.coerceBoolJs = function coerceBoolJs(value) {
  if (typeof value === 'boolean') return value;
  if (typeof value === 'number') return value !== 0;
  return String(value === undefined || value === null ? '' : value).trim().toLowerCase() === 'true';
};
globalThis.applyConfigSettingsToControls = function applyConfigSettingsToControls() {
  SETTING_CONTROLS.forEach(control => {
    const input = document.getElementById(control.id);
    if (!input) return;
    const raw = effectiveConfigValue(control.key);
    if (control.kind === 'bool') {
      input.checked = coerceBoolJs(raw);
    } else if (control.kind === 'int') {
      const n = parseInt(raw, 10);
      if (Number.isFinite(n)) input.value = String(n);
    } else if (control.kind === 'select') {
      // The player stores an unset weatherUnit as "" (location-based auto).
      const text = (raw === undefined || raw === null ? '' : String(raw)).trim().toUpperCase();
      const option = (text === 'C' || text === 'F')
        ? input.querySelector(`option[value="${text}"]`)
        : input.querySelector('option[value=""]');
      if (option) input.value = option.value;
    } else {
      input.value = raw === undefined || raw === null ? '' : String(raw);
    }
  });
  applyConfigColoursToControls();
  applyConfigFontFilesToControls();
};
globalThis.hexOrCssValue = function hexOrCssValue(value) {
  const parsed = parseConfigColour(value);
  if (parsed && parsed.named === undefined) {
    return '#' + [parsed.r, parsed.g, parsed.b].map(c => c.toString(16).padStart(2, '0')).join('');
  }
  if (typeof value === 'string' && value.startsWith('#') && value.length >= 7) return value.slice(0, 7);
  return '';
};
globalThis.applyConfigColoursToControls = function applyConfigColoursToControls() {
  const buttonPick = document.getElementById('buttonColorPicker');
  const labelPick = document.getElementById('labelColorPicker');
  if (buttonPick) {
    const hex = hexOrCssValue(effectiveThemeColour('buttoncolor'));
    if (hex) buttonPick.value = hex;
  }
  if (labelPick) {
    const hex = hexOrCssValue(effectiveThemeColour('labelcolor'));
    if (hex) labelPick.value = hex;
  }
};
globalThis.applyConfigFontFilesToControls = function applyConfigFontFilesToControls() {
  const fontsValue = effectiveConfigValue('fonts');
  const map = (fontsValue && typeof fontsValue === 'object' && !Array.isArray(fontsValue)) ? fontsValue : {};
  [['title', 'titleFontFile'], ['big', 'bigFontFile'], ['medium', 'mediumFontFile'], ['small', 'smallFontFile']]
    .forEach(([role, id]) => {
      const input = document.getElementById(id);
      if (!input) return;
      const hit = customValueJs(map, role);
      input.value = typeof hit === 'string' ? hit : (hit === undefined || hit === null ? '' : String(hit));
    });
};
globalThis.setupSettingsControlListeners = function setupSettingsControlListeners() {
  SETTING_CONTROLS.forEach(control => {
    const input = document.getElementById(control.id);
    if (!input) return;
    const capitalKey = control.key.charAt(0).toUpperCase() + control.key.slice(1);
    const write = () => {
      let value;
      if (control.kind === 'bool') value = input.checked;
      else if (control.kind === 'int') {
        value = parseInt(input.value, 10);
        if (!value || !Number.isFinite(value)) return;
      } else value = input.value;
      if (control.kind === 'bool') {
        // Booleans always mean a choice: true or false, never "default".
        panelCustomMap()[capitalKey] = value;
      } else {
        assignSettingValue(control.key, value);
      }
      scheduleAutoSave();
      scheduleValidationRefresh();
    };
    if (control.kind === 'bool' || control.kind === 'select') {
      input.addEventListener('change', write);
    } else {
      input.addEventListener('input', write);
    }
  });

  ['buttonColorPicker', 'labelColorPicker'].forEach(id => {
    const input = document.getElementById(id);
    if (!input) return;
    input.addEventListener('input', () => {
      panelCustomMap()[id === 'buttonColorPicker' ? 'ButtonColor' : 'LabelColor'] = input.value;
      applyEditorVariablePaint();
      scheduleAutoSave();
    });
  });

  [['titleFontFile', 'title'], ['bigFontFile', 'big'], ['mediumFontFile', 'medium'], ['smallFontFile', 'small']]
    .forEach(([id, role]) => {
      const input = document.getElementById(id);
      if (!input) return;
      input.addEventListener('input', () => {
        if (typeof variables !== 'object' || !variables) variables = {};
        if (typeof variables.fonts !== 'object' || variables.fonts === null) variables.fonts = {};
        variables.fonts[role] = input.value;
        scheduleAutoSave();
      });
    });
};
globalThis.assignSettingValue = function assignSettingValue(key, value) {
  if (typeof variables !== 'object' || !variables) variables = {};
  delete variables[key];
  const custom = panelCustomMap();
  delete custom[key];
  delete custom[key.charAt(0).toUpperCase() + key.slice(1)];
  if (value !== '' && value !== undefined && value !== null) variables[key] = value;
};
globalThis.applyEditorVariablePaint = function applyEditorVariablePaint() {
  if (!configCustomMemo) return withConfigCustomMemo(applyEditorVariablePaint);
  const paintElement = el => {
    if (!el || el.nodeType !== 1) return;
    [['data-color', 'color'], ['data-bg-color', 'background']].forEach(([attr, styleProp]) => {
      const raw = el.getAttribute(attr);
      if (!raw || !raw.trim().startsWith('$')) return;
      const resolved = previewColourValue(raw.trim().slice(1));
      if (resolved) el.style[styleProp === 'background' ? 'backgroundColor' : 'color'] = resolved;
    });
  };
  if (canvas) canvas.querySelectorAll('.element').forEach(paintElement);
  Object.values(scenes || {}).forEach(elements => (elements || []).forEach(paintElement));
};

// panelCustomMap is published by the function prelude above.


// coerceBoolJs is published by the function prelude above.


// Push the imported config's effective settings into the settings controls and
// the theme/font inputs, so the panel shows what the device actually uses.
// applyConfigSettingsToControls is published by the function prelude above.


// The theme pickers show hex colours, so "r,g,b" strings are converted first —
// matching what the player's rgbHex writes for an appearance field.
// hexOrCssValue is published by the function prelude above.


// applyConfigColoursToControls is published by the function prelude above.


// variables.fonts holds the font-file paths (EqualFold keys, like the player's
// typed Fonts map).
// applyConfigFontFilesToControls is published by the function prelude above.


// Write-back: an edit becomes a Custom entry with the player's key casing
// ("Fullscreen", not "fullscreen") because Custom overrides the typed fields —
// the same call order syncVariableOverrides uses on the device.
// setupSettingsControlListeners is published by the function prelude above.


// The player's precedence for these settings: the typed variable wins, Custom
// only overrides it (syncVariableOverrides on the device writes the typed
// struct). So an edit writes the typed key and clears any Custom override in
// either casing — otherwise a stale Custom key would silently mask the new
// value at export. An empty value clears both: "player default" (weatherUnit
// "" is auto).
// assignSettingValue is published by the function prelude above.


// Edit-mode colour resolution: paints $name references on the canvas and the
// saved scene snapshots with the values the player resolves, so what you design
// against is what the device draws. Attributes keep the raw "$name" strings for
// the round trip.
// applyEditorVariablePaint is published by the function prelude above.


if (document.readyState === 'loading') {
  document.addEventListener('DOMContentLoaded', setupSettingsControlListeners);
} else {
  setupSettingsControlListeners();
}

// One offscreen 2D context for every measurement (an import measures each
// unsized button and label). Where canvas is unavailable or blocked, a width
// estimate keeps the import going instead of throwing on a null context and
// abandoning the config halfway through.
let textMeasureContext;

// Keep the original global binding live for the other concerns and tests.
Object.defineProperty(globalThis, "textMeasureContext", {
  configurable: true,
  enumerable: true,
  get: () => textMeasureContext,
  set: (value) => { textMeasureContext = value; },
});
