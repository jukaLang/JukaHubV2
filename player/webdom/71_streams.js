// 71_streams.js — the Web Streams API: ReadableStream, WritableStream, TransformStream and the queuing
// strategies. Framework apps (Next.js App Router, SvelteKit data loaders, fetch body readers) build and
// consume streams directly; without the constructors and their controllers those bundles fail on the first
// `new ReadableStream(...)` and never render. The transport underneath still delivers whole bodies
// (webdom_net.go); Response.body and Blob.stream() wrap their bytes in a real ReadableStream here.

var ST_R = Symbol('jukahub.readableStream');
var ST_RC = Symbol('jukahub.readableController');
var ST_RR = Symbol('jukahub.readableReader');
var ST_W = Symbol('jukahub.writableStream');
var ST_WC = Symbol('jukahub.writableController');
var ST_WR = Symbol('jukahub.writableReader');
var ST_T = Symbol('jukahub.transformStream');

function stPair() {
  var resolve, reject;
  var promise = new Promise(function (r, j) { resolve = r; reject = j; });
  return { promise: promise, resolve: resolve, reject: reject };
}

// A promise the stream owns internally (closed) must not be reported as an unhandled rejection when the
// page only reads chunks and never looks at reader.closed.
function stQuiet(p) {
  p.then(undefined, function () {});
  return p;
}

function stIsObject(v) { return v !== null && (typeof v === 'object' || typeof v === 'function'); }

function stByteView(chunk) {
  if (chunk instanceof ArrayBuffer) return new Uint8Array(chunk);
  if (ArrayBuffer.isView(chunk)) return new Uint8Array(chunk.buffer, chunk.byteOffset, chunk.byteLength);
  return null;
}

function stMarkDisturbed(st) {
  if (st.disturbed) return;
  st.disturbed = true;
  if (st.onDisturb) {
    try { st.onDisturb(); } catch (e) { /* best effort */ }
  }
}

function stReadableState(stream) {
  var st = stream[ST_R];
  if (!st) throw new TypeError('Illegal invocation');
  return st;
}

function stWritableState(stream) {
  var st = stream[ST_W];
  if (!st) throw new TypeError('Illegal invocation');
  return st;
}

// ---------------------------------------------------------------- ReadableStream

var ReadableStreamDefaultController = iface('ReadableStreamDefaultController', null);

function stReadableDesiredSize(st) {
  if (st.state === 'errored') return null;
  if (st.state === 'closed') return 0;
  return st.highWaterMark - st.queueSize;
}

function stReadableFinishClose(st) {
  if (st.state !== 'readable') return;
  st.state = 'closed';
  st.closed.resolve(undefined);
  var rr = st.reader && st.reader[ST_RR];
  if (rr && rr.pendingReads.length) {
    var reads = rr.pendingReads;
    rr.pendingReads = [];
    for (var i = 0; i < reads.length; i++) reads[i].resolve({ value: undefined, done: true });
  }
}

function stReadableError(st, err) {
  if (st.state !== 'readable') return;
  st.state = 'errored';
  st.storedError = err;
  st.queue = [];
  st.queueSize = 0;
  st.closed.reject(err);
  var rr = st.reader && st.reader[ST_RR];
  if (rr && rr.pendingReads.length) {
    var reads = rr.pendingReads;
    rr.pendingReads = [];
    for (var i = 0; i < reads.length; i++) reads[i].reject(err);
  }
}

function stReadableCallPull(stream) {
  var st = stream[ST_R];
  if (!st || st.state !== 'readable' || st.closeRequested) return;
  if (!st.reader) return;
  if (st.pulling) { st.pullAgain = true; return; }
  var rr = st.reader[ST_RR];
  var want = rr.pendingReads.length > 0 || stReadableDesiredSize(st) > 0;
  if (!want) return;
  if (typeof st.source.pull !== 'function') return;
  st.pulling = true;
  var result;
  try {
    result = st.source.pull(st.controller);
  } catch (e) {
    st.pulling = false;
    stReadableError(st, e);
    return;
  }
  Promise.resolve(result).then(function () {
    st.pulling = false;
    if (st.pullAgain) {
      st.pullAgain = false;
      stReadableCallPull(stream);
    }
  }, function (e) {
    st.pulling = false;
    stReadableError(st, e);
  });
}

function stReadableCancel(stream, reason) {
  var st = stream[ST_R];
  if (st.state === 'closed') return Promise.resolve(undefined);
  if (st.state === 'errored') return Promise.reject(st.storedError);
  stMarkDisturbed(st);
  st.queue = [];
  st.queueSize = 0;
  st.closeRequested = true;
  stReadableFinishClose(st);
  if (typeof st.source.cancel === 'function') {
    try {
      return Promise.resolve(st.source.cancel(reason));
    } catch (e) {
      return Promise.reject(e);
    }
  }
  return Promise.resolve(undefined);
}

mix(ReadableStreamDefaultController.prototype, {
  get desiredSize() {
    var c = this[ST_RC];
    if (!c) throw new TypeError('Illegal invocation');
    return stReadableDesiredSize(c.stream[ST_R]);
  },
  enqueue: function (chunk) {
    var c = this[ST_RC];
    if (!c) throw new TypeError('Illegal invocation');
    var st = c.stream[ST_R];
    if (st.state !== 'readable' || st.closeRequested) {
      throw new TypeError("Failed to execute 'enqueue' on 'ReadableStreamDefaultController': Cannot enqueue a chunk into a stream that is closed or errored");
    }
    if (st.bytes) {
      var bv = stByteView(chunk);
      if (!bv) {
        var berr = new TypeError("Failed to execute 'enqueue' on 'ReadableByteStreamController': The chunk must be an ArrayBufferView.");
        stReadableError(st, berr);
        throw berr;
      }
      chunk = bv;
    }
    var size = 1;
    if (st.sizeFn) {
      try {
        size = st.sizeFn(chunk);
      } catch (e) {
        stReadableError(st, e);
        throw e;
      }
      if (typeof size !== 'number' || isNaN(size) || size < 0) {
        var err = new TypeError("Failed to execute 'enqueue' on 'ReadableStreamDefaultController': The size algorithm returned an invalid size");
        stReadableError(st, err);
        throw err;
      }
    }
    var rr = st.reader && st.reader[ST_RR];
    if (rr && rr.pendingReads.length > 0) {
      var read = rr.pendingReads.shift();
      read.resolve({ value: chunk, done: false });
    } else {
      st.queue.push({ value: chunk, size: size });
      st.queueSize += size;
    }
    stReadableCallPull(c.stream);
  },
  close: function () {
    var c = this[ST_RC];
    if (!c) throw new TypeError('Illegal invocation');
    var st = c.stream[ST_R];
    if (st.state !== 'readable' || st.closeRequested) {
      throw new TypeError("Failed to execute 'close' on 'ReadableStreamDefaultController': Cannot close a stream that is closed or errored");
    }
    st.closeRequested = true;
    if (st.queue.length === 0) stReadableFinishClose(st);
  },
  error: function (err) {
    var c = this[ST_RC];
    if (!c) throw new TypeError('Illegal invocation');
    stReadableError(c.stream[ST_R], err);
  }
});

var ReadableByteStreamController = iface('ReadableByteStreamController', null);
setProto(ReadableByteStreamController.prototype, ReadableStreamDefaultController.prototype);
mix(ReadableByteStreamController.prototype, {
  get byobRequest() { return null; }
});

function stNewReadable(underlyingSource, strategy, internal) {
  if (underlyingSource === undefined || underlyingSource === null) underlyingSource = {};
  if (!stIsObject(underlyingSource)) throw new TypeError("Failed to construct 'ReadableStream': The provided value is not of type 'UnderlyingSource'.");
  if (strategy === undefined || strategy === null) strategy = {};
  if (!stIsObject(strategy)) throw new TypeError("Failed to construct 'ReadableStream': The provided value is not of type 'QueuingStrategy'.");
  var type = underlyingSource.type;
  if (type !== undefined && type !== 'bytes') {
    throw new RangeError("Failed to construct 'ReadableStream': The type provided ('" + String(type) + "') is invalid.");
  }
  var highWaterMark = 1;
  if (strategy.highWaterMark !== undefined) {
    highWaterMark = Number(strategy.highWaterMark);
    if (isNaN(highWaterMark) || highWaterMark < 0) {
      throw new RangeError("Failed to construct 'ReadableStream': Invalid highWaterMark");
    }
  }
  var sizeFn = typeof strategy.size === 'function' ? strategy.size : null;
  var st = {
    source: underlyingSource,
    queue: [],
    queueSize: 0,
    highWaterMark: highWaterMark,
    sizeFn: sizeFn,
    bytes: type === 'bytes',
    state: 'readable',
    storedError: undefined,
    closeRequested: false,
    disturbed: false,
    reader: null,
    controller: null,
    started: false,
    pulling: false,
    pullAgain: false,
    closed: stPair(),
    onDisturb: internal && internal.onDisturb ? internal.onDisturb : null
  };
  stQuiet(st.closed.promise);
  var stream = objCreate(ReadableStream.prototype);
  defineProperty(stream, ST_R, { value: st });
  var ctrl = objCreate(type === 'bytes' ? ReadableByteStreamController.prototype : ReadableStreamDefaultController.prototype);
  defineProperty(ctrl, ST_RC, { value: { stream: stream } });
  st.controller = ctrl;
  var startResult;
  if (typeof st.source.start === 'function') {
    try {
      startResult = st.source.start(ctrl);
    } catch (e) {
      stReadableError(st, e);
      return stream;
    }
  }
  st.started = true;
  Promise.resolve(startResult).then(function () {
    stReadableCallPull(stream);
  }, function (e) {
    stReadableError(st, e);
  });
  return stream;
}

var ReadableStream = iface('ReadableStream', null, function ReadableStream(underlyingSource, strategy) {
  if (!(this instanceof ReadableStream)) throw new TypeError("Failed to construct 'ReadableStream': Please use the 'new' operator.");
  var stream = stNewReadable(underlyingSource, strategy, null);
  // Reuse this object as the public wrapper: its prototype is already ReadableStream.prototype.
  var st = stream[ST_R];
  defineProperty(this, ST_R, { value: st });
  st.controller[ST_RC].stream = this;
  // The constructor's returned object must be `this`; the internal start/pull callbacks hold the controller
  // which now points at `this`, so both refer to the same stream state.
  return this;
});

mix(ReadableStream.prototype, {
  get locked() { return !!(this[ST_R] && this[ST_R].reader); },
  cancel: function (reason) {
    var st = stReadableState(this);
    if (st.reader) return Promise.reject(new TypeError("Failed to execute 'cancel' on 'ReadableStream': Cannot cancel a locked stream"));
    return stReadableCancel(this, reason);
  },
  getReader: function (options) {
    var st = stReadableState(this);
    var mode = 'default';
    if (options !== undefined && options !== null) {
      if (!stIsObject(options)) throw new TypeError("Failed to execute 'getReader' on 'ReadableStream': The provided value is not of type 'ReadableStreamGetReaderOptions'.");
      if (options.mode !== undefined) {
        if (options.mode === 'byob') {
          if (!st.bytes) throw new TypeError("Failed to execute 'getReader' on 'ReadableStream': Cannot get a BYOB reader for a stream that is not a byte stream");
          mode = 'byob';
        } else {
          throw new TypeError("Failed to execute 'getReader' on 'ReadableStream': The provided value '" + String(options.mode) + "' is not a valid enum value of type ReadableStreamReaderMode.");
        }
      }
    }
    if (st.reader) throw new TypeError("Failed to execute 'getReader' on 'ReadableStream': ReadableStream is locked");
    var reader = objCreate(mode === 'byob' ? ReadableStreamBYOBReader.prototype : ReadableStreamDefaultReader.prototype);
    defineProperty(reader, ST_RR, {
      value: { stream: this, pendingReads: [], closedPromise: st.closed.promise, released: false }
    });
    st.reader = reader;
    return reader;
  },
  pipeThrough: function (transform, options) {
    if (!stIsObject(transform) || !stIsObject(transform.readable) || !stIsObject(transform.writable)) {
      throw new TypeError("Failed to execute 'pipeThrough' on 'ReadableStream': parameter 1 is not of type 'ReadableWritablePair'.");
    }
    var piped = stPipeTo(this, transform.writable, options);
    piped.then(undefined, function () {});
    return transform.readable;
  },
  pipeTo: function (destination, options) {
    if (!(destination instanceof WritableStream)) {
      return Promise.reject(new TypeError("Failed to execute 'pipeTo' on 'ReadableStream': parameter 1 is not of type 'WritableStream'."));
    }
    return stPipeTo(this, destination, options);
  },
  tee: function () {
    return stTee(this);
  },
  values: function (options) {
    return stReadableValues(this, options || {});
  }
});
defineProperty(ReadableStream.prototype, Symbol.asyncIterator, {
  value: function () { return stReadableValues(this, {}); },
  writable: true, configurable: true
});
ReadableStream.from = function (iterable) {
  if (iterable === null || iterable === undefined) throw new TypeError("Failed to execute 'from' on 'ReadableStream': The provided value is not an object.");
  var syncIt = typeof iterable[Symbol.iterator] === 'function';
  var asyncIt = typeof iterable[Symbol.asyncIterator] === 'function';
  if (!syncIt && !asyncIt) throw new TypeError("Failed to execute 'from' on 'ReadableStream': The provided value is not iterable.");
  var iterator = asyncIt ? iterable[Symbol.asyncIterator]() : iterable[Symbol.iterator]();
  return new ReadableStream({
    pull: function (controller) {
      return Promise.resolve(iterator.next()).then(function (res) {
        if (res.done) { controller.close(); return; }
        controller.enqueue(res.value);
      }, function (e) { controller.error(e); });
    },
    cancel: function (reason) {
      if (typeof iterator.return === 'function') return iterator.return(reason);
    }
  });
};

var ReadableStreamDefaultReader = iface('ReadableStreamDefaultReader', null);
mix(ReadableStreamDefaultReader.prototype, {
  get closed() {
    var r = this[ST_RR];
    if (!r) throw new TypeError('Illegal invocation');
    return r.closedPromise;
  },
  read: function () {
    var r = this[ST_RR];
    if (!r) return Promise.reject(new TypeError('Illegal invocation'));
    if (r.released) return Promise.reject(new TypeError("Failed to execute 'read' on 'ReadableStreamDefaultReader': Reader has been released"));
    var st = r.stream[ST_R];
    stMarkDisturbed(st);
    if (st.state === 'closed') return Promise.resolve({ value: undefined, done: true });
    if (st.state === 'errored') return Promise.reject(st.storedError);
    if (st.queue.length > 0) {
      var entry = st.queue.shift();
      st.queueSize -= entry.size;
      if (st.closeRequested && st.queue.length === 0) stReadableFinishClose(st);
      else stReadableCallPull(r.stream);
      return Promise.resolve({ value: entry.value, done: false });
    }
    var pair = stPair();
    r.pendingReads.push(pair);
    stReadableCallPull(r.stream);
    return pair.promise;
  },
  cancel: function (reason) {
    var r = this[ST_RR];
    if (!r) return Promise.reject(new TypeError('Illegal invocation'));
    if (r.released) return Promise.reject(new TypeError("Failed to execute 'cancel' on 'ReadableStreamDefaultReader': Reader has been released"));
    return stReadableCancel(r.stream, reason);
  },
  releaseLock: function () {
    var r = this[ST_RR];
    if (!r) throw new TypeError('Illegal invocation');
    if (r.pendingReads.length) throw new TypeError("Failed to execute 'releaseLock' on 'ReadableStreamDefaultReader': Cannot release a reader that has pending read requests");
    if (!r.released) {
      r.released = true;
      if (r.stream[ST_R].reader === this) r.stream[ST_R].reader = null;
      r.closedPromise = stQuiet(Promise.reject(new TypeError('Reader was released')));
    }
  }
});

function stByobDeliver(st, r, view, pair, chunk) {
  var bytes = stByteView(chunk);
  if (!bytes) {
    var err = new TypeError("Failed to execute 'read' on 'ReadableStreamBYOBReader': The stream chunk is not an ArrayBufferView.");
    stReadableError(st, err);
    pair.reject(err);
    return;
  }
  var take = Math.min(bytes.length, view.byteLength);
  if (take > 0) new Uint8Array(view.buffer, view.byteOffset, view.byteLength).set(bytes.subarray(0, take));
  if (take < bytes.length) {
    st.queue.unshift({ value: bytes.slice(take), size: 1 });
    st.queueSize += 1;
  }
  if (st.closeRequested && st.queue.length === 0) stReadableFinishClose(st);
  else stReadableCallPull(r.stream);
  pair.resolve({ value: new view.constructor(view.buffer, view.byteOffset, take), done: false });
}

function stByobReadNow(st, r, view, pair) {
  if (st.state === 'closed') { pair.resolve({ value: undefined, done: true }); return; }
  if (st.state === 'errored') { pair.reject(st.storedError); return; }
  if (st.queue.length === 0) {
    r.pendingReads.push({
      resolve: function (res) {
        if (res.done) { pair.resolve({ value: undefined, done: true }); return; }
        stByobDeliver(st, r, view, pair, res.value);
      },
      reject: function (err) { pair.reject(err); }
    });
    stReadableCallPull(r.stream);
    return;
  }
  var entry = st.queue.shift();
  st.queueSize -= entry.size;
  stByobDeliver(st, r, view, pair, entry.value);
}

var ReadableStreamBYOBReader = iface('ReadableStreamBYOBReader', null);
mix(ReadableStreamBYOBReader.prototype, {
  get closed() {
    var r = this[ST_RR];
    if (!r) throw new TypeError('Illegal invocation');
    return r.closedPromise;
  },
  read: function (view) {
    var r = this[ST_RR];
    if (!r) return Promise.reject(new TypeError('Illegal invocation'));
    if (r.released) return Promise.reject(new TypeError("Failed to execute 'read' on 'ReadableStreamBYOBReader': Reader has been released"));
    if (!ArrayBuffer.isView(view)) return Promise.reject(new TypeError("Failed to execute 'read' on 'ReadableStreamBYOBReader': parameter 1 is not of type 'ArrayBufferView'."));
    if (view.byteLength === 0) return Promise.reject(new TypeError("Failed to execute 'read' on 'ReadableStreamBYOBReader': The view must have a non-zero byte length."));
    var st = r.stream[ST_R];
    stMarkDisturbed(st);
    var pair = stPair();
    stByobReadNow(st, r, view, pair);
    return pair.promise;
  },
  cancel: function (reason) {
    var r = this[ST_RR];
    if (!r) return Promise.reject(new TypeError('Illegal invocation'));
    if (r.released) return Promise.reject(new TypeError("Failed to execute 'cancel' on 'ReadableStreamBYOBReader': Reader has been released"));
    return stReadableCancel(r.stream, reason);
  },
  releaseLock: function () {
    var r = this[ST_RR];
    if (!r) throw new TypeError('Illegal invocation');
    if (r.pendingReads.length) throw new TypeError("Failed to execute 'releaseLock' on 'ReadableStreamBYOBReader': Cannot release a reader that has pending read requests");
    if (!r.released) {
      r.released = true;
      if (r.stream[ST_R].reader === this) r.stream[ST_R].reader = null;
      r.closedPromise = stQuiet(Promise.reject(new TypeError('Reader was released')));
    }
  }
});

function stReadableValues(stream, options) {
  var reader = stream.getReader();
  var preventCancel = !!(options && options.preventCancel);
  var it = {
    next: function () {
      return reader.read().then(function (res) {
        return { value: res.value, done: res.done };
      });
    },
    return: function (value) {
      if (preventCancel) {
        try { reader.releaseLock(); } catch (e) { /* pending reads */ }
        return Promise.resolve({ value: value, done: true });
      }
      return reader.cancel(value).then(function () {
        return { value: value, done: true };
      });
    }
  };
  it[Symbol.asyncIterator] = function () { return this; };
  defineProperty(it, Symbol.toStringTag, { value: 'ReadableStream AsyncIterator', configurable: true });
  return it;
}

// ---------------------------------------------------------------- WritableStream

var WritableStreamDefaultController = iface('WritableStreamDefaultController', null);
mix(WritableStreamDefaultController.prototype, {
  error: function (err) {
    var c = this[ST_WC];
    if (!c) throw new TypeError('Illegal invocation');
    stWritableError(c.stream[ST_W], err);
  },
  get signal() {
    var c = this[ST_WC];
    if (!c) throw new TypeError('Illegal invocation');
    return c.signal;
  }
});

function stWritableError(st, err) {
  if (st.state === 'errored') return;
  st.state = 'errored';
  st.storedError = err;
  st.closed.reject(err);
}

function stWritableWrite(stream, chunk) {
  var st = stream[ST_W];
  if (st.state === 'closed') return Promise.reject(new TypeError("Failed to execute 'write' on 'WritableStreamDefaultWriter': The stream is closed"));
  if (st.state === 'errored') return Promise.reject(st.storedError);
  if (st.closing) return Promise.reject(new TypeError("Failed to execute 'write' on 'WritableStreamDefaultWriter': The stream is closing"));
  var op = st.writeChain.then(function () {
    if (st.state !== 'writable' || st.closing) {
      if (st.state === 'errored') throw st.storedError;
      throw new TypeError("Failed to execute 'write' on 'WritableStreamDefaultWriter': The stream is closed or closing");
    }
    if (typeof st.sink.write === 'function') {
      return st.sink.write(chunk, st.controller);
    }
  });
  st.writeChain = op.then(function () {}, function () {});
  return op.then(undefined, function (err) {
    stWritableError(st, err);
    throw err;
  });
}

function stWritableClose(stream) {
  var st = stream[ST_W];
  if (st.state === 'closed') return Promise.reject(new TypeError("Failed to execute 'close' on 'WritableStreamDefaultWriter': The stream is already closed"));
  if (st.state === 'errored') return Promise.reject(st.storedError);
  if (st.closing) return Promise.reject(new TypeError("Failed to execute 'close' on 'WritableStreamDefaultWriter': The stream is already closing"));
  st.closing = true;
  return st.writeChain.then(function () {
    if (st.state === 'errored') throw st.storedError;
    if (typeof st.sink.close === 'function') return st.sink.close();
  }).then(function () {
    if (st.state === 'writable') {
      st.state = 'closed';
      st.closed.resolve(undefined);
    }
  }, function (err) {
    stWritableError(st, err);
    throw err;
  });
}

function stWritableAbort(stream, reason) {
  var st = stream[ST_W];
  if (st.state === 'closed') return Promise.resolve(undefined);
  if (st.state === 'errored') return Promise.resolve(undefined);
  st.closing = true;
  var res;
  if (typeof st.sink.abort === 'function') {
    try {
      res = st.sink.abort(reason);
    } catch (e) {
      stWritableError(st, e);
      return Promise.reject(e);
    }
  }
  return Promise.resolve(res).then(function () {
    if (st.state === 'writable') {
      st.state = 'closed';
      st.closed.resolve(undefined);
    }
  }, function (e) {
    stWritableError(st, e);
    throw e;
  });
}

var WritableStream = iface('WritableStream', null, function WritableStream(underlyingSink, strategy) {
  if (!(this instanceof WritableStream)) throw new TypeError("Failed to construct 'WritableStream': Please use the 'new' operator.");
  if (underlyingSink === undefined || underlyingSink === null) underlyingSink = {};
  if (!stIsObject(underlyingSink)) throw new TypeError("Failed to construct 'WritableStream': The provided value is not of type 'UnderlyingSink'.");
  var st = {
    sink: underlyingSink,
    state: 'writable',
    storedError: undefined,
    writer: null,
    writeChain: Promise.resolve(),
    closing: false,
    closed: stPair(),
    controller: null
  };
  stQuiet(st.closed.promise);
  defineProperty(this, ST_W, { value: st });
  var ctrl = objCreate(WritableStreamDefaultController.prototype);
  var ac = typeof AbortController === 'function' ? new AbortController() : null;
  defineProperty(ctrl, ST_WC, { value: { stream: this, signal: ac ? ac.signal : undefined } });
  st.controller = ctrl;
  var startResult;
  if (typeof st.sink.start === 'function') {
    try {
      startResult = st.sink.start(ctrl);
    } catch (e) {
      stWritableError(st, e);
      return this;
    }
  }
  Promise.resolve(startResult).then(undefined, function (e) { stWritableError(st, e); });
});
mix(WritableStream.prototype, {
  get locked() { return !!(this[ST_W] && this[ST_W].writer); },
  abort: function (reason) {
    var st = stWritableState(this);
    if (st.writer) return Promise.reject(new TypeError("Failed to execute 'abort' on 'WritableStream': Cannot abort a locked stream"));
    return stWritableAbort(this, reason);
  },
  close: function () {
    var st = stWritableState(this);
    if (st.writer) return Promise.reject(new TypeError("Failed to execute 'close' on 'WritableStream': Cannot close a locked stream"));
    return stWritableClose(this);
  },
  getWriter: function () {
    var st = stWritableState(this);
    if (st.writer) throw new TypeError("Failed to execute 'getWriter' on 'WritableStream': WritableStream is locked");
    var writer = objCreate(WritableStreamDefaultWriter.prototype);
    defineProperty(writer, ST_WR, {
      value: { stream: this, closedPromise: st.closed.promise, readyPromise: Promise.resolve(undefined), released: false }
    });
    st.writer = writer;
    return writer;
  }
});

var WritableStreamDefaultWriter = iface('WritableStreamDefaultWriter', null);
mix(WritableStreamDefaultWriter.prototype, {
  get closed() {
    var w = this[ST_WR];
    if (!w) throw new TypeError('Illegal invocation');
    return w.closedPromise;
  },
  get ready() {
    var w = this[ST_WR];
    if (!w) throw new TypeError('Illegal invocation');
    var st = w.stream[ST_W];
    if (st.state === 'errored') return Promise.reject(st.storedError);
    return Promise.resolve(undefined);
  },
  get desiredSize() {
    var w = this[ST_WR];
    if (!w) throw new TypeError('Illegal invocation');
    var st = w.stream[ST_W];
    if (st.state === 'errored') return null;
    if (st.state === 'closed') return 0;
    return 1;
  },
  write: function (chunk) {
    var w = this[ST_WR];
    if (!w) return Promise.reject(new TypeError('Illegal invocation'));
    if (w.released) return Promise.reject(new TypeError("Failed to execute 'write' on 'WritableStreamDefaultWriter': Writer has been released"));
    return stWritableWrite(w.stream, chunk);
  },
  close: function () {
    var w = this[ST_WR];
    if (!w) return Promise.reject(new TypeError('Illegal invocation'));
    if (w.released) return Promise.reject(new TypeError("Failed to execute 'close' on 'WritableStreamDefaultWriter': Writer has been released"));
    return stWritableClose(w.stream);
  },
  abort: function (reason) {
    var w = this[ST_WR];
    if (!w) return Promise.reject(new TypeError('Illegal invocation'));
    if (w.released) return Promise.reject(new TypeError("Failed to execute 'abort' on 'WritableStreamDefaultWriter': Writer has been released"));
    return stWritableAbort(w.stream, reason);
  },
  releaseLock: function () {
    var w = this[ST_WR];
    if (!w) throw new TypeError('Illegal invocation');
    if (!w.released) {
      w.released = true;
      if (w.stream[ST_W].writer === this) w.stream[ST_W].writer = null;
      w.closedPromise = stQuiet(Promise.reject(new TypeError('Writer was released')));
    }
  }
});

// ---------------------------------------------------------------- TransformStream

var TransformStream = iface('TransformStream', null, function TransformStream(transformer, writableStrategy, readableStrategy) {
  if (!(this instanceof TransformStream)) throw new TypeError("Failed to construct 'TransformStream': Please use the 'new' operator.");
  if (transformer === undefined || transformer === null) transformer = {};
  if (!stIsObject(transformer)) throw new TypeError("Failed to construct 'TransformStream': The provided value is not of type 'Transformer'.");
  var readableController = null;
  var readableState = null;
  var readable = new ReadableStream({
    start: function (c) {
      readableController = c;
      readableState = c[ST_RC].stream[ST_R];
    },
    pull: function () {}
  }, readableStrategy);
  function fail(err) {
    if (readableState) stReadableError(readableState, err);
  }
  var writable = new WritableStream({
    start: function (c) {
      if (typeof transformer.start === 'function') return transformer.start(readableController);
    },
    write: function (chunk) {
      if (typeof transformer.transform === 'function') {
        var result;
        try {
          result = transformer.transform(chunk, readableController);
        } catch (e) {
          fail(e);
          throw e;
        }
        return Promise.resolve(result).then(undefined, function (e) {
          fail(e);
          throw e;
        });
      }
      readableController.enqueue(chunk);
    },
    close: function () {
      if (typeof transformer.flush === 'function') {
        var result;
        try {
          result = transformer.flush(readableController);
        } catch (e) {
          fail(e);
          throw e;
        }
        return Promise.resolve(result).then(function () {
          try { readableController.close(); } catch (e) { /* already closed */ }
        }, function (e) {
          fail(e);
          throw e;
        });
      }
      try { readableController.close(); } catch (e) { /* already closed */ }
    },
    abort: function (reason) {
      if (typeof transformer.abort === 'function') {
        var result;
        try {
          result = transformer.abort(reason);
        } catch (e) {
          fail(e);
          throw e;
        }
        return Promise.resolve(result).then(function () {
          fail(reason === undefined ? domErr('AbortError', 'The transform stream was aborted') : reason);
        }, function (e) {
          fail(e);
          throw e;
        });
      }
      fail(reason === undefined ? domErr('AbortError', 'The transform stream was aborted') : reason);
    }
  }, writableStrategy);
  defineProperty(this, ST_T, { value: { readable: readable, writable: writable } });
});
mix(TransformStream.prototype, {
  get readable() {
    var t = this[ST_T];
    if (!t) throw new TypeError('Illegal invocation');
    return t.readable;
  },
  get writable() {
    var t = this[ST_T];
    if (!t) throw new TypeError('Illegal invocation');
    return t.writable;
  }
});

// ---------------------------------------------------------------- pipeTo, tee

function stPipeTo(source, destination, options) {
  options = options || {};
  var reader;
  try {
    reader = source.getReader();
  } catch (e) {
    return Promise.reject(e);
  }
  var writer;
  try {
    writer = destination.getWriter();
  } catch (e) {
    try { reader.releaseLock(); } catch (x) { /* ignore */ }
    return Promise.reject(e);
  }
  var signal = options.signal;
  var settled = false;
  var abortHandler = null;
  function cleanup() {
    if (signal && abortHandler) {
      try { signal.removeEventListener('abort', abortHandler); } catch (e) { /* ignore */ }
    }
    try { reader.releaseLock(); } catch (e) { /* ignore */ }
    try { writer.releaseLock(); } catch (e) { /* ignore */ }
  }
  return new Promise(function (resolve, reject) {
    function finishResolve() {
      if (settled) return;
      settled = true;
      cleanup();
      resolve(undefined);
    }
    function finishReject(err, abortWriter, cancelReader) {
      if (settled) return;
      settled = true;
      if (cancelReader) reader.cancel(err).then(undefined, function () {});
      var aborted = abortWriter ? writer.abort(err) : Promise.resolve(undefined);
      aborted.then(function () {
        cleanup();
        reject(err);
      }, function () {
        cleanup();
        reject(err);
      });
    }
    if (signal && signal.aborted) {
      finishReject(signal.reason, true, true);
      return;
    }
    if (signal) {
      abortHandler = function () {
        finishReject(signal.reason, true, true);
      };
      signal.addEventListener('abort', abortHandler);
    }
    function pump() {
      if (settled) return;
      reader.read().then(function (res) {
        if (settled) return;
        if (res.done) {
          writer.close().then(finishResolve, function (e) {
            finishReject(e, false, false);
          });
          return;
        }
        writer.write(res.value).then(pump, function (e) {
          finishReject(e, true, true);
        });
      }, function (e) {
        finishReject(e, true, false);
      });
    }
    pump();
  });
}

function stTee(stream) {
  var reader = stream.getReader();
  var c1 = null, c2 = null;
  var reading = false, closed = false;
  var cancelled1 = false, cancelled2 = false, cancelReason;
  function maybeCancel() {
    if (cancelled1 && cancelled2 && !closed) {
      closed = true;
      reader.cancel(cancelReason).then(undefined, function () {});
    }
  }
  function pump() {
    if (reading || closed || !c1 || !c2) return;
    reading = true;
    reader.read().then(function (res) {
      reading = false;
      if (closed) return;
      if (res.done) {
        closed = true;
        try { c1.close(); } catch (e) { /* ignore */ }
        try { c2.close(); } catch (e) { /* ignore */ }
        return;
      }
      try { c1.enqueue(res.value); } catch (e) { /* branch closed */ }
      try { c2.enqueue(res.value); } catch (e) { /* branch closed */ }
    }, function (e) {
      reading = false;
      closed = true;
      try { c1.error(e); } catch (x) { /* ignore */ }
      try { c2.error(e); } catch (x) { /* ignore */ }
    });
  }
  var b1 = new ReadableStream({
    start: function (c) { c1 = c; },
    pull: function () { pump(); },
    cancel: function (reason) {
      cancelled1 = true;
      cancelReason = reason;
      maybeCancel();
    }
  });
  var b2 = new ReadableStream({
    start: function (c) { c2 = c; },
    pull: function () { pump(); },
    cancel: function (reason) {
      cancelled2 = true;
      cancelReason = reason;
      maybeCancel();
    }
  });
  return [b1, b2];
}

// ---------------------------------------------------------------- queuing strategies

var ByteLengthQueuingStrategy = iface('ByteLengthQueuingStrategy', null, function ByteLengthQueuingStrategy(init) {
  if (!(this instanceof ByteLengthQueuingStrategy)) throw new TypeError("Failed to construct 'ByteLengthQueuingStrategy': Please use the 'new' operator.");
  if (arguments.length < 1 || !stIsObject(init)) throw new TypeError("Failed to construct 'ByteLengthQueuingStrategy': 1 argument required.");
  var hwm = Number(init.highWaterMark);
  if (isNaN(hwm) || hwm < 0) throw new RangeError("Failed to construct 'ByteLengthQueuingStrategy': Invalid highWaterMark");
  defineProperty(this, 'highWaterMark', { value: hwm, enumerable: true });
});
mix(ByteLengthQueuingStrategy.prototype, {
  size: function (chunk) { return chunk && chunk.byteLength !== undefined ? chunk.byteLength : 0; }
});

var CountQueuingStrategy = iface('CountQueuingStrategy', null, function CountQueuingStrategy(init) {
  if (!(this instanceof CountQueuingStrategy)) throw new TypeError("Failed to construct 'CountQueuingStrategy': Please use the 'new' operator.");
  if (arguments.length < 1 || !stIsObject(init)) throw new TypeError("Failed to construct 'CountQueuingStrategy': 1 argument required.");
  var hwm = Number(init.highWaterMark);
  if (isNaN(hwm) || hwm < 0) throw new RangeError("Failed to construct 'CountQueuingStrategy': Invalid highWaterMark");
  defineProperty(this, 'highWaterMark', { value: hwm, enumerable: true });
});
mix(CountQueuingStrategy.prototype, {
  size: function () { return 1; }
});
// ---------------------------------------------------------------- encoding and compression streams

function stCompressionFormat(format) {
  var f = str(format).toLowerCase();
  if (f !== 'gzip' && f !== 'deflate' && f !== 'deflate-raw') {
    throw new TypeError("Failed to construct 'CompressionStream': Unsupported compression format: " + str(format));
  }
  return f;
}

function stCompressionPair(ctorName, format, op) {
  var f = stCompressionFormat(format);
  var chunks = [];
  var readableController = null;
  var readable = new ReadableStream({
    start: function (c) { readableController = c; }
  });
  var writable = new WritableStream({
    write: function (chunk) {
      var bytes = netBufferBytes(chunk);
      if (!bytes) throw new TypeError("Failed to execute 'write' on '" + ctorName + "': parameter is not of type 'BufferSource'.");
      chunks.push(new Uint8Array(bytes));
    },
    close: function () {
      var out = N.zlib(op, f, netConcat(chunks));
      if (!out) {
        readableController.error(domErr('TypeError', 'The compressed data is invalid.'));
        return;
      }
      readableController.enqueue(new Uint8Array(out));
      readableController.close();
    },
    abort: function (reason) {
      try { readableController.error(reason); } catch (e) { /* already closed */ }
    }
  });
  return { readable: readable, writable: writable };
}

var CompressionStream = iface('CompressionStream', null, function CompressionStream(format) {
  if (!(this instanceof CompressionStream)) throw new TypeError("Failed to construct 'CompressionStream': Please use the 'new' operator.");
  if (arguments.length < 1) throw new TypeError("Failed to construct 'CompressionStream': 1 argument required, but only 0 present.");
  defineProperty(this, ST_T, { value: stCompressionPair('CompressionStream', format, 'deflate') });
});
mix(CompressionStream.prototype, {
  get readable() { var t = this[ST_T]; if (!t) throw new TypeError('Illegal invocation'); return t.readable; },
  get writable() { var t = this[ST_T]; if (!t) throw new TypeError('Illegal invocation'); return t.writable; }
});

var DecompressionStream = iface('DecompressionStream', null, function DecompressionStream(format) {
  if (!(this instanceof DecompressionStream)) throw new TypeError("Failed to construct 'DecompressionStream': Please use the 'new' operator.");
  if (arguments.length < 1) throw new TypeError("Failed to construct 'DecompressionStream': 1 argument required, but only 0 present.");
  defineProperty(this, ST_T, { value: stCompressionPair('DecompressionStream', format, 'inflate') });
});
mix(DecompressionStream.prototype, {
  get readable() { var t = this[ST_T]; if (!t) throw new TypeError('Illegal invocation'); return t.readable; },
  get writable() { var t = this[ST_T]; if (!t) throw new TypeError('Illegal invocation'); return t.writable; }
});

var TextEncoderStream = iface('TextEncoderStream', null, function TextEncoderStream() {
  if (!(this instanceof TextEncoderStream)) throw new TypeError("Failed to construct 'TextEncoderStream': Please use the 'new' operator.");
  var enc = new TextEncoder();
  var ts = new TransformStream({
    transform: function (chunk, ctrl) {
      ctrl.enqueue(enc.encode(str(chunk)));
    }
  });
  defineProperty(this, ST_T, { value: { readable: ts.readable, writable: ts.writable } });
});
mix(TextEncoderStream.prototype, {
  get encoding() { return 'utf-8'; },
  get readable() { var t = this[ST_T]; if (!t) throw new TypeError('Illegal invocation'); return t.readable; },
  get writable() { var t = this[ST_T]; if (!t) throw new TypeError('Illegal invocation'); return t.writable; }
});

var TextDecoderStream = iface('TextDecoderStream', null, function TextDecoderStream(label, options) {
  if (!(this instanceof TextDecoderStream)) throw new TypeError("Failed to construct 'TextDecoderStream': Please use the 'new' operator.");
  var dec = new TextDecoder(label, options);
  var ts = new TransformStream({
    transform: function (chunk, ctrl) {
      var bytes = netBufferBytes(chunk);
      if (!bytes) throw new TypeError("Failed to execute 'transform' on 'TextDecoderStream': parameter 1 is not of type 'BufferSource'.");
      var text = dec.decode(bytes, { stream: true });
      if (text) ctrl.enqueue(text);
    },
    flush: function (ctrl) {
      var text = dec.decode();
      if (text) ctrl.enqueue(text);
    }
  });
  defineProperty(this, ST_T, { value: { readable: ts.readable, writable: ts.writable, dec: dec } });
});
mix(TextDecoderStream.prototype, {
  get encoding() { var t = this[ST_T]; if (!t) throw new TypeError('Illegal invocation'); return t.dec.encoding; },
  get fatal() { var t = this[ST_T]; if (!t) throw new TypeError('Illegal invocation'); return t.dec.fatal; },
  get ignoreBOM() { var t = this[ST_T]; if (!t) throw new TypeError('Illegal invocation'); return t.dec.ignoreBOM; },
  get readable() { var t = this[ST_T]; if (!t) throw new TypeError('Illegal invocation'); return t.readable; },
  get writable() { var t = this[ST_T]; if (!t) throw new TypeError('Illegal invocation'); return t.writable; }
});
