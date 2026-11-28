/* Service worker for the JukaHub builder: a versioned cache of the app's own
 * files only. The cache name changes with the version so an update installs
 * beside the old one and old pages keep working until they are closed. */
const CACHE = 'jukahub-builder-v1';
const FILES = [
  './',
  './index.html',
  './style.css',
  './script.js',
  './builder-icons.js',
  './builder-device.js',
  './builder-gallery.js',
  './gallery/layouts.js',
  './manifest.webmanifest',
  './branding/jukahub-logo-1024.png',
];

self.addEventListener('install', event => {
  event.waitUntil(caches.open(CACHE).then(cache => cache.addAll(FILES)).then(() => self.skipWaiting()));
});

self.addEventListener('activate', event => {
  event.waitUntil(
    caches.keys()
      .then(keys => Promise.all(keys.filter(key => key.startsWith('jukahub-builder-') && key !== CACHE).map(key => caches.delete(key))))
      .then(() => self.clients.claim())
  );
});

self.addEventListener('fetch', event => {
  const request = event.request;
  if (request.method !== 'GET' || new URL(request.url).origin !== self.location.origin) return;
  event.respondWith(
    caches.match(request).then(cached => cached || fetch(request).then(response => {
      if (response && response.ok) {
        const copy = response.clone();
        caches.open(CACHE).then(cache => cache.put(request, copy));
      }
      return response;
    }))
  );
});
