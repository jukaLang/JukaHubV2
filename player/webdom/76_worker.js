// 76_worker.js — Web Workers as a same-runtime compatibility layer.
//
// The reader has one JavaScript engine and no threads, but framework pages
// still construct Workers for search indexes, data processors and filters
// (Lunar's anime listing does). A Worker here runs its script in a small
// worker global (self, postMessage, message listeners, timers, fetch, crypto,
// URL, Blob) and delivers messages asynchronously through the page's task
// queue, so pages that need a Worker to answer keep working instead of
// stopping at ReferenceError.

var WK = Symbol('jukahub.worker');

var WorkerGlobalScope = iface('WorkerGlobalScope', EventTarget);
var DedicatedWorkerGlobalScope = iface('DedicatedWorkerGlobalScope', WorkerGlobalScope);

function workerClone(data) {
  return envStructuredClone(data);
}

function workerOrigin() { return envLoc ? envLoc.origin : 'null'; }

function workerFireError(workerObj, st, err) {
  if (st.terminated) return;
  var msg = err && err.message !== undefined ? str(err.message) : str(err);
  loopQueueTask(function () {
    if (st.terminated) return;
    try {
      fireEvent(workerObj, 'error', { message: msg, error: err, filename: str(st.url), lineno: 0, colno: 0 }, ErrorEvent);
    } catch (e) { reportException(e); }
    try { N.log('error', 'worker error: ' + msg); } catch (e) { /* best effort */ }
  });
}

function workerToParent(workerObj, st, data) {
  if (st.terminated) return;
  var cloned;
  try { cloned = workerClone(data); } catch (e) { workerFireError(workerObj, st, e); return; }
  var origin = workerOrigin();
  loopQueueTask(function () {
    if (st.terminated) return;
    try { fireEvent(workerObj, 'message', { data: cloned, origin: origin }, MessageEvent); } catch (e) { reportException(e); }
  });
}

function workerDeliverToSelf(workerObj, st, data) {
  if (st.terminated) return;
  var cloned;
  try { cloned = workerClone(data); } catch (e) { workerFireError(workerObj, st, e); return; }
  loopQueueTask(function () {
    if (st.terminated) return;
    var selfObj = st.selfObj;
    var ev = new MessageEvent('message', { data: cloned, origin: workerOrigin() });
    if (typeof selfObj.onmessage === 'function') {
      try { selfObj.onmessage.call(selfObj, ev); } catch (e) { workerFireError(workerObj, st, e); }
    }
    try { EventTarget.prototype.dispatchEvent.call(selfObj, ev); } catch (e) { reportException(e); }
  });
}

function workerRunScript(workerObj, st, source, url) {
  var selfObj = st.selfObj;
  var location = {
    href: url, origin: /^https?:/i.test(url) ? (envParseURL(url) || {}).origin || workerOrigin() : workerOrigin(),
    protocol: (/^([a-z][a-z0-9+.-]*:)/i.exec(url) || ['blob:'])[0],
    host: (envParseURL(url) || {}).host || '', hostname: (envParseURL(url) || {}).hostname || '',
    port: (envParseURL(url) || {}).port || '', pathname: (envParseURL(url) || {}).pathname || '/',
    search: (envParseURL(url) || {}).search || '', hash: (envParseURL(url) || {}).hash || ''
  };
  selfObj.location = location;
  var post = function (data) { workerToParent(workerObj, st, data); };
  var add = function (type, cb, options) { EventTarget.prototype.addEventListener.call(selfObj, type, cb, options); };
  var remove = function (type, cb, options) { EventTarget.prototype.removeEventListener.call(selfObj, type, cb, options); };
  var dispatch = function (ev) { return EventTarget.prototype.dispatchEvent.call(selfObj, ev); };
  var close = function () { workerClose(workerObj, st); };
  var nav = {
    userAgent: envNavigator.userAgent, language: envNavigator.language, languages: envNavigator.languages,
    platform: envNavigator.platform, hardwareConcurrency: 4, onLine: true
  };
  var fn;
  try {
    fn = new Function('self', 'postMessage', 'addEventListener', 'removeEventListener', 'dispatchEvent', 'close',
      'location', 'navigator', 'console', 'setTimeout', 'clearTimeout', 'setInterval', 'clearInterval',
      'queueMicrotask', 'fetch', 'URL', 'URLSearchParams', 'Blob', 'File', 'FileReader', 'TextEncoder',
      'TextDecoder', 'crypto', 'performance', 'document', 'window', 'onmessage', 'onerror',
      source + '\n;if (typeof onmessage === "function") self.onmessage = onmessage;');
  } catch (e) {
    workerFireError(workerObj, st, e);
    return;
  }
  try {
    fn.call(selfObj, selfObj, post, add, remove, dispatch, close, location, nav, envConsole,
      selfObj.setTimeout, global.clearTimeout, selfObj.setInterval, global.clearInterval, queueMicrotask,
      selfObj.fetch, URL, URLSearchParams, Blob, File, FileReader, TextEncoder, TextDecoder,
      envCrypto, envPerformance, undefined, undefined, undefined, undefined);
  } catch (e) {
    workerFireError(workerObj, st, e);
  }
}

function workerClose(workerObj, st) {
  st.terminated = true;
  st.pending = [];
  // The worker's timers are the page's timers, so they are cleared by hand.
  var ids = st.timers;
  st.timers = [];
  for (var i = 0; i < ids.length; i++) global.clearTimeout(ids[i]);
}

// workerTimer starts a timer owned by the worker; a stopped worker starts none.
function workerTimer(st, start, args) {
  if (st.terminated) return 0;
  var id = start.apply(global, args);
  st.timers.push(id);
  return id;
}

// workerFetch resolves a relative address against the worker script, not the page.
function workerFetch(st, input, init) {
  if (typeof input === 'string' && /^https?:/i.test(st.url)) {
    try { input = new URL(input, st.url).href; } catch (e) { /* fetch reports it */ }
  }
  return global.fetch(input, init);
}

function workerNewSelf(workerObj, st) {
  var selfObj = objCreate(DedicatedWorkerGlobalScope.prototype);
  selfObj.onmessage = null;
  selfObj.onerror = null;
  selfObj.self = selfObj;
  selfObj.postMessage = function (data) { workerToParent(workerObj, st, data); };
  selfObj.close = function () { workerClose(workerObj, st); };
  selfObj.addEventListener = function (type, cb, options) { EventTarget.prototype.addEventListener.call(selfObj, type, cb, options); };
  selfObj.removeEventListener = function (type, cb, options) { EventTarget.prototype.removeEventListener.call(selfObj, type, cb, options); };
  selfObj.dispatchEvent = function (ev) { return EventTarget.prototype.dispatchEvent.call(selfObj, ev); };
  selfObj.setTimeout = function () { return workerTimer(st, global.setTimeout, arguments); };
  selfObj.clearTimeout = function (id) { return global.clearTimeout(id); };
  selfObj.setInterval = function () { return workerTimer(st, global.setInterval, arguments); };
  selfObj.clearInterval = function (id) { return global.clearInterval(id); };
  selfObj.queueMicrotask = queueMicrotask;
  selfObj.fetch = function (input, init) { return workerFetch(st, input, init); };
  selfObj.console = envConsole;
  selfObj.navigator = {
    userAgent: envNavigator.userAgent, language: envNavigator.language, languages: envNavigator.languages,
    platform: envNavigator.platform, hardwareConcurrency: 4, onLine: true
  };
  return selfObj;
}

var Worker = iface('Worker', EventTarget, function Worker(scriptURL, options) {
  if (!(this instanceof Worker)) throw new TypeError("Failed to construct 'Worker': Please use the 'new' operator.");
  if (arguments.length < 1) throw new TypeError("Failed to construct 'Worker': 1 argument required, but only 0 present.");
  var target = resolveURL(mainDoc, str(scriptURL));
  if (!target) throw new SyntaxError("Failed to construct 'Worker': Failed to parse URL from " + str(scriptURL));
  var st = { url: target, terminated: false, ready: false, pending: [], timers: [], selfObj: null };
  defineProperty(this, WK, { value: st });
  st.selfObj = workerNewSelf(this, st);
  var workerObj = this;
  var source = null;
  if (/^blob:/i.test(target)) {
    var blob = netBlobURLs[envNoFragment(target)];
    if (!blob) throw new TypeError("Failed to construct 'Worker': The blob URL is not valid.");
    source = netDecode(new Uint8Array(blob[BLOB].data), 'utf-8');
  }
  if (source !== null) {
    st.ready = true;
    workerRunScript(this, st, source, target);
    return;
  }
  fetch(target).then(function (resp) {
    if (!resp.ok) throw new TypeError('Failed to load worker script');
    return resp.text();
  }).then(function (text) {
    if (st.terminated) return;
    st.ready = true;
    workerRunScript(workerObj, st, text, target);
    var pending = st.pending;
    st.pending = [];
    for (var i = 0; i < pending.length; i++) workerDeliverToSelf(workerObj, st, pending[i]);
  }, function (err) {
    workerFireError(workerObj, st, err);
  });
});
mix(Worker.prototype, {
  postMessage: function (message, transfer) {
    var st = this[WK];
    if (!st) throw new TypeError('Illegal invocation');
    if (st.terminated) return;
    var data = workerClone(message);
    if (!st.ready) { st.pending.push(data); return; }
    workerDeliverToSelf(this, st, data);
  },
  terminate: function () {
    var st = this[WK];
    if (!st) throw new TypeError('Illegal invocation');
    workerClose(this, st);
  }
});
envOnProps(Worker.prototype, ['message', 'error', 'messageerror']);
