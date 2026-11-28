// script.js — classic bootstrap shared by both web-builder paths.
//
// Modern browsers use the ES-module graph in web/builder/main.js. Browsers that
// do not run module scripts take the nomodule concern files in index.html, in
// the same order, so jsdom and the existing test suites keep working unchanged.
// This file is loaded in both paths and contains only the service-worker
// registration, so the builder is never initialized twice.

(function registerBuilderServiceWorker() {
  if (!('serviceWorker' in navigator)) return;
  if (!window.isSecureContext && location.hostname !== 'localhost' && location.hostname !== '127.0.0.1') return;
  navigator.serviceWorker.register('./sw.js').then(reg => {
    reg.addEventListener('updatefound', () => {
      const worker = reg.installing;
      if (!worker) return;
      worker.addEventListener('statechange', () => {
        if (worker.state === 'installed' && navigator.serviceWorker.controller) {
          if (window.showToast) window.showToast('A new builder version is ready — reload to use it', 'info');
        }
      });
    });
  }).catch(() => { /* offline-first is optional, never a hard failure */ });
})();
