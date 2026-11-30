// web/builder/widgets.js — tile drawing, config-to-element creation and mobile widgets.
//
// Loaded by web/builder/main.js as an ES module in browsers, and by the classic
// fallback script.js (for jsdom and older browsers) in the same order. The
// original editor's globals stay reachable through the live properties below:
// tests and the other concerns use the same public surface.

// Top-level functions are published before this module's own statements.
globalThis.calculateTextDimensions = function calculateTextDimensions(text, fontSize, fontFamily = 'Inter, sans-serif', fontWeight = '900') {
  if (textMeasureContext === undefined) {
    try {
      textMeasureContext = document.createElement('canvas').getContext('2d') || null;
    } catch (e) {
      textMeasureContext = null;
    }
  }
  let width;
  if (textMeasureContext) {
    textMeasureContext.font = `${fontWeight} ${fontSize}px ${fontFamily}`;
    width = textMeasureContext.measureText(text).width;
  } else {
    width = estimateTextWidth(text, parseInt(fontSize, 10) || 24);
  }
  return {
    width: Math.ceil(width + 16), // Add padding
    height: Math.ceil(parseInt(fontSize) * 1.4) // Line height factor
  };
};
globalThis.sceneLayout = function sceneLayout(name) {
  const extras = importedConfig && importedConfig.scenes ? importedConfig.scenes[name] : null;
  if (!extras || typeof extras.layout !== 'string') return '';
  return extras.layout.trim().toLowerCase();
};
globalThis.tileIconName = function tileIconName(icon, text, trigger, layout) {
  const name = String(icon || '').trim().toLowerCase();
  const title = String(text || '').trim().toLowerCase();
  const own = (table, key) => (Object.prototype.hasOwnProperty.call(table, key) ? table[key] : '');

  if (layout === 'home') {
    // An icon name in the config replaces the card's own glyph outright, so an
    // unknown name draws the ring the player's fallback paints instead of
    // guessing from the title.
    if (name) return own(HOME_ICON_NAMES, name) || HOME_ICON_FALLBACK;
    // With no icon of its own the card keeps the one rebuildItems gave it, and
    // configItemFor finds that card by title (or by any title naming tools).
    const card = own(HOME_TITLE_ICONS, title) || (title.includes('tools') ? 'tools' : '');
    return own(HOME_ICON_NAMES, card) || HOME_ICON_FALLBACK;
  }

  if (name && own(TILE_ICON_NAMES, name)) return TILE_ICON_NAMES[name];
  const key = (title + ' ' + name + ' ' + String(trigger || '').toLowerCase()).toLowerCase();
  for (const [needles, glyph] of TILE_ICON_NEEDLES) {
    if (needles.some(needle => key.includes(needle))) return glyph;
  }
  return TILE_ICON_FALLBACK;
};
globalThis.applyDeviceBackground = function applyDeviceBackground(top) {
  const value = top && typeof top.Background === 'string' ? top.Background.trim() : '';
  canvas.style.backgroundColor = value;
};
globalThis.createElementFromData = function createElementFromData(elementData, layout) {
  const el = document.createElement('div');
  el.className = 'element';
  el.style.position = 'absolute';
  el.style.left = `${elementData.x}px`;
  el.style.top = `${elementData.y}px`;
  el.setAttribute('data-type', elementData.type);
  el.setAttribute('data-x', elementData.x);
  el.setAttribute('data-y', elementData.y);

  // Keep the config entry this element came from: anything the builder does not
  // model is written back verbatim on export.
  setElementRawData(el, elementData);

  // Fix opacity handling
  if (elementData.opacity !== undefined) {
    const opacityValue = Math.round(elementData.opacity * 100);
    el.style.opacity = elementData.opacity;
    el.setAttribute('data-opacity', opacityValue);
  } else {
    el.style.opacity = 1;
    el.setAttribute('data-opacity', '100');
  }

  // Handle menu element specifically
  if (elementData.type === 'menu') {
    el.style.width = `${canvasWidth}px`; // Full width
    el.style.height = `${elementData.height || 50}px`;
    el.setAttribute('data-width', canvasWidth);
    el.setAttribute('data-height', elementData.height || 50);

    // Create menu structure
    el.innerHTML = `
            <div class="menu-scene-buttons"></div>
            <div class="menu-clock">00:00</div>
            <span class="remove-button">${iconSvg('close')}</span>
        `;

    // Scene buttons and clock (the remove button is wired by setupElementEvents)
    updateMenuSceneButtons(el);
    updateMenuClock(el.querySelector('.menu-clock'));

    return el;
  }

  // Handle button and label elements with null dimensions
  let width = elementData.width;
  let height = elementData.height;

  if ((elementData.type === 'button' || elementData.type === 'label') &&
    (width === null || height === null)) {
    const fontSize = getFontSize(elementData.font || 'medium');
    const dimensions = calculateTextDimensions(
      elementData.text || elementData.type,
      fontSize
    );

    if (width === null) width = dimensions.width;
    if (height === null) height = dimensions.height;
  }

  if (elementData.trigger === 'play_video' || elementData.trigger === 'play_image') {
    el.setAttribute('data-media-variable', elementData.mediaVariable || '');
  }

  // Set default dimensions if still null
  width = width || 100;
  height = height || 40;

  el.style.width = `${width}px`;
  el.style.height = `${height}px`;
  // The canvas needs a concrete box to draw, but a config that omitted the size
  // ("width": "" means "player decides") must export that way again.
  const explicitWidth = elementData.width !== null && elementData.width !== undefined && elementData.width !== '';
  const explicitHeight = elementData.height !== null && elementData.height !== undefined && elementData.height !== '';
  el.setAttribute('data-width', explicitWidth ? width : '');
  el.setAttribute('data-height', explicitHeight ? height : '');

  // Add text content
  const textSpan = document.createElement('span');
  textSpan.className = 'text-content';
  textSpan.textContent = elementData.text || elementData.type.charAt(0).toUpperCase() + elementData.type.slice(1);
  if (!elementData.text) el.setAttribute('data-text-auto', '1');
  el.appendChild(textSpan);

  // The player draws a tile button as a rounded card with an icon above the
  // label and the label along the bottom edge (player/core.go renderAppTile),
  // not as a plain box with centred text. Without the icon the home screen's
  // eight tiles read as coloured rectangles, which is the biggest difference
  // between the canvas and the device.
  if (elementData.type === 'button' && elementData.style === 'tile') {
    el.classList.add('is-tile');
    const icon = document.createElement('span');
    icon.className = 'tile-icon';
    icon.setAttribute('aria-hidden', 'true');
    icon.innerHTML = iconSvg(tileIconName(elementData.icon, elementData.text, elementData.trigger, layout));
    // The player sizes the glyph at a third of the tile, clamped to 44..64 px.
    icon.style.fontSize = Math.min(64, Math.max(44, Math.round(width / 3))) + 'px';
    el.insertBefore(icon, textSpan);
  }

  // A form field is a rounded 8 px box with its text against the left edge on
  // the device (player/core.go renderInputField), and an empty one shows its
  // placeholder. The canvas centred a bold "Input" instead, which read as a
  // button rather than a field.
  if (elementData.type === 'input') {
    el.classList.add('is-input');
    if (!elementData.text && elementData.placeholder) {
      textSpan.textContent = elementData.placeholder;
      el.classList.add('is-placeholder');
    }
  }

  // The Continue card is its own renderer on the device (player/recent.go).
  // Its own `color`/`bgColor` are ignored there, and an empty history shows the
  // icon-and-two-lines state, so the canvas shows that same card.
  if (elementData.type === 'recent') {
    el.classList.add('is-recent');
    const card = document.createElement('span');
    card.className = 'recent-card';
    card.innerHTML = '<span class="recent-title">Continue</span>' +
      '<span class="recent-empty">' +
      iconSvg('media-stack') +
      '<span class="recent-empty-title">Nothing played recently</span>' +
      '<span class="recent-empty-hint">Play a game or open Media to start</span>' +
      '</span>';
    el.insertBefore(card, textSpan);
    const title = card.querySelector('.recent-title');
    if (title) title.style.fontSize = getFontSize('medium') + 'px';
    card.querySelectorAll('.recent-empty-title, .recent-empty-hint').forEach(line => {
      line.style.fontSize = getFontSize('small') + 'px';
    });
    // The card's heading is fixed on the device; the element's own text stays in
    // the markup (and in the export) but is not what the player draws.
    textSpan.hidden = true;
  }

  // Add remove button
  const removeButton = document.createElement('span');
  removeButton.innerHTML = iconSvg('close');
  removeButton.className = 'remove-button';
  el.appendChild(removeButton);

  // Set element-specific properties
  if (elementData.type === 'dynamiclist') {
    el.setAttribute('data-command', elementData.command || '');
    el.setAttribute('data-variable', elementData.variable || '');
    setupDynamicListExecution(el);
  }
  if (elementData.type === 'textbrowser') {
    el.setAttribute('data-variable', elementData.variable || '');
    el.setAttribute('data-source', elementData.source || 'system');
    el.setAttribute('data-json-path', elementData.jsonPath || '');
    el.setAttribute('data-auto-refresh', elementData.autoRefresh ? 'true' : 'false');
    if (el.querySelector('.text-content')) {
      el.setAttribute('data-text-auto', '1');
      setTextBrowserLabel(el, elementData.source || 'system');
    }
  }
  // The canvas needs concrete colours and a font size to draw, but a default it
  // applied itself is presentation, not design: only values the config declared
  // become attributes, so they are what the export writes back out.
  const declared = (name, value) => {
    if (value === undefined || value === null || value === '') el.removeAttribute(name);
    else el.setAttribute(name, String(value));
  };
  // Unset colours draw the way the player draws them (resolveColor falls back
  // to the card surface and light text for buttons, white for labels), not
  // black-on-white, so a config that leaves them blank looks the same here.
  if (elementData.type === 'button') {
    el.style.color = elementData.color || '#F8FAFC';
    el.style.backgroundColor = elementData.bgColor || '#182236';
    el.style.fontSize = getFontSize(elementData.font || 'medium') + 'px';
    declared('data-color', elementData.color);
    declared('data-bg-color', elementData.bgColor);
    declared('data-font', elementData.font);
  } else if (elementData.type === 'label') {
    el.style.color = elementData.color || '#FFFFFF';
    // The player shortens a label with no width to what fits before the screen
    // edge instead of letting it run off; mirror that with an ellipsis.
    if (String(elementData.width ?? '').trim() === '') {
      const room = Math.max(40, (parseFloat(canvas.style.width) || 1280) - (parseFloat(elementData.x) || 0) - 8);
      el.style.setProperty('--label-room', room + 'px');
      el.setAttribute('data-fit-canvas', '1');
    }
    el.style.fontSize = getFontSize(elementData.font || 'medium') + 'px';
    el.style.background = 'none';
    declared('data-color', elementData.color);
    declared('data-font', elementData.font);
  }

  // Everything else the player supports (triggers, variables, style, grid sizes,
  // ...) has to reach the export too, not just the two types above.
  applyElementConfigAttributes(el, elementData);

  return el;
};
globalThis.setMobileElementMenuOpen = function setMobileElementMenuOpen(open) {
  const menu = document.getElementById('mobileElementMenu');
  const button = document.querySelector('.mobile-add-button');
  if (!menu || !button) return;
  menu.classList.toggle('open', open);
  button.setAttribute('aria-expanded', String(open));
};
globalThis.setupMobileElementAdding = function setupMobileElementAdding() {
  if (window.innerWidth > 768 || document.querySelector('.mobile-add-button')) return;

  const mobileAddButton = document.createElement('button');
  mobileAddButton.type = 'button';
  mobileAddButton.className = 'mobile-add-button';
  mobileAddButton.setAttribute('aria-label', 'Add a component');
  mobileAddButton.setAttribute('aria-haspopup', 'true');
  mobileAddButton.setAttribute('aria-expanded', 'false');
  mobileAddButton.setAttribute('aria-controls', 'mobileElementMenu');
  mobileAddButton.innerHTML = iconSvg('plus');

  const mobileMenu = document.createElement('div');
  mobileMenu.id = 'mobileElementMenu';
  mobileMenu.className = 'mobile-element-menu';
  mobileMenu.setAttribute('role', 'group');
  mobileMenu.setAttribute('aria-label', 'Add a component');

  MOBILE_COMPONENTS.forEach(component => {
    const item = document.createElement('button');
    item.type = 'button';
    item.className = 'mobile-menu-item';
    item.innerHTML = `${iconSvg(component.icon)} ${escapeHtml(component.name)}`;
    item.addEventListener('click', () => {
      setMobileElementMenuOpen(false);
      // Add element to center of canvas
      const added = addElement(component.type, canvasWidth / 2 - 60, canvasHeight / 2 - 20);
      if (added) showToast(`${component.name} added to ${currentScene}`, 'success');
    });
    mobileMenu.appendChild(item);
  });

  mobileAddButton.addEventListener('click', (e) => {
    e.stopPropagation(); // the document listener below would close it again
    setMobileElementMenuOpen(!mobileMenu.classList.contains('open'));
  });

  document.body.append(mobileAddButton, mobileMenu);
};
globalThis.setupMobileDoubleTap = function setupMobileDoubleTap() {
  if ('ontouchstart' in window) {
    let lastTap = 0;
    document.addEventListener('touchend', function (event) {
      const currentTime = new Date().getTime();
      const tapLength = currentTime - lastTap;

      if (tapLength < 300 && tapLength > 0 && !previewMode) {
        // Double tap detected: the same undoable edit as a double-click.
        const element = event.target.closest('#canvas .element');
        if (element && !isMenuElement(element)) {
          event.preventDefault();
          editElementText(element);
        }
      }
      lastTap = currentTime;
    }, { passive: false });
  }
};
globalThis.executeDynamicListCommand = function executeDynamicListCommand(el, command, variable) {
  // This would be implemented in the Juka runtime
  // Simulate command execution
  const result = [{ name: "Item 1", value: "1" }, { name: "Item 2", value: "2" }];
  showDynamicListItems(el, result, variable);
};
globalThis.showDynamicListItems = function showDynamicListItems(el, items, variable) {
  // Clear existing content
  el.innerHTML = '';

  // Create dropdown/list UI
  const select = document.createElement('select');
  select.className = 'dynamic-list-select';
  select.style.width = '100%';
  select.style.height = '100%';

  // Add items to select
  items.forEach(item => {
    const option = document.createElement('option');
    option.value = item.value;
    option.textContent = item.name;
    select.appendChild(option);
  });

  // Handle selection
  select.addEventListener('change', () => {
    if (variable) {
      variables[variable] = select.value;

      // Update all elements with variables
      document.querySelectorAll('.text-content').forEach(textEl => {
        processTextForVariables(textEl);
      });
    }
  });

  el.appendChild(select);

  // Add remove button
  const removeButton = document.createElement('span');
  removeButton.innerHTML = iconSvg('close');
  removeButton.className = 'remove-button';
  removeButton.addEventListener('click', (e) => {
    e.stopPropagation();
    // On the canvas this is an ordinary, undoable delete.
    if (canvas.contains(el)) deleteCanvasElement(el);
    else el.remove();
  });
  el.appendChild(removeButton);
};
globalThis.setupMobileCanvasClick = function setupMobileCanvasClick() {
  canvas.addEventListener('touchstart', (e) => {
    if (e.target === canvas && !previewMode) {
      clearSelectionState();

      // Scroll to top of properties panel on mobile
      if (window.innerWidth <= 768) {
        document.querySelector('.right-sidebar').scrollTo(0, 0);
      }
    }
  }, { passive: true });
};
globalThis.setupDynamicListExecution = function setupDynamicListExecution(el) {
  el.addEventListener('click', (e) => {
    // Only a click on the element itself previews the list; the remove button
    // deletes the element and must not also swap its content.
    if (e.target !== el) return;

    const command = el.getAttribute('data-command');
    const variable = el.getAttribute('data-variable');

    if (command && variable) {
      // Execute command and store result
      executeDynamicListCommand(el, command, variable);
    }
  });
};
globalThis.updateVariableSelector = function updateVariableSelector(selector, currentValue) {
  selector.innerHTML = '';

  // Add empty option
  const emptyOption = document.createElement('option');
  emptyOption.value = '';
  emptyOption.textContent = 'Select variable';
  selector.appendChild(emptyOption);

  // Add all variables
  Object.keys(variables).forEach(variableName => {
    const option = document.createElement('option');
    option.value = variableName;
    option.textContent = variableName;
    if (variableName === currentValue) {
      option.selected = true;
    }
    selector.appendChild(option);
  });
};

// calculateTextDimensions is published by the function prelude above.


// The player has two icon vocabularies, and a tile has to be drawn with the one
// its screen uses: the same `icon` name is not the same picture everywhere.
//
//  - A scene with `layout: "home"` is drawn by player/homelayout.go
//    drawHomeIconShapes. It picks the glyph from the element's `icon` name alone
//    (no label matching) and falls back to a plain ring. An element without an
//    `icon` keeps the icon its home card was built with (rebuildItems), which is
//    why the title is enough on that screen.
//  - Every other scene draws tiles the way player/launcher.go does: tileIconKind
//    takes an explicit glyph name first (explicitTileIcon), then searches the
//    label and the trigger for a known word in a fixed order, and falls back to
//    the app grid; drawTileIcon paints the result.
//
// The tables below mirror both, name for name and in the player's order, and
// map each name onto a drawing in builder-icons.js.
// tests/web/builder.test.mjs checks them against the shipped jukaconfig.json, so
// a glyph the player gains without a picture here fails the suite instead of
// shipping a tile that looks one way on the web and another on the handheld.
const HOME_ICON_NAMES = {
  media: 'media',
  continue: 'media',
  files: 'folder',
  packages: 'package',
  apps: 'apps',
  favorites: 'star',
  browser: 'globe',
  chat: 'chat',
  tools: 'sliders',
  settings: 'settings',
  palette: 'palette',
  image: 'image',
  clock: 'clock',
  gamepad: 'gamepad',
  emulator: 'gamepad',
  emulators: 'gamepad',
  controller: 'gamepad',
  play: 'play',
  exit: 'power',
  back: 'back'
};

// Keep the original global binding live for the other concerns and tests.
Object.defineProperty(globalThis, "HOME_ICON_NAMES", {
  configurable: true,
  enumerable: true,
  get: () => HOME_ICON_NAMES,
  set: (value) => { HOME_ICON_NAMES = value; },
});


// A home card's built-in icon, so a tile without its own `icon` still shows the
// picture the device shows. Keys are card titles, lowercased.
const HOME_TITLE_ICONS = {
  continue: 'continue',
  media: 'media',
  files: 'files',
  packages: 'packages',
  apps: 'apps',
  favorites: 'favorites',
  browser: 'browser',
  chat: 'chat',
  tools: 'tools',
  emulator: 'emulator',
  games: 'emulator',
  settings: 'settings',
  clock: 'clock',
  exit: 'exit',
  back: 'back'
};

// Keep the original global binding live for the other concerns and tests.
Object.defineProperty(globalThis, "HOME_TITLE_ICONS", {
  configurable: true,
  enumerable: true,
  get: () => HOME_TITLE_ICONS,
  set: (value) => { HOME_TITLE_ICONS = value; },
});


// explicitTileIcon: the names a config may put in `icon` to mean one shape.
const TILE_ICON_NAMES = {
  play: 'play',
  chat: 'chat',
  files: 'folder',
  tv: 'tv',
  box: 'package',
  mic: 'mic',
  chart: 'chart',
  star: 'star',
  cloud: 'cloud',
  gear: 'settings',
  palette: 'palette',
  chip: 'cpu',
  terminal: 'terminal',
  game: 'gamepad',
  resume: 'play',
  clock: 'clock',
  speed: 'speed',
  disk: 'disk',
  logs: 'logs',
  cache: 'broom',
  update: 'download',
  network: 'network'
};

// Keep the original global binding live for the other concerns and tests.
Object.defineProperty(globalThis, "TILE_ICON_NAMES", {
  configurable: true,
  enumerable: true,
  get: () => TILE_ICON_NAMES,
  set: (value) => { TILE_ICON_NAMES = value; },
});


// tileIconKind's word list, in its order. The order is the point: "Tools" hits
// apps/tools before it can be read as a tool of its own, and "Continue" is last.
const TILE_ICON_NEEDLES = [
  [['youtube', 'media', 'play'], 'play'],
  [['chat', 'discord'], 'chat'],
  [['file', 'explorer'], 'folder'],
  [['live', 'tv', 'stream'], 'tv'],
  [['package', 'store'], 'package'],
  [['podcast', 'shorts'], 'mic'],
  [['ticker'], 'chart'],
  [['favorite'], 'star'],
  [['weather'], 'cloud'],
  [['setting'], 'settings'],
  [['misc', 'apps', 'tools'], 'apps'],
  [['hardware', 'device', 'system'], 'cpu'],
  [['terminal', 'cron', 'task'], 'terminal'],
  [['jukaland', 'game'], 'gamepad'],
  [['continue', 'recent'], 'play']
];

// Keep the original global binding live for the other concerns and tests.
Object.defineProperty(globalThis, "TILE_ICON_NEEDLES", {
  configurable: true,
  enumerable: true,
  get: () => TILE_ICON_NEEDLES,
  set: (value) => { TILE_ICON_NEEDLES = value; },
});


// The launcher's app grid, and the ring drawHomeIconShapes paints for a name it
// does not know.
const TILE_ICON_FALLBACK = 'apps';

// Keep the original global binding live for the other concerns and tests.
Object.defineProperty(globalThis, "TILE_ICON_FALLBACK", {
  configurable: true,
  enumerable: true,
  get: () => TILE_ICON_FALLBACK,
  set: (value) => { TILE_ICON_FALLBACK = value; },
});

const HOME_ICON_FALLBACK = 'ring';

// Keep the original global binding live for the other concerns and tests.
Object.defineProperty(globalThis, "HOME_ICON_FALLBACK", {
  configurable: true,
  enumerable: true,
  get: () => HOME_ICON_FALLBACK,
  set: (value) => { HOME_ICON_FALLBACK = value; },
});


// sceneLayout is the loaded scene's `layout` field ("home" or ""). The player
// switches the whole screen onto its home card renderer on that field, so the
// canvas has to know it before it can draw the same icons.
// sceneLayout is published by the function prelude above.


// tileIconName picks the glyph (a builder-icons.js name) for one tile from its
// icon name, label and trigger, the way the player does for the scene that
// holds it.
// tileIconName is published by the function prelude above.


// applyDeviceBackground paints the design's own Background colour on the
// canvas. The player fills the screen with config.Background before it draws
// anything, but the canvas kept the designer's device colour, so a config with
// #0B0F17 and one with #F0F2F5 looked identical until the design was exported.
// applyDeviceBackground is published by the function prelude above.


// createElementFromData is published by the function prelude above.




// The phone "+" button and its component menu. Built once and kept: the resize
// handler used to tear both down and rebuild them on every resize event below
// 768 px, adding one more document click listener each time, and the menu's
// inline styles named CSS variables that do not exist (--surface,
// --border-radius-md), so it rendered with no background or rounding.
const MOBILE_COMPONENTS = [
  { type: 'button', icon: 'button', name: 'Button' },
  { type: 'label', icon: 'type', name: 'Label' },
  { type: 'image', icon: 'image', name: 'Image' },
  { type: 'input', icon: 'edit', name: 'Input' },
  { type: 'menu', icon: 'menu-bar', name: 'Menu' },
  { type: 'dynamiclist', icon: 'list', name: 'Dynamic List' },
  { type: 'textlog', icon: 'align-left', name: 'Text Log' },
  { type: 'textbrowser', icon: 'globe', name: 'Text Browser' },
  { type: 'searchresults', icon: 'grid', name: 'Search Results' }
];

// Keep the original global binding live for the other concerns and tests.
Object.defineProperty(globalThis, "MOBILE_COMPONENTS", {
  configurable: true,
  enumerable: true,
  get: () => MOBILE_COMPONENTS,
  set: (value) => { MOBILE_COMPONENTS = value; },
});


// setMobileElementMenuOpen is published by the function prelude above.


// setupMobileElementAdding is published by the function prelude above.


// Registered once for the page's lifetime; both controls are looked up live.
document.addEventListener('click', (e) => {
  const menu = document.getElementById('mobileElementMenu');
  if (menu && menu.classList.contains('open') && !menu.contains(e.target)) setMobileElementMenuOpen(false);
});

window.addEventListener('resize', () => {
  if (window.innerWidth <= 768) {
    setupMobileElementAdding();
    return;
  }
  document.querySelector('.mobile-add-button')?.remove();
  document.getElementById('mobileElementMenu')?.remove();
});

// setupMobileDoubleTap is published by the function prelude above.


// executeDynamicListCommand is published by the function prelude above.


// showDynamicListItems is published by the function prelude above.




// setupMobileCanvasClick is published by the function prelude above.


// setupDynamicListExecution is published by the function prelude above.


// updateVariableSelector is published by the function prelude above.




// ----- AI Assistant module (injected from ai-assistant.js) -----

// AI Assistant (builder-only helper)
// Suggests element placement and can generate a scene config JSON blob.
// Uses a free provider by default; paid provider keys stay in the page only.
