// web/builder/validation.js — design validation, contrast checks and the validation panel.
//
// Loaded by web/builder/main.js as an ES module in browsers, and by the classic
// fallback script.js (for jsdom and older browsers) in the same order. The
// original editor's globals stay reachable through the live properties below:
// tests and the other concerns use the same public surface.

// Top-level functions are published before this module's own statements.
globalThis.parseConfigColour = function parseConfigColour(value) {
  if (typeof value !== 'string') return null;
  const v = value.trim().toLowerCase();
  if (!v) return null;
  let m = v.match(/^#([0-9a-f]{3,8})$/);
  if (m) {
    let hex = m[1];
    if (hex.length === 3) hex = hex.split('').map(c => c + c).join('');
    if (hex.length !== 6 && hex.length !== 8) return null;
    return { r: parseInt(hex.slice(0, 2), 16), g: parseInt(hex.slice(2, 4), 16), b: parseInt(hex.slice(4, 6), 16) };
  }
  m = v.match(/^rgba?\(\s*(\d{1,3})\s*,\s*(\d{1,3})\s*,\s*(\d{1,3})/);
  if (!m) m = v.match(/^(\d{1,3})\s*,\s*(\d{1,3})\s*,\s*(\d{1,3})$/);
  if (m) {
    const rgb = [Number(m[1]), Number(m[2]), Number(m[3])];
    if (rgb.some(n => n > 255)) return null;
    return { r: rgb[0], g: rgb[1], b: rgb[2] };
  }
  // Named CSS colours are valid for the browser preview; the player only
  // understands hex/rgb, so flag them without trying to compute contrast.
  if (/^[a-z]+$/.test(v)) return { named: v };
  return null;
};
globalThis.colourIsCss = function colourIsCss(value) {
  if (typeof value !== 'string') return false;
  const v = value.trim().toLowerCase();
  if (!v) return false;
  // Colours are commonly "$buttonColor": the player substitutes variables when
  // it draws, so a reference is valid and cannot be checked statically.
  if (/^\$[a-z_][a-z0-9_]*$/i.test(v)) return true;
  if (parseConfigColour(v)) return true;
  return /^hsla?\(/.test(v) || /^var\(--/.test(v) || /^(transparent|currentcolor)$/.test(v);
};
globalThis.luminance = function luminance(rgb) {
  const channel = c => {
    const s = c / 255;
    return s <= 0.03928 ? s / 12.92 : Math.pow((s + 0.055) / 1.055, 2.4);
  };
  return 0.2126 * channel(rgb.r) + 0.7152 * channel(rgb.g) + 0.0722 * channel(rgb.b);
};
globalThis.contrastRatio = function contrastRatio(a, b) {
  if (!a || !b || a.named || b.named) return null;
  const la = luminance(a);
  const lb = luminance(b);
  const light = Math.max(la, lb);
  const dark = Math.min(la, lb);
  return (light + 0.05) / (dark + 0.05);
};
globalThis.estimateTextWidth = function estimateTextWidth(text, fontSize) {
  return String(text || '').length * fontSize * 0.56;
};
globalThis.validateProject = function validateProject(config) {
  const issues = [];
  const add = (severity, code, message, fix, where, target) => {
    issues.push(Object.assign({ severity, code, message, fix: fix || '', where: where || '' }, target || {}));
  };

  if (!config || typeof config !== 'object') {
    add('error', 'config', 'There is no design to check.', 'Add a scene and try again.');
    return { issues, errors: 1, warnings: 0 };
  }
  const sceneList = Array.isArray(config.scenes) ? config.scenes : [];
  if (sceneList.length === 0) {
    add('error', 'no-scenes', 'This design has no scenes.', 'Add a scene from the canvas toolbar.');
    return { issues, errors: 1, warnings: 0 };
  }

  const canvasW = toIntOrNull(config.Width) || canvasWidth || DEFAULT_SCENE_WIDTH;
  const canvasH = toIntOrNull(config.Height) || canvasHeight || DEFAULT_SCENE_HEIGHT;
  const sceneNames = new Set();
  const duplicateNames = new Set();
  sceneList.forEach(scene => {
    const name = String(scene && scene.name || '').trim();
    if (!name) return;
    if (sceneNames.has(name)) duplicateNames.add(name);
    sceneNames.add(name);
  });
  const fontSizes = (config.variables && config.variables.fontSizes) || {};
  FONT_ROLES.forEach(role => {
    if (fontSizes[role] === undefined) return;
    const size = toIntOrNull(fontSizes[role]);
    if (size === null || size < 8 || size > 96) {
      add('warning', 'font-size', `The "${role}" font size (${fontSizes[role]}) is outside 8–96 px.`, 'Pick a size between 8 and 96 px in App Info.', 'Font sizes');
    }
  });

  const allVariables = Object.assign({}, (config.variables && config.variables.Custom) || {}, config.variables || {});

  sceneList.forEach((scene, sceneIndex) => {
    const sceneName = String(scene && scene.name || '').trim();
    const whereScene = sceneName ? `Scene “${sceneName}”` : `Scene ${sceneIndex + 1}`;
    if (!sceneName) {
      add('error', 'scene-name', 'A scene has no name.', 'Rename the scene so the menu and scene links can target it.', whereScene, { sceneIndex });
    } else if (duplicateNames.has(sceneName)) {
      add('error', 'scene-duplicate', `Two scenes are both named “${sceneName}”.`, 'Rename one scene; the player can only open one of them.', whereScene, { sceneIndex });
    }
    if (scene.background && !colourIsCss(scene.background)) {
      add('warning', 'scene-background', `Scene background “${scene.background}” is not a colour the player understands.`, 'Use #rrggbb or an image path for the background.', whereScene, { sceneIndex });
    }

    const elements = Array.isArray(scene.elements) ? scene.elements : [];
    if (elements.length === 0 && !PLAYER_BUILT_SCENES.includes(sceneName)) {
      add('warning', 'scene-empty', 'This scene has no elements.', 'Add a label or a button, or remove the scene.', whereScene, { sceneIndex });
    }
    let menuRect = null;
    elements.forEach(el => {
      if (String(el.type || '').toLowerCase() === 'menu') {
        menuRect = { x: 0, y: toIntOrNull(el.y) || 0, w: canvasW, h: toIntOrNull(el.height) || 50 };
      }
    });

    elements.forEach((el, elementIndex) => {
      const type = String(el.type || '').toLowerCase();
      const text = el.text === undefined || el.text === null ? '' : String(el.text);
      const label = text.trim() || type || 'element';
      const where = `${whereScene} · ${label.length > 32 ? label.slice(0, 32) + '…' : label}`;
      const target = { sceneIndex, elementIndex };

      if (!type) {
        add('error', 'element-type', 'An element has no type.', 'Choose a type in the Inspector.', whereScene, target);
        return;
      }
      if (!PLAYER_ELEMENT_TYPES.includes(type)) {
        add('error', 'element-type-unknown', `“${type}” is not an element type the player draws.`, `Use one of: ${PLAYER_ELEMENT_TYPES.join(', ')}.`, where, target);
      }

      const x = toIntOrNull(el.x);
      const y = toIntOrNull(el.y);
      if (x === null || y === null) {
        add('error', 'element-position', 'This element has a missing or non-numeric position.', 'Set X and Y to whole pixels.', where, target);
      } else {
        if (x < 0 || y < 0) add('error', 'element-negative', `Position ${x}, ${y} is off the top-left of the canvas.`, 'Move it inside the canvas.', where, target);
        if (x >= canvasW || y >= canvasH) add('error', 'element-offcanvas', `Position ${x}, ${y} is outside the ${canvasW}×${canvasH} canvas.`, 'Move it inside the canvas.', where, target);
      }

      const w = toIntOrNull(el.width);
      const h = toIntOrNull(el.height);
      if (el.width !== undefined && el.width !== null && el.width !== '' && (w === null || w <= 0)) {
        add('error', 'element-width', 'Width is not a positive number.', 'Set a width in pixels, or clear it to let the player size it.', where, target);
      }
      if (el.height !== undefined && el.height !== null && el.height !== '' && (h === null || h <= 0)) {
        add('error', 'element-height', 'Height is not a positive number.', 'Set a height in pixels, or clear it to let the player size it.', where, target);
      }
      if (x !== null && y !== null && w && h && (x + w > canvasW || y + h > canvasH)) {
        add('warning', 'element-overflow', `This element extends past the ${canvasW}×${canvasH} canvas and will be clipped.`, 'Move it left/up or reduce its size.', where, target);
      }

      if (['button', 'input', 'menu'].includes(type) && w && h && (w < 36 || h < 36)) {
        add('warning', 'tap-target', `This ${type} is only ${w}×${h} px — hard to hit on a handheld.`, 'Make touch controls at least 36×36 px.', where, target);
      }

      // Handheld linting. The same design is read at 1280×720 on a five-inch
      // panel, so a size that reads fine in the desktop editor can be
      // unreadable, or sit under the panel's rounded corner, on the device.
      // These stay warnings: the builder still exports the design.
      if (text.trim() && !PLAYER_SELF_PAINTING_TYPES.includes(type)) {
        const role = String(el.font || 'medium').toLowerCase();
        const px = toIntOrNull(fontSizes[role]) || toIntOrNull(fontSizes.medium) || 24;
        if (px < 14) {
          add('warning', 'handheld-type', `Text at ${px} px is below the handheld's 14 px legible floor.`, 'Raise this role in App Info › Font sizes.', where, target);
        }
      }
      if (['button', 'input', 'menu', 'toggle'].includes(type) && x !== null && y !== null && w && h) {
        // Only the four corner squares are cut by the panel's rounded corners.
        // "Closer than 32 px to any edge" fired on every control of a design
        // with a 24 px gutter — the app's own media and games screens — and
        // called a search field 72 px below the top edge clipped.
        const inset = 32;
        const nearLeftOrRight = x < inset || x + w > canvasW - inset;
        const nearTopOrBottom = y < inset || y + h > canvasH - inset;
        if (nearLeftOrRight && nearTopOrBottom) {
          add('warning', 'safe-area', 'This control reaches into a rounded corner the handheld clips.', 'Keep controls 32 px clear of the four corners.', where, target);
        }
      }
      if (['button', 'label'].includes(type) && !text.trim() && !el.variable && type !== 'label') {
        add('warning', 'empty-text', 'This button has no text.', 'Double-click it on the canvas to add a label.', where, target);
      }

      if (el.font && !FONT_ROLES.includes(String(el.font).toLowerCase())) {
        add('warning', 'font-role', `Font role “${el.font}” is not one the player knows.`, `Use ${FONT_ROLES.join(', ')}.`, where, target);
      }
      if (el.color && !colourIsCss(el.color)) {
        add('warning', 'text-colour', `Text colour “${el.color}” is not valid.`, 'Use #rrggbb in the Inspector.', where, target);
      }
      if (el.bgColor && !colourIsCss(el.bgColor)) {
        add('warning', 'bg-colour', `Background colour “${el.bgColor}” is not valid.`, 'Use #rrggbb in the Inspector.', where, target);
      }

      const resolveColour = value => {
        if (typeof value !== 'string') return value;
        const ref = value.trim().replace(/^\$/, '');
        if (ref === value.trim()) return value;
        const resolved = allVariables[ref];
        return typeof resolved === 'string' ? resolved : '';
      };
      if (!PLAYER_SELF_PAINTING_TYPES.includes(type)) {
        const fg = parseConfigColour(resolveColour(el.color) || '#F8FAFC');
        const bg = parseConfigColour(resolveColour(el.bgColor) || resolveColour(scene.background) || '');
        const ratio = bg ? contrastRatio(fg, bg) : null;
        if (ratio !== null && ratio < 4.5 && (text.trim() || type === 'button')) {
          add('warning', 'contrast', `Text contrast is ${ratio.toFixed(1)}:1, below the 4.5:1 readable minimum.`, 'Lighten the text or darken the background.', where, target);
        }
      }

      const trigger = String(el.trigger || '').trim();
      let sceneTarget = String(el.sceneChange || '').trim();
      if (!sceneTarget && trigger.startsWith('change_scene:')) sceneTarget = trigger.slice('change_scene:'.length).trim();
      if ((trigger === 'change_scene' || trigger.startsWith('change_scene:')) && !sceneTarget) {
        add('error', 'scene-target-missing', 'This element changes scene but has no target scene.', 'Pick a target scene in the Inspector.', where, target);
      } else if (sceneTarget && !sceneNames.has(sceneTarget)) {
        add('error', 'scene-target-unknown', `Scene “${sceneTarget}” does not exist.`, 'Pick an existing scene, or create it first.', where, target);
      }

      // $variable references: the player substitutes an empty string for an
      // unknown name, which looks like a blank tile with no explanation.
      const refs = new Set();
      const regex = /\$([a-zA-Z_][a-zA-Z0-9_]*)/g;
      let match;
      while ((match = regex.exec(text)) !== null) refs.add(match[1]);
      refs.forEach(name => {
        if (allVariables[name] === undefined && !(config.variables && config.variables[name] !== undefined)) {
          add('warning', 'unknown-variable', `“$${name}” is not defined, so the player will draw nothing there.`, `Add a “${name}” variable in the Variables panel.`, where, target);
        }
      });

      if (text.trim() && w && !PLAYER_SELF_PAINTING_TYPES.includes(type)) {
        const size = toIntOrNull(fontSizes[String(el.font || 'medium').toLowerCase()]) || toIntOrNull(fontSizes.medium) || 24;
        const estimated = estimateTextWidth(text, size);
        if (estimated > w * 1.15) {
          add('warning', 'text-overflow', `“${text.trim().slice(0, 24)}…” may not fit in ${w} px at ${size} px.`, 'Widen the element, shorten the text, or use a smaller font role.', where, target);
        }
      }

      if (menuRect && type !== 'menu' && y !== null && h) {
        const bottom = y + h;
        if (bottom > menuRect.y && y < menuRect.y + menuRect.h) {
          add('warning', 'menu-overlap', 'This element is underneath the menu bar and will be covered.', 'Move it above the menu or shorten the menu.', where, target);
        }
      }
    });

    // A scene is one screenful on the handheld. Past a couple of dozen
    // controls the list scrolls, and a D-pad walk to the bottom is the cost.
    const controls = elements.filter(el => ['button', 'input', 'toggle'].includes(String(el.type || '').toLowerCase())).length;
    if (controls > 24) {
      add('warning', 'scene-density', `${controls} controls in one scene will scroll on the handheld.`, 'Split them across scenes or use a list element.', whereScene, { sceneIndex });
    }
  });

  const errors = issues.filter(issue => issue.severity === 'error').length;
  return { issues, errors, warnings: issues.length - errors };
};
globalThis.scheduleValidationRefresh = function scheduleValidationRefresh() {
  const badge = document.getElementById('validateCount');
  if (!badge) return;
  if (validationTimer) clearTimeout(validationTimer);
  validationTimer = setTimeout(() => {
    validationTimer = null;
    const result = validateProject(buildEditorConfig());
    const total = result.errors + result.warnings;
    badge.hidden = total === 0;
    badge.textContent = String(total);
    badge.classList.toggle('has-errors', result.errors > 0);
    const btn = document.getElementById('validateBtn');
    if (btn) {
      btn.title = total === 0
        ? 'No problems found (Ctrl+Shift+K)'
        : `${result.errors} error${result.errors === 1 ? '' : 's'}, ${result.warnings} warning${result.warnings === 1 ? '' : 's'} (Ctrl+Shift+K)`;
    }
    // The Check button is hidden on phones; the More button carries the count
    // so a design with problems still says so in the bar.
    const moreBadge = document.getElementById('mobileMoreBadge');
    if (moreBadge) {
      moreBadge.hidden = badge.hidden;
      moreBadge.textContent = badge.textContent;
      moreBadge.classList.toggle('has-errors', result.errors > 0);
    }
  }, 700);
};
globalThis.renderValidationPanel = function renderValidationPanel(result, report) {
  const list = document.getElementById('validateList');
  const empty = document.getElementById('validateEmpty');
  const summary = document.getElementById('validateSummary');
  const exportAnyway = document.getElementById('validateExportAnyway');
  if (!list || !summary) return;

  list.innerHTML = '';
  const total = result.errors + result.warnings;
  // When the design is clean the honour-banner (validateEmpty) already says
  // "No problems found"; keep the header for what the check actually covers.
  summary.textContent = total === 0
    ? 'Checked values, scene links, contrast and thumb-fit.'
    : `${result.errors} error${result.errors === 1 ? '' : 's'} and ${result.warnings} warning${result.warnings === 1 ? '' : 's'}. Errors block export; warnings do not.`;
  if (report) {
    summary.textContent += ` Imported: ${importReportMessage(report)}.`;
  }
  empty.hidden = total !== 0;
  if (exportAnyway) exportAnyway.hidden = result.errors === 0;

  result.issues.forEach(issue => {
    const li = document.createElement('li');
    li.className = 'validate-item';
    const button = document.createElement('button');
    button.type = 'button';
    button.className = `validate-issue is-${issue.severity}`;
    button.setAttribute('aria-label', `${issue.severity}: ${issue.message}. ${issue.fix}`);
    button.innerHTML = `
      ${iconSvg(issue.severity === 'error' ? 'alert-circle' : 'warning', 'validate-icon')}
      <span class="validate-issue-body">
        <span class="validate-issue-where">${escapeHtml(issue.where || 'Design')}</span>
        <span>${escapeHtml(issue.message)}</span>
        ${issue.fix ? `<span class="validate-issue-fix">${escapeHtml(issue.fix)}</span>` : ''}
      </span>`;
    button.addEventListener('click', () => focusValidationIssue(issue));
    li.appendChild(button);
    list.appendChild(li);
  });
};
globalThis.createVariableItem = function createVariableItem(key, val) {
  const item = document.createElement('div');
  item.className = 'variable-item';

  const info = document.createElement('div');
  const nameEl = document.createElement('span');
  nameEl.className = 'variable-name';
  nameEl.textContent = String(key);
  const valueEl = document.createElement('span');
  valueEl.className = 'variable-value';
  valueEl.textContent = renderVariablePanelValue(val);
  info.append(nameEl, ' ', valueEl);

  const actions = document.createElement('div');
  actions.className = 'variable-actions';
  const makeButton = (verb, iconName, handler) => {
    const btn = document.createElement('button');
    btn.type = 'button';
    btn.setAttribute('aria-label', `${verb} ${key}`);
    btn.title = `${verb} ${key}`;
    btn.appendChild(createIcon(iconName));
    btn.addEventListener('click', () => handler(String(key)));
    return btn;
  };
  actions.append(
    makeButton('Edit', 'edit', name => editVariable(name)),
    makeButton('Delete', 'trash', name => deleteVariable(name))
  );

  item.append(info, actions);
  return item;
};
globalThis.escapeHtml = function escapeHtml(text) {
  return String(text).replace(/[&<>"']/g, ch => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' }[ch]));
};
globalThis.focusValidationIssue = function focusValidationIssue(issue) {
  if (issue.sceneIndex === undefined) return;
  const names = Object.keys(scenes);
  const sceneName = names[issue.sceneIndex];
  if (!sceneName) return;
  const changed = currentScene !== sceneName;
  if (changed) {
    sceneSelector.value = sceneName;
    changeScene();
  }
  closeValidationPanel();
  if (issue.elementIndex === undefined) return;
  const elements = canvas.querySelectorAll('.element');
  const el = elements[issue.elementIndex];
  if (!el) return;
  el.scrollIntoView({ block: 'nearest', inline: 'nearest' });
  el.click();
  el.focus({ preventScroll: true });
  announce(`Selected ${el.getAttribute('data-type') || 'element'} in ${sceneName}.`);
};
globalThis.openValidationPanel = function openValidationPanel(report) {
  const panel = document.getElementById('validatePanel');
  if (!panel) return;
  const result = validateProject(buildEditorConfig());
  renderValidationPanel(result, report || null);
  panel.removeAttribute('hidden');
  panel.setAttribute('aria-hidden', 'false');
  // The first control the dialog itself owns. The old fallback looked for
  // [data-close-validate] and matched the backdrop first, and a backdrop div
  // cannot take focus: on a design with nothing wrong the dialog opened with
  // the focus still on the toolbar behind it, so Tab walked the page under an
  // aria-modal overlay and the checker's own buttons were never reached.
  const firstIssue = panel.querySelector('.validate-issue');
  const firstControl = panel.querySelector('.guide-content button:not([disabled])');
  (firstIssue || firstControl)?.focus();
  announce(result.errors || result.warnings
    ? `Design check: ${result.errors} errors, ${result.warnings} warnings.`
    : 'Design check found no problems.');
};
globalThis.closeValidationPanel = function closeValidationPanel() {
  const panel = document.getElementById('validatePanel');
  if (!panel || panel.hasAttribute('hidden')) return;
  panel.setAttribute('hidden', '');
  panel.setAttribute('aria-hidden', 'true');
  // On a phone the Check button is display:none; focusing it would leave the
  // keyboard on <body>. The More button is the visible opener there.
  focusToolbarTrigger('validateBtn');
};
globalThis.exportWithValidation = function exportWithValidation(kind) {
  const result = validateProject(buildEditorConfig());
  if (result.errors > 0) {
    pendingExportKind = kind;
    openValidationPanel(lastImportReport);
    showToast(`Fix ${result.errors} error${result.errors === 1 ? '' : 's'} before exporting`, 'error');
    return false;
  }
  return true;
};

// parseConfigColour is published by the function prelude above.


// colourIsCss is published by the function prelude above.


// luminance is published by the function prelude above.


// contrastRatio is published by the function prelude above.


// Rough text width for clipping warnings; the builder canvas uses Inter 900, but
// an estimate keeps validation pure and fast across every element.
// estimateTextWidth is published by the function prelude above.


// The single validation pass used by the Check panel and the export gate. It
// checks what actually breaks on the handheld, not style preferences: values the
// Go loader rejects, scene links that go nowhere, text that will not fit, and
// controls too small to hit with a thumb.
// validateProject is published by the function prelude above.


// --- Design check panel ------------------------------------------------------
let validationTimer = null;

// Keep the original global binding live for the other concerns and tests.
Object.defineProperty(globalThis, "validationTimer", {
  configurable: true,
  enumerable: true,
  get: () => validationTimer,
  set: (value) => { validationTimer = value; },
});

let pendingExportKind = null;

// Keep the original global binding live for the other concerns and tests.
Object.defineProperty(globalThis, "pendingExportKind", {
  configurable: true,
  enumerable: true,
  get: () => pendingExportKind,
  set: (value) => { pendingExportKind = value; },
});


// scheduleValidationRefresh is published by the function prelude above.


// renderValidationPanel is published by the function prelude above.


// Builds one row of the Variables list with DOM APIs only. Variable names and
// values come from imported configs, XML files and share links, so they must
// never be parsed as HTML or spliced into an inline handler.
// createVariableItem is published by the function prelude above.


// escapeHtml is published by the function prelude above.


// focusValidationIssue is published by the function prelude above.


// openValidationPanel is published by the function prelude above.


// closeValidationPanel is published by the function prelude above.


// exportWithValidation is published by the function prelude above.


// Export functionality
