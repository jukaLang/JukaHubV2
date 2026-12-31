// web/builder/exporting.js — JSON export and clipboard helpers.
//
// Loaded by web/builder/main.js as an ES module in browsers, and by the classic
// fallback script.js (for jsdom and older browsers) in the same order. The
// original editor's globals stay reachable through the live properties below:
// tests and the other concerns use the same public surface.

// Top-level functions are published before this module's own statements.
globalThis.createJukaApp = function createJukaApp() {
  const config = buildEditorConfig();

  const dataStr = "data:text/json;charset=utf-8," + encodeURIComponent(JSON.stringify(config, null, 2));
  const downloadAnchorNode = document.createElement('a');
  downloadAnchorNode.href = dataStr;
  downloadAnchorNode.download = "jukaconfig.json";
  document.body.appendChild(downloadAnchorNode);
  downloadAnchorNode.click();
  downloadAnchorNode.remove();
  showToast('Exported jukaconfig.json', 'success');
};
globalThis.exportConfig = function exportConfig(force) {
  if (!force && !exportWithValidation('json')) return;
  createJukaApp();
};
globalThis.copyConfigJsonText = function copyConfigJsonText() {
  return JSON.stringify(buildEditorConfig(), null, 2);
};
globalThis.copyConfigJson = async function copyConfigJson() {
  if (!exportWithValidation('json')) return;
  let text;
  try {
    text = copyConfigJsonText();
  } catch (e) {
    showToast('Could not build the config: ' + e.message, 'error');
    return;
  }
  try {
    await navigator.clipboard.writeText(text);
  } catch (e) {
    // The Clipboard API needs a secure context. A hidden textarea still works on
    // file:// previews and older browsers, which is how the builder is often
    // opened straight from a folder.
    const area = document.createElement('textarea');
    area.value = text;
    area.setAttribute('readonly', '');
    area.style.position = 'fixed';
    area.style.opacity = '0';
    document.body.appendChild(area);
    area.select();
    let copied = false;
    try {
      copied = document.execCommand('copy');
    } catch (err) {
      copied = false;
    }
    area.remove();
    if (!copied) {
      showToast('Could not copy — use Export as JSON instead', 'warning');
      return;
    }
  }
  showToast('Config JSON copied to the clipboard', 'success');
};

// createJukaApp is published by the function prelude above.


// Legacy alias for inline Export buttons. The design check gates export on
// errors, because a config the player cannot load is worse than no download.
// exportConfig is published by the function prelude above.


// Copy as JSON: the same config Export writes, straight to the clipboard. This
// is for people pasting into Discord, a GitHub issue or a chat with the phone
// companion, where a downloaded file is one extra step.
// copyConfigJsonText is published by the function prelude above.


// copyConfigJson is published by the function prelude above.


// ---
// Design sharing (theme + layout in a URL)
// ---
// The shared payload is the same config buildEditorConfig() exports, gzipped
// and base64url-encoded into the fragment. Nothing is uploaded: the link is
// the transport. Opening one never overwrites the local workspace - the
// recipient explicitly presses Remix, which loads a copy through the normal
// import path.
