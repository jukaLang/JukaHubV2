// 90_host.js — the prelude's entry points for Go (__jhHost), deleted from the global once Go has them.
//
// webdom_runtime.go calls these in the order a browser goes through a page: boot → nextParserScript/
// execScript until null → ready('interactive') → nextDeferredScript/execScript until null →
// ready('domcontentloaded') → runTask/fetchDone/scriptLoaded until idle → ready('complete') → the loop again →
// serialize → stats. Each call is one task; goja runs its promise jobs before the call returns.

var hostErrors = [];
var hostTextBefore = 0;
var hostTextAfter = 0;

function hostNoteError(msg) {
  if (hostErrors.length < 10) hostErrors.push(str(msg).slice(0, 300));
}

// hostBusy is set while a host call runs and cleared when it returns normally. A call the watchdog
// interrupts never returns into the prelude — goja unwinds it without running finally blocks and drops the
// promise jobs it had queued — so the next call finds the flag still set and repairs what was left half-done.
var hostBusy = false;

// hostRecover undoes an interrupted call: re-entrancy flags on records, the event dispatch stack, the
// error-reporting depth, the custom-element construction state, the timer nesting level, and the two
// schedulers that ran on promise jobs (MutationObserver delivery, storage saves), which would otherwise
// never run again for the rest of the page.
function hostRecover() {
  flagsReset();
  eventsRecover();
  envReporting = 0;
  ceCreateDoc = null;
  ceUpgradeStack.length = 0;
  loopNesting = 0;
  loopChain = null;
  loopFrameChain = null;
  moRecover();
  stoRecover();
}

// hostEnter starts a host call. Every call also clears what only a running script may hold: currentScript
// and the document.write buffer.
function hostEnter() {
  if (hostBusy) hostRecover();
  hostBusy = true;
  if (mainDoc) mainDoc.cur = null;
  scrWrite = null;
}

function hostLeave(v) {
  hostBusy = false;
  return v;
}

var HOST_SKIP_TEXT = { script: 1, style: 1, noscript: 1, template: 1, head: 1, title: 1 };
var HOST_TEXT = /\S/;

// hostTextLength counts the visible text characters of the document, the measure of "did the scripts leave
// the page with content".
function hostTextLength(d) {
  var n = 0;
  if (!d) return 0;
  var r = d.f;
  while (r) {
    if (r.t === 1 && HOST_SKIP_TEXT[r.ln] === 1 && r.ns === 0) {
      r = nextSkipping(r, d);
      continue;
    }
    if (r.t === 3 && HOST_TEXT.test(r.x)) n += r.x.length;
    r = nextNode(r, d);
  }
  return n;
}

function hostNodeCount(d) {
  var n = 0;
  for (var r = d ? d.f : null; r; r = nextNode(r, d)) n++;
  return n;
}

// An unhandled promise rejection is reported on a task of its own, the way a browser waits until the
// microtask checkpoint is over. Go calls hostPromiseEvents after a call with goja's notifications:
// {op: 'reject'|'handle', promise, reason}. A handler attached before the task runs cancels the report;
// one attached after it fires rejectionhandled.
var hostRejections = [];

function hostDropRejection(entry) {
  var i = hostRejections.indexOf(entry);
  if (i >= 0) hostRejections.splice(i, 1);
}

function hostRejectionHandledTask(entry) {
  try {
    fireEvent(global, 'rejectionhandled', { promise: entry.p, reason: entry.reason, cancelable: false }, PromiseRejectionEvent);
  } catch (e) { /* nothing */ }
}

function hostRejectionTask(entry) {
  if (entry.handled) {
    hostDropRejection(entry);
    return;
  }
  entry.fired = true;
  var msg = envErrorText(entry.reason);
  try {
    var ev = fireEvent(global, 'unhandledrejection', {
      promise: entry.p, reason: entry.reason, cancelable: true
    }, PromiseRejectionEvent);
    if (!ev || !ev.defaultPrevented) {
      hostNoteError(msg);
      N.log('error', 'unhandled rejection: ' + msg);
    }
  } catch (e) {
    try { hostNoteError(msg); N.log('error', 'unhandled rejection: ' + msg); } catch (x) { /* nothing */ }
  }
}

function hostPromiseEvents(list) {
  try {
    for (var i = 0; i < list.length; i++) {
      var e = list[i];
      if (!e) continue;
      if (e.op === 'handle') {
        for (var j = 0; j < hostRejections.length; j++) {
          var h = hostRejections[j];
          if (h.p !== e.promise) continue;
          if (h.fired) {
            hostDropRejection(h);
            loopQueueTask((function (x) { return function () { hostRejectionHandledTask(x); }; })(h));
          } else {
            h.handled = true;
          }
          break;
        }
        continue;
      }
      if (hostRejections.length >= 256) {
        var drop = -1;
        for (var k = 0; k < hostRejections.length; k++) {
          var old = hostRejections[k];
          if (old.handled || old.fired) { drop = k; break; }
        }
        if (drop < 0) continue;
        hostRejections.splice(drop, 1);
      }
      var entry = { p: e.promise, reason: e.reason, handled: false, fired: false };
      hostRejections.push(entry);
      loopQueueTask((function (x) { return function () { hostRejectionTask(x); }; })(entry));
    }
  } catch (e) { /* nothing */ }
}

// Script-built buttons: elements that look interactive (a role=button div, an onclick handler, a
// tabindex) but are not a link or a form control the reader already draws. The serialisation marks
// them with data-jh-node="k"; a tap on one comes back through host.click(k) and runs the page's own
// click handler here, where the page's DOM and script state still live.
var hostClickNodes = [];
var hostClickSeq = 0;
var HOST_CLICK_ROLES = { button: 1, link: 1, tab: 1, menuitem: 1, menuitemcheckbox: 1, menuitemradio: 1, option: 1, checkbox: 1, radio: 1, switch: 1, treeitem: 1 };

function hostClickCandidate(r) {
  if (!r || r.t !== 1 || r.ns !== 0) return false;
  var ln = r.ln;
  // A link and the elements the reader already draws as text fields or buttons keep their own path.
  if (ln === 'a' && getAttrRaw(r, 'href') !== null) return false;
  if (ln === 'input' || ln === 'select' || ln === 'textarea' || ln === 'label' || ln === 'button' || ln === 'summary' || ln === 'option') return false;
  var role = asciiLower(stripWS(getAttrRaw(r, 'role') || ''));
  if (HOST_CLICK_ROLES[role] === 1) return true;
  if (getAttrRaw(r, 'onclick') !== null) return true;
  var ti = getAttrRaw(r, 'tabindex');
  if (ti !== null) {
    ti = stripWS(ti);
    if (ti !== '' && ti !== '-1') return true;
  }
  return false;
}

// hostNodeAttrs adds data-jh-node="k" to a clickable element and keeps the record so host.click(k)
// can click it. The same element keeps its id across serialisations of the page.
function hostNodeAttrs(r, attrs) {
  if (!hostClickCandidate(r)) return attrs;
  var id = r.jhNode;
  if (!id) {
    if (hostClickSeq >= 1024) return attrs;
    id = ++hostClickSeq;
    r.jhNode = id;
    hostClickNodes[id] = r;
  }
  return attrsWith(attrs, 'data-jh-node', String(id));
}

// hostClickNode clicks one marked element the way a mouse does: mousedown, mouseup, then clickElement
// (a bubbling click event plus the activation behaviour a browser gives a button or a link).
function hostClickNode(r) {
  if (!r || r.t !== 1) return false;
  try {
    var down = createEvent(MouseEvent, 'mousedown', { bubbles: true, cancelable: true, composed: true, view: global, detail: 1, button: 0, buttons: 1 });
    dispatchEvent(wrap(r), down);
    var up = createEvent(MouseEvent, 'mouseup', { bubbles: true, cancelable: true, composed: true, view: global, detail: 1, button: 0, buttons: 0 });
    dispatchEvent(wrap(r), up);
  } catch (e) { reportException(e); }
  try { clickElement(r); } catch (e) { reportException(e); return false; }
  return true;
}

function hostReady(state) {
  hostEnter();
  hostReadyStep(state);
  hostLeave();
}

function hostReadyStep(state) {
  var d = mainDoc;
  if (!d) return;
  if (state === 'interactive') {
    scrParsing = false;
    d.ready = 'interactive';
    fireEvent(wrap(d), 'readystatechange', {}, Event);
  } else if (state === 'domcontentloaded') {
    scrParsing = false;
    fireEvent(wrap(d), 'DOMContentLoaded', { bubbles: true }, Event);
    scrParsedLoads();
  } else if (state === 'complete') {
    // The timer, frame and skipped-time budgets start again here: what a page does at load is usually the
    // work the reader is waiting for, and an interval or poll that ran before it must not have spent it.
    loopResetBudgets();
    d.ready = 'complete';
    fireEvent(wrap(d), 'readystatechange', {}, Event);
    fireEvent(global, 'load', {}, Event);
    fireEvent(global, 'pageshow', { persisted: false }, PageTransitionEvent);
  }
}

defineProperty(global, '__jhHost', {
  configurable: true,
  value: {
    boot: function (treeJSON, url, configJSON) {
      hostEnter();
      var cfg = {};
      try { cfg = JSON.parse(str(configJSON || '{}')) || {}; } catch (e) { cfg = {}; }
      envApplyConfig(cfg);
      bootDocument(treeJSON, str(url));
      envSetDocURL(str(url));
      hostTextBefore = hostTextLength(mainDoc);
      scrBoot();
      return hostLeave(JSON.stringify({ scripts: scrPrefetch.scripts, modules: scrPrefetch.modules }));
    },
    nextParserScript: function () {
      hostEnter();
      return hostLeave(scrNextParser());
    },
    execScript: function (id, code, finalURL, errText) {
      hostEnter();
      scrExec(id, code, finalURL, errText);
      hostLeave();
    },
    nextDeferredScript: function () {
      hostEnter();
      return hostLeave(scrNextDeferred());
    },
    ready: hostReady,
    runTask: function (mayAdvance) {
      hostEnter();
      return hostLeave(loopRunTask(!!mayAdvance));
    },
    fetchDone: function (id, resp) {
      hostEnter();
      netFetchDone(id, resp);
      hostLeave();
    },
    scriptLoaded: function (id, code, finalURL, errText) {
      hostEnter();
      scrLoaded(id, code, finalURL, errText);
      hostLeave();
    },
    serialize: function () {
      hostEnter();
      hostTextAfter = hostTextLength(mainDoc);
      return hostLeave(serializeForRenderer(mainDoc));
    },
    click: function (id) {
      hostEnter();
      var ok = false;
      try {
        loopResetBudgets();
        ok = hostClickNode(hostClickNodes[id]);
      } catch (e) { reportException(e); }
      return hostLeave(ok);
    },
    stats: function () {
      return JSON.stringify({
        scripts: scrStats.run, scriptErrors: scrStats.failed, errors: hostErrors, timers: loopTimerRunsTotal,
        fetches: netStats.fetches, nodes: hostNodeCount(mainDoc), textBefore: hostTextBefore, textAfter: hostTextAfter
      });
    },
    promiseEvents: hostPromiseEvents
  }
});

if (testHooks) {
  testHooks.loop = { runTask: loopRunTask, hasWork: loopHasWork, now: loopNow };
  // breakState leaves what a watchdog interrupt leaves (goja skips finally blocks and drops promise jobs), so
  // a test can check that the next host call repairs it.
  testHooks.host = {
    recover: hostRecover,
    busy: function () { return hostBusy; },
    breakState: function () {
      hostBusy = true;
      moScheduled = true;
      envReporting = 1;
      loopNesting = 9;
      if (stoLocal) stoLocal[STO].pending = true;
    }
  };
  testHooks.env = { evalMedia: envEvalMedia, clone: envStructuredClone, parseURL: envParseURL };
  testHooks.scripts = { kind: scrKind, balanced: scrBalanced, stats: scrStats, modules: modRecords, resolve: modResolve };
}
