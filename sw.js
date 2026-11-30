/* Service worker for the JukaHub builder: a versioned cache of the app's own
 * files only. The cache name changes with the version so an update installs
 * beside the old one and old pages keep working until they are closed.
 *
 * The list below is what the page loads to boot, all of it: index.html,
 * style.css, the vendored font, and every script index.html names or
 * web/builder/main.js imports. Leaving the modules out was the reason a
 * returning visitor could open the builder offline and get an empty page: the
 * HTML came from this cache and each module it then asked for failed. */
const CACHE = 'jukahub-builder-v2';
const FILES = [
  './',
  './index.html',
  './style.css',
  './fonts/inter.css',
  './fonts/inter-latin-wght-normal.woff2',
  './script.js',
  './normalize-loader.js',
  './builder-icons.js',
  './builder-device.js',
  './builder-gallery.js',
  './gallery/layouts.js',
  './web/builder/main.js',
  './web/builder/core.js',
  './web/builder/history.js',
  './web/builder/canvas.js',
  './web/builder/events.js',
  './web/builder/scenes.js',
  './web/builder/elements.js',
  './web/builder/inspector.js',
  './web/builder/io.js',
  './web/builder/validation.js',
  './web/builder/exporting.js',
  './web/builder/sharing.js',
  './web/builder/loading.js',
  './web/builder/settings.js',
  './web/builder/widgets.js',
  './web/builder/ai.js',
  './web/builder/ai-prompts.js',
  './web/builder/actions.js',
  './manifest.webmanifest',
  './favicon.svg',
  './favicon.png',
  './branding/jukahub-logo-1024.png',
];

// A response worth keeping: a 200 for this origin with no partial body. A 206
// is `ok` too, and a stored slice of a video served later as a whole one would
// break playback, so partial content is never cached.
function storable(response) {
  return Boolean(response && response.ok && response.status !== 206 && response.type === 'basic' && !response.redirected);
}

function remember(key, response) {
  if (!storable(response)) return;
  const copy = response.clone();
  caches.open(CACHE).then(cache => cache.put(key, copy)).catch(() => {});
}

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
  // A range request is the browser streaming media through this worker; leave
  // it to the network rather than answering with a stored whole file.
  if (request.headers.has('range')) return;

  // A navigation asks the network first: a deploy's new index.html is what a
  // returning visitor must open. Serving the cached page first left every
  // returning visitor on the HTML of the deploy that installed this worker,
  // because a deploy that leaves sw.js alone never re-installs it.
  if (request.mode === 'navigate') {
    event.respondWith(
      fetch(request).then(response => {
        remember('./index.html', response);
        return response;
      }).catch(() => caches.match('./index.html').then(cached => cached || caches.match(request)))
    );
    return;
  }

  // Everything else is served from the cache when it is there and refreshed
  // in the background, so the next load has the deploy's copy and an offline
  // load still has the last one it saw.
  event.respondWith((async () => {
    const cached = await caches.match(request);
    const fresh = fetch(request).then(response => {
      remember(request, response);
      return response;
    });
    if (!cached) return fresh;
    // The background refresh failing offline is not a failure of this load.
    fresh.catch(() => {});
    return cached;
  })());
});
