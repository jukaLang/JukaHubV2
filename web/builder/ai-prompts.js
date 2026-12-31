// web/builder/ai-prompts.js — AI prompts, announcements, nudges, dialog focus and quality wiring.
//
// Loaded by web/builder/main.js as an ES module in browsers, and by the classic
// fallback script.js (for jsdom and older browsers) in the same order. The
// original editor's globals stay reachable through the live properties below:
// tests and the other concerns use the same public surface.

// Top-level functions are published before this module's own statements.
globalThis.SUGGEST_PROMPT = function SUGGEST_PROMPT(userText) {
  return [
    AI_SYSTEM,
    '',
    'A user wrote: "' + userText + '"\n\n' +
    'Give 3 to 6 concise suggestions for what to add or change, then list the specific elements to place ' +
    'using this shape for each one:\n' +
    '  { "type": "button", "text": "Media", "color": "#F8FAFC", "bgColor": "#1E3A8A", "font": "big", "align": "left", "w": 220, "h": 168, "x": 30, "y": 312, "trigger": "change_scene:Tube" }\n\n' +
    'Rules:\n' +
    ' - Prefer types: button, label, input only. Do not invent new types.\n' +
    ' - Use sensible colors for button backgrounds (#1E3A8A, #0F766E, #9A3412, #5B21B6, #334155, #0E7490, #475569); labels usually have no background (bgColor "").\n' +
    ' - Keep coordinates inside x=36..1244, y=44..672 and sizes realistic for a handheld UI.\n' +
    ' - If a search bar is requested, include both an input (placeholder "Search or paste a link") and a Search button.\n' +
    ' - Respond in plain text: a short bulleted suggestion list, then an "Elements to add" list with the JSON shapes above.',
  ].join('\n');
};
globalThis.GENERATE_PROMPT = function GENERATE_PROMPT(userText) {
  return [
    AI_SYSTEM,
    '',
    'A user wrote: "' + userText + '"\n\n' +
    'Generate a JSON scene object for a 1280x720 canvas. Return a single scene with this exact top-level shape:\n' +
    '{\n' +
    '  "scenes": [\n' +
    '    {\n' +
    '      "name": "Suggested Scene",\n' +
    '      "background": "#0B0F17",\n' +
    '      "elements": [\n' +
    '        { "type": "label", "text": "Home", "color": "#F8FAFC", "bgColor": "", "font": "title", "align": "center", "x": 36, "y": 44, "width": 1208, "height": 64 },\n' +
    '        { "type": "button", "text": "Media", "color": "#F8FAFC", "bgColor": "#1E3A8A", "font": "big", "align": "left", "x": 36, "y": 150, "width": 220, "height": 168, "trigger": "change_scene:Tube" }\n' +
    '      ]\n' +
    '    }\n' +
    '  ]\n' +
    '}\n\n' +
    'Rules:\n' +
    ' - Return ONLY a single JSON object. No markdown fences (no ```json ... ```), no commentary before or after, no trailing text.\n' +
    ' - The response must parse as JSON with JSON.parse(). Do not include explanatory prose.\n' +
    ' - Use only these element types: button, label, input. Do not invent new types.\n' +
    ' - For each element, include only the fields you need. A label needs: type, text, color, bgColor (often ""), font, align, x, y, width, height. A button adds: trigger. An input adds: placeholder. Do not pad every element with empty placeholder/variable/command/listVariable/columns/rows/image/jsonPath/autoRefresh/externalAppPath/externalAppReturn/variableChange/variableChangeValue fields.\n' +
    ' - Keep x between 36 and 1244, y between 44 and 672. Keep sizes realistic for a handheld UI: buttons/tiles 180-300px wide and 120-180px tall, titles ~64px tall, inputs ~46px tall.\n' +
    ' - Title label near the top (y ~44), tiles in a grid below, optional control hint near the bottom (y ~672).\n' +
    ' - Use clear text labels, not short codes. Use a sensible dark surface color for button backgrounds (#1E3A8A, #0F766E, #9A3412, #5B21B6, #334155, #0E7490, #475569, #7C3AED) and light text (#F8FAFC). Labels usually have no background.\n' +
    ' - If the user asked for a search bar, include one input (placeholder "Search or paste a link") plus one button ("Search", trigger "youtube_search").\n' +
    ' - Be conservative: for an ambiguous request, add a small sensible set (title + 3-5 tiles), not a huge screen.',
  ].join('\n');
};
globalThis.announce = function announce(message) {
  const live = document.getElementById('a11yStatus');
  if (!live || !message) return;
  live.textContent = '';
  setTimeout(() => { live.textContent = message; }, 40);
};
globalThis.nudgeElement = function nudgeElement(el, dx, dy) {
  if (!el || (!dx && !dy)) return;
  if (!nudgeBase) nudgeBase = captureWorkspace('move');
  const x = Number(el.getAttribute('data-x')) || 0;
  const y = Number(el.getAttribute('data-y')) || 0;
  const width = Number(el.getAttribute('data-width')) || el.offsetWidth || 0;
  const height = Number(el.getAttribute('data-height')) || el.offsetHeight || 0;
  const nextX = Math.max(0, Math.min(x + dx, Math.max(0, canvasWidth - width)));
  const nextY = Math.max(0, Math.min(y + dy, Math.max(0, canvasHeight - height)));
  if (nextX === x && nextY === y) return;
  el.style.left = `${nextX}px`;
  el.style.top = `${nextY}px`;
  el.setAttribute('data-x', nextX);
  el.setAttribute('data-y', nextY);
  const xInput = document.getElementById('datax');
  const yInput = document.getElementById('datay');
  if (xInput && currentElement === el) xInput.value = nextX;
  if (yInput && currentElement === el) yInput.value = nextY;
  announce(`Moved to ${nextX}, ${nextY}.`);
  scheduleAutoSave();
  scheduleValidationRefresh();
  if (nudgeTimer) clearTimeout(nudgeTimer);
  nudgeTimer = setTimeout(() => {
    commitUndoSnapshot(nudgeBase);
    nudgeBase = null;
    nudgeTimer = null;
  }, 450);
};
globalThis.trapDialogFocus = function trapDialogFocus(panel) {
  if (!panel) return;
  panel.addEventListener('keydown', event => {
    if (event.key !== 'Tab') return;
    const focusable = Array.from(panel.querySelectorAll(
      'a[href], button:not([disabled]), input:not([disabled]), select:not([disabled]), textarea:not([disabled]), [tabindex]:not([tabindex="-1"])'
    )).filter(el => el.offsetParent !== null);
    if (focusable.length === 0) return;
    const first = focusable[0];
    const last = focusable[focusable.length - 1];
    if (event.shiftKey && document.activeElement === first) {
      event.preventDefault();
      last.focus();
    } else if (!event.shiftKey && document.activeElement === last) {
      event.preventDefault();
      first.focus();
    }
  });

  // Restore focus to whatever opened the dialog once it closes.
  let opener = null;
  if (typeof MutationObserver === 'function') {
    new MutationObserver(() => {
      if (panel.hasAttribute('hidden')) {
        if (opener && document.contains(opener) && typeof opener.focus === 'function') opener.focus();
        opener = null;
      } else if (!opener) {
        opener = document.activeElement;
      }
    }).observe(panel, { attributes: true, attributeFilter: ['hidden'] });
  }
};
// --- In-app ask/confirm dialog ---------------------------------------------
// window.prompt and window.confirm stop the whole page, cannot be styled, and
// are read out by the browser rather than by the app. One dialog replaces both:
// a labelled text field for the prompt cases, or just a message for the confirm
// ones. It traps Tab like the other modals, Escape cancels, closing returns the
// focus to whatever opened it, and every close path settles the promise so the
// caller's "cancelled" branch always runs.
let askResolve = null;
let askOpener = null;
let askKind = 'ask';

globalThis.closeAskDialog = function closeAskDialog(result) {
  const dialog = document.getElementById('askDialog');
  const settle = askResolve;
  const opener = askOpener;
  const kind = askKind;
  const answer = result === undefined ? (kind === 'confirm' ? false : null) : result;
  askResolve = null;
  askOpener = null;
  askKind = 'ask';
  if (dialog) {
    dialog.setAttribute('hidden', '');
    dialog.setAttribute('aria-hidden', 'true');
  }
  if (opener && document.contains(opener) && typeof opener.focus === 'function') opener.focus();
  if (settle) settle(answer);
};

globalThis.openAskDialog = function openAskDialog(options) {
  const opts = options || {};
  const kind = opts.kind === 'confirm' ? 'confirm' : 'ask';
  const dialog = document.getElementById('askDialog');
  if (!dialog) return Promise.resolve(kind === 'confirm' ? false : null);
  // One dialog at a time: a second request cancels the first rather than
  // leaving its caller waiting on a promise nothing will settle.
  if (askResolve) closeAskDialog();

  askKind = kind;
  askOpener = document.activeElement;

  const title = document.getElementById('askTitle');
  const message = document.getElementById('askMessage');
  const field = document.getElementById('askFieldRow');
  const label = document.getElementById('askLabel');
  const input = document.getElementById('askInput');
  const error = document.getElementById('askError');
  const form = document.getElementById('askForm');
  const confirmBtn = document.getElementById('askConfirm');
  const cancelBtn = document.getElementById('askCancel');

  title.textContent = opts.title || (kind === 'confirm' ? 'Are you sure?' : 'Enter a value');
  message.textContent = opts.message || '';
  message.hidden = !opts.message;
  label.textContent = opts.label || 'Value';
  input.value = kind === 'confirm' ? '' : (opts.value == null ? '' : String(opts.value));
  input.placeholder = opts.placeholder || '';
  input.removeAttribute('aria-invalid');
  error.textContent = '';
  error.hidden = true;
  field.hidden = kind === 'confirm';
  confirmBtn.textContent = opts.confirmText || (kind === 'confirm' ? 'Continue' : 'Save');
  confirmBtn.className = 'action-button primary' + (opts.danger ? ' danger' : '');
  cancelBtn.textContent = opts.cancelText || 'Cancel';

  const cancel = () => closeAskDialog(kind === 'confirm' ? false : null);

  form.onsubmit = event => {
    event.preventDefault();
    if (askKind === 'confirm') {
      closeAskDialog(true);
      return;
    }
    const value = input.value;
    const problem = typeof opts.validate === 'function' ? opts.validate(value) : null;
    if (problem) {
      // The dialog stays open and says why: the caller never sees an invalid
      // answer, and the message is in a role=alert plus the live region.
      error.textContent = problem;
      error.hidden = false;
      input.setAttribute('aria-invalid', 'true');
      input.focus();
      announce(problem);
      return;
    }
    input.removeAttribute('aria-invalid');
    closeAskDialog(value);
  };
  cancelBtn.onclick = cancel;
  dialog.querySelectorAll('[data-close-ask]').forEach(el => { el.onclick = cancel; });
  dialog.onkeydown = event => {
    if (event.key !== 'Escape') return;
    event.preventDefault();
    event.stopPropagation();
    cancel();
  };

  dialog.removeAttribute('hidden');
  dialog.setAttribute('aria-hidden', 'false');
  announce([title.textContent, opts.message].filter(Boolean).join('. '));
  if (kind === 'confirm') confirmBtn.focus();
  else { input.focus(); input.select(); }

  return new Promise(resolve => { askResolve = resolve; });
};

globalThis.controlLabelFor = function controlLabelFor(input) {
  if (!input) return 'edit';
  const group = input.closest('.control-group, .size-group, .field, .form-group');
  const label = group && group.querySelector('label');
  const text = (label && label.textContent) || input.getAttribute('aria-label') || input.id || 'edit';
  return text.trim().replace(/\s+/g, ' ').slice(0, 32) || 'edit';
};
globalThis.setupEditorQuality = function setupEditorQuality() {
  document.getElementById('undoBtn')?.addEventListener('click', undo);
  document.getElementById('redoBtn')?.addEventListener('click', redo);
  document.getElementById('validateBtn')?.addEventListener('click', () => openValidationPanel(lastImportReport));

  document.querySelectorAll('[data-close-validate]').forEach(el => {
    el.addEventListener('click', closeValidationPanel);
  });
  document.getElementById('validateRecheck')?.addEventListener('click', () => {
    renderValidationPanel(validateProject(buildEditorConfig()), lastImportReport);
    announce('Design re-checked.');
  });
  document.getElementById('validateExportAnyway')?.addEventListener('click', () => {
    const kind = pendingExportKind || 'json';
    pendingExportKind = null;
    closeValidationPanel();
    if (kind === 'xml') exportConfigXml(true);
    else exportConfig(true);
  });

  // Inspector edits are undoable even though the inputs mutate the DOM directly.
  // The "before" snapshot is taken in the capture phase of the first input or
  // change event, i.e. before the field's own handler has touched anything, and
  // committed on change only if something actually changed. Snapshotting on
  // every focus (and again after every change) serialised the whole project
  // each time focus moved through the panel.
  let inspectorBase = null;
  const inspectorPanels = [
    document.getElementById('elementProperties'),
    document.getElementById('appInfoPanel')
  ].filter(Boolean);
  const takeInspectorBase = event => {
    if (inspectorBase) return;
    const input = event.target && event.target.closest ? event.target.closest('input, select, textarea') : null;
    if (!input) return;
    inspectorBase = captureWorkspace('edit ' + controlLabelFor(input));
  };
  inspectorPanels.forEach(panel => {
    panel.addEventListener('input', takeInspectorBase, true);
    panel.addEventListener('change', takeInspectorBase, true);
    panel.addEventListener('change', () => {
      if (!inspectorBase) return;
      const base = inspectorBase;
      inspectorBase = null;
      commitUndoSnapshot(base);
      scheduleValidationRefresh();
    });
    // A field typed into and put back without a change event must not leave
    // a stale snapshot for the next edit. (change fires before focusout.)
    panel.addEventListener('focusout', () => { inspectorBase = null; });
  });

  // Library tiles are keyboard buttons: Enter/Space drops the component in the
  // middle of the canvas, so the builder is usable without a drag gesture.
  document.querySelectorAll('.left-sidebar .element[data-type]').forEach(tile => {
    tile.addEventListener('keydown', event => {
      if (event.key !== 'Enter' && event.key !== ' ') return;
      event.preventDefault();
      const type = tile.getAttribute('data-type');
      const el = addElement(type, Math.round(canvasWidth / 2 - 60), Math.round(canvasHeight / 2 - 20));
      el.click();
      announce(`Added ${type} to ${currentScene}.`);
    });
  });

  document.querySelectorAll('.guide-modal').forEach(trapDialogFocus);

  // Mobile tab strip: arrow keys move between tabs. Selection state (class and
  // aria-selected) is kept by the click handler in setupEventListeners, which
  // also follows drawers that close on their own; the markup starts on Canvas.
  const mobileTabs = Array.from(document.querySelectorAll('.mobile-tab'));
  mobileTabs.forEach((tab, index) => {
    tab.addEventListener('keydown', event => {
      if (event.key !== 'ArrowLeft' && event.key !== 'ArrowRight') return;
      event.preventDefault();
      const next = mobileTabs[(index + (event.key === 'ArrowRight' ? 1 : mobileTabs.length - 1)) % mobileTabs.length];
      next.focus();
      next.click();
    });
  });

  // Inspector tabs: the same arrow-key walk the phone tab strip has. The
  // markup is a real tablist (role="tab", aria-controls, role="tabpanel"), and
  // a tablist whose tabs can only be reached with Tab does not behave like one:
  // Left/Right move the selection, and only the selected tab is a Tab stop.
  const inspectorTabs = Array.from(document.querySelectorAll('.properties-tab'));
  inspectorTabs.forEach((tab, index) => {
    tab.tabIndex = tab.getAttribute('aria-selected') === 'true' ? 0 : -1;
    tab.addEventListener('keydown', event => {
      if (event.key !== 'ArrowLeft' && event.key !== 'ArrowRight') return;
      event.preventDefault();
      const next = inspectorTabs[(index + (event.key === 'ArrowRight' ? 1 : inspectorTabs.length - 1)) % inspectorTabs.length];
      next.focus();
      next.click();
    });
  });

  // Keep the validation badge honest after scene/variable changes that do not
  // go through an inspector field.
  ['sceneSelector', 'canvasSize', 'customWidth', 'customHeight'].forEach(id => {
    document.getElementById(id)?.addEventListener('change', scheduleValidationRefresh);
  });
};

const AI_SYSTEM = [
  'You are a JukaHub GUI builder assistant. JukaHub is a config-driven GUI framework for handheld retro gaming devices (TrimUI, RK2020, etc.).',
  'Apps are defined by a JSON config with one or more scenes. Each scene has a name, an optional background color, and an array of elements.',
  'Each element has at least: type, text, x, y, width, height, color, bgColor, font.',
  'Element types you may use: button, label, input. (If asked for more, use only these three — do not invent new types.)',
  'Buttons commonly use type "button". Input fields use "input". Titles and hints use "label".',
  'Coordinates are pixels on a 1280x720 logical canvas. Keep x between 36 and 1244, y between 44 and 672. Keep sizes realistic for a handheld UI held at arm\'s length: buttons 120-300px wide, tiles 180-300px, titles ~64px tall, inputs ~46px tall.',
  'Font roles: title (biggest, for the app/title), big (card titles), medium (body), small (captions/hints). Pick one per element.',
  'Alignment: "left", "center", or "right". Most tiles are left-aligned text on a colored background.',
  'Triggers are strings that tell the runtime what to do when the element is activated. Common triggers: "change_scene:Tube", "change_scene:FileExplorer", "change_scene:Packages", "change_scene:Chat", "change_scene:Favorites", "change_scene:Settings", "change_scene:Misc", "youtube_smart", "youtube_search", "youtube_play", "youtube_trending", "play_focused", "play_video_from_var", "custom_link", "ip_stream", "iptv_load", "podcast_load", "fe_list", "fe_up", "netspeed_run", "benchmark_run", "terminal_run", "hw_load", "save_config", "cache_clear", "" (none).',
  'Colors: use readable dark-surface backgrounds for buttons (e.g. #1E3A8A, #0F766E, #9A3412, #5B21B6, #334155, #0E7490, #475569) and light text (#F8FAFC). Labels usually have no background (bgColor "") and use #F8FAFC or #9AA6B6.',
  'When asked for a scene config, return ONLY valid JSON. No markdown fences, no commentary before or after. Use this exact top-level shape: { "scenes": [ { "name": "...", "background": "#0B0F17", "elements": [ ... ] } ] }.',
  'When asked for layout advice (not a config), respond in plain text with concise, actionable suggestions.',
  'Be conservative: if the request is ambiguous, add a small sensible set rather than a huge screen. Prefer a title near the top, tiles in a grid, and a small control hint near the bottom.',  ].join('\n');

// Keep the original global binding live for the other concerns and tests.
Object.defineProperty(globalThis, "AI_SYSTEM", {
  configurable: true,
  enumerable: true,
  get: () => AI_SYSTEM,
  set: (value) => { AI_SYSTEM = value; },
});


// SUGGEST_PROMPT is published by the function prelude above.


// GENERATE_PROMPT is published by the function prelude above.


// Initialize AI panel once the DOM is ready, after the editor's own handler.
if (typeof AI !== 'undefined' && typeof AI.init === 'function') {
  document.addEventListener('DOMContentLoaded', () => {
    try { AI.init(); } catch (e) { console.warn('AI init failed:', e); }
  });
}

// === Quick-start cards & App Info glue for the restored editor shell ==========
// The guide's quick-start cards and the Background Image Path field are newer
// than the editor core, so they are wired here instead of inline.
(function () {
  // Keep the Background Image Path field in step with the loaded config and let
  // it set the canvas background by path (no file upload required).
  const bgPathInput = document.getElementById('backgroundPathInput');
  if (bgPathInput) {
    const syncBgField = () => {
      bgPathInput.value = backgroundPath && !backgroundPath.startsWith('data:') ? backgroundPath : '';
    };
    syncBgField();
    bgPathInput.addEventListener('change', () => {
      backgroundPath = bgPathInput.value.trim();
      canvas.style.backgroundImage = backgroundPath ? `url(${backgroundPath})` : '';
      canvas.style.backgroundSize = backgroundPath ? 'cover' : '';
    });
    // Loading, reloading and Clear All sync this field through
    // applyLoadedDesignState (history.js), which owns the design's own state;
    // wrapping the loaders here as well made four writers for one value, and
    // the boot path was the one writer missing.
  }

  // "60-second demo": a controller-navigable taste of the real shell, boxed to
  // the leading-trust dark theme. It loads and jumps straight into preview with
  // D-pad emulation, so a stranger sees the device work without owning one.
  const demoTemplate = {
    title: 'JukaHub demo',
    author: 'JukaHub',
    description: 'A controller-navigable demo of the real home screen. Try the arrow keys.',
    variables: { fontSizes: { title: 48, big: 34, medium: 24, small: 18 } },
    scenes: [
      {
        name: 'Home',
        background: '#0f1115',
        elements: [
          { type: 'label', text: 'JukaHub', color: '#e8eefc', bgColor: '', font: 'title', x: 48, y: 40, width: 480, height: 64 },
          { type: 'label', text: 'Continue · Retro Drive, 45 min', color: '#8FA0B8', bgColor: '', font: 'small', x: 48, y: 104, width: 560, height: 30 },
          { type: 'button', text: 'Media', color: '#f0f2f5', bgColor: '#1E3A8A', font: 'big', x: 48, y: 160, width: 292, height: 200, sceneChange: 'Media', trigger: 'change_scene' },
          { type: 'button', text: 'Files', color: '#f0f2f5', bgColor: '#0F766E', font: 'big', x: 356, y: 160, width: 292, height: 200 },
          { type: 'button', text: 'Apps', color: '#f0f2f5', bgColor: '#7C3AED', font: 'big', x: 664, y: 160, width: 292, height: 200 },
          { type: 'button', text: 'Favorites', color: '#f0f2f5', bgColor: '#9A3412', font: 'big', x: 972, y: 160, width: 292, height: 200 },
          { type: 'button', text: 'YouTube', color: '#f0f2f5', bgColor: '#0E7490', font: 'big', x: 48, y: 384, width: 292, height: 200, trigger: 'youtube_search' },
          { type: 'button', text: 'Browser', color: '#f0f2f5', bgColor: '#334155', font: 'big', x: 356, y: 384, width: 292, height: 200 },
          { type: 'button', text: 'Settings', color: '#f0f2f5', bgColor: '#475569', font: 'big', x: 664, y: 384, width: 292, height: 200, sceneChange: 'Settings', trigger: 'change_scene' },
          { type: 'label', text: 'A · select    B · back    Start · menu', color: '#77839A', bgColor: '', font: 'small', x: 48, y: 640, width: 560, height: 30 }
        ]
      },
      {
        name: 'Media',
        background: '#0f1115',
        elements: [
          { type: 'label', text: 'Media', color: '#e8eefc', bgColor: '', font: 'title', x: 48, y: 40, width: 480, height: 64 },
          { type: 'input', text: '', placeholder: 'Search or paste a link', color: '#e8eefc', bgColor: '#141a26', font: 'medium', x: 48, y: 128, width: 880, height: 64, variable: 'search_query' },
          { type: 'button', text: 'Search', color: '#f0f2f5', bgColor: '#0E7490', font: 'medium', x: 952, y: 128, width: 280, height: 64, trigger: 'youtube_search' },
          { type: 'button', text: 'Tube', color: '#f0f2f5', bgColor: '#9A3412', font: 'big', x: 48, y: 228, width: 292, height: 200, sceneChange: 'Tube', trigger: 'change_scene' },
          { type: 'button', text: 'Shorts', color: '#f0f2f5', bgColor: '#7C3AED', font: 'big', x: 356, y: 228, width: 292, height: 200 },
          { type: 'button', text: 'Music', color: '#f0f2f5', bgColor: '#0F766E', font: 'big', x: 664, y: 228, width: 292, height: 200 },
          { type: 'button', text: 'Back', color: '#f0f2f5', bgColor: '#334155', font: 'medium', x: 48, y: 464, width: 220, height: 72, sceneChange: 'Home', trigger: 'change_scene' }
        ]
      },
      {
        name: 'Tube',
        background: '#0f1115',
        elements: [
          { type: 'label', text: 'YouTube', color: '#e8eefc', bgColor: '', font: 'title', x: 48, y: 40, width: 480, height: 64 },
          { type: 'label', text: 'Search results render here on the device', color: '#8FA0B8', bgColor: '', font: 'small', x: 48, y: 128, width: 900, height: 30 },
          { type: 'button', text: 'lofi beats to install to — 3 h mix', color: '#f0f2f5', bgColor: '#1E3A8A', font: 'medium', x: 48, y: 180, width: 380, height: 200, trigger: 'play' },       { type: 'button', text: 'Speedrun — Retro Drive any% in 12:14', color: '#f0f2f5', bgColor: '#0F766E', font: 'medium', x: 444, y: 180, width: 380, height: 200, trigger: 'play' },
          { type: 'button', text: 'Streaming on a $60 handheld', color: '#f0f2f5', bgColor: '#7C3AED', font: 'medium', x: 840, y: 180, width: 380, height: 200, trigger: 'play' },
          { type: 'button', text: 'Back', color: '#f0f2f5', bgColor: '#334155', font: 'medium', x: 48, y: 464, width: 220, height: 72, sceneChange: 'Media', trigger: 'change_scene' }
        ]
      },
      {
        name: 'Settings',
        background: '#0f1115',
        elements: [
          { type: 'label', text: 'Settings', color: '#e8eefc', bgColor: '', font: 'title', x: 48, y: 40, width: 480, height: 64 },
          { type: 'button', text: 'Theme · Dark', color: '#f0f2f5', bgColor: '#475569', font: 'medium', x: 48, y: 140, width: 420, height: 84, trigger: 'cycle_theme' },
          { type: 'button', text: 'Resolution · 720', color: '#f0f2f5', bgColor: '#475569', font: 'medium', x: 48, y: 240, width: 420, height: 84, trigger: 'cycle_resolution' },
          { type: 'button', text: 'Check for updates', color: '#e9fff1', bgColor: '#0e2418', font: 'medium', x: 48, y: 340, width: 420, height: 84, trigger: 'check_updates' },
          { type: 'button', text: 'Back', color: '#f0f2f5', bgColor: '#334155', font: 'medium', x: 48, y: 464, width: 220, height: 72, sceneChange: 'Home', trigger: 'change_scene' }
        ]
      }
    ]
  };

  // "Start from template": a small two-scene project to remix.
  const starterTemplate = {
    title: 'My Juka App',
    author: '',
    description: 'A ready-made two-scene project to remix.',
    variables: { fontSizes: { title: 48, big: 36, medium: 24, small: 18 } },
    scenes: [
      {
        name: 'Main',
        elements: [
          { type: 'label', text: 'Welcome to JukaHub', color: '#F8FAFC', font: 'title', x: 36, y: 44, width: 600, height: 64 },
          { type: 'button', text: 'Settings', color: '#F8FAFC', bgColor: '#1E3A8A', font: 'big', x: 36, y: 150, width: 220, height: 168, sceneChange: 'Settings' }
        ]
      },
      {
        name: 'Settings',
        elements: [
          { type: 'label', text: 'Settings', color: '#F8FAFC', font: 'title', x: 36, y: 44, width: 600, height: 64 },
          { type: 'button', text: 'Back', color: '#F8FAFC', bgColor: '#334155', font: 'big', x: 36, y: 150, width: 220, height: 168, sceneChange: 'Main' }
        ]
      }
    ]
  };

  function applyLoadedConfig(config) {
    if (autoSaveTimer) { clearTimeout(autoSaveTimer); autoSaveTimer = null; }
    importedConfigSnapshot = JSON.parse(JSON.stringify(config));
    loadJukaApp(config);
    scheduleAutoSave();
    refreshReloadButtonState();
  }

  document.querySelectorAll('.welcome-card[data-start]').forEach(card => {
    card.addEventListener('click', () => {
      const action = card.getAttribute('data-start');
      closeGuideFn();
      if (action === 'load') {
        const input = document.getElementById('loadFile');
        if (input) input.click();
      } else if (action === 'template') {
        applyLoadedConfig(JSON.parse(JSON.stringify(starterTemplate)));
        showToast('Starter template loaded', 'success');
      } else if (action === 'blank') {
        clearAll();
      } else if (action === 'demo') {
        applyLoadedConfig(JSON.parse(JSON.stringify(demoTemplate)));
        // The whole point: the visitor lands on a working, navigable shell.
        requestAnimationFrame(() => {
          enterPreviewMode();
        });
      }
    });
  });
})();

// ============================================================================
// Editor quality-of-life wiring
// ============================================================================
// Screen-reader announcements. Toasts are visible and already live, but mode
// changes and keyboard nudges need a short spoken confirmation that does not
// repeat the toast's whole sentence.
// announce is published by the function prelude above.


// Arrow-key nudging is one undo step per burst of key presses, not one per
// pixel: holding an arrow key should not evict the rest of the history.
let nudgeBase = null;

// Keep the original global binding live for the other concerns and tests.
Object.defineProperty(globalThis, "nudgeBase", {
  configurable: true,
  enumerable: true,
  get: () => nudgeBase,
  set: (value) => { nudgeBase = value; },
});

let nudgeTimer = null;

// Keep the original global binding live for the other concerns and tests.
Object.defineProperty(globalThis, "nudgeTimer", {
  configurable: true,
  enumerable: true,
  get: () => nudgeTimer,
  set: (value) => { nudgeTimer = value; },
});

// nudgeElement is published by the function prelude above.


// trapDialogFocus is published by the function prelude above.


// controlLabelFor is published by the function prelude above.


// setupEditorQuality is published by the function prelude above.


// Static toolbar buttons used to carry inline onclick/onchange attributes. They
// are wired here instead so the page can adopt a strict Content-Security-Policy
// later. Only these named builder actions can be triggered from the markup.
