// 72_canvas.js — HTMLCanvasElement.getContext('2d') and CanvasRenderingContext2D.
//
// The drawing surface itself is Go (player/webcanvas.go): a canvas gets an id when getContext('2d') first
// succeeds, its bitmap lives in the script session, and every operation below serializes the state Go needs
// (current transform, style paint, line settings, alpha, path arguments) into a small native call. All style
// state, the transform matrix and the save() stack live here in JS; clipping masks and the path live in Go,
// with save()/restore() mirrored so the clip stack stays in step. Native calls are wrapped so a failure or an
// unsupported call never breaks the page's script.
//
// Canvas pixels reach the reader through 35_serialize.js: renderAttrs asks cvExportRecord for a PNG data URI
// and writes it as data-jh-canvas; webpage.go turns that <canvas> into an image block, so CSS sizing,
// clipping, opacity and stacking all come from the normal image path. A canvas the script never touched
// keeps its old placeholder box.

var CV_STATE = Symbol('jukahub.canvasState');
var CV_GRAD = Symbol('jukahub.canvasGradient');
var CV_PAT = Symbol('jukahub.canvasPattern');

function cvCall(id, op, payload) {
  try { return N.canvasOp(id, op, payload === undefined ? '' : payload); } catch (e) { return false; }
}

function cvNum(v) { var n = +v; return isFinite(n) ? n : NaN; }

function cvDim(r, name, def) {
  var v = getAttrRaw(r, name);
  if (v === null) return def;
  var n = parseHTMLInt(v);
  if (isNaN(n) || n < 0) return def;
  if (n > 2147483647) n = 2147483647;
  return n;
}

function cvClampAlpha(v) {
  var n = +v;
  if (!isFinite(n)) return 1;
  if (n < 0) return 0;
  if (n > 1) return 1;
  return n;
}

function cvResetStyle(st) {
  st.fillStyle = '#000000';
  st.strokeStyle = '#000000';
  st.lineWidth = 1;
  st.lineCap = 'butt';
  st.lineJoin = 'miter';
  st.miterLimit = 10;
  st.lineDash = [];
  st.dashOffset = 0;
  st.globalAlpha = 1;
  st.font = '10px sans-serif';
  st.textAlign = 'start';
  st.textBaseline = 'alphabetic';
  st.globalCompositeOperation = 'source-over';
  st.t = [1, 0, 0, 1, 0, 0];
  st.stack = [];
}

// cvSync keeps the Go bitmap's size in step with the element's current width/height attributes. A change
// resets the canvas (clears pixels and context state), as changing width/height does in a browser — whether
// it was set through the property or setAttribute.
function cvSync(st) {
  var r = st.rec;
  if (!r) return;
  var w = cvDim(r, 'width', 300), h = cvDim(r, 'height', 150);
  if (w !== st.w || h !== st.h) {
    st.w = w;
    st.h = h;
    try { N.canvasResize(st.id, w, h); } catch (e) { /* size stays as it was */ }
    cvResetStyle(st);
  }
}

function cvForceSize(st) {
  var r = st.rec;
  var w = cvDim(r, 'width', 300), h = cvDim(r, 'height', 150);
  st.w = w;
  st.h = h;
  try { N.canvasResize(st.id, w, h); } catch (e) { /* ignore */ }
  cvResetStyle(st);
}

function cvState(o) {
  var st = o[CV_STATE];
  if (!st) throw new TypeError('Illegal invocation');
  return st;
}

// ---------------------------------------------------------------- paint helpers

function cvMakeGrad(kind, x0, y0, x1, y1, r0, r1) {
  var g = objCreate(CanvasGradient.prototype);
  defineProperty(g, '_kind', { value: kind, writable: true, configurable: true });
  defineProperty(g, '_x0', { value: x0, writable: true, configurable: true });
  defineProperty(g, '_y0', { value: y0, writable: true, configurable: true });
  defineProperty(g, '_x1', { value: x1, writable: true, configurable: true });
  defineProperty(g, '_y1', { value: y1, writable: true, configurable: true });
  defineProperty(g, '_r0', { value: r0, writable: true, configurable: true });
  defineProperty(g, '_r1', { value: r1, writable: true, configurable: true });
  defineProperty(g, '_stops', { value: [], writable: true, configurable: true });
  defineProperty(g, CV_GRAD, { value: true });
  return g;
}

function cvGradPayload(g) {
  var stops = [];
  for (var i = 0; i < g._stops.length; i++) stops.push({ o: g._stops[i][0], c: g._stops[i][1] });
  if (g._kind === 'linear') {
    return { kind: 'linear', x0: g._x0, y0: g._y0, x1: g._x1, y1: g._y1, stops: stops };
  }
  return { kind: 'radial', x0: g._x0, y0: g._y0, r0: g._r0, x1: g._x1, y1: g._y1, r1: g._r1, stops: stops };
}

function cvPaint(v) {
  if (typeof v === 'string') return { color: v };
  if (v && v[CV_GRAD]) return { grad: cvGradPayload(v) };
  // Patterns and other unsupported paints draw nothing rather than failing.
  return { color: 'transparent' };
}

var CanvasGradient = iface('CanvasGradient');
mix(CanvasGradient.prototype, {
  addColorStop: function (offset, color) {
    var g = this;
    if (!g || !g[CV_GRAD]) throw new TypeError('Illegal invocation');
    var off = +offset;
    if (!isFinite(off) || off < 0 || off > 1) throw domErr('IndexSizeError', 'The color stop offset is out of range.');
    g._stops.push([off, str(color)]);
  }
});

var CanvasPattern = iface('CanvasPattern');
mix(CanvasPattern.prototype, {
  setTransform: function () {}
});

var Path2D = iface('Path2D', null, function Path2D() {});
mix(Path2D.prototype, {
  addPath: function () {}, closePath: function () {}, moveTo: function () {}, lineTo: function () {},
  bezierCurveTo: function () {}, quadraticCurveTo: function () {}, rect: function () {}, arc: function () {},
  arcTo: function () {}, ellipse: function () {}, roundRect: function () {}
});

var ImageData = iface('ImageData', null, function ImageData(a, b) {
  var w = 0, h = 0;
  if (a && typeof a === 'object') { w = +a.width || 0; h = +a.height || 0; }
  else { w = +a || 0; h = +b || 0; }
  w = Math.max(0, Math.min(4096, w | 0));
  h = Math.max(0, Math.min(4096, h | 0));
  if (w * h > 1048576) { w = 0; h = 0; }
  defineProperty(this, 'width', { value: w, writable: true, configurable: true, enumerable: true });
  defineProperty(this, 'height', { value: h, writable: true, configurable: true, enumerable: true });
  defineProperty(this, 'data', { value: new Uint8ClampedArray(w * h * 4), writable: true, configurable: true, enumerable: true });
});

// ---------------------------------------------------------------- the 2D context

var CanvasRenderingContext2D = iface('CanvasRenderingContext2D');

function cvProp(name, read, write) {
  defineProperty(CanvasRenderingContext2D.prototype, name, {
    get: function () { return read(cvState(this)); },
    set: function (v) { write(cvState(this), v); },
    enumerable: true, configurable: true
  });
}

cvProp('canvas', function (st) { return st.el; });
cvProp('fillStyle', function (st) { return st.fillStyle; }, function (st, v) {
  if (typeof v === 'string' || (v && v[CV_GRAD]) || (v && v[CV_PAT])) st.fillStyle = v;
});
cvProp('strokeStyle', function (st) { return st.strokeStyle; }, function (st, v) {
  if (typeof v === 'string' || (v && v[CV_GRAD]) || (v && v[CV_PAT])) st.strokeStyle = v;
});
cvProp('lineWidth', function (st) { return st.lineWidth; }, function (st, v) {
  var n = +v;
  if (isFinite(n) && n > 0) st.lineWidth = n;
});
cvProp('lineCap', function (st) { return st.lineCap; }, function (st, v) {
  var s = asciiLower(str(v));
  if (s === 'butt' || s === 'round' || s === 'square') st.lineCap = s;
});
cvProp('lineJoin', function (st) { return st.lineJoin; }, function (st, v) {
  var s = asciiLower(str(v));
  if (s === 'miter' || s === 'round' || s === 'bevel') st.lineJoin = s;
});
cvProp('miterLimit', function (st) { return st.miterLimit; }, function (st, v) {
  var n = +v;
  if (isFinite(n) && n > 0) st.miterLimit = n;
});
cvProp('globalAlpha', function (st) { return st.globalAlpha; }, function (st, v) {
  var n = +v;
  if (isFinite(n)) st.globalAlpha = n < 0 ? 0 : (n > 1 ? 1 : n);
});
cvProp('font', function (st) { return st.font; }, function (st, v) {
  if (v !== null && v !== undefined) {
    var s = str(v);
    if (s) st.font = s;
  }
});
cvProp('textAlign', function (st) { return st.textAlign; }, function (st, v) {
  var s = asciiLower(str(v));
  if (s === 'left' || s === 'right' || s === 'center' || s === 'start' || s === 'end') st.textAlign = s;
});
cvProp('textBaseline', function (st) { return st.textBaseline; }, function (st, v) {
  var s = asciiLower(str(v));
  if (s === 'top' || s === 'hanging' || s === 'middle' || s === 'alphabetic' || s === 'ideographic' || s === 'bottom') st.textBaseline = s;
});
cvProp('globalCompositeOperation', function (st) { return st.globalCompositeOperation; }, function (st, v) {
  if (typeof v === 'string') st.globalCompositeOperation = str(v);
});
cvProp('direction', function (st) { return st.dir || 'ltr'; }, function (st, v) {
  var s = asciiLower(str(v));
  if (s === 'ltr' || s === 'rtl') st.dir = s;
});
cvProp('lineDashOffset', function (st) { return st.dashOffset || 0; }, function (st, v) {
  var n = +v;
  if (isFinite(n)) st.dashOffset = n;
});

function cvPathOp(st, op, args) {
  cvSync(st);
  cvCall(st.id, op, JSON.stringify({ t: st.t, a: args }));
}

function cvMul(m, a, b, c, d, e, f) {
  return [
    m[0] * a + m[2] * b,
    m[1] * a + m[3] * b,
    m[0] * c + m[2] * d,
    m[1] * c + m[3] * d,
    m[0] * e + m[2] * f + m[4],
    m[1] * e + m[3] * f + m[5]
  ];
}

function cvSvgRule(rule) {
  if (rule === 'evenodd') return 'evenodd';
  if (rule === 'nonzero') return 'nonzero';
  return 'nonzero';
}

mix(CanvasRenderingContext2D.prototype, {
  // ---- state
  save: function () {
    var st = cvState(this);
    cvSync(st);
    st.stack.push({
      fillStyle: st.fillStyle, strokeStyle: st.strokeStyle, lineWidth: st.lineWidth,
      lineCap: st.lineCap, lineJoin: st.lineJoin, miterLimit: st.miterLimit,
      lineDash: st.lineDash.slice(), dashOffset: st.dashOffset,
      globalAlpha: st.globalAlpha, font: st.font, textAlign: st.textAlign,
      textBaseline: st.textBaseline, globalCompositeOperation: st.globalCompositeOperation,
      t: st.t.slice()
    });
    cvCall(st.id, 'save', '');
  },
  restore: function () {
    var st = cvState(this);
    var s = st.stack.pop();
    if (!s) return;
    st.fillStyle = s.fillStyle; st.strokeStyle = s.strokeStyle; st.lineWidth = s.lineWidth;
    st.lineCap = s.lineCap; st.lineJoin = s.lineJoin; st.miterLimit = s.miterLimit;
    st.lineDash = s.lineDash; st.dashOffset = s.dashOffset;
    st.globalAlpha = s.globalAlpha; st.font = s.font; st.textAlign = s.textAlign;
    st.textBaseline = s.textBaseline; st.globalCompositeOperation = s.globalCompositeOperation;
    st.t = s.t;
    cvCall(st.id, 'restore', '');
    cvSync(st);
  },
  reset: function () {
    var st = cvState(this);
    try { N.canvasResize(st.id, st.w, st.h); } catch (e) { /* ignore */ }
    cvResetStyle(st);
  },

  // ---- transforms
  translate: function (x, y) {
    var st = cvState(this);
    x = cvNum(x); y = cvNum(y);
    if (isNaN(x) || isNaN(y)) return;
    st.t = cvMul(st.t, 1, 0, 0, 1, x, y);
  },
  scale: function (x, y) {
    var st = cvState(this);
    x = cvNum(x); y = cvNum(y);
    if (isNaN(x) || isNaN(y)) return;
    st.t = cvMul(st.t, x, 0, 0, y, 0, 0);
  },
  rotate: function (angle) {
    var st = cvState(this);
    var a = cvNum(angle);
    if (isNaN(a)) return;
    var c = Math.cos(a), s = Math.sin(a);
    st.t = cvMul(st.t, c, s, -s, c, 0, 0);
  },
  transform: function (a, b, c, d, e, f) {
    var st = cvState(this);
    a = cvNum(a); b = cvNum(b); c = cvNum(c); d = cvNum(d); e = cvNum(e); f = cvNum(f);
    if (isNaN(a) || isNaN(b) || isNaN(c) || isNaN(d) || isNaN(e) || isNaN(f)) return;
    st.t = cvMul(st.t, a, b, c, d, e, f);
  },
  setTransform: function (a, b, c, d, e, f) {
    var st = cvState(this);
    if (a && typeof a === 'object') {
      var m = a;
      a = m.a; b = m.b; c = m.c; d = m.d; e = m.e; f = m.f;
    }
    if (a === undefined) { st.t = [1, 0, 0, 1, 0, 0]; return; }
    a = cvNum(a); b = cvNum(b); c = cvNum(c); d = cvNum(d); e = cvNum(e); f = cvNum(f);
    if (isNaN(a) || isNaN(b) || isNaN(c) || isNaN(d) || isNaN(e) || isNaN(f)) return;
    st.t = [a, b, c, d, e, f];
  },
  resetTransform: function () {
    var st = cvState(this);
    st.t = [1, 0, 0, 1, 0, 0];
  },
  getTransform: function () {
    var st = cvState(this);
    return { a: st.t[0], b: st.t[1], c: st.t[2], d: st.t[3], e: st.t[4], f: st.t[5], is2D: true };
  },

  // ---- path construction
  beginPath: function () {
    var st = cvState(this);
    cvPathOp(st, 'beginPath', []);
  },
  closePath: function () {
    var st = cvState(this);
    cvPathOp(st, 'closePath', []);
  },
  moveTo: function (x, y) {
    var st = cvState(this);
    x = cvNum(x); y = cvNum(y);
    if (isNaN(x) || isNaN(y)) return;
    cvPathOp(st, 'moveTo', [x, y]);
  },
  lineTo: function (x, y) {
    var st = cvState(this);
    x = cvNum(x); y = cvNum(y);
    if (isNaN(x) || isNaN(y)) return;
    cvPathOp(st, 'lineTo', [x, y]);
  },
  quadraticCurveTo: function (cpx, cpy, x, y) {
    var st = cvState(this);
    cpx = cvNum(cpx); cpy = cvNum(cpy); x = cvNum(x); y = cvNum(y);
    if (isNaN(cpx) || isNaN(cpy) || isNaN(x) || isNaN(y)) return;
    cvPathOp(st, 'quadraticCurveTo', [cpx, cpy, x, y]);
  },
  bezierCurveTo: function (c1x, c1y, c2x, c2y, x, y) {
    var st = cvState(this);
    c1x = cvNum(c1x); c1y = cvNum(c1y); c2x = cvNum(c2x); c2y = cvNum(c2y); x = cvNum(x); y = cvNum(y);
    if (isNaN(c1x) || isNaN(c1y) || isNaN(c2x) || isNaN(c2y) || isNaN(x) || isNaN(y)) return;
    cvPathOp(st, 'bezierCurveTo', [c1x, c1y, c2x, c2y, x, y]);
  },
  rect: function (x, y, w, h) {
    var st = cvState(this);
    x = cvNum(x); y = cvNum(y); w = cvNum(w); h = cvNum(h);
    if (isNaN(x) || isNaN(y) || isNaN(w) || isNaN(h)) return;
    cvPathOp(st, 'rect', [x, y, w, h]);
  },
  roundRect: function (x, y, w, h, r) {
    var st = cvState(this);
    x = cvNum(x); y = cvNum(y); w = cvNum(w); h = cvNum(h);
    if (isNaN(x) || isNaN(y) || isNaN(w) || isNaN(h)) return;
    var rad = 0;
    if (typeof r === 'number') rad = r;
    else if (r && typeof r === 'object') {
      if (typeof r.x === 'number') rad = Math.min(r.x, typeof r.y === 'number' ? r.y : r.x);
      else if (r.length > 0) rad = +r[0] || 0;
    }
    if (!isFinite(rad) || rad < 0) rad = 0;
    cvPathOp(st, 'roundRect', [x, y, w, h, rad]);
  },
  arc: function (x, y, r, a0, a1, ccw) {
    var st = cvState(this);
    x = cvNum(x); y = cvNum(y); r = cvNum(r); a0 = cvNum(a0); a1 = cvNum(a1);
    if (isNaN(x) || isNaN(y) || isNaN(r) || isNaN(a0) || isNaN(a1)) return;
    if (r < 0) return;
    cvPathOp(st, 'arc', [x, y, r, a0, a1, ccw ? 1 : 0]);
  },
  arcTo: function (x1, y1, x2, y2, r) {
    var st = cvState(this);
    x1 = cvNum(x1); y1 = cvNum(y1); x2 = cvNum(x2); y2 = cvNum(y2); r = cvNum(r);
    if (isNaN(x1) || isNaN(y1) || isNaN(x2) || isNaN(y2) || isNaN(r)) return;
    if (r < 0) return;
    cvPathOp(st, 'arcTo', [x1, y1, x2, y2, r]);
  },
  ellipse: function (x, y, rx, ry, rot, a0, a1, ccw) {
    var st = cvState(this);
    x = cvNum(x); y = cvNum(y); rx = cvNum(rx); ry = cvNum(ry);
    rot = rot === undefined ? 0 : cvNum(rot);
    a0 = cvNum(a0); a1 = cvNum(a1);
    if (isNaN(x) || isNaN(y) || isNaN(rx) || isNaN(ry) || isNaN(rot) || isNaN(a0) || isNaN(a1)) return;
    if (rx < 0 || ry < 0) return;
    cvPathOp(st, 'ellipse', [x, y, rx, ry, rot, a0, a1, ccw ? 1 : 0]);
  },

  // ---- drawing
  fill: function (rule) {
    var st = cvState(this);
    if (rule && typeof rule === 'object') rule = rule._rule;
    cvSync(st);
    cvCall(st.id, 'fill', JSON.stringify({
      t: st.t, paint: cvPaint(st.fillStyle), alpha: st.globalAlpha, rule: cvSvgRule(rule)
    }));
  },
  stroke: function (path) {
    var st = cvState(this);
    cvSync(st);
    cvCall(st.id, 'stroke', JSON.stringify({
      t: st.t, paint: cvPaint(st.strokeStyle), alpha: st.globalAlpha,
      lw: st.lineWidth, cap: st.lineCap, join: st.lineJoin, ml: st.miterLimit,
      dash: st.lineDash, do: st.dashOffset
    }));
  },
  clip: function (rule) {
    var st = cvState(this);
    if (rule && typeof rule === 'object') return;
    cvSync(st);
    cvCall(st.id, 'clip', JSON.stringify({ t: st.t, rule: cvSvgRule(rule) }));
  },
  fillRect: function (x, y, w, h) {
    var st = cvState(this);
    x = cvNum(x); y = cvNum(y); w = cvNum(w); h = cvNum(h);
    if (isNaN(x) || isNaN(y) || isNaN(w) || isNaN(h)) return;
    cvSync(st);
    cvCall(st.id, 'fillRect', JSON.stringify({
      t: st.t, a: [x, y, w, h], paint: cvPaint(st.fillStyle), alpha: st.globalAlpha
    }));
  },
  strokeRect: function (x, y, w, h) {
    var st = cvState(this);
    x = cvNum(x); y = cvNum(y); w = cvNum(w); h = cvNum(h);
    if (isNaN(x) || isNaN(y) || isNaN(w) || isNaN(h)) return;
    cvSync(st);
    cvCall(st.id, 'strokeRect', JSON.stringify({
      t: st.t, a: [x, y, w, h], paint: cvPaint(st.strokeStyle), alpha: st.globalAlpha,
      lw: st.lineWidth, cap: st.lineCap, join: st.lineJoin, ml: st.miterLimit,
      dash: st.lineDash, do: st.dashOffset
    }));
  },
  clearRect: function (x, y, w, h) {
    var st = cvState(this);
    x = cvNum(x); y = cvNum(y); w = cvNum(w); h = cvNum(h);
    if (isNaN(x) || isNaN(y) || isNaN(w) || isNaN(h)) return;
    cvSync(st);
    cvCall(st.id, 'clearRect', JSON.stringify({ t: st.t, a: [x, y, w, h] }));
  },
  fillText: function (text, x, y, maxWidth) {
    var st = cvState(this);
    x = cvNum(x); y = cvNum(y);
    if (isNaN(x) || isNaN(y)) return;
    cvSync(st);
    cvCall(st.id, 'fillText', JSON.stringify({
      t: st.t, a: [x, y], text: str(text), font: st.font, align: st.textAlign, baseline: st.textBaseline,
      paint: cvPaint(st.fillStyle), alpha: st.globalAlpha
    }));
  },
  strokeText: function (text, x, y, maxWidth) {
    var st = cvState(this);
    x = cvNum(x); y = cvNum(y);
    if (isNaN(x) || isNaN(y)) return;
    cvSync(st);
    cvCall(st.id, 'strokeText', JSON.stringify({
      t: st.t, a: [x, y], text: str(text), font: st.font, align: st.textAlign, baseline: st.textBaseline,
      paint: cvPaint(st.strokeStyle), alpha: st.globalAlpha,
      lw: st.lineWidth, cap: st.lineCap, join: st.lineJoin, ml: st.miterLimit
    }));
  },
  measureText: function (text) {
    var st = cvState(this);
    var width = 0;
    try { width = +N.canvasMeasure(st.id, st.font, str(text)) || 0; } catch (e) { width = 0; }
    return {
      width: width,
      actualBoundingBoxLeft: 0, actualBoundingBoxRight: width,
      actualBoundingBoxAscent: 0, actualBoundingBoxDescent: 0,
      fontBoundingBoxAscent: 0, fontBoundingBoxDescent: 0,
      emHeightAscent: 0, emHeightDescent: 0,
      hangingBaseline: 0, alphabeticBaseline: 0, ideographicBaseline: 0
    };
  },
  createLinearGradient: function (x0, y0, x1, y1) {
    x0 = cvNum(x0); y0 = cvNum(y0); x1 = cvNum(x1); y1 = cvNum(y1);
    if (isNaN(x0) || isNaN(y0) || isNaN(x1) || isNaN(y1)) return cvMakeGrad('linear', 0, 0, 0, 0, 0, 0);
    return cvMakeGrad('linear', x0, y0, x1, y1, 0, 0);
  },
  createRadialGradient: function (x0, y0, r0, x1, y1, r1) {
    x0 = cvNum(x0); y0 = cvNum(y0); r0 = cvNum(r0); x1 = cvNum(x1); y1 = cvNum(y1); r1 = cvNum(r1);
    if (isNaN(x0) || isNaN(y0) || isNaN(r0) || isNaN(x1) || isNaN(y1) || isNaN(r1) || r0 < 0 || r1 < 0) {
      return cvMakeGrad('radial', 0, 0, 0, 0, 0, 0);
    }
    return cvMakeGrad('radial', x0, y0, x1, y1, r0, r1);
  },
  createConicGradient: function (a, x, y) {
    var g = cvMakeGrad('conic', +x || 0, +y || 0, 0, 0, 0, 0);
    g._kind = 'conic';
    return g;
  },
  createPattern: function () {
    var p = objCreate(CanvasPattern.prototype);
    defineProperty(p, CV_PAT, { value: true });
    return p;
  },

  // ---- images
  drawImage: function (image) {
    var st = cvState(this);
    cvSync(st);
    var src = cvImageSource(image);
    if (!src) return;
    var n = arguments.length - 1;
    if (n !== 2 && n !== 4 && n !== 8) return;
    var a = [];
    for (var i = 1; i <= n; i++) {
      var v = cvNum(arguments[i]);
      if (isNaN(v)) return;
      a.push(v);
    }
    var payload = { t: st.t, a: a, alpha: st.globalAlpha, region: n };
    if (src.id) payload.src = src.id; else payload.url = src.url;
    cvCall(st.id, 'drawImage', JSON.stringify(payload));
  },

  // ---- unsupported / stubbed surface: never throws, so page scripts keep going
  setLineDash: function (segments) {
    var st = cvState(this);
    if (segments === null || segments === undefined || typeof segments !== 'object') {
      throw new TypeError("Failed to execute 'setLineDash': segments must be a sequence of numbers");
    }
    var n = +segments.length;
    if (!isFinite(n) || n < 0) n = 0;
    if (n > 64) n = 64;
    var out = [];
    for (var i = 0; i < n; i++) {
      var v = cvNum(segments[i]);
      if (isNaN(v) || v < 0) {
        throw new TypeError("Failed to execute 'setLineDash': segments must be non-negative finite numbers");
      }
      out.push(v);
    }
    if (out.length % 2 === 1) out = out.concat(out);
    st.lineDash = out;
  },
  getLineDash: function () {
    return cvState(this).lineDash.slice();
  },
  isPointInPath: function () { return false; },
  isPointInStroke: function () { return false; },
  getImageData: function (sx, sy, sw, sh) {
    sw = Math.max(0, Math.min(4096, (+sw | 0)));
    sh = Math.max(0, Math.min(4096, (+sh | 0)));
    if (sw * sh > 1048576) { sw = 0; sh = 0; }
    return { width: sw, height: sh, data: new Uint8ClampedArray(sw * sh * 4) };
  },
  putImageData: function () {},
  createImageData: function (w, h) {
    if (w && typeof w === 'object') { h = w.height; w = w.width; }
    return new ImageData(w, h);
  },
  drawFocusIfNeeded: function () {},
  scrollPathIntoView: function () {}
});

// cvImageSource turns whatever drawImage was handed into either another canvas's id or a URL the Go
// image loader can fetch (data: URIs decode directly; http(s) goes through the session's network rules).
function cvImageSource(img) {
  if (!img || typeof img !== 'object') return null;
  var r = null;
  try { r = elementOf(img); } catch (e) { r = null; }
  if (!r) return null;
  if (r.t !== 1) return null;
  if (r.ns === 0 && r.ln === 'canvas') {
    if (r.jhId && r.jhOn) {
      if (r.jhState) cvSync(r.jhState);
      return { id: r.jhId };
    }
    return null;
  }
  if (r.ns === 0 && r.ln === 'img') {
    var v = getAttrRaw(r, 'src');
    if (v === null) return null;
    if (stripWS(v) === '') return null;
    var u = resolveURL(r.d, v) || v;
    return { url: u };
  }
  return null;
}

// ---------------------------------------------------------------- HTMLCanvasElement wiring

function cvGetContext(el, r, type) {
  if (type !== '2d') return null;
  if (r.jhCtx) {
    cvSync(r.jhState);
    return r.jhCtx;
  }
  var w = cvDim(r, 'width', 300), h = cvDim(r, 'height', 150);
  var id = 0;
  try { id = +N.canvasCreate(w, h) || 0; } catch (e) { id = 0; }
  if (!id) return null;
  var st = {
    id: id, rec: r, el: el, w: w, h: h, stack: []
  };
  cvResetStyle(st);
  var ctx = objCreate(CanvasRenderingContext2D.prototype);
  defineProperty(ctx, CV_STATE, { value: st });
  r.jhId = id;
  r.jhOn = true;
  r.jhState = st;
  r.jhCtx = ctx;
  return ctx;
}

// cvExportRecord is what 35_serialize.js calls for a <canvas>: the current bitmap as a PNG data URI, or ''
// when the script never got a 2D context (the canvas then keeps its old placeholder box).
function cvExportRecord(r) {
  if (!r || !r.jhOn || !r.jhId) return '';
  if (r.jhState) cvSync(r.jhState);
  var uri = '';
  try { uri = N.canvasExport(r.jhId, 'image/png'); } catch (e) { uri = ''; }
  return typeof uri === 'string' ? uri : '';
}

function cvBlobBytes(uri) {
  var comma = uri.indexOf(',');
  if (comma < 0) return null;
  var s = null;
  try { s = N.atob(uri.slice(comma + 1)); } catch (e) { s = null; }
  if (s === null || s === undefined) return null;
  var out = new Uint8Array(s.length);
  for (var i = 0; i < s.length; i++) out[i] = s.charCodeAt(i) & 255;
  return out;
}

function cvDimensionProp(name, def) {
  defineProperty(HTMLCanvasElement.prototype, name, {
    get: function () { return cvDim(R(this), name, def); },
    set: function (v) {
      var r = R(this);
      var n = Number(v);
      if (!isFinite(n) || n < 0) n = 0;
      n = Math.floor(n);
      if (n > 2147483647) n = 2147483647;
      setAttrRaw(r, name, String(n));
      if (r.jhCtx && r.jhState) cvForceSize(r.jhState);
    },
    enumerable: true, configurable: true
  });
}
if (typeof HTMLCanvasElement !== 'undefined') {
  cvDimensionProp('width', 300);
  cvDimensionProp('height', 150);
  mix(HTMLCanvasElement.prototype, {
    getContext: function (type) {
      var r = R(this);
      return cvGetContext(this, r, asciiLower(str(type || '')));
    },
    toDataURL: function () {
      var r = R(this);
      var uri = cvExportRecord(r);
      return uri || 'data:,';
    },
    toBlob: function (cb, type) {
      var r = R(this);
      var uri = cvExportRecord(r);
      var bytes = uri ? cvBlobBytes(uri) : null;
      var blob = null;
      if (bytes && typeof Blob === 'function') {
        try { blob = new Blob([bytes], { type: 'image/png' }); } catch (e) { blob = null; }
      }
      if (typeof cb === 'function') {
        var deliver = function () { cb(blob); };
        if (hooks && typeof hooks.queueTask === 'function') hooks.queueTask(deliver);
        else deliver();
      }
    },
    transferControlToOffscreen: function () {
      throw domErr('InvalidStateError', 'OffscreenCanvas is not supported.');
    },
    captureStream: function () {
      throw domErr('NotSupportedError', 'Canvas capture is not supported.');
    }
  });
}
