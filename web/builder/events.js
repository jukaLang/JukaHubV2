// web/builder/events.js — keyboard shortcuts, menus, themes, toasts, tabs and canvas-size controls.
//
// Loaded by web/builder/main.js as an ES module in browsers, and by the classic
// fallback script.js (for jsdom and older browsers) in the same order. The
// original editor's globals stay reachable through the live properties below:
// tests and the other concerns use the same public surface.

// Top-level functions are published before this module's own statements.
globalThis.setupKeyboardShortcuts = function setupKeyboardShortcuts() {
  document.addEventListener('keydown', (e) => {
    // Skip if inside an input/textarea/select
    const tag = e.target.tagName;
    const isInput = tag === 'INPUT' || tag === 'TEXTAREA' || tag === 'SELECT' || e.target.isContentEditable;

    // Ctrl/Cmd + Z = Undo (inside a text field the browser's own text undo wins)
    if ((e.ctrlKey || e.metaKey) && !e.shiftKey && e.key === 'z') {
      if (isInput) return;
      e.preventDefault();
      undo();
      return;
    }

    // Ctrl/Cmd + Shift + Z = Redo
    if ((e.ctrlKey || e.metaKey) && e.shiftKey && e.key === 'z') {
      if (isInput) return;
      e.preventDefault();
      redo();
      return;
    }

    // Ctrl/Cmd + Y = Redo
    if ((e.ctrlKey || e.metaKey) && e.key === 'y') {
      if (isInput) return;
      e.preventDefault();
      redo();
      return;
    }

    // Ctrl/Cmd + Shift + K = Design check
    if ((e.ctrlKey || e.metaKey) && e.shiftKey && e.key.toLowerCase() === 'k') {
      e.preventDefault();
      openValidationPanel(lastImportReport);
      return;
    }

    // Ctrl/Cmd + D = Duplicate selected element
    if ((e.ctrlKey || e.metaKey) && e.key === 'd') {
      e.preventDefault();
      if (currentElement && !isMenuElement(currentElement)) {
        pushUndo('duplicate');
        duplicateElement(currentElement);
      }
      return;
    }

    // Ctrl/Cmd + C / V = copy and paste the selected element. A text selection
    // or a focused field keeps the browser's own copy and paste.
    if ((e.ctrlKey || e.metaKey) && !e.shiftKey && !e.altKey && e.key.toLowerCase() === 'c') {
      if (isInput || previewMode) return;
      if (window.getSelection && String(window.getSelection()).length > 0) return;
      if (currentElement && copyElementToClipboard(currentElement)) e.preventDefault();
      return;
    }
    if ((e.ctrlKey || e.metaKey) && !e.shiftKey && !e.altKey && e.key.toLowerCase() === 'v') {
      if (isInput || previewMode) return;
      if (elementClipboard) {
        e.preventDefault();
        pasteElementFromClipboard();
      }
      return;
    }

    // Ctrl/Cmd + S = Export JSON (save)
    if ((e.ctrlKey || e.metaKey) && e.key === 's') {
      e.preventDefault();
      exportConfig();
      return;
    }

    // Ctrl/Cmd + P (or Ctrl+Shift+P, as the guide says) = Toggle preview
    if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === 'p') {
      e.preventDefault();
      togglePreviewMode();
      return;
    }

    // Preview: the D-pad. Arrows move the focus ring when the scene has
    // anything to focus; Shift+left/right still walks the scenes like the
    // device menu (and clicks the scene bar when focus would not move).
    if (previewMode && !isInput && e.key.startsWith('Arrow')) {
      e.preventDefault();
      if (e.shiftKey) {
        previewStep(e.key === 'ArrowRight' ? 1 : -1);
      } else if (!previewDpadMove(e.key) && (e.key === 'ArrowLeft' || e.key === 'ArrowRight')) {
        previewStep(e.key === 'ArrowRight' ? 1 : -1);
      }
      return;
    }

    // Preview: Enter/Space gen “A”, Backspace is “B” (scene back).
    if (previewMode && !isInput && (e.key === 'Enter' || e.key === ' ')) {
      e.preventDefault();
      if (previewFocusEl) previewFocusEl.click();
      return;
    }
    if (previewMode && !isInput && e.key === 'Backspace') {
      e.preventDefault();
      previewGoBack();
      return;
    }

    // Enter/Space activate a focused canvas element, matching a touch tap.
    if (!isInput && (e.key === 'Enter' || e.key === ' ') &&
        document.activeElement && document.activeElement.classList.contains('element')) {
      e.preventDefault();
      document.activeElement.click();
      return;
    }

    // Arrow keys nudge the selected element: 1 px, or 10 px with Shift.
    if (!isInput && !previewMode && currentElement && e.key.startsWith('Arrow')) {
      const step = e.shiftKey ? 10 : 1;
      const dx = e.key === 'ArrowLeft' ? -step : e.key === 'ArrowRight' ? step : 0;
      const dy = e.key === 'ArrowUp' ? -step : e.key === 'ArrowDown' ? step : 0;
      e.preventDefault();
      nudgeElement(currentElement, dx, dy);
      return;
    }

    // Escape peels back one layer per press: an open menu, the design check,
    // preview, the guide. The share, remix, device and gallery dialogs close
    // themselves; only with nothing open does Escape drop the selection. (Two
    // separate handlers used to run, so closing a dialog also deselected.)
    if (e.key === 'Escape') {
      if (closeTransientMenus()) return;
      const validate = document.getElementById('validatePanel');
      if (validate && !validate.hasAttribute('hidden')) {
        e.preventDefault();
        closeValidationPanel();
        return;
      }
      if (previewMode) {
        exitPreviewMode();
        return;
      }
      if (guidePanel && !guidePanel.hasAttribute('hidden')) {
        closeGuideFn();
        return;
      }
      if (document.querySelector('.guide-modal:not([hidden])')) return;
      if (currentElement) clearSelectionState();
      return;
    }

    // Delete / Backspace = Delete selected element (when not in input)
    if ((e.key === 'Delete' || e.key === 'Backspace') && !isInput) {
      if (currentElement && !isMenuElement(currentElement)) {
        e.preventDefault();
        deleteCanvasElement(currentElement);
        showToast('Element deleted', 'info');
      }
      return;
    }
  });
};
globalThis.closeTransientMenus = function closeTransientMenus() {
  let closed = false;
  const ctx = document.getElementById('contextMenu');
  if (ctx && ctx.style.display !== 'none') {
    // The menu can be opened from the keyboard (Shift+F10), so leaving the
    // focus on a button that is about to be hidden would drop it on the body.
    const hadFocus = ctx.contains(document.activeElement);
    ctx.style.display = 'none';
    closed = true;
    if (hadFocus && contextMenuTarget && typeof contextMenuTarget.focus === 'function') {
      contextMenuTarget.focus();
    }
  }
  contextMenuTarget = null;
  const mobileMenu = document.getElementById('mobileElementMenu');
  if (mobileMenu && mobileMenu.classList.contains('open')) {
    setMobileElementMenuOpen(false);
    closed = true;
  }
  return closeExportDropdowns() || closed;
};
globalThis.deleteCanvasElement = function deleteCanvasElement(el) {
  if (!el) return;
  pushUndo('delete');
  el.remove();
  const sceneElements = scenes[currentScene] || [];
  const index = sceneElements.findIndex(item => item === el || item.isEqualNode(el));
  if (index > -1) sceneElements.splice(index, 1);
  if (currentElement && (currentElement === el || !canvas.contains(currentElement))) clearSelectionState();
  scheduleAutoSave();
  scheduleValidationRefresh();
};
globalThis.setupEventListeners = function setupEventListeners() {
  // Dark mode toggle
  if (darkModeToggle) {
    darkModeToggle.addEventListener('click', () => {
      const isLight = document.body.classList.toggle('theme-light');
      document.body.classList.toggle('theme-dark', !isLight);
      setThemeToggleLabel(isLight);
      try { localStorage.setItem('jukahub-theme', isLight ? 'light' : 'dark'); } catch (e) { /* storage blocked */ }
    });
  }

  const snapGridBtn = document.getElementById('snapGridBtn');
  if (snapGridBtn) snapGridBtn.addEventListener('click', () => {
    snapToGrid = !snapToGrid;
    snapGridBtn.setAttribute('aria-pressed', String(snapToGrid));
  });

  const safeAreaBtn = document.getElementById('safeAreaBtn');
  if (safeAreaBtn) safeAreaBtn.addEventListener('click', () => {
    showSafeArea = !showSafeArea;
    safeAreaBtn.setAttribute('aria-pressed', String(showSafeArea));
    updateSafeAreaOverlay();
  });

  const alignmentGuidesBtn = document.getElementById('alignmentGuidesBtn');
  if (alignmentGuidesBtn) alignmentGuidesBtn.addEventListener('click', () => {
    showAlignmentGuides = !showAlignmentGuides;
    alignmentGuidesBtn.setAttribute('aria-pressed', String(showAlignmentGuides));
    if (!showAlignmentGuides) hideAlignmentGuides();
  });

  // Canvas zoom: fit by default, with explicit stepping. Refit on resize while
  // the user has not chosen a scale, so the device stays fully visible.
  const zoomOutBtn = document.getElementById('zoomOutBtn');
  const zoomInBtn = document.getElementById('zoomInBtn');
  const zoomFitBtn = document.getElementById('zoomFitBtn');
  if (zoomOutBtn) zoomOutBtn.addEventListener('click', () => zoomCanvas(1 / 1.2));
  if (zoomInBtn) zoomInBtn.addEventListener('click', () => zoomCanvas(1.2));
  if (zoomFitBtn) zoomFitBtn.addEventListener('click', () => fitCanvasToViewport());

  let canvasFitTimer = null;
  window.addEventListener('resize', () => {
    if (previewMode || zoomIsManual) return;
    clearTimeout(canvasFitTimer);
    canvasFitTimer = setTimeout(fitCanvasToViewport, 120);
  });

  // Guide panel toggle
  if (toggleGuide && guidePanel) {
    toggleGuide.addEventListener('click', () => {
      const isHidden = guidePanel.hasAttribute('hidden');
      if (isHidden) openGuide(); else closeGuide();
    });
  }

  if (closeGuide) {
    closeGuide.addEventListener('click', closeGuideFn);
  }

  // (Escape is handled in setupKeyboardShortcuts, one layer per press.)

  // Properties tabs
  propertiesTabs.forEach(tab => {
    tab.addEventListener('click', () => {
      const tabId = tab.getAttribute('data-tab');
      switchTab(tabId);
    });
  });
  const focusOrderList = document.getElementById('focusOrderList');
  focusOrderList?.addEventListener('click', event => {
    // Selecting the layer the row names: the row label is a button now, because
    // the list only reacted to the two tiny arrows before.
    const select = event.target.closest('button[data-focus-select]');
    if (select) {
      const live = canvas.children[Number(select.dataset.focusSelect)];
      if (live) {
        live.scrollIntoView({ block: 'nearest', inline: 'nearest' });
        live.click();
        live.focus({ preventScroll: true });
      }
      return;
    }
    const button = event.target.closest('button[data-focus-move]');
    if (button) moveFocusOrder(Number(button.dataset.focusIndex), button.dataset.focusMove);
  });
  // Arrow keys on a row move it, so reordering does not mean hunting for the
  // small Up/Down buttons. stopPropagation keeps the canvas nudge handler from
  // also moving the selected element by a pixel.
  focusOrderList?.addEventListener('keydown', event => {
    if (event.key !== 'ArrowUp' && event.key !== 'ArrowDown') return;
    const row = event.target.closest('[data-focus-index]');
    if (!row) return;
    event.preventDefault();
    event.stopPropagation();
    moveFocusOrder(Number(row.dataset.focusIndex), event.key === 'ArrowDown' ? 'down' : 'up');
  });

  // Sidebar panel toggles: off-canvas drawers on small screens, collapsible
  // rails on desktop.
  const leftToggle = document.getElementById('leftSidebarToggle');
  const rightToggle = document.getElementById('rightSidebarToggle');

  function sidebarToggle(side) {
    const sb = document.getElementById(side === 'left' ? 'leftSidebar' : 'rightSidebar');
    const btn = side === 'left' ? leftToggle : rightToggle;
    const label = side === 'left' ? 'library' : 'inspector';
    if (!sb) return () => {};
    return () => {
      if (window.innerWidth <= 992) {
        const open = sb.classList.toggle('open');
        if (btn) btn.setAttribute('aria-expanded', String(open));
        syncMobileTabs();
        return;
      }
      const collapsed = sb.classList.toggle('collapsed');
      document.body.classList.toggle(side + '-collapsed', collapsed);
      if (btn) {
        btn.setAttribute('aria-expanded', String(!collapsed));
        btn.setAttribute('aria-label', (collapsed ? 'Expand ' : 'Collapse ') + label);
        btn.setAttribute('title', (collapsed ? 'Expand ' : 'Collapse ') + label);
      }
      try {
        localStorage.setItem('jukahub-' + side + '-collapsed', collapsed ? '1' : '0');
      } catch (e) { /* private mode can deny localStorage */ }
    };
  }

  if (leftToggle) leftToggle.addEventListener('click', sidebarToggle('left'));
  if (rightToggle) rightToggle.addEventListener('click', sidebarToggle('right'));

  // Restore collapsed rails from the last session (desktop only; the CSS that
  // honours .collapsed is scoped to min-width: 993px).
  ['left', 'right'].forEach((side) => {
    let stored = false;
    try { stored = localStorage.getItem('jukahub-' + side + '-collapsed') === '1'; } catch (e) { /* ignore */ }
    if (!stored) return;
    const sb = document.getElementById(side === 'left' ? 'leftSidebar' : 'rightSidebar');
    const btn = side === 'left' ? leftToggle : rightToggle;
    const label = side === 'left' ? 'library' : 'inspector';
    if (!sb) return;
    sb.classList.add('collapsed');
    document.body.classList.add(side + '-collapsed');
    if (btn) {
      btn.setAttribute('aria-expanded', 'false');
      btn.setAttribute('aria-label', 'Expand ' + label);
      btn.setAttribute('title', 'Expand ' + label);
    }
  });

  // Mobile panel tabs. The strip mirrors whichever drawer is open, including
  // when a drawer closes another way (a tap outside it, its own chevron);
  // before, the Library or Inspector tab stayed lit over a bare canvas.
  const mobileTabs = Array.from(document.querySelectorAll('.mobile-tab'));
  const leftDrawer = document.getElementById('leftSidebar');
  const rightDrawer = document.getElementById('rightSidebar');
  function syncMobileTabs() {
    if (!leftDrawer || !rightDrawer) return;
    const open = leftDrawer.classList.contains('open') ? 'left'
      : rightDrawer.classList.contains('open') ? 'right' : 'canvas';
    mobileTabs.forEach(t => {
      const on = t.getAttribute('data-target') === open;
      t.classList.toggle('active', on);
      t.setAttribute('aria-selected', String(on));
    });
    // The floating add button belongs to the canvas. Over an open drawer it
    // covered the Inspector's fields and the Variables panel's row actions.
    document.body.classList.toggle('drawer-open', open !== 'canvas');
    if (open !== 'canvas' && typeof setMobileElementMenuOpen === 'function') {
      setMobileElementMenuOpen(false);
    }
    // A closed off-canvas drawer is only translated outside the viewport, so
    // its controls would otherwise stay in the tab order and the accessibility
    // tree on phones. inert keeps both out until the drawer is opened; desktop
    // sidebars are always visible and must stay interactive.
    const mobile = window.innerWidth <= 992;
    [[leftDrawer, 'left'], [rightDrawer, 'right']].forEach(([drawer, side]) => {
      const closed = mobile && !drawer.classList.contains('open');
      drawer.toggleAttribute('inert', closed);
      if (closed) {
        drawer.setAttribute('aria-hidden', 'true');
        if (drawer.contains(document.activeElement)) {
          mobileTabs.find(t => t.getAttribute('data-target') === side)?.focus();
        }
      } else {
        drawer.removeAttribute('aria-hidden');
      }
    });
    // On phones the drawer chevrons say whether their drawer is open (on
    // desktop they describe the collapsed rail and are left alone).
    if (window.innerWidth <= 992) {
      if (leftToggle) leftToggle.setAttribute('aria-expanded', String(open === 'left'));
      if (rightToggle) rightToggle.setAttribute('aria-expanded', String(open === 'right'));
    }
  }
  mobileTabs.forEach(tab => {
    tab.addEventListener('click', () => {
      const target = tab.getAttribute('data-target');
      leftDrawer.classList.toggle('open', target === 'left');
      rightDrawer.classList.toggle('open', target === 'right');
      syncMobileTabs();
    });
  });
  syncMobileTabs();
  window.addEventListener('resize', syncMobileTabs);

  // Component filter
  const componentSearch = document.getElementById('componentSearch');
  if (componentSearch) {
    componentSearch.addEventListener('input', (e) => {
      const term = e.target.value.trim().toLowerCase();
      let matches = 0;
      document.querySelectorAll('.left-sidebar .component-section').forEach(section => {
        let sectionMatches = 0;
        section.querySelectorAll('.element[data-type]').forEach(el => {
          const text = (el.textContent || '').toLowerCase();
          const type = (el.getAttribute('data-type') || '').toLowerCase();
          el.hidden = term.length > 0 && !text.includes(term) && !type.includes(term);
          if (!el.hidden) sectionMatches++;
        });
        section.hidden = sectionMatches === 0;
        matches += sectionMatches;
      });
      const empty = document.getElementById('componentSearchEmpty');
      if (empty) empty.hidden = matches > 0;
    });
  }

  // Canvas drop zone
  canvas.addEventListener('dragover', e => e.preventDefault());

  canvas.addEventListener('drop', e => {
    e.preventDefault();
    const type = e.dataTransfer.getData('type');
    const rect = canvas.getBoundingClientRect();
    // The canvas is scaled to fit the pane, so screen pixels are not canvas pixels.
    const x = (e.clientX - rect.left) / canvasScale;
    const y = (e.clientY - rect.top) / canvasScale;
    const added = addElement(type, x, y);
    if (added) {
      // A drop used to add a layer in total silence; the toast container is a
      // live region, so this is also the announcement.
      showToast(`${(type || 'element').replace(/^./, ch => ch.toUpperCase())} added to ${currentScene}`, 'success');
    }
  });

  // Canvas click to deselect
  canvas.addEventListener('click', e => {
    if (e.target === canvas && !previewMode) clearSelectionState();
  });

  // Initialize drag events for elements
  document.querySelectorAll('.left-sidebar .element').forEach(el => {
    el.addEventListener('dragstart', e => {
      e.dataTransfer.setData('type', e.target.getAttribute('data-type'));
    });
  });

  // Canvas size controls
  canvasSizeSelect.addEventListener('change', updateCanvasSize);
  customWidthInput.addEventListener('change', updateCanvasSize);
  customHeightInput.addEventListener('change', updateCanvasSize);

  // Background image file input
  if (backgroundFileInput) {
    backgroundFileInput.addEventListener('change', setBackground);
  }

  // Add variable button
  addVariableButton.addEventListener('click', addVariable);

  setupMobileDoubleTap();

  // Load file
  loadFileInput.addEventListener('change', function (e) {
    const file = e.target.files[0];
    if (!file) return;
    importConfigFile(file);
    // Allow selecting the same file again after a failed import.
    e.target.value = '';
  });

  // Import a theme JSON made from an image (theme from image, Main screen).
  const themeFileInput = document.getElementById('loadThemeFile');
  if (themeFileInput) {
    themeFileInput.addEventListener('change', function (e) {
      const file = e.target.files[0];
      if (!file) return;
      importThemeFile(file);
      e.target.value = '';
    });
  }

  // On phones the Load and Import theme labels are hidden (the More menu
  // carries their actions), so their visually hidden inputs must leave the
  // tab order too. Without this, Tab landed on two invisible stops.
  function syncMobileFileInputs() {
    const coarse = window.matchMedia && matchMedia('(pointer: coarse)').matches;
    const compact = window.innerWidth <= 768 || (coarse && window.innerWidth <= 992);
    ['loadFile', 'loadThemeFile'].forEach((id) => {
      const input = document.getElementById(id);
      if (!input) return;
      if (compact) input.setAttribute('tabindex', '-1');
      else input.removeAttribute('tabindex');
    });
  }
  syncMobileFileInputs();
  window.addEventListener('resize', syncMobileFileInputs);

  // Clear button
  clearButton.addEventListener('click', clearAll);

  // Close mobile sidebars when clicking outside on narrow screens
  document.addEventListener('click', (e) => {
    if (window.innerWidth > 992) return;
    if (!e.target.closest || e.target.closest('.mobile-tab')) return;
    let changed = false;
    [[leftDrawer, leftToggle], [rightDrawer, rightToggle]].forEach(([drawer, toggle]) => {
      if (drawer && drawer.classList.contains('open') && !drawer.contains(e.target) &&
          !(toggle && toggle.contains(e.target))) {
        drawer.classList.remove('open');
        changed = true;
      }
    });
    if (changed) syncMobileTabs();
  });
};
globalThis.setThemeToggleLabel = function setThemeToggleLabel(isLight) {
  if (!darkModeToggle) return;
  const label = isLight ? 'Switch to dark theme' : 'Switch to light theme';
  darkModeToggle.innerHTML = iconSvg(isLight ? 'sun' : 'moon');
  darkModeToggle.setAttribute('aria-label', label);
  darkModeToggle.title = label;
};
globalThis.loadTheme = function loadTheme() {
  let saved = null;
  try { saved = localStorage.getItem('jukahub-theme'); } catch (e) { /* storage blocked: use the default theme */ }
  const prefersLight = saved === 'light';
  document.body.classList.toggle('theme-light', prefersLight);
  document.body.classList.toggle('theme-dark', !prefersLight);
  setThemeToggleLabel(prefersLight);
};
globalThis.openGuide = function openGuide() {
  if (!guidePanel) return;
  guidePanel.removeAttribute('hidden');
  guidePanel.setAttribute('aria-hidden', 'false');
  guidePanel.querySelector('.close-button')?.focus();
};
// Put the keyboard back on a control that is really on screen. A dialog opened
// from the phone More menu was opened by a hidden button, and focusing that
// button does nothing, so focus used to land on <body>.
globalThis.focusToolbarTrigger = function focusToolbarTrigger(primaryId) {
  // getClientRects is authoritative in a browser; the computed-style fallback
  // keeps jsdom (which has no layout) on the old primary-button behaviour.
  const shown = (el) => !!el && (el.getClientRects().length > 0 || getComputedStyle(el).display !== 'none');
  const primary = document.getElementById(primaryId);
  if (shown(primary)) {
    primary.focus();
    return;
  }
  const more = document.getElementById('mobileMoreBtn');
  if (shown(more)) more.focus();
};
globalThis.closeGuideFn = function closeGuideFn() {
  if (!guidePanel) return;
  guidePanel.setAttribute('hidden', '');
  guidePanel.setAttribute('aria-hidden', 'true');
  focusToolbarTrigger('toggleGuide');
};
globalThis.updateCanvasReadout = function updateCanvasReadout() {
  const readout = document.getElementById('canvasSizeReadout');
  if (readout) readout.textContent = `${canvasWidth} × ${canvasHeight}`;
  // The subtitle names the target hardware, so it must follow the device picker
  // instead of claiming the Smart Pro while a Brick-size canvas is selected.
  const subtitle = document.getElementById('projectTitle');
  if (subtitle) {
    const device = canvasWidth === 1280 && canvasHeight === 720
      ? 'TrimUI Smart Pro'
      : canvasWidth === 1024 && canvasHeight === 768
        ? 'TrimUI Brick'
        : 'Custom canvas';
    subtitle.textContent = `${device} · ${canvasWidth} × ${canvasHeight}`;
  }
};
globalThis.updateSceneBadge = function updateSceneBadge() {
  const badge = document.getElementById('sceneNameBadge');
  if (badge) badge.textContent = currentScene;
};
globalThis.showToast = function showToast(message, type = 'info') {
  const container = document.getElementById('toastContainer');
  if (!container) return;
  const toast = document.createElement('div');
  toast.className = `toast ${type}`;
  toast.textContent = message;
  container.appendChild(toast);
  // Room to read it. A flat three seconds is plenty for "Exported" and not
  // for the sentence an import or a failed share produces, which vanished
  // mid-read; ~24 characters a second, clamped so a wall of text does not
  // leave toasts stacked over the canvas for a minute.
  const readableFor = Math.min(9000, 3000 + String(message || '').length * 40);
  setTimeout(() => {
    toast.style.opacity = '0';
    toast.addEventListener('transitionend', () => toast.remove(), { once: true });
    setTimeout(() => toast.remove(), 500);
  }, readableFor);
};
globalThis.setLoading = function setLoading(button, on) {
  if (!button) return;
  button.classList.toggle('spinning', on);
  if (on) {
    button.setAttribute('aria-busy', 'true');
  } else {
    button.removeAttribute('aria-busy');
  }
};
globalThis.reloadImportedConfig = function reloadImportedConfig() {
  const btn = document.getElementById('reloadConfigBtn');
  if (!importedConfigSnapshot) {
    showToast('Load a JSON or XML config before reloading', 'warning');
    return;
  }

  setLoading(btn, true);
  try {
    // Exit preview without restoring its snapshot; a reload intentionally
    // replaces the workspace with the last loaded file.
    if (previewMode) {
      previewMode = false;
      document.body.classList.remove('preview-mode');
      setPreviewButtonLabel(false);
    }

    if (autoSaveTimer) {
      clearTimeout(autoSaveTimer);
      autoSaveTimer = null;
    }
    try { localStorage.removeItem('jukahub-autosave'); } catch (e) { /* ignore */ }

    const source = JSON.parse(JSON.stringify(importedConfigSnapshot));
    loadJukaApp(source);
    scheduleAutoSave();
    showToast('Configuration reloaded from last import', 'success');
  } catch (e) {
    showToast('Reload failed: ' + e.message, 'error');
  } finally {
    setLoading(btn, false);
  }
};
// The four App Info font sizes are what the canvas paints and what
// exportFontSizes writes into variables.fontSizes, and the boxes accepted
// anything: a 0 or a negative left the canvas drawing the fallback size while
// the export carried the impossible number, so the handheld drew text the
// editor never showed. Each box now commits a whole number inside the range
// the design check calls legible (8-96) and shows what it committed.
globalThis.commitFontSize = function commitFontSize(input, fallback) {
  if (!input) return;
  const raw = String(input.value).trim();
  const parsed = raw === '' ? NaN : Number(raw);
  const value = Number.isFinite(parsed) ? Math.round(Math.min(96, Math.max(8, parsed))) : fallback;
  if (String(value) !== input.value) input.value = String(value);
  input.removeAttribute('aria-invalid');
  updateAllFontSizes();
  scheduleAutoSave();
  scheduleValidationRefresh();
};
globalThis.setupFontSizeListeners = function setupFontSizeListeners() {
  [
    [titleSizeInput, 48],
    [bigSizeInput, 36],
    [mediumSizeInput, 24],
    [smallSizeInput, 18],
  ].forEach(([input, fallback]) => {
    if (!input) return;
    input.addEventListener('change', () => commitFontSize(input, fallback));
  });
};
globalThis.updateAllFontSizes = function updateAllFontSizes() {
  document.querySelectorAll('.element').forEach(el => {
    const fontType = el.getAttribute('data-font');
    if (fontType && fontType !== 'dynamiclist') {
      el.style.fontSize = getFontSize(fontType) + 'px';
    }
  });
  document.querySelectorAll('.menu-scene-button').forEach(el => {
    el.style.fontSize = getFontSize("small") + 'px';
  });

  document.querySelectorAll('.menu-clock').forEach(el => {
    el.style.fontSize = getFontSize("small") + 'px';
  });
};
globalThis.switchTab = function switchTab(tabId) {
  // Update active tab
  propertiesTabs.forEach(tab => {
    const isMatch = tab.getAttribute('data-tab') === tabId;
    tab.classList.toggle('active', isMatch);
    tab.setAttribute('aria-selected', String(isMatch));
    // One Tab stop for the whole tablist, as the tab pattern asks.
    tab.tabIndex = isMatch ? 0 : -1;
  });

  // Show/hide panels
  for (const [id, panel] of [
    ['app-properties', appInfoPanel],
    ['focus-properties', focusPropertiesPanel],
  ]) {
    if (!panel) continue;
    const show = tabId === id;
    panel.style.display = show ? 'block' : 'none';
    panel.classList.toggle('active', show);
  }
  elementPropertiesPanel.style.display = tabId === 'app-properties' || tabId === 'focus-properties' ? 'none' : 'block';
  elementPropertiesPanel.classList.toggle('active', tabId !== 'app-properties' && tabId !== 'focus-properties');
  if (tabId === 'focus-properties') renderFocusOrder();
};
globalThis.syncCanvasSizeControls = function syncCanvasSizeControls() {
  if (!canvasSizeSelect) return;
  const preset = `${canvasWidth}x${canvasHeight}`;
  const hasPreset = Array.from(canvasSizeSelect.options).some(option => option.value === preset);
  canvasSizeSelect.value = hasPreset ? preset : 'custom';
  const customFields = document.getElementById('customSizeFields');
  if (customFields) customFields.style.display = hasPreset ? 'none' : 'grid';
  if (customWidthInput) customWidthInput.value = canvasWidth;
  if (customHeightInput) customHeightInput.value = canvasHeight;
  canvas.style.width = `${canvasWidth}px`;
  canvas.style.height = `${canvasHeight}px`;
  applyCanvasScale(canvasScale);
};
globalThis.updateCanvasSize = function updateCanvasSize() {
  if (canvasSizeSelect.value === 'custom') {
    canvasWidth = parseInt(customWidthInput.value) || 1280;
    canvasHeight = parseInt(customHeightInput.value) || 720;
    document.getElementById('customSizeFields').style.display = 'grid';
  } else {
    const [width, height] = canvasSizeSelect.value.split('x').map(Number);
    canvasWidth = width;
    canvasHeight = height;
    document.getElementById('customSizeFields').style.display = 'none';
  }

  // Apply new size
  canvas.style.width = `${canvasWidth}px`;
  canvas.style.height = `${canvasHeight}px`;
  updateCanvasReadout();
  fitCanvasToViewport();

  // Update menu position
  document.querySelectorAll('.element[data-type="menu"]').forEach(menu => {
    menu.style.top = `${canvasHeight - 50}px`;
  });

  // Update all elements to stay within the new bounds. A menu is pinned to the
  // bottom edge the block above just moved it to, so only its recorded y moves
  // with it: clamping it like a free element would put it back where it was
  // dropped. An auto-sized element (data-width="auto": Text Browser, Search
  // Results, Text Log) has no number in that attribute, and reading one out of
  // it turned the element's recorded position into NaN, which the export then
  // carried into the player. Those keep the box they measure. The clamp never
  // goes below zero, or a canvas narrower than an element pushed it off the
  // visible area.
  document.querySelectorAll('.element').forEach(el => {
    if (el.getAttribute('data-type') === 'menu') {
      el.setAttribute('data-y', Math.max(0, canvasHeight - 50));
      return;
    }
    const x = parseInt(el.getAttribute('data-x'), 10);
    const y = parseInt(el.getAttribute('data-y'), 10);
    if (!Number.isFinite(x) || !Number.isFinite(y)) return;
    const width = parseInt(el.getAttribute('data-width'), 10) || el.offsetWidth || 0;
    const height = parseInt(el.getAttribute('data-height'), 10) || el.offsetHeight || 0;

    // Ensure element stays within canvas
    const newX = Math.max(0, Math.min(x, canvasWidth - width));
    const newY = Math.max(0, Math.min(y, canvasHeight - height));

    el.style.left = `${newX}px`;
    el.style.top = `${newY}px`;
    el.setAttribute('data-x', newX);
    el.setAttribute('data-y', newY);
  });
  // The size is part of the exported config (and of the autosave snapshot), so
  // a resize has to queue a save like every other edit: without this, picking
  // Brick and reloading put the canvas back on the old preset.
  scheduleAutoSave();
};

// ---

// setupKeyboardShortcuts is published by the function prelude above.


// The context menu, the Export dropdowns and the phone component menu.
// Returns whether one was open.
// closeTransientMenus is published by the function prelude above.


// One delete path for the Delete key, the context menu and the remove button:
// an undo step, the element gone from the canvas and its scene, and the
// inspector released if it was showing that element.
// deleteCanvasElement is published by the function prelude above.


// Set up all event listeners
// setupEventListeners is published by the function prelude above.


// The theme control is icon-only, so its accessible name has to carry the
// current state instead of a hidden label.
// setThemeToggleLabel is published by the function prelude above.


// Theme helpers
// loadTheme is published by the function prelude above.


// openGuide is published by the function prelude above.


// closeGuideFn is published by the function prelude above.


// updateCanvasReadout is published by the function prelude above.


// updateSceneBadge is published by the function prelude above.


// showToast is published by the function prelude above.


// setLoading is published by the function prelude above.


// Restore the last successfully imported JSON/XML config, discarding workspace
// edits and replacing the local auto-save with the imported source.
// reloadImportedConfig is published by the function prelude above.



// Set up font size change listeners
// setupFontSizeListeners is published by the function prelude above.


// Update all font sizes when font size inputs change
// updateAllFontSizes is published by the function prelude above.


// Switch between tabs
// switchTab is published by the function prelude above.


// Reflect the live canvas geometry in the size picker and its custom fields so
// an import or an undo cannot leave the controls describing a different canvas.
// syncCanvasSizeControls is published by the function prelude above.


// Update canvas size based on selection
// updateCanvasSize is published by the function prelude above.
