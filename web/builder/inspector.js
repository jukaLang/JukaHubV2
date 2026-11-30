// web/builder/inspector.js — focus order, element inspector, menus and variables.
//
// Loaded by web/builder/main.js as an ES module in browsers, and by the classic
// fallback script.js (for jsdom and older browsers) in the same order. The
// original editor's globals stay reachable through the live properties below:
// tests and the other concerns use the same public surface.

// Top-level functions are published before this module's own statements.
globalThis.focusableSceneElements = function focusableSceneElements(sceneName) {
  return (scenes[sceneName] || []).map((el, index) => ({ el, index }))
    .filter(({ el }) => FOCUSABLE_TYPES.has((el.getAttribute('data-type') || '').toLowerCase()));
};
globalThis.focusRank = function focusRank(el) {
  const value = Number(el.getAttribute('data-focus-order'));
  return Number.isFinite(value) ? value : Number.MAX_SAFE_INTEGER;
};
globalThis.focusOrderForScene = function focusOrderForScene(sceneName) {
  return focusableSceneElements(sceneName)
    .sort((a, b) => focusRank(a.el) - focusRank(b.el) || a.index - b.index)
    .map(({ index }) => index);
};
globalThis.setFocusOrder = function setFocusOrder(sceneName, order) {
  const ranks = new Map(order.map((index, rank) => [index, rank]));
  // The canvas is authoritative: saveCurrentScene() copies it into scenes[],
  // so writing only the stored clones would be undone at the next export.
  Array.from(canvas.children).forEach((el, index) => {
    if (!FOCUSABLE_TYPES.has((el.getAttribute('data-type') || '').toLowerCase())) return;
    if (ranks.has(index)) el.setAttribute('data-focus-order', String(ranks.get(index)));
  });
};
globalThis.focusItemLabel = function focusItemLabel(el) {
  const text = (el.querySelector('.text-content')?.textContent || el.getAttribute('data-type') || 'element').trim();
  return text.length > 42 ? text.slice(0, 41) + '…' : text;
};
globalThis.renderFocusOrder = function renderFocusOrder() {
  const list = document.getElementById('focusOrderList');
  if (!list || !scenes[currentScene]) return;
  list.replaceChildren();
  const order = focusOrderForScene(currentScene);
  order.forEach((index, position) => {
    const el = scenes[currentScene][index];
    if (!el) return;
    const item = document.createElement('li');
    item.className = 'focus-order-item';
    // The row's own tab stop. Selecting a layer on the canvas from this list
    // used to be impossible without a mouse: the label was a plain span.
    const label = document.createElement('button');
    label.type = 'button';
    label.className = 'focus-order-label';
    label.dataset.focusSelect = String(index);
    label.dataset.focusIndex = String(index);
    label.setAttribute('aria-label', `Select ${focusItemLabel(el)} on the canvas`);
    label.textContent = `${position + 1}. ${focusItemLabel(el)}`;
    item.appendChild(label);
    for (const [move, glyph] of [['up', '↑'], ['down', '↓']]) {
      const button = document.createElement('button');
      button.type = 'button';
      button.textContent = glyph;
      button.dataset.focusMove = move;
      button.dataset.focusIndex = String(index);
      button.setAttribute('aria-label', `Move ${focusItemLabel(el)} ${move} in D-pad order`);
      button.disabled = move === 'up' ? position === 0 : position === order.length - 1;
      item.appendChild(button);
    }
    list.appendChild(item);
  });
};
globalThis.moveFocusOrder = function moveFocusOrder(index, move) {
  const order = focusOrderForScene(currentScene);
  const from = order.indexOf(index);
  const to = from + (move === 'down' ? 1 : -1);
  if (from < 0 || to < 0 || to >= order.length) return;
  // Which control asked for the move. The list is rebuilt below, so without
  // this the pressed button vanished and the keyboard focus fell to <body>
  // after every single reorder.
  const focused = document.activeElement;
  const control = focused && focused.dataset
    ? (focused.dataset.focusMove || (focused.dataset.focusSelect !== undefined ? 'select' : ''))
    : '';
  pushUndo('focus order');
  [order[from], order[to]] = [order[to], order[from]];
  setFocusOrder(currentScene, order);
  saveCurrentScene(); // the export reads scenes[], not the live canvas
  renderFocusOrder();
  scheduleAutoSave();
  showToast('D-pad order updated', 'success');
  if (control) {
    const selector = control === 'select'
      ? `#focusOrderList button[data-focus-select="${index}"]`
      : `#focusOrderList button[data-focus-move="${control}"][data-focus-index="${index}"]`;
    document.querySelector(selector)?.focus();
  }
};
globalThis.showElementProperties = function showElementProperties(el) {
  const noSelection = document.getElementById('noSelection');
  if (noSelection) noSelection.style.display = 'none';

  if (window.innerWidth <= 768) {
    document.getElementById('appInfoPanel').style.display = 'none';
    document.getElementById('elementPropertiesPanel').style.display = 'block';

    // Scroll to properties panel on mobile
    setTimeout(() => {
      document.querySelector('.right-sidebar').scrollIntoView({
        behavior: 'smooth',
        block: 'nearest'
      });
    }, 100);
  }

  const triggerControls = document.querySelector('.trigger-controls');
  if (triggerControls) {
    if (['button', 'input', 'textbrowser'].includes(el.getAttribute('data-type'))) {
      triggerControls.style.display = 'block';
    } else {
      triggerControls.style.display = 'none';
    }
  }

  // Dynamic List properties - only show for dynamiclist elements
  const dynamicListProperties = document.querySelector('.dynamic-list-properties');
  if (el.getAttribute('data-type') === 'dynamiclist') {
    dynamicListProperties.style.display = 'block';

    // Set command path
    const commandInput = document.getElementById('dynamicCommand');
    commandInput.value = el.getAttribute('data-command') || '';
    commandInput.onchange = () => {
      el.setAttribute('data-command', commandInput.value);
    };

    // Set up variable selector
    const variableSelector = document.getElementById('dynamicVariable');
    updateVariableSelector(variableSelector, el.getAttribute('data-variable') || '');
    variableSelector.onchange = () => {
      el.setAttribute('data-variable', variableSelector.value);
    };
  } else {
    dynamicListProperties.style.display = 'none';
  }

  // Text Browser properties - only show for textbrowser elements
  const textBrowserProperties = document.querySelector('.textbrowser-properties');
  if (el.getAttribute('data-type') === 'textbrowser') {
    textBrowserProperties.style.display = 'block';

    const tbVariable = document.getElementById('textBrowserVariable');
    updateVariableSelector(tbVariable, el.getAttribute('data-variable') || '');
    tbVariable.onchange = () => {
      el.setAttribute('data-variable', tbVariable.value);
    };

    const tbSource = document.getElementById('textBrowserSource');
    tbSource.value = el.getAttribute('data-source') || 'system';
    tbSource.onchange = () => {
      el.setAttribute('data-source', tbSource.value);
      setTextBrowserLabel(el, tbSource.value);
      const jsonPathGroup = document.getElementById('textBrowserJsonPathGroup');
      if (jsonPathGroup) {
        jsonPathGroup.style.display = tbSource.value === 'json' ? 'block' : 'none';
      }
      updateSourceBadges(tbSource.value);
    };

    const tbJsonPath = document.getElementById('textBrowserJsonPath');
    if (tbJsonPath) {
      tbJsonPath.value = el.getAttribute('data-json-path') || '';
      tbJsonPath.onchange = () => {
        el.setAttribute('data-json-path', tbJsonPath.value);
      };
    }

    const jsonPathGroup = document.getElementById('textBrowserJsonPathGroup');
    if (jsonPathGroup) {
      jsonPathGroup.style.display = tbSource.value === 'json' ? 'block' : 'none';
    }

    const tbAutoRefresh = document.getElementById('textBrowserAutoRefresh');
    if (tbAutoRefresh) {
      tbAutoRefresh.checked = el.getAttribute('data-auto-refresh') === 'true';
      tbAutoRefresh.onchange = () => {
        el.setAttribute('data-auto-refresh', tbAutoRefresh.checked ? 'true' : 'false');
      };
    }

    updateSourceBadges(tbSource.value);
  } else {
    textBrowserProperties.style.display = 'none';
  }

  // Search-results grid properties - only show for searchresults elements.
  const searchResultsProperties = document.querySelector('.searchresults-properties');
  if (searchResultsProperties) {
    if (el.getAttribute('data-type') === 'searchresults') {
      searchResultsProperties.style.display = 'block';

      const resultsVariable = document.getElementById('resultsVariable');
      if (resultsVariable) {
        resultsVariable.value = el.getAttribute('data-variable') || '';
        resultsVariable.onchange = () => {
          const value = resultsVariable.value.trim();
          if (value) el.setAttribute('data-variable', value);
          else el.removeAttribute('data-variable');
        };
      }

      // Grid geometry: blank means "use the player default", so an emptied
      // field removes the attribute instead of exporting columns: "".
      const gridColumnsInput = document.getElementById('gridColumns');
      if (gridColumnsInput) {
        gridColumnsInput.value = el.getAttribute('data-columns') || '';
        gridColumnsInput.onchange = () => {
          const value = String(gridColumnsInput.value).trim();
          if (value !== '') {
            // A clamped number has to appear in the box: showing 99 while the
            // layer (and the export) carry 8 is how this used to lie.
            const columns = Math.max(1, Math.min(8, parseInt(value, 10) || 1));
            gridColumnsInput.value = String(columns);
            el.setAttribute('data-columns', columns);
            scheduleAutoSave();
          } else el.removeAttribute('data-columns');
        };
      }

      const gridRowsInput = document.getElementById('gridRows');
      if (gridRowsInput) {
        gridRowsInput.value = el.getAttribute('data-rows') || '';
        gridRowsInput.onchange = () => {
          const value = String(gridRowsInput.value).trim();
          if (value !== '') {
            const rows = Math.max(1, Math.min(12, parseInt(value, 10) || 1));
            gridRowsInput.value = String(rows);
            el.setAttribute('data-rows', rows);
            scheduleAutoSave();
          } else el.removeAttribute('data-rows');
        };
      }
    } else {
      searchResultsProperties.style.display = 'none';
    }
  }

  // Input properties - the config key the player stores typed text under.
  const inputProperties = document.querySelector('.input-properties');
  if (inputProperties) {
    if (el.getAttribute('data-type') === 'input') {
      inputProperties.style.display = 'block';
      const inputVariable = document.getElementById('inputVariable');
      if (inputVariable) {
        inputVariable.value = el.getAttribute('data-variable') || '';
        inputVariable.onchange = () => {
          const value = inputVariable.value.trim();
          if (value) el.setAttribute('data-variable', value);
          else el.removeAttribute('data-variable');
        };
      }
    } else {
      inputProperties.style.display = 'none';
    }
  }

  function updateSourceBadges(activeSource) {
    const badges = document.querySelectorAll('.source-badge');
    badges.forEach(badge => {
      badge.classList.remove('active');
      badge.style.opacity = '0.4';
      badge.style.transform = 'scale(0.92)';
      badge.style.boxShadow = 'none';
    });
    const activeBadge = document.querySelector('.source-badge.' + activeSource);
    if (activeBadge) {
      activeBadge.classList.add('active');
      activeBadge.style.opacity = '1';
      activeBadge.style.transform = 'scale(1)';
      const colors = {
        'system': 'rgba(67, 97, 238, 0.35)',
        'zeroconf': 'rgba(46, 204, 113, 0.35)',
        'json': 'rgba(155, 89, 182, 0.35)'
      };
      activeBadge.style.boxShadow = `0 3px 12px ${colors[activeSource] || 'rgba(0,0,0,0.1)'}`;
    }
  }


  // Hide all trigger options first
  document.querySelectorAll('#triggerOptions > *').forEach(el => {
    el.style.display = 'none';
  });



  elementProperties.classList.add('visible');

  // Add null checks for all DOM elements
  const bgColorPicker = document.getElementById('bgColorPicker');
  if (!bgColorPicker) return;

  const bgColorGroup = bgColorPicker.closest('.control-group');
  if (!bgColorGroup) return;

  if (el.getAttribute('data-type') === 'label') {
    bgColorGroup.style.display = 'none';
    el.style.backgroundColor = 'transparent';
    el.removeAttribute('data-bg-color');
  } else {
    bgColorGroup.style.display = 'block';
  }

  // Position/size
  const datax = document.getElementById('datax');
  const datay = document.getElementById('datay');
  const dataWidth = document.getElementById('dataWidth');
  const dataHeight = document.getElementById('dataHeight');

  if (datax && datay && dataWidth && dataHeight) {
    // Each box commits a whole number inside the range the design check
    // enforces, or refuses the keystroke. The old handler copied whatever was
    // in the box straight into data-x/data-width and the inline style, so an
    // emptied Width wrote data-width="" (the export then invented a size), a
    // 0 or a negative collapsed the layer under a canvas that kept drawing the
    // old box, and nothing here ever queued an autosave, so an inspector
    // resize was gone on reload.
    const fields = [
      { input: datax, attr: 'data-x', css: 'left', min: 0, max: Math.max(0, canvasWidth - 1), fallback: 0 },
      { input: datay, attr: 'data-y', css: 'top', min: 0, max: Math.max(0, canvasHeight - 1), fallback: 0 },
      { input: dataWidth, attr: 'data-width', css: 'width', min: 1, max: Math.max(1, canvasWidth), fallback: 100 },
      { input: dataHeight, attr: 'data-height', css: 'height', min: 1, max: Math.max(1, canvasHeight), fallback: 100 },
    ];
    const fieldText = field => {
      const raw = el.getAttribute(field.attr);
      if (raw == null || raw === '') return String(field.fallback);
      const n = Number(raw);
      // "auto" (Text Browser, Search Results, Text Log) stays a blank box: the
      // player sizes those, and printing a number there would claim a size the
      // layer does not have.
      return Number.isFinite(n) ? String(n) : '';
    };
    const commitField = field => {
      const raw = String(field.input.value).trim();
      const parsed = raw === '' ? NaN : Number(raw);
      if (!Number.isFinite(parsed)) {
        // Empty or half-typed ("-", "1e"): write nothing this keystroke, so a
        // stray Backspace cannot blank the layer's geometry mid-edit.
        field.input.setAttribute('aria-invalid', raw === '' ? 'false' : 'true');
        return;
      }
      const value = Math.round(Math.min(field.max, Math.max(field.min, parsed)));
      field.input.removeAttribute('aria-invalid');
      // A clamped number is shown in the box, or the field would claim a size
      // the layer does not have.
      if (String(value) !== field.input.value) field.input.value = String(value);
      el.setAttribute(field.attr, String(value));
      el.style[field.css] = `${value}px`;
      scheduleAutoSave();
      scheduleValidationRefresh();
    };

    fields.forEach(field => {
      field.input.value = fieldText(field);
      field.input.oninput = () => commitField(field);
      // An emptied box shows the number the layer still has, instead of an
      // empty box over a layer that kept its geometry.
      field.input.onchange = () => {
        field.input.removeAttribute('aria-invalid');
        if (String(field.input.value).trim() === '') field.input.value = fieldText(field);
        else commitField(field);
      };
    });
  }

  // Text styling
  if (!['image', 'input'].includes(el.getAttribute('data-type'))) {
    const colorPicker = document.getElementById('colorPicker');
    const fontSizePicker = document.getElementById('fontSizePicker');

    colorPicker.value = el.getAttribute('data-color') || '#000000';
    colorPicker.oninput = () => {
      el.style.color = colorPicker.value;
      el.setAttribute('data-color', colorPicker.value);
    };

    fontSizePicker.value = el.getAttribute('data-font') || 'medium';
    fontSizePicker.onchange = () => {
      el.setAttribute('data-font', fontSizePicker.value);
      el.style.fontSize = getFontSize(fontSizePicker.value) + 'px';
    };

    if (el.getAttribute('data-type') !== 'label') {
      const bgColorPicker = document.getElementById('bgColorPicker');
      bgColorPicker.value = el.getAttribute('data-bg-color') || '#ffffff';
      bgColorPicker.oninput = () => {
        el.style.backgroundColor = bgColorPicker.value;
        el.setAttribute('data-bg-color', bgColorPicker.value);
      };
    }
  }

  // Transparency
  if (['image', 'button', 'video', 'input', 'collapsedlist'].includes(el.getAttribute('data-type'))) {
    const opacitySlider = document.getElementById('opacitySlider');
    const opacityValue = document.getElementById('opacityValue');

    // Get opacity from data attribute or style
    let opacity = el.getAttribute('data-opacity');
    if (!opacity) {
      // Extract opacity from style if not in data attribute
      const styleOpacity = parseFloat(el.style.opacity || 1);
      opacity = Math.round(styleOpacity * 100);
      el.setAttribute('data-opacity', opacity);
    }

    opacitySlider.value = opacity;
    opacityValue.textContent = `${opacity}%`;
    el.style.opacity = opacity / 100;

    opacitySlider.oninput = () => {
      const value = opacitySlider.value;
      el.style.opacity = value / 100;
      el.setAttribute('data-opacity', value);
      opacityValue.textContent = `${value}%`;
    };
  }

  // Trigger controls
  const triggerSelector = document.getElementById('triggerSelector');
  triggerSelector.value = el.getAttribute('data-trigger') || '';

  // Show relevant options based on selected trigger
  if (triggerSelector.value === 'change_scene') {
    document.getElementById('sceneChangeSelector').style.display = 'block';
    document.getElementById('sceneChangeSelector').value = el.getAttribute('data-scene-change') || '';
  } else if (triggerSelector.value === 'external_app') {
    document.getElementById('externalAppPath').style.display = 'block';
    document.getElementById('externalAppPath').value = el.getAttribute('data-external-app-path') || '';
    document.getElementById('externalAppReturnVar').style.display = 'block';
    document.getElementById('externalAppReturnVar').value = el.getAttribute('data-external-app-return') || '';
  } else if (triggerSelector.value === 'set_variable') {
    document.getElementById('variableChangeSelector').style.display = 'block';
    document.getElementById('variableChangeSelector').value = el.getAttribute('data-variable-change') || '';
    document.getElementById('variableChangeValue').style.display = 'block';
    document.getElementById('variableChangeValue').value = el.getAttribute('data-variable-change-value') || '';
  } else if (triggerSelector.value === 'play_video' || triggerSelector.value === 'play_image') {
    document.getElementById('mediaVariableSelector').style.display = 'block';

    // Set up media variable selector
    const mediaVariableSelector = document.getElementById('mediaVariableSelector');
    updateVariableSelector(mediaVariableSelector, el.getAttribute('data-media-variable') || '');
    mediaVariableSelector.onchange = () => {
      el.setAttribute('data-media-variable', mediaVariableSelector.value);
    };
  } else if (triggerSelector.value === 'youtube_search') {
    // The player reads the command override and result variable from the
    // element's TriggerTarget/TriggerValue (core.go planMediaSearchTrigger),
    // so both fields map onto those attributes.
    const ytSearchCommand = document.getElementById('ytSearchCommand');
    const ytSearchResultVar = document.getElementById('ytSearchResultVar');
    ytSearchCommand.style.display = 'block';
    ytSearchCommand.value = el.getAttribute('data-trigger-target') || '';
    ytSearchResultVar.style.display = 'block';
    ytSearchResultVar.value = el.getAttribute('data-trigger-value') || '';
  } else if (triggerSelector.value === 'play_video_from_var') {
    const playFromVarSelector = document.getElementById('playFromVarSelector');
    playFromVarSelector.style.display = 'block';
    updateVariableSelector(playFromVarSelector, el.getAttribute('data-trigger-target') || '');
  }


  // Add this change handler to the existing ones in showElementProperties function
  const mediaVariableSelectorEl = document.getElementById('mediaVariableSelector');
  if (mediaVariableSelectorEl) {
    mediaVariableSelectorEl.onchange = () => {
      el.setAttribute('data-media-variable', mediaVariableSelectorEl.value);
    };
  }

  // Update trigger change handler
  triggerSelector.onchange = () => {
    const value = triggerSelector.value;
    el.setAttribute('data-trigger', value);

    // Hide all options first
    document.querySelectorAll('#triggerOptions > *').forEach(el => {
      el.style.display = 'none';
    });

    // Show relevant options
    if (value === 'change_scene') {
      document.getElementById('sceneChangeSelector').style.display = 'block';
    } else if (value === 'external_app') {
      document.getElementById('externalAppPath').style.display = 'block';
      document.getElementById('externalAppReturnVar').style.display = 'block';
    } else if (value === 'set_variable') {
      document.getElementById('variableChangeSelector').style.display = 'block';
      document.getElementById('variableChangeValue').style.display = 'block';
      // In triggerSelector.onchange, update the play_video/play_image section:
    } else if (value === 'play_video' || value === 'play_image') {
      document.getElementById('mediaVariableSelector').style.display = 'block';

      // Set up media variable selector
      const mediaVariableSelector = document.getElementById('mediaVariableSelector');
      updateVariableSelector(mediaVariableSelector, el.getAttribute('data-media-variable') || '');
      mediaVariableSelector.onchange = () => {
        el.setAttribute('data-media-variable', mediaVariableSelector.value);
      };
    } else if (value === 'youtube_search') {
      const ytSearchCommand = document.getElementById('ytSearchCommand');
      const ytSearchResultVar = document.getElementById('ytSearchResultVar');
      ytSearchCommand.style.display = 'block';
      ytSearchCommand.value = el.getAttribute('data-trigger-target') || '';
      ytSearchResultVar.style.display = 'block';
      ytSearchResultVar.value = el.getAttribute('data-trigger-value') || '';
    } else if (value === 'play_video_from_var') {
      const playFromVarSelector = document.getElementById('playFromVarSelector');
      playFromVarSelector.style.display = 'block';
      updateVariableSelector(playFromVarSelector, el.getAttribute('data-trigger-target') || '');
    }
    // youtube_play / youtube_trending / play_focused carry no options.

    scheduleAutoSave();
  };

  const videoVariableEl = document.getElementById('videoVariable');
  if (videoVariableEl) {
    videoVariableEl.onchange = () => {
      el.setAttribute('data-video-variable', videoVariableEl.value);
    };
  }

  const imageVariableEl = document.getElementById('imageVariable');
  if (imageVariableEl) {
    imageVariableEl.onchange = () => {
      el.setAttribute('data-image-variable', imageVariableEl.value);
    };
  }

  // Set up change handlers for trigger options
  const sceneChangeSelectorEl = document.getElementById('sceneChangeSelector');
  if (sceneChangeSelectorEl) {
    sceneChangeSelectorEl.value = el.getAttribute('data-scene-change') || '';
    sceneChangeSelectorEl.onchange = () => {
      el.setAttribute('data-scene-change', sceneChangeSelectorEl.value);
    };
  }

  const externalAppPathEl = document.getElementById('externalAppPath');
  if (externalAppPathEl) {
    externalAppPathEl.value = el.getAttribute('data-external-app-path') || '';
    externalAppPathEl.onchange = () => {
      el.setAttribute('data-external-app-path', externalAppPathEl.value);
    };
  }

  const externalAppReturnVarEl = document.getElementById('externalAppReturnVar');
  if (externalAppReturnVarEl) {
    externalAppReturnVarEl.onchange = () => {
      el.setAttribute('data-external-app-return', externalAppReturnVarEl.value);
    };
  }

  const variableChangeSelectorEl = document.getElementById('variableChangeSelector');
  if (variableChangeSelectorEl) {
    variableChangeSelectorEl.onchange = () => {
      el.setAttribute('data-variable-change', variableChangeSelectorEl.value);
    };
  }

  const variableChangeValueEl = document.getElementById('variableChangeValue');
  if (variableChangeValueEl) {
    variableChangeValueEl.onchange = () => {
      el.setAttribute('data-variable-change-value', variableChangeValueEl.value);
    };
  }

  const ytSearchCommandEl = document.getElementById('ytSearchCommand');
  if (ytSearchCommandEl) {
    ytSearchCommandEl.onchange = () => {
      const value = ytSearchCommandEl.value.trim();
      if (value) el.setAttribute('data-trigger-target', value);
      else el.removeAttribute('data-trigger-target');
    };
  }

  const ytSearchResultVarEl = document.getElementById('ytSearchResultVar');
  if (ytSearchResultVarEl) {
    ytSearchResultVarEl.onchange = () => {
      const value = ytSearchResultVarEl.value.trim();
      if (value) el.setAttribute('data-trigger-value', value);
      else el.removeAttribute('data-trigger-value');
    };
  }

  const playFromVarSelectorEl = document.getElementById('playFromVarSelector');
  if (playFromVarSelectorEl) {
    playFromVarSelectorEl.onchange = () => {
      const value = playFromVarSelectorEl.value.trim();
      if (value) el.setAttribute('data-trigger-target', value);
      else el.removeAttribute('data-trigger-target');
    };
  }

  const videoPathEl = document.getElementById('videoPath');
  if (videoPathEl) {
    videoPathEl.onchange = () => {
      el.setAttribute('data-video-path', videoPathEl.value);
    };
  }

  const imagePathEl = document.getElementById('imagePath');
  if (imagePathEl) {
    imagePathEl.onchange = () => {
      el.setAttribute('data-image-path', imagePathEl.value);
    };
  }
};
globalThis.isMenuElement = function isMenuElement(el) {
  return Boolean(el && (el.getAttribute('data-type') === 'menu' || el.classList.contains('menu')));
};
globalThis.updateMenuSceneButtons = function updateMenuSceneButtons(menuEl) {
  const sceneButtonsContainer = menuEl.querySelector('.menu-scene-buttons');
  if (!sceneButtonsContainer) return;

  sceneButtonsContainer.innerHTML = '';

  Object.keys(scenes).forEach(sceneName => {
    const button = document.createElement('button');
    button.type = 'button';
    button.className = 'menu-scene-button';
    if (sceneName === currentScene) {
      button.classList.add('active');
      button.setAttribute('aria-current', 'page');
    }
    button.textContent = sceneName;
    // changeScene() rebuilds the canvas, and the new bar marks the active scene.
    button.addEventListener('click', () => {
      sceneSelector.value = sceneName;
      changeScene();
    });
    sceneButtonsContainer.appendChild(button);
  });
};
globalThis.refreshMenuClock = function refreshMenuClock(clockEl) {
  if (!clockEl) return;
  const now = new Date();
  clockEl.textContent = `${String(now.getHours()).padStart(2, '0')}:${String(now.getMinutes()).padStart(2, '0')}`;
};
globalThis.scheduleMenuClockTick = function scheduleMenuClockTick() {
  const now = new Date();
  // Wake just after the next minute boundary so the bar flips on time.
  const delay = 60000 - (now.getSeconds() * 1000 + now.getMilliseconds()) + 50;
  menuClockTimer = setTimeout(() => {
    canvas.querySelectorAll('.menu-clock').forEach(refreshMenuClock);
    scheduleMenuClockTick();
  }, delay);
};
globalThis.updateMenuClock = function updateMenuClock(clockEl) {
  refreshMenuClock(clockEl);
  if (menuClockTimer === null) scheduleMenuClockTick();
};
globalThis.addVariable = async function addVariable() {
  // An in-app dialog instead of window.prompt: the prompt stopped the page and
  // could not show why a name was refused. The rules are unchanged, just
  // answered inside the dialog; cancelling leaves the panel untouched.
  const asked = await openAskDialog({
    title: 'Add a variable',
    message: 'A name you can drop into any text as $name and change without editing the label.',
    label: 'Variable name',
    placeholder: 'TileCount',
    confirmText: 'Add variable',
    validate: value => {
      const name = String(value == null ? '' : value).trim();
      if (!name) return 'Variable name cannot be empty.';
      if (!/^[a-zA-Z_][a-zA-Z0-9_]*$/.test(name)) {
        return 'Use letters, digits or underscores: the player can only substitute those in text.';
      }
      if (variables[name] !== undefined) return `Variable "${name}" already exists.`;
      return null;
    },
  });
  if (asked === null) return; // cancelled: nothing touched
  const variableName = String(asked).trim();
  // The player only substitutes $name references made of letters, digits and
  // underscores, so a name it can never read would be a silent dead end.
  if (!/^[a-zA-Z_][a-zA-Z0-9_]*$/.test(variableName)) {
    return showToast(`Use letters, digits or underscores — "${variableName}" is not referable in text.`, 'error');
  }
  if (variables[variableName] !== undefined) return showToast(`Variable "${variableName}" already exists.`, 'info');

  pushUndo('add variable');
  variables[variableName] = '';

  // Create variable item
  const variableItem = createVariableItem(variableName, variables[variableName]);

  variablesList.appendChild(variableItem);

  document.querySelectorAll('.dynamic-variable-selector').forEach(selector => {
    const currentValue = selector.value;
    updateVariableSelector(selector, currentValue);
  });

  updateVariableChangeSelector();
  scheduleAutoSave();
  scheduleValidationRefresh();
  showToast(`Variable "${variableName}" added`, 'success');
};
globalThis.editVariable = async function editVariable(name) {
  const newValue = await openAskDialog({
    title: `Edit ${name}`,
    message: 'Used everywhere the $' + name + ' reference appears.',
    label: 'Value',
    value: variables[name],
    confirmText: 'Save value',
  });
  if (newValue !== null && newValue !== variables[name]) {
    pushUndo('edit variable');
    variables[name] = newValue;

    // Update UI
    document.querySelectorAll('.variable-item').forEach(item => {
      if (item.querySelector('.variable-name').textContent === name) {
        item.querySelector('.variable-value').textContent = renderVariablePanelValue(newValue);
      }
    });

    // Update all elements with variables
    document.querySelectorAll('.text-content').forEach(textEl => {
      processTextForVariables(textEl);
    });
    scheduleAutoSave();
    scheduleValidationRefresh();
    showToast(`Variable "${name}" updated`, 'success');
  }
};
globalThis.deleteVariable = function deleteVariable(name) {
  // No confirm() here: it stopped the whole page, it cannot be styled or read
  // out reliably and the panel's other destructive action (Clear All) deletes
  // and offers Undo instead. The undo snapshot below is what makes this safe,
  // and the toast is the confirmation the dialog used to be.
  pushUndo('delete variable');
  delete variables[name];

  // Remove from UI
  document.querySelectorAll('.variable-item').forEach(item => {
    if (item.querySelector('.variable-name').textContent === name) {
      item.remove();
    }
  });

  document.querySelectorAll('.dynamic-variable-selector').forEach(selector => {
    const currentValue = selector.value === name ? '' : selector.value;
    updateVariableSelector(selector, currentValue);
  });

  // Update variable change selector
  updateVariableChangeSelector();

  // Update all elements with variables
  document.querySelectorAll('.text-content').forEach(textEl => {
    processTextForVariables(textEl);
  });
  scheduleAutoSave();
  scheduleValidationRefresh();
  showToast(`Variable "${name}" deleted \u2014 Undo restores it`, 'success');
};
globalThis.updateVariableChangeSelector = function updateVariableChangeSelector() {
  const selector = document.getElementById('variableChangeSelector');
  selector.innerHTML = '';

  Object.keys(variables).forEach(variableName => {
    const option = document.createElement('option');
    option.value = variableName;
    option.textContent = variableName;
    selector.appendChild(option);
  });
};
globalThis.updateSceneChangeSelector = function updateSceneChangeSelector() {
  const selector = document.getElementById('sceneChangeSelector');
  selector.innerHTML = '';

  Object.keys(scenes).forEach(sceneName => {
    const option = document.createElement('option');
    option.value = sceneName;
    option.textContent = sceneName;
    selector.appendChild(option);
  });
};
globalThis.processTextForVariables = function processTextForVariables(textElement) {
  let text = textElement.textContent;
  const regex = /\$([a-zA-Z_][a-zA-Z0-9_]*)/g;
  let variablesUsed = {};
  let match;

  // Find all unique variables in the text
  while ((match = regex.exec(text)) !== null) {
    const varName = match[1];
    variablesUsed[varName] = variables[varName] || '""';
  }

  // If no variables, remove any existing tooltip and return
  if (Object.keys(variablesUsed).length === 0) {
    textElement.parentElement.classList.remove('has-variables');
    return;
  }

  // Add has-variables class for styling
  textElement.parentElement.classList.add('has-variables');

  // Format the tooltip text with evaluated values
  let evaluatedText = text;
  for (const [varName, varValue] of Object.entries(variablesUsed)) {
    evaluatedText = evaluatedText.replace(`$${varName}`, varValue);
  }

  const tooltipText = `Evaluated: ${evaluatedText}\n\nVariables:\n${Object.entries(variablesUsed)
    .map(([name, value]) => `${name}: ${value}`)
    .join('\n')}`;

  // Remove any existing event listeners
  const parentEl = textElement.parentElement;
  parentEl.removeEventListener('mouseenter', parentEl._tooltipMouseEnter);
  parentEl.removeEventListener('mouseleave', parentEl._tooltipMouseLeave);

  // Add new event listeners using the global tooltip
  parentEl._tooltipMouseEnter = function (e) {
    globalTooltip.textContent = tooltipText;
    globalTooltip.style.display = 'block';

    const rect = parentEl.getBoundingClientRect();
    const scrollTop = window.pageYOffset || document.documentElement.scrollTop;

    globalTooltip.style.left = `${rect.left + (rect.width / 2) - (globalTooltip.offsetWidth / 2)}px`;
    globalTooltip.style.top = `${rect.top + scrollTop - globalTooltip.offsetHeight - 5}px`;

    // Ensure tooltip stays within viewport
    const tooltipRect = globalTooltip.getBoundingClientRect();
    if (tooltipRect.left < 5) globalTooltip.style.left = '5px';
    if (tooltipRect.right > window.innerWidth - 5) {
      globalTooltip.style.left = `${window.innerWidth - tooltipRect.width - 5}px`;
    }
  };

  parentEl._tooltipMouseLeave = function (e) {
    globalTooltip.style.display = 'none';
  };

  parentEl.addEventListener('mouseenter', parentEl._tooltipMouseEnter);
  parentEl.addEventListener('mouseleave', parentEl._tooltipMouseLeave);
};
globalThis.setBackground = function setBackground() {
  const file = backgroundFileInput.files[0];
  if (!file) return;

  const reader = new FileReader();
  reader.onload = (e) => {
    canvas.style.backgroundImage = `url(${e.target.result})`;
    canvas.style.backgroundSize = 'cover';
    backgroundPath = e.target.result;
  };
  reader.readAsDataURL(file);
};
globalThis.getFontSize = function getFontSize(fontSize) {
  const sizes = {
    title: parseInt(titleSizeInput.value) || 48,
    big: parseInt(bigSizeInput.value) || 36,
    medium: parseInt(mediumSizeInput.value) || 24,
    small: parseInt(smallSizeInput.value) || 18
  };

  return sizes[fontSize] || 24;
};

// The player's focus graph accepts these types (focus.go:isFocusableElement).
// Keep the two lists in step: the inspector only orders elements that can
// actually receive focus.
const FOCUSABLE_TYPES = new Set([
  'button', 'input', 'searchresults', 'dynamiclist', 'recent', 'favorites',
  'chat', 'themegallery', 'toggle', 'textbrowser', 'shortslist', 'packagelist',
]);

// Keep the original global binding live for the other concerns and tests.
Object.defineProperty(globalThis, "FOCUSABLE_TYPES", {
  configurable: true,
  enumerable: true,
  get: () => FOCUSABLE_TYPES,
  set: (value) => { FOCUSABLE_TYPES = value; },
});


// focusableSceneElements is published by the function prelude above.


// focusRank is published by the function prelude above.


// The exported scene list: indices into scene.elements, in D-pad order.
// focusOrderForScene is published by the function prelude above.


// setFocusOrder is published by the function prelude above.


// focusItemLabel is published by the function prelude above.


// renderFocusOrder is published by the function prelude above.


// moveFocusOrder is published by the function prelude above.


// showElementProperties is published by the function prelude above.


// Menu Functions
// The scene bar ("menu") is the builder's own chrome. It has no .menu class,
// so checks for that class never matched and the bar could be duplicated,
// copied or opened in the element context menu.
// isMenuElement is published by the function prelude above.


// updateMenuSceneButtons is published by the function prelude above.


// One timer drives every scene-bar clock on the canvas. Each menu used to start
// its own setInterval that was never cleared, so every added scene leaked a
// timer that kept rewriting a detached element while the visible clock froze.
let menuClockTimer = null;

// Keep the original global binding live for the other concerns and tests.
Object.defineProperty(globalThis, "menuClockTimer", {
  configurable: true,
  enumerable: true,
  get: () => menuClockTimer,
  set: (value) => { menuClockTimer = value; },
});


// refreshMenuClock is published by the function prelude above.


// scheduleMenuClockTick is published by the function prelude above.


// updateMenuClock is published by the function prelude above.


// Variable Management
// addVariable is published by the function prelude above.


// editVariable is published by the function prelude above.


// deleteVariable is published by the function prelude above.


// updateVariableChangeSelector is published by the function prelude above.


// updateSceneChangeSelector is published by the function prelude above.


// Process text for variables and add tooltips
// processTextForVariables is published by the function prelude above.


// File Operations
// setBackground is published by the function prelude above.


// getFontSize is published by the function prelude above.


// === Config round-trip fidelity ===
// The builder models only part of the player's config. Everything it does not
// model is kept verbatim on import (per element, per scene, and at the top
// level) so exporting can never silently drop part of a design it just loaded.
//
// Round-trip is the design goal: load a config through the browser's XML or JSON
// import, edit nothing, and export the same format — the resulting file must load
// through the player's Go loaders identically to the original. The tests in the
// player/ harness (harness_gen.go) verify both formats, and the editor's own
// export paths are the equivalent in-browser check: an exported JSON must round
// trip through the same JSON loader, and an exported XML must round trip through
// the same XML loader.
