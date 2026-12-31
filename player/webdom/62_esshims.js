// 62_esshims.js — the few ECMAScript built-ins browsers have and goja does not.
//
// goja is close to current ECMAScript (iterator helpers, Set methods, Promise.withResolvers, toSorted…), but
// it has no WeakRef, no FinalizationRegistry and no Array.fromAsync. Framework builds use the first two
// directly (caches of DOM nodes, signal graphs) and a missing global is a ReferenceError that stops the whole
// bundle, so they are filled in here — each only when the engine lacks it, so a node test run keeps V8's.
//
// The stand-ins are honest about what a page pass can promise: a WeakRef holds its target strongly (the whole
// runtime is dropped when the page's pass ends, so nothing outlives it anyway) and a FinalizationRegistry
// never calls back (nothing is collected while the pass runs).

var esWeakTarget = Symbol('jukahub.weakref');

function esIsObject(v) { return v !== null && (typeof v === 'object' || typeof v === 'function'); }

if (typeof global.WeakRef !== 'function') {
  var EsWeakRef = function WeakRef(target) {
    if (!(this instanceof EsWeakRef)) throw new TypeError("Constructor WeakRef requires 'new'");
    if (!esIsObject(target)) throw new TypeError('WeakRef: target must be an object');
    defineProperty(this, esWeakTarget, { value: target });
  };
  defineProperty(EsWeakRef.prototype, 'deref', {
    value: function deref() { return this[esWeakTarget]; }, writable: true, configurable: true
  });
  defineProperty(EsWeakRef.prototype, Symbol.toStringTag, { value: 'WeakRef', configurable: true });
  defineGlobal('WeakRef', EsWeakRef);
}

if (typeof global.FinalizationRegistry !== 'function') {
  var EsFinalizationRegistry = function FinalizationRegistry(callback) {
    if (!(this instanceof EsFinalizationRegistry)) throw new TypeError("Constructor FinalizationRegistry requires 'new'");
    if (typeof callback !== 'function') throw new TypeError('FinalizationRegistry: cleanup must be callable');
  };
  var esFRMethods = {
    register: function register(target) {
      if (!esIsObject(target)) throw new TypeError('FinalizationRegistry.register: target must be an object');
    },
    unregister: function unregister(token) {
      if (!esIsObject(token)) throw new TypeError('FinalizationRegistry.unregister: token must be an object');
      return false;
    },
    cleanupSome: function cleanupSome() {}
  };
  for (var esFRName in esFRMethods) {
    defineProperty(EsFinalizationRegistry.prototype, esFRName, { value: esFRMethods[esFRName], writable: true, configurable: true });
  }
  defineProperty(EsFinalizationRegistry.prototype, Symbol.toStringTag, { value: 'FinalizationRegistry', configurable: true });
  defineGlobal('FinalizationRegistry', EsFinalizationRegistry);
}

if (typeof Array.fromAsync !== 'function') {
  // Array.fromAsync(items[, mapFn[, thisArg]]): async iterables are walked through their iterator, sync
  // iterables and array-likes have each value awaited in turn, exactly once and in order.
  defineProperty(Array, 'fromAsync', {
    writable: true, configurable: true,
    value: function fromAsync(items, mapFn, thisArg) {
      var Ctor = this;
      return new Promise(function (resolve, reject) {
        if (mapFn !== undefined && typeof mapFn !== 'function') throw new TypeError('Array.fromAsync: mapper is not a function');
        if (items === null || items === undefined) throw new TypeError('Array.fromAsync requires an iterable or array-like');
        var out = typeof Ctor === 'function' && Ctor !== Array ? new Ctor() : [];
        var index = 0;
        var put = function (v) {
          return Promise.resolve(mapFn ? mapFn.call(thisArg, v, index) : v).then(function (mv) {
            out[index++] = mv;
          });
        };
        var finish = function () { out.length = index; resolve(out); };
        var asyncIt = items[Symbol.asyncIterator];
        if (typeof asyncIt === 'function') {
          var it = asyncIt.call(items);
          var stepAsync = function () {
            Promise.resolve(it.next()).then(function (res) {
              if (res.done) return finish();
              return put(res.value).then(stepAsync);
            }).then(null, reject);
          };
          stepAsync();
          return;
        }
        var syncIt = items[Symbol.iterator];
        if (typeof syncIt === 'function') {
          var sit = syncIt.call(items);
          var stepSync = function () {
            var res;
            try { res = sit.next(); } catch (e) { reject(e); return; }
            if (res.done) return finish();
            Promise.resolve(res.value).then(put).then(stepSync, reject);
          };
          stepSync();
          return;
        }
        var len = Math.min(Math.max(Number(items.length) || 0, 0), 4294967295);
        var i = 0;
        var stepLike = function () {
          if (i >= len) return finish();
          var v = items[i++];
          Promise.resolve(v).then(put).then(stepLike, reject);
        };
        stepLike();
      });
    }
  });
}

// ---------------------------------------------------------------- async generators
//
// goja has async functions and sync generators, but not async generator functions (`async function*`,
// `async *method()`). webJSRewriteAsyncGenerators (webscript.go) rewrites those into sync generators that
// yield marker objects: __jhAgenAwait(x) for an `await` and __jhAgenStar(x) for a `yield*`. jhAgen below
// drives the sync generator, awaits the markers, and returns the async generator object a browser returns:
// next/return/throw return Promises queued in call order, Symbol.asyncIterator returns the object itself,
// yielded and returned values are awaited, and yield* delegates to async or sync iterables.
var jhAgenAwaitKey = Symbol('jukahub.agen.await');
var jhAgenStarKey = Symbol('jukahub.agen.star');

function jhAgenAwait(v) {
  var o = {};
  o[jhAgenAwaitKey] = v;
  return o;
}

function jhAgenStar(v) {
  var o = {};
  o[jhAgenStarKey] = v;
  return o;
}

// jhAgenAsyncIter adapts an async or sync iterable into {next, ret, thr} returning Promises of results.
function jhAgenAsyncIter(v) {
  if (v === null || v === undefined) throw new TypeError('Value is not async iterable');
  var am = v[Symbol.asyncIterator];
  if (typeof am === 'function') {
    var a = am.call(v);
    var wrapA = function (r) { return { value: r.value, done: !!r.done }; };
    return {
      next: function (x) { return Promise.resolve().then(function () { return a.next(x); }).then(wrapA); },
      ret: typeof a['return'] === 'function' ? function (x) { return Promise.resolve().then(function () { return a['return'](x); }).then(wrapA); } : null,
      thr: typeof a['throw'] === 'function' ? function (x) { return Promise.resolve().then(function () { return a['throw'](x); }).then(wrapA); } : null
    };
  }
  var sm = v[Symbol.iterator];
  if (typeof sm !== 'function') throw new TypeError('Value is not async iterable');
  var s = sm.call(v);
  var wrapS = function (r) {
    if (r.done) return Promise.resolve(r.value).then(function (x) { return { value: x, done: true }; });
    return Promise.resolve(r.value).then(function (x) { return { value: x, done: false }; });
  };
  var callS = function (name, x) {
    return Promise.resolve().then(function () { return s[name](x); }).then(wrapS);
  };
  return {
    next: function (x) { return callS('next', x); },
    ret: typeof s['return'] === 'function' ? function (x) { return callS('return', x); } : null,
    thr: typeof s['throw'] === 'function' ? function (x) { return callS('throw', x); } : null
  };
}

function jhAgen(fn) {
  var wrapped = function () {
    var self = this;
    var args = arguments;
    var it = null;
    var started = false;
    var finished = false;
    var deleg = null;
    var chain = Promise.resolve();

    async function step(method, arg) {
      if (finished) {
        if (method === 'throw') throw arg;
        return { value: method === 'return' ? arg : undefined, done: true };
      }
      if (!started) {
        if (method === 'return') { finished = true; return { value: arg, done: true }; }
        if (method === 'throw') { finished = true; throw arg; }
        started = true;
        it = fn.apply(self, args);
      }
      var m = method, a = arg;
      for (;;) {
        if (deleg) {
          var d = deleg, dr;
          try {
            if (m === 'return') {
              if (!d.ret) { deleg = null; continue; }
              dr = await d.ret(a);
            } else if (m === 'throw') {
              if (!d.thr) {
                deleg = null;
                if (d.ret) { try { await d.ret(); } catch (e0) { /* closing only */ } }
                continue;
              }
              dr = await d.thr(a);
            } else {
              dr = await d.next(a);
            }
          } catch (e) {
            deleg = null; m = 'throw'; a = e; continue;
          }
          if (dr && !dr.done) return { value: dr.value, done: false };
          deleg = null;
          if (m === 'return') { a = dr ? dr.value : undefined; continue; }
          m = 'next'; a = dr ? dr.value : undefined; continue;
        }
        var r;
        try {
          if (m === 'next') r = it.next(a);
          else if (m === 'throw') r = it.throw(a);
          else r = it.return(a);
        } catch (e) { finished = true; throw e; }
        if (r.done) {
          finished = true;
          var fv = await r.value;
          return { value: fv, done: true };
        }
        var y = r.value;
        if (y !== null && typeof y === 'object') {
          if (jhAgenAwaitKey in y) {
            try { a = await y[jhAgenAwaitKey]; m = 'next'; } catch (e) { a = e; m = 'throw'; }
            continue;
          }
          if (jhAgenStarKey in y) {
            deleg = jhAgenAsyncIter(y[jhAgenStarKey]);
            m = 'next'; a = undefined; continue;
          }
        }
        var val = await y;
        return { value: val, done: false };
      }
    }

    function enqueue(method, arg) {
      var run = function () { return step(method, arg); };
      var p = chain.then(run, run);
      chain = p.then(function () {}, function () {});
      return p;
    }

    var obj = {
      next: function (v) { return enqueue('next', v); },
      'return': function (v) { return enqueue('return', v); },
      'throw': function (e) { return enqueue('throw', e); }
    };
    obj[Symbol.asyncIterator] = function () { return this; };
    return obj;
  };
  try { defineProperty(wrapped, 'name', { value: fn.name, configurable: true }); } catch (e) { /* ok */ }
  return wrapped;
}

defineGlobal('__jhAgen', jhAgen);
defineGlobal('__jhAgenAwait', jhAgenAwait);
defineGlobal('__jhAgenStar', jhAgenStar);
defineGlobal('__jhAgenIter', jhAgenAsyncIter);
