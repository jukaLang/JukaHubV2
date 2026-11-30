// web/builder/actions.js — declarative toolbar actions.
//
// Loaded by web/builder/main.js as an ES module in browsers, and by the classic
// fallback script.js (for jsdom and older browsers) in the same order. The
// original editor's globals stay reachable through the live properties below:
// tests and the other concerns use the same public surface.

(function bindDeclarativeActions() {
  const actions = {
    exportConfig: () => exportConfig(),
    exportConfigXml: () => exportConfigXml(),
    copyConfigJson: () => copyConfigJson(),
    addScene: () => addScene(),
    renameScene: () => renameScene(),
    deleteScene: () => deleteScene(),
    duplicateScene: () => duplicateScene(),
    changeScene: () => changeScene(),
  };
  const bind = () => {
    document.querySelectorAll('[data-click]').forEach(el => {
      const fn = actions[el.dataset.click];
      if (fn) el.addEventListener('click', fn);
    });
    document.querySelectorAll('[data-change]').forEach(el => {
      const fn = actions[el.dataset.change];
      if (fn) el.addEventListener('change', fn);
    });
  };
  if (document.readyState === 'loading') document.addEventListener('DOMContentLoaded', bind);
  else bind();
})();
