// web/builder/scenes.js — scene add/rename/duplicate/delete and scene links.
//
// Loaded by web/builder/main.js as an ES module in browsers, and by the classic
// fallback script.js (for jsdom and older browsers) in the same order. The
// original editor's globals stay reachable through the live properties below:
// tests and the other concerns use the same public surface.

// Top-level functions are published before this module's own statements.
globalThis.sceneExists = function sceneExists(name) {
  return Object.prototype.hasOwnProperty.call(scenes, name);
};
globalThis.nextSceneName = function nextSceneName() {
  let n = Object.keys(scenes).length + 1;
  while (sceneExists(`Scene ${n}`)) n += 1;
  return `Scene ${n}`;
};
globalThis.findSceneOption = function findSceneOption(name) {
  return Array.from(sceneSelector.options).find(option => option.value === name) || null;
};
globalThis.retargetSceneLinks = function retargetSceneLinks(oldName, newName) {
  const retarget = el => {
    if (el.getAttribute('data-scene-change') === oldName) el.setAttribute('data-scene-change', newName);
    if ((el.getAttribute('data-trigger') || '').trim() === `change_scene:${oldName}`) {
      el.setAttribute('data-trigger', `change_scene:${newName}`);
    }
  };
  Object.values(scenes).forEach(list => list.forEach(retarget));
  canvas.querySelectorAll('.element').forEach(retarget);
};
globalThis.addScene = function addScene() {
  pushUndo('add scene');
  saveCurrentScene();
  const newSceneName = nextSceneName();
  scenes[newSceneName] = [];

  const option = document.createElement('option');
  option.value = newSceneName;
  option.textContent = newSceneName;
  sceneSelector.appendChild(option);
  sceneSelector.value = newSceneName;

  currentScene = newSceneName;
  loadScene(currentScene);
  updateSceneBadge();

  // Add menu to new scene (the scene itself is already one history step)
  addElement('menu', 0, canvasHeight - 50, false);

  // Update scene change selector
  updateSceneChangeSelector();

  // Update all menu scene buttons in all scenes
  updateAllMenuSceneButtons();
  updateAllStoredMenus();
  scheduleAutoSave();
  showToast(`Scene "${newSceneName}" added`, 'success');
};
globalThis.updateAllMenuSceneButtons = function updateAllMenuSceneButtons() {
  document.querySelectorAll('.element[data-type="menu"]').forEach(menu => {
    updateMenuSceneButtons(menu);
  });
};
globalThis.updateAllStoredMenus = function updateAllStoredMenus() {
  for (const sceneName in scenes) {
    scenes[sceneName].forEach(el => {
      if (el.getAttribute('data-type') === 'menu') {
        updateMenuSceneButtons(el);
      }
    });
  }
};
globalThis.duplicateScene = async function duplicateScene() {
  saveCurrentScene();
  const asked = await openAskDialog({
    title: 'Duplicate scene',
    message: 'The copy starts out identical and can be edited on its own.',
    label: 'Name for the copy',
    value: `${currentScene} Copy`,
    confirmText: 'Duplicate',
  });
  if (asked === null) return; // cancelled: nothing touched
  const newSceneName = String(asked).trim();
  if (!newSceneName) return;
  // Same as a rename: a name already in the scene bar is refused out loud
  // rather than leaving the duplicate looking like it silently failed.
  if (sceneExists(newSceneName)) {
    showToast(`A scene named "${newSceneName}" already exists`, 'warning');
    return;
  }
  pushUndo('duplicate scene');

  scenes[newSceneName] = scenes[currentScene].map(el => el.cloneNode(true));

  const option = document.createElement('option');
  option.value = newSceneName;
  option.textContent = newSceneName;
  sceneSelector.appendChild(option);
  sceneSelector.value = newSceneName;
  currentScene = newSceneName;

  loadScene(newSceneName);
  updateSceneBadge();

  // Update scene change selector
  updateSceneChangeSelector();

  // Update all menu scene buttons
  updateAllMenuSceneButtons();
  updateAllStoredMenus();
  scheduleAutoSave();
  showToast(`Scene "${newSceneName}" duplicated`, 'success');
};
globalThis.changeScene = function changeScene() {
  currentScene = sceneSelector.value;
  loadScene(currentScene); // also refreshes the scene bars
  updateSceneBadge();
  renderFocusOrder();
};
globalThis.loadScene = function loadScene(sceneName) {
  if (activeDrag) endElementDrag();
  canvas.innerHTML = '';
  if (scenes[sceneName]) {
    // One insertion instead of one per element.
    const fragment = document.createDocumentFragment();
    scenes[sceneName].forEach(el => {
      const clonedEl = el.cloneNode(true);
      setupElementEvents(clonedEl);
      fragment.appendChild(clonedEl);
    });
    canvas.appendChild(fragment);
  }

  // The inspector must not keep editing an element that just left the canvas:
  // its edits would land on a detached node and be lost without a word.
  if (currentElement && !canvas.contains(currentElement)) clearSelectionState();

  // Scene bars list the current scenes and show the time now, not the time the
  // stored copy was made. (Menus carry data-type="menu"; there is no .menu
  // class, so the old '.menu' query here never matched anything.)
  canvas.querySelectorAll('.element[data-type="menu"]').forEach(menu => {
    updateMenuSceneButtons(menu);
    refreshMenuClock(menu.querySelector('.menu-clock'));
  });
};

// Update the addScene function to call the new function
// Scene bookkeeping shared by add, rename, duplicate and delete.
// sceneExists is published by the function prelude above.


// "Scene N" with N one past the count is not safe once a scene has been deleted
// or renamed: with Scene 1 deleted, the next name would be "Scene 3" again and
// silently replace the scene already called that.
// nextSceneName is published by the function prelude above.


// Scene names are free text (imported configs use quotes and brackets), so look
// the option up by comparing values instead of building a CSS selector from it.
// findSceneOption is published by the function prelude above.


// Buttons reach a scene by name ("change_scene:Tube" or data-scene-change).
// Renaming the scene has to carry those links with it or navigation dead-ends.
// retargetSceneLinks is published by the function prelude above.


// addScene is published by the function prelude above.


// updateAllMenuSceneButtons is published by the function prelude above.


// updateAllStoredMenus is published by the function prelude above.


// duplicateScene is published by the function prelude above.


// changeScene is published by the function prelude above.


// loadScene is published by the function prelude above.


// Small helper so both preview-exit and reload can keep font-size controls in
// sync without duplicating the same four assignments.
// Element Management


// Moved here from the preview section: the wrapper needs loadScene itself.
const baseLoadSceneForPreview = loadScene;
loadScene = function (sceneName) {
  baseLoadSceneForPreview(sceneName);
  if (previewMode) {
    applyPreviewVariables();
    updatePreviewBar();
    fitPreviewCanvas();
    previewFocusReset();
  } else {
    // Edit mode repaints $colour references like the player draws them. Stored
    // clones carry the resolved inline styles, so restoring a scene keeps them.
    applyEditorVariablePaint();
  }
};
