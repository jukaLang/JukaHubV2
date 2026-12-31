// web/builder/elements.js — element creation, dragging, resizing and pointer listeners.
//
// Loaded by web/builder/main.js as an ES module in browsers, and by the classic
// fallback script.js (for jsdom and older browsers) in the same order. The
// original editor's globals stay reachable through the live properties below:
// tests and the other concerns use the same public surface.

// Top-level functions are published before this module's own statements.
globalThis.addElement = function addElement(type, x, y, recordHistory = true) {
  if (type === 'menu-element') {
    type = 'menu'; // Convert to the actual type used on canvas
  }
  if (recordHistory && editorReady && typeof pushUndo === 'function') pushUndo('add ' + type);
  const el = document.createElement('div');
  el.className = 'element';
  el.style.position = 'absolute';
  el.style.left = `${x}px`;
  el.style.top = `${y}px`;
  el.setAttribute('data-opacity', '100');
  el.style.opacity = 1;
  el.style.fontFamily = 'Inter, sans-serif';
  el.style.fontWeight = '900';


  // Set default dimensions
  const dimensions = {
    button: { width: '120px', height: '40px' },
    label: { width: '120px', height: '40px' },
    menu: { width: '100%', height: '50px', y: canvasHeight - 50 },
    image: { width: '100px', height: '100px' },
    input: { width: '150px', height: '40px' },
    video: { width: '200px', height: '150px' },
    dynamiclist: { width: '600px', height: '40px' }, // Add this line
    default: { width: 'auto', height: 'auto' }
  };

  const { width, height } = dimensions[type] || dimensions.default;
  el.style.width = width;
  el.style.height = height;


  // Make elements larger on mobile for better touch interaction
  if (window.innerWidth <= 768) {
    if (type === 'button' || type === 'label' || type === 'input') {
      el.style.minHeight = '44px'; // Minimum touch target size
      el.style.minWidth = '80px';
    }
  }


  if (type === 'dynamiclist') {
    el.innerHTML = `
      <span class="text-content">Dynamic List</span>
      <span class="remove-button">${iconSvg('close')}</span>
  `;
    el.setAttribute('data-command', '');
    el.setAttribute('data-variable', '');
    setupDynamicListExecution(el);
  } else if (type === 'textbrowser') {
    el.innerHTML = `
      <span class="text-content"></span>
      <span class="remove-button">${iconSvg('close')}</span>
    `;
    setTextBrowserLabel(el, 'system');
    el.setAttribute('data-variable', '');
    el.setAttribute('data-source', 'system');
  } else if (type === 'menu') {
    el.style.top = `${dimensions.menu.y}px`;
    el.style.left = '0px';
    el.innerHTML = `
                    <div class="menu-scene-buttons"></div>
                    <div class="menu-clock">00:00</div>
                    <span class="remove-button">${iconSvg('close')}</span>
                `; // Removed the language button
    el.style.fontSize = '16px';
    el.setAttribute('data-type', 'menu');
    updateMenuSceneButtons(el);
    updateMenuClock(el.querySelector('.menu-clock'));
  } else {
    const textSpan = document.createElement('span');
    textSpan.className = 'text-content';

    // Fix for Collapsed List text
    let displayText = type.charAt(0).toUpperCase() + type.slice(1);
    if (type === 'collapsedlist') {
      displayText = 'Collapsed List';
    }
    textSpan.textContent = displayText;

    el.appendChild(textSpan);

    const removeButton = document.createElement('span');
    removeButton.innerHTML = iconSvg('close');
    removeButton.className = 'remove-button';
    el.appendChild(removeButton);

    el.setAttribute('data-type', type);

    // Special handling for input elements
    if (type === 'input') {
      textSpan.style.display = 'none';
      const input = document.createElement('input');
      input.type = 'text';
      input.className = 'element-input';
      input.placeholder = 'Input text';
      input.addEventListener('mousedown', (e) => {
        e.stopPropagation(); // Prevent dragging when clicking on input
      });
      el.appendChild(input);
    }

    // Special handling for image elements
    if (type === 'image') {
      const img = document.createElement('img');
      img.className = 'element-image';
      img.src = '';
      img.draggable = false; // Prevent image dragging
      el.appendChild(img);
      textSpan.style.display = 'none';
    }

    // Update the addElement function
    if (type === 'collapsedlist') {
      const listIcon = createIcon('menu');
      listIcon.style.marginRight = '8px';
      textSpan.prepend(listIcon);

      // Set up collapsed list properties
      el.setAttribute('data-list-variable', '');
    }

    // Labels should have no background
    if (type === 'label') {
      el.style.background = 'none';
    }
  }

  // Set element attributes
  // Stamp the type here so special-cased branches above (textbrowser,
  // dynamiclist, ...) export and inspect like every other element instead of
  // serialising with no type at all.
  el.setAttribute('data-type', type);
  el.setAttribute('data-x', x | 0);
  el.setAttribute('data-y', y | 0);
  el.setAttribute('data-width', width.replace('px', '') || '100');
  el.setAttribute('data-height', height.replace('px', '') || '100');

  if (type !== 'menu') {
    el.setAttribute('data-color', '#000000');
    el.setAttribute('data-font', 'medium');
    el.style.fontSize = getFontSize('medium') + 'px';
    el.style.padding = '4px';

    if (type === 'button') {
      el.setAttribute('data-bg-color', '#ffffff');
      el.style.backgroundColor = '#ffffff';
    }
  }

  // Add to canvas
  canvas.appendChild(el);
  setupElementEvents(el);

  if (!scenes[currentScene]) scenes[currentScene] = [];
  scenes[currentScene].push(el.cloneNode(true));

  scheduleAutoSave();
  scheduleValidationRefresh();
  return el;
};
globalThis.hideAlignmentGuides = function hideAlignmentGuides() {
  const overlay = document.getElementById('alignmentGuides');
  if (overlay) overlay.hidden = true;
};
globalThis.updateAlignmentGuides = function updateAlignmentGuides(el, x, y) {
  const overlay = document.getElementById('alignmentGuides');
  if (!overlay || !showAlignmentGuides) return;
  const candidatesX = [0, canvasWidth / 2, canvasWidth];
  const candidatesY = [0, canvasHeight / 2, canvasHeight];
  for (const other of canvas.children) {
    if (other === el || !other.classList.contains('element') || other.hidden) continue;
    const left = other.offsetLeft, top = other.offsetTop;
    candidatesX.push(left, left + other.offsetWidth / 2, left + other.offsetWidth);
    candidatesY.push(top, top + other.offsetHeight / 2, top + other.offsetHeight);
  }
  const closest = (positions, candidates) => {
    let best = null, distance = 4 / canvasScale;
    for (const position of positions) {
      for (const candidate of candidates) {
        const delta = Math.abs(position - candidate);
        if (delta <= distance && (best === null || delta < distance)) { best = candidate; distance = delta; }
      }
    }
    return best;
  };
  const vertical = closest([x, x + el.offsetWidth / 2, x + el.offsetWidth], candidatesX);
  const horizontal = closest([y, y + el.offsetHeight / 2, y + el.offsetHeight], candidatesY);
  const vLine = overlay.querySelector('.alignment-guide--vertical');
  const hLine = overlay.querySelector('.alignment-guide--horizontal');
  vLine.hidden = vertical === null;
  hLine.hidden = horizontal === null;
  if (vertical !== null) vLine.style.left = `${vertical * canvasScale}px`;
  if (horizontal !== null) hLine.style.top = `${horizontal * canvasScale}px`;
  overlay.hidden = vertical === null && horizontal === null;
};
globalThis.beginElementDrag = function beginElementDrag(el, clientX, clientY, tapTarget) {
  // A pointer-up that never arrived (released outside the window) must not
  // leave the previous drag hanging.
  if (activeDrag) endElementDrag();
  // Pointer start plus the element's canvas offset at that moment. Dividing the
  // pointer delta by canvasScale keeps 1:1 tracking when the device is zoomed.
  // The undo snapshot waits for the first real movement: a plain click (which
  // is how every element gets selected) used to serialise the whole project
  // twice, once here and once to find out nothing had changed.
  activeDrag = {
    el,
    startX: clientX,
    startY: clientY,
    startLeft: el.offsetLeft,
    startTop: el.offsetTop,
    undoBase: null,
    moved: false,
    tapTarget: tapTarget || null,
  };
  installDragListeners();
};
globalThis.moveElementDrag = function moveElementDrag(clientX, clientY) {
  const drag = activeDrag;
  if (!drag) return;
  const el = drag.el;
  let newX = drag.startLeft + (clientX - drag.startX) / canvasScale;
  let newY = drag.startTop + (clientY - drag.startY) / canvasScale;

  // A stationary pointer must not move an off-grid element when it is selected.
  if (snapToGrid && (clientX !== drag.startX || clientY !== drag.startY)) {
    newX = Math.round(newX / SNAP_GRID_SIZE) * SNAP_GRID_SIZE;
    newY = Math.round(newY / SNAP_GRID_SIZE) * SNAP_GRID_SIZE;
  }
  newX = Math.round(Math.max(0, Math.min(newX, canvasWidth - el.offsetWidth)));
  newY = Math.round(Math.max(0, Math.min(newY, canvasHeight - el.offsetHeight)));

  if (!drag.moved) {
    if (newX === drag.startLeft && newY === drag.startTop) return;
    drag.undoBase = captureWorkspace('move');
    drag.moved = true;
    // The grabbing cursor follows the pointer even when it outruns the element.
    document.body.classList.add('is-dragging');
    el.style.transition = 'none';
  }
  el.style.left = `${newX}px`;
  el.style.top = `${newY}px`;
  el.setAttribute('data-x', newX);
  el.setAttribute('data-y', newY);
  updateAlignmentGuides(el, newX, newY);
};
globalThis.endElementDrag = function endElementDrag(event) {
  const drag = activeDrag;
  if (!drag) return;
  activeDrag = null;
  hideAlignmentGuides();
  if (drag.moved) {
    document.body.classList.remove('is-dragging');
    commitUndoSnapshot(drag.undoBase);
    syncInspectorGeometry(drag.el, ['x', 'y']);
    scheduleAutoSave();
  } else if (event && event.type === 'touchend' && drag.tapTarget && drag.tapTarget.isConnected) {
    // touchstart has to cancel the default (or the page scrolls under the
    // drag), and that also cancels the click a tap produces. Without this a
    // tap could not select an element, press its remove button or switch
    // scenes from the scene bar on a phone or tablet.
    drag.tapTarget.click();
  }
};
globalThis.syncInspectorGeometry = function syncInspectorGeometry(el, keys) {
  if (!el || el !== currentElement) return;
  const fields = { x: 'datax', y: 'datay', width: 'dataWidth', height: 'dataHeight' };
  keys.forEach(key => {
    const input = document.getElementById(fields[key]);
    const value = el.getAttribute('data-' + key);
    if (input && value !== null && value !== '') input.value = value;
  });
};
globalThis.installDragListeners = function installDragListeners() {
  if (dragListenersInstalled) return;
  dragListenersInstalled = true;
  document.addEventListener('touchmove', (event) => {
    if (!activeDrag) return;
    event.preventDefault();
    const touch = event.touches[0];
    if (touch) moveElementDrag(touch.clientX, touch.clientY);
  }, { passive: false });
  document.addEventListener('touchend', endElementDrag, { passive: false });
  document.addEventListener('touchcancel', endElementDrag, { passive: false });
  document.addEventListener('mousemove', (event) => moveElementDrag(event.clientX, event.clientY));
  document.addEventListener('mouseup', endElementDrag);
};
globalThis.setupElementEvents = function setupElementEvents(el) {
  // Canvas elements are part of the keyboard editing surface: Tab reaches them,
  // Enter selects, and arrow keys nudge (handled globally in the shortcuts).
  if (el.getAttribute('data-type') !== 'menu') {
    el.tabIndex = 0;
    el.setAttribute('role', 'group');
    const label = el.querySelector('.text-content')?.textContent || el.getAttribute('data-type') || 'element';
    el.setAttribute('aria-label', `${el.getAttribute('data-type') || 'element'}: ${label}`);
  }

  // Touch events for mobile. Only the start is per element; moving and ending
  // are shared (see beginElementDrag).
  el.addEventListener('touchstart', (event) => {
    if (previewMode) return;
    // A text field inside the element must still take focus from a tap, the
    // same exemption the mouse path makes.
    if (event.target.tagName === 'INPUT') return;
    if (event.touches.length === 1) {
      event.preventDefault();
      const touch = event.touches[0];
      beginElementDrag(el, touch.clientX, touch.clientY, event.target);
    }
  }, { passive: false });

  // Mouse events for dragging and resizing
  el.addEventListener('mousedown', (event) => {
    if (previewMode) return;
    if (event.button === 2) { // Right click for resize
      handleResize(el, event);
    } else { // Left click for drag
      // Prevent dragging if clicking on input or image
      if (event.target.tagName === 'INPUT' || event.target.tagName === 'IMG') {
        return;
      }

      beginElementDrag(el, event.clientX, event.clientY);

      // Prevent text selection during drag
      event.preventDefault();
    }
  });

  // Context menu prevention
  el.addEventListener('contextmenu', (event) => event.preventDefault());

  // Double click for editing
  el.addEventListener('dblclick', async (event) => {
    if (previewMode) return;
    event.stopPropagation();
    const type = el.getAttribute('data-type');
    if (['button', 'label', 'video'].includes(type)) {
      editElementText(el);
    } else if (type === 'image') {
      const fileInput = document.createElement('input');
      fileInput.type = 'file';
      fileInput.accept = 'image/*';
      fileInput.style.display = 'none';

      fileInput.onchange = (e) => {
        const file = e.target.files[0];
        if (!file) return;

        const reader = new FileReader();
        reader.onload = (e) => {
          const img = el.querySelector('.element-image');
          if (img) img.src = e.target.result;
          const textSpan = el.querySelector('.text-content');
          if (textSpan) textSpan.style.display = 'none';
        };
        reader.readAsDataURL(file);
      };

      document.body.appendChild(fileInput);
      fileInput.click();
      document.body.removeChild(fileInput);
    } else if (type === 'input') {
      const input = el.querySelector('.element-input');
      if (input) input.focus();
    } else if (type === 'dynamiclist') {
      // The two prompts that used to stop the page here are the in-app dialog
      // now; each one still cancels on its own, leaving the other field alone.
      const command = await openAskDialog({
        title: 'List command',
        message: 'Run on the handheld to fill this list.',
        label: 'Command path',
        value: el.getAttribute('data-command') || '',
        confirmText: 'Save command',
      });
      if (command !== null) {
        el.setAttribute('data-command', command);
      }

      const variable = await openAskDialog({
        title: 'List variable',
        message: 'Where the picked row is stored.',
        label: 'Variable name',
        value: el.getAttribute('data-variable') || '',
        confirmText: 'Save variable',
      });
      if (variable !== null) {
        el.setAttribute('data-variable', variable);
      }
    }
  });

  // Selection: highlight the element and open the Element tab of the
  // Inspector. switchTab keeps aria-selected in step; the old hand-rolled
  // toggle left screen readers announcing the App Info tab as current.
  el.addEventListener('click', (e) => {
    if (previewMode) return;
    // closest(): the badge holds an SVG, which can be the event target.
    if (e.target.closest('.remove-button') ||
      e.target.classList.contains('menu-scene-button') ||
      e.target.classList.contains('menu-language') ||
      e.target.classList.contains('element-input')) {
      return;
    }

    canvas.querySelectorAll('.element.selected').forEach(otherEl => {
      if (otherEl !== el) otherEl.classList.remove('selected');
    });
    el.classList.add('selected');
    currentElement = el;
    document.body.classList.add('element-selected');
    showElementProperties(el);
    switchTab('element-properties');
  });

  // Remove button
  const removeButton = el.querySelector('.remove-button');
  if (removeButton) {
    removeButton.addEventListener('click', (event) => {
      event.stopPropagation();
      deleteCanvasElement(el);
    });
  }

  // Process text for variables
  const textSpan = el.querySelector('.text-content');
  if (textSpan) {
    processTextForVariables(textSpan);
  }
};
globalThis.handleResize = function handleResize(el, event) {
  const startX = event.clientX;
  const startY = event.clientY;
  const startWidth = el.offsetWidth;
  const startHeight = el.offsetHeight;
  // Taken on the first size change. A right-click usually just opens the
  // context menu, and it used to snapshot the whole project twice for that.
  let undoBase = null;

  // Dragging keeps an element on the device; resizing has to as well, or a
  // stretched button runs off the panel and the player clips it.
  const left = parseFloat(el.style.left) || 0;
  const top = parseFloat(el.style.top) || 0;
  const maxWidth = Math.max(50, canvasWidth - left);
  const maxHeight = Math.max(50, canvasHeight - top);

  const onMouseMove = (e) => {
    const newWidth = Math.min(maxWidth, Math.max(50, Math.round(startWidth + (e.clientX - startX) / canvasScale)));
    const newHeight = Math.min(maxHeight, Math.max(50, Math.round(startHeight + (e.clientY - startY) / canvasScale)));
    if (!undoBase) {
      if (newWidth === startWidth && newHeight === startHeight) return;
      undoBase = captureWorkspace('resize');
      document.body.classList.add('is-resizing');
    }
    el.style.width = `${newWidth}px`;
    el.style.height = `${newHeight}px`;
    el.setAttribute('data-width', newWidth);
    el.setAttribute('data-height', newHeight);
  };

  const onMouseUp = () => {
    document.removeEventListener('mousemove', onMouseMove);
    document.removeEventListener('mouseup', onMouseUp);
    if (!undoBase) return;
    document.body.classList.remove('is-resizing');
    commitUndoSnapshot(undoBase);
    syncInspectorGeometry(el, ['width', 'height']);
    scheduleAutoSave();
  };

  document.addEventListener('mousemove', onMouseMove);
  document.addEventListener('mouseup', onMouseUp);
};

// addElement is published by the function prelude above.


// Dragging. The pointer-move and pointer-up listeners live on the document, so
// they are installed once and drive whichever element is being dragged. They
// used to be added four at a time for every element: each scene switch then
// leaked the elements it replaced, and every mouse move ran one handler per
// element ever loaded.
let activeDrag = null;

// Keep the original global binding live for the other concerns and tests.
Object.defineProperty(globalThis, "activeDrag", {
  configurable: true,
  enumerable: true,
  get: () => activeDrag,
  set: (value) => { activeDrag = value; },
});

let dragListenersInstalled = false;

// Keep the original global binding live for the other concerns and tests.
Object.defineProperty(globalThis, "dragListenersInstalled", {
  configurable: true,
  enumerable: true,
  get: () => dragListenersInstalled,
  set: (value) => { dragListenersInstalled = value; },
});


// hideAlignmentGuides is published by the function prelude above.


// Draw the closest edge or center match on each axis. The tolerance is in
// screen pixels so it feels the same at every zoom; guides do not snap.
// updateAlignmentGuides is published by the function prelude above.


// beginElementDrag is published by the function prelude above.


// moveElementDrag is published by the function prelude above.


// endElementDrag is published by the function prelude above.


// Keeps the Inspector's position/size fields in step with an element moved or
// resized on the canvas (the change happened outside the fields).
// syncInspectorGeometry is published by the function prelude above.


// installDragListeners is published by the function prelude above.


// setupElementEvents is published by the function prelude above.


// handleResize is published by the function prelude above.
