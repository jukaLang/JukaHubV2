// Smoke and security tests for the static web builder. Runs the real
// index.html and scripts inside jsdom with network access blocked.
import { test, before, after } from 'node:test';
import assert from 'node:assert/strict';
import { webcrypto } from 'node:crypto';
import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { JSDOM, VirtualConsole, requestInterceptor } from 'jsdom';

const root = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '../..');

// The page is served from http://localhost/ (so localStorage works) but its
// files are read from the repo; the builder loads nothing from elsewhere, and
// anything off-origin would get an empty reply so the suite stays offline-safe.
const ORIGIN = 'http://localhost/';
const MIME = { '.js': 'application/javascript', '.css': 'text/css', '.json': 'application/json', '.html': 'text/html', '.png': 'image/png', '.jpg': 'image/jpeg' };

// jsdom 27+ replaced the ResourceLoader class with request interceptors: the
// callback returns a synthetic Response, or undefined to let the request go to
// the network. Nothing may reach the network here, so every unknown URL gets an
// empty reply.
const localOnly = requestInterceptor(async request => {
  const url = request.url;
  if (url.startsWith(ORIGIN)) {
    const rel = decodeURIComponent(url.slice(ORIGIN.length).split(/[?#]/)[0]) || 'index.html';
    const file = path.join(root, rel);
    if (file.startsWith(root) && fs.existsSync(file) && fs.statSync(file).isFile()) {
      const type = MIME[path.extname(file).toLowerCase()] || 'application/octet-stream';
      return new Response(fs.readFileSync(file), { headers: { 'Content-Type': type } });
    }
    return new Response('', { status: 404 });
  }
  // Off-origin: nothing should ask, and an empty reply keeps the suite offline.
  return new Response('', { headers: { 'Content-Type': 'text/css' } });
});

let dom;

// Drive the in-app ask/confirm dialog the way a person does: type into the field
// (when there is one), then press the confirming or cancelling button and let
// the awaited promise settle.
async function answerAskDialog(window, { value, confirm = true } = {}) {
  const doc = window.document;
  if (value !== undefined) {
    const input = doc.getElementById('askInput');
    input.value = value;
    input.dispatchEvent(new window.Event('input', { bubbles: true }));
  }
  doc.getElementById(confirm ? 'askConfirm' : 'askCancel').click();
  await new Promise(resolve => setTimeout(resolve, 0));
}

const pageErrors = [];
// builder-icons.js warns once per icon name it does not draw.
const iconWarnings = [];

before(async () => {
  const virtualConsole = new VirtualConsole();
  virtualConsole.on('jsdomError', err => pageErrors.push(err));
  virtualConsole.on('warn', (...args) => {
    const text = args.map(String).join(' ');
    if (text.startsWith('builder-icons:')) iconWarnings.push(text);
  });
  dom = await JSDOM.fromFile(path.join(root, 'index.html'), {
    url: ORIGIN,
    runScripts: 'dangerously',
    resources: { interceptors: [localOnly] },
    pretendToBeVisual: true,
    virtualConsole,
    beforeParse(window) {
      // The live builder signs its requests with WebCrypto; jsdom has no
      // subtle crypto, so give it Node's implementation.
      Object.defineProperty(window, 'crypto', { value: webcrypto, configurable: true });
      window.localStorage.setItem('jukahub-ai-key', 'old-test-key');
      window.localStorage.setItem('jukahub-ai-provider', 'openai');
      window.matchMedia ||= () => ({ matches: false, addEventListener() {}, removeEventListener() {}, addListener() {}, removeListener() {} });
      window.ResizeObserver ||= class { observe() {} unobserve() {} disconnect() {} };
      window.IntersectionObserver ||= class { observe() {} unobserve() {} disconnect() {} };
      window.HTMLElement.prototype.scrollIntoView ||= function () {};
      window.HTMLCanvasElement.prototype.getContext = () => null;
      // jsdom has no fetch: serve repo files, refuse everything else.
      window.fetch ||= async url => {
        const full = new URL(String(url), ORIGIN).href;
        const file = full.startsWith(ORIGIN) ? path.join(root, decodeURIComponent(full.slice(ORIGIN.length).split(/[?#]/)[0])) : '';
        if (!file || !file.startsWith(root) || !fs.existsSync(file)) return { ok: false, status: 404, statusText: 'Not Found', json: async () => ({}), text: async () => '' };
        const text = fs.readFileSync(file, 'utf8');
        return { ok: true, status: 200, statusText: 'OK', json: async () => JSON.parse(text), text: async () => text };
      };
      window.URL.createObjectURL ||= () => 'blob:test';
      window.URL.revokeObjectURL ||= () => {};
    },
  });
  // Let load handlers and DOMContentLoaded work finish.
  if (dom.window.document.readyState !== 'complete') {
    await Promise.race([
      new Promise(resolve => dom.window.addEventListener('load', resolve)),
      new Promise(resolve => setTimeout(resolve, 5000)),
    ]);
  }
  await new Promise(resolve => setTimeout(resolve, 100));
});

// The builder keeps timers running (clock, autosave); close the window so the
// test process can exit.
after(() => { dom.window.close(); });

test('page loads without uncaught script errors', () => {
  const real = pageErrors.filter(e => !/Could not load|Could not parse CSS|Not implemented/.test(String(e && e.message)));
  assert.deepEqual(real.map(e => String(e.message)), []);
});

test('viewport does not block pinch zoom', () => {
  const meta = dom.window.document.querySelector('meta[name="viewport"]').content;
  assert.doesNotMatch(meta, /user-scalable\s*=\s*no/);
  assert.doesNotMatch(meta, /maximum-scale\s*=\s*1(\.0)?\b/);
});

test('no inline event-handler attributes remain in the markup', () => {
  const offenders = [...dom.window.document.querySelectorAll('*')]
    .filter(el => [...el.attributes].some(a => /^on[a-z]+$/i.test(a.name)))
    .map(el => el.outerHTML.slice(0, 80));
  assert.deepEqual(offenders, []);
});

test('external links that open a new tab set rel=noopener noreferrer', () => {
  const bad = [...dom.window.document.querySelectorAll('a[target="_blank"]')]
    .filter(a => !/noopener/.test(a.rel) || !/noreferrer/.test(a.rel))
    .map(a => a.href);
  assert.deepEqual(bad, []);
});

test('variable rows render hostile names and values as inert text', () => {
  const { window } = dom;
  const nasty = `<img src=x onerror="window.__pwned=1">`;
  const item = window.createVariableItem(nasty, `</div><script>window.__pwned=2</script>`);
  window.document.body.appendChild(item);
  assert.equal(item.querySelector('img'), null);
  assert.equal(item.querySelector('script'), null);
  assert.equal(item.querySelector('.variable-name').textContent, nasty);
  assert.ok(![...item.querySelectorAll('*')].some(el => el.hasAttribute('onclick')));
  assert.equal(window.__pwned, undefined);
});

test('variable row buttons call edit/delete with the exact name, even with quotes', () => {
  const { window } = dom;
  const calls = [];
  // These two replacements used to leak: every later test saw the recorder
  // instead of the real functions, so a delete stopped deleting.
  const realEdit = window.editVariable;
  const realDelete = window.deleteVariable;
  window.editVariable = name => calls.push(['edit', name]);
  window.deleteVariable = name => calls.push(['delete', name]);
  try {
    const name = `x');alert(1);//`;
    const item = window.createVariableItem(name, 'v');
    const [edit, del] = item.querySelectorAll('button');
    edit.click();
    del.click();
    assert.deepEqual(calls, [['edit', name], ['delete', name]]);
  } finally {
    window.editVariable = realEdit;
    window.deleteVariable = realDelete;
  }
});

test('share sanitizer removes secrets before a design becomes a link', () => {
  const clean = dom.window.sanitizeSharedConfig({
    variables: { apiKey: 'sk-live', theme: 'dark', nested: { password: 'p', ok: 1 } },
  });
  assert.equal(clean.variables.apiKey, undefined);
  assert.equal(clean.variables.nested.password, undefined);
  assert.equal(clean.variables.theme, 'dark');
  assert.equal(clean.variables.nested.ok, 1);
});

test('the builder is installable offline with a versioned service worker', () => {
  const read = name => fs.readFileSync(path.join(root, name), 'utf8');
  const manifest = JSON.parse(read('manifest.webmanifest'));
  assert.equal(manifest.display, 'standalone');
  assert.ok(manifest.icons.some(i => fs.existsSync(path.join(root, i.src))));
  const worker = read('sw.js');
  assert.match(worker, /const CACHE = 'jukahub-builder-v\d+'/);
  assert.match(worker, /addEventListener\('fetch'/);
  // Installable offline means the precache holds every file the page needs to
  // boot, not just the HTML and the stylesheet: a worker that left the module
  // graph out opened the builder offline to an empty page.
  const precached = new Set([...worker.matchAll(/'\.\/([^']+)'/g)].map(m => m[1]));
  assert.ok(precached.has('index.html'));
  assert.ok(precached.has('normalize.css'), 'the vendored reset is not precached');
  assert.ok(precached.has('fonts/inter.css'), 'the stylesheet carrying the font face is not precached');
  const html = read('index.html');
  const scripts = [...html.matchAll(/<script[^>]*\bsrc="([^"]+)"/g)].map(m => m[1]);
  assert.ok(scripts.length > 0);
  for (const src of scripts) assert.ok(precached.has(src), `${src} is loaded by index.html but not precached`);
  for (const m of read('web/builder/main.js').matchAll(/^import '([^']+)';/gm)) {
    const target = path.posix.normalize(path.posix.join('web/builder', m[1]));
    assert.ok(precached.has(target), `${target} is imported by the entry point but not precached`);
  }
  assert.match(read('index.html'), /rel="manifest" href="manifest\.webmanifest"/);
  assert.match(read('script.js'), /serviceWorker\.register\('\.\/sw\.js'\)/);
});

test('the editor produces a JSON-serializable config with scenes', () => {
  const config = dom.window.buildEditorConfig();
  const round = JSON.parse(JSON.stringify(config));
  assert.ok(round.scenes && typeof round.scenes === 'object');
});

test('the inspector edits D-pad order and exports it for the player', () => {
  const { window } = dom;
  const snapshot = window.eval('captureWorkspace("focus-order-test")');
  try {
    const before = window.eval('focusOrderForScene(currentScene)');
    window.addElement('button', 40, 40);
    window.addElement('button', 40, 120);
    window.eval('saveCurrentScene()');
    window.eval("switchTab('focus-properties')");
    const list = window.document.getElementById('focusOrderList');
    const order = window.eval('focusOrderForScene(currentScene)');
    assert.equal(order.length, before.length + 2, 'both new buttons are focusable');
    assert.equal(list.children.length, order.length, 'every focusable element is listed');

    const down = list.querySelector('button[data-focus-move="down"]');
    assert.ok(down, 'the first row has a Down control');
    assert.ok(down.getAttribute('aria-label'), 'the control is labelled');
    down.dispatchEvent(new window.MouseEvent('click', { bubbles: true }));
    const expected = order.slice();
    [expected[0], expected[1]] = [expected[1], expected[0]];
    assert.deepEqual(window.eval('focusOrderForScene(currentScene)'), expected);
    const scene = window.eval('currentScene');
    const exported = window.buildEditorConfig().scenes.find(s => s.name === scene);
    assert.deepEqual(exported.focusOrder, expected, 'the reordered list is exported');
    assert.match(fs.readFileSync(path.join(root, 'player/config.go'), 'utf8'), /FocusOrder \[\]int/);
  } finally {
    window.eval("switchTab('element-properties')");
    window.restoreSnapshot(snapshot);
  }
});

test('clicking a Dynamic List element previews its items instead of throwing', () => {
  const { window } = dom;
  const el = window.document.createElement('div');
  el.className = 'element';
  el.setAttribute('data-type', 'dynamiclist');
  el.setAttribute('data-command', '/bin/ls');
  el.setAttribute('data-variable', 'picked');
  window.document.body.appendChild(el);
  window.setupDynamicListExecution(el);

  const errorsBefore = pageErrors.length;
  el.click();

  // The handler used to read an `el` that was not in scope: a ReferenceError on
  // every click, reported by jsdom as an uncaught page error.
  assert.equal(pageErrors.length, errorsBefore, pageErrors.slice(errorsBefore).map(e => String(e.message)).join('; '));
  const select = el.querySelector('select.dynamic-list-select');
  assert.ok(select, 'a preview <select> replaces the element content');
  assert.equal(select.options.length, 2);
  el.remove();
});

test('the remove button of a Dynamic List does not trigger the preview', () => {
  const { window } = dom;
  const el = window.document.createElement('div');
  el.setAttribute('data-command', '/bin/ls');
  el.setAttribute('data-variable', 'picked');
  const remove = window.document.createElement('span');
  remove.className = 'remove-button';
  el.appendChild(remove);
  window.document.body.appendChild(el);
  window.setupDynamicListExecution(el);

  remove.click();
  assert.equal(el.querySelector('select'), null);
  el.remove();
});

test('welcome cards use valid markup: no headings or paragraphs inside buttons', () => {
  const bad = [...dom.window.document.querySelectorAll('button h1, button h2, button h3, button h4, button h5, button h6, button p, button div')]
    .map(el => el.outerHTML.slice(0, 60));
  assert.deepEqual(bad, []);
  assert.equal(dom.window.document.querySelectorAll('.welcome-card .welcome-card-title').length, 4);
  const demoCard = dom.window.document.querySelector('.welcome-card[data-start="demo"]');
  assert.ok(demoCard, 'the 60-second demo card exists in the welcome dialog');
});

test('the AI key field asks browsers not to autofill or autocorrect it', () => {
  const input = dom.window.document.getElementById('aiApiKey');
  assert.equal(input.getAttribute('autocomplete'), 'off');
  assert.equal(input.getAttribute('spellcheck'), 'false');
});

test('searchresults and input elements reveal their inspector blocks and keep them wired', () => {
  const { window } = dom;
  const doc = window.document;

  const results = doc.createElement('div');
  results.className = 'element';
  results.setAttribute('data-type', 'searchresults');
  results.setAttribute('data-variable', 'search_results');
  results.setAttribute('data-columns', '3');
  results.setAttribute('data-rows', '6');
  doc.body.appendChild(results);
  window.showElementProperties(results);

  const block = doc.querySelector('.searchresults-properties');
  assert.equal(block.style.display, 'block');
  assert.equal(doc.getElementById('resultsVariable').value, 'search_results');
  assert.equal(doc.getElementById('gridColumns').value, '3');

  // Blank fields mean "use the player default", so they must remove the
  // attribute instead of exporting nulls/empty strings.
  doc.getElementById('gridColumns').value = '';
  doc.getElementById('gridColumns').onchange();
  assert.equal(results.hasAttribute('data-columns'), false);
  assert.equal(window.elementToConfig(results).columns, undefined);
  assert.equal(window.elementToConfig(results).variable, 'search_results');

  // Another element type hides the block again.
  const button = doc.createElement('div');
  button.className = 'element';
  button.setAttribute('data-type', 'button');
  doc.body.appendChild(button);
  window.showElementProperties(button);
  assert.equal(block.style.display, 'none');

  const input = doc.createElement('div');
  input.className = 'element';
  input.setAttribute('data-type', 'input');
  input.setAttribute('data-variable', 'terminal_cmd');
  doc.body.appendChild(input);
  window.showElementProperties(input);
  const inputBlock = doc.querySelector('.input-properties');
  assert.equal(inputBlock.style.display, 'block');
  assert.equal(doc.getElementById('inputVariable').value, 'terminal_cmd');
  doc.getElementById('inputVariable').value = '';
  doc.getElementById('inputVariable').onchange();
  assert.equal(input.hasAttribute('data-variable'), false);

  [results, button, input].forEach(el => el.remove());
});

test('youtube trigger options are visible, prefilled and round-trip to triggerTarget', () => {
  const { window } = dom;
  const doc = window.document;

  const search = doc.createElement('button');
  search.className = 'element';
  search.setAttribute('data-type', 'button');
  search.setAttribute('data-trigger', 'youtube_search');
  search.setAttribute('data-trigger-target', 'yt-dlp ytsearch20:$search_query');
  search.setAttribute('data-trigger-value', 'search_results');
  doc.body.appendChild(search);
  window.showElementProperties(search);
  const cmd = doc.getElementById('ytSearchCommand');
  const resultVar = doc.getElementById('ytSearchResultVar');
  assert.equal(cmd.style.display, 'block');
  assert.equal(cmd.value, 'yt-dlp ytsearch20:$search_query');
  assert.equal(resultVar.style.display, 'block');
  assert.equal(resultVar.value, 'search_results');

  const play = doc.createElement('button');
  play.className = 'element';
  play.setAttribute('data-type', 'button');
  play.setAttribute('data-trigger', 'play_video_from_var');
  doc.body.appendChild(play);
  window.showElementProperties(play);
  const playFromVar = doc.getElementById('playFromVarSelector');
  assert.equal(playFromVar.style.display, 'block');

  // Choosing a target variable writes the attribute the player reads
  // (core.go reads TriggerTarget for play_video_from_var).
  if (playFromVar.options.length > 0) {
    playFromVar.value = playFromVar.options[playFromVar.options.length - 1].value;
    playFromVar.onchange();
    assert.equal(play.getAttribute('data-trigger-target'), playFromVar.value);
  }

  // Export maps the trigger payloads onto the fields core.go reads.
  const exported = window.elementToConfig(search);
  assert.equal(exported.triggerTarget, 'yt-dlp ytsearch20:$search_query');
  assert.equal(exported.triggerValue, 'search_results');

  [search, play].forEach(el => el.remove());
});

test('a change_scene:Target trigger shows its scene and keeps the shorthand in step', () => {
  const { window } = dom;
  const doc = window.document;

  const link = doc.createElement('button');
  link.className = 'element';
  link.setAttribute('data-type', 'button');
  link.setAttribute('data-trigger', 'change_scene:Tube');
  doc.body.appendChild(link);
  window.showElementProperties(link);

  const kind = doc.getElementById('triggerSelector');
  const target = doc.getElementById('sceneChangeSelector');
  assert.equal(kind.value, 'change_scene', 'the shorthand selects the Change Scene option');
  assert.equal(target.style.display, 'block', 'the target scene selector is shown');

  // The test document may not ship a Tube scene; use a real option and check
  // the target survives a reopen. Option 0 is the "Choose a scene" placeholder.
  const option = [...target.options].find(o => o.value === 'Tube') || [...target.options].find(o => o.value);
  if (option) {
    link.setAttribute('data-trigger', `change_scene:${option.value}`);
    window.showElementProperties(link);
    assert.equal(kind.value, 'change_scene');
    assert.equal(target.value, option.value, 'the target is read from the shorthand');

    const next = [...target.options].find(o => o.value && o.value !== option.value);
    if (next) {
      target.value = next.value;
      target.onchange();
      assert.equal(link.getAttribute('data-scene-change'), next.value);
      assert.equal(link.getAttribute('data-trigger'), `change_scene:${next.value}`);

      // Exit then Change Scene must not drop the target that was shown.
      kind.value = 'exit';
      kind.onchange();
      kind.value = 'change_scene';
      kind.onchange();
      assert.equal(link.getAttribute('data-scene-change'), next.value, 'the target survives the trigger change');
      assert.equal(window.elementToConfig(link).sceneChange, next.value, 'the export keeps the target');
    }
  }

  // A Change Scene with no target is a visible choice, not a blank select.
  const empty = doc.createElement('button');
  empty.className = 'element';
  empty.setAttribute('data-type', 'button');
  empty.setAttribute('data-trigger', 'change_scene');
  doc.body.appendChild(empty);
  window.showElementProperties(empty);
  assert.equal(kind.value, 'change_scene');
  assert.equal(target.value, '');
  assert.equal(target.selectedOptions[0].textContent, 'Choose a scene', 'the target field shows a choice');
  assert.equal(target.style.display, 'block', 'the target field stays visible');
  empty.remove();
  link.remove();
});

test('supported and imported triggers never leave the Inspector dropdown blank', () => {
  const { window } = dom;
  const doc = window.document;
  const select = doc.getElementById('triggerSelector');
  const values = [...select.options].map(o => o.value);
  ['youtube_smart', 'play_video', 'play_image'].forEach(v => assert.ok(values.includes(v), `${v} is offered`));

  const smart = doc.createElement('button');
  smart.className = 'element';
  smart.setAttribute('data-type', 'button');
  smart.setAttribute('data-trigger', 'youtube_smart');
  smart.setAttribute('data-trigger-target', 'yt-dlp ytsearch20:$search_query');
  doc.body.appendChild(smart);
  window.showElementProperties(smart);
  assert.equal(select.value, 'youtube_smart');
  assert.equal(doc.getElementById('ytSearchCommand').style.display, 'block', 'smart search uses the search fields');

  const imported = doc.createElement('button');
  imported.className = 'element';
  imported.setAttribute('data-type', 'button');
  imported.setAttribute('data-trigger', 'legacy_trigger');
  doc.body.appendChild(imported);
  window.showElementProperties(imported);
  assert.equal(select.value, 'legacy_trigger', 'an imported value stays selected');
  assert.ok([...select.options].some(o => o.value === 'legacy_trigger'), 'the imported value is visible in the list');

  // Changing the dropdown to None goes through the same sync as opening the
  // element: the fallback leaves the list and the element stores None.
  select.value = '';
  select.onchange();
  assert.equal(imported.getAttribute('data-trigger'), '', 'the change path stores None');
  assert.equal([...select.options].some(o => o.value === 'legacy_trigger'), false, 'the change path drops the imported option');
  // The dropdown change really did store None on that element. Restore the
  // imported value it would still carry in an imported design, then reopen it.
  imported.setAttribute('data-trigger', 'legacy_trigger');
  window.showElementProperties(imported);
  assert.equal(select.value, 'legacy_trigger');
  assert.ok([...select.options].some(o => o.value === 'legacy_trigger'), 'reopening restores the imported option');

  // The fallback belongs to that element; the next element with a listed
  // trigger must not inherit it.
  const exit = doc.createElement('button');
  exit.className = 'element';
  exit.setAttribute('data-type', 'button');
  exit.setAttribute('data-trigger', 'exit');
  doc.body.appendChild(exit);
  window.showElementProperties(exit);
  assert.equal(select.value, 'exit');
  assert.equal([...select.options].some(o => o.value === 'legacy_trigger'), false, 'the imported option does not leak');

  // Imported -> None -> imported: None must not keep the fallback, and coming
  // back must show it again for the element that carries it.
  const none = doc.createElement('button');
  none.className = 'element';
  none.setAttribute('data-type', 'button');
  doc.body.appendChild(none);
  window.showElementProperties(none);
  assert.equal(select.value, '', 'None is selected');
  assert.equal([...select.options].some(o => o.value === 'legacy_trigger'), false, 'None drops the imported option');
  window.showElementProperties(imported);
  assert.equal(select.value, 'legacy_trigger');
  assert.ok([...select.options].some(o => o.value === 'legacy_trigger'), 'coming back restores the imported option');

  window.showElementProperties(none);
  [smart, imported, exit, none].forEach(el => el.remove());
});

test('every conditional trigger field has a visible label and renders from one path', () => {
  const { window } = dom;
  const doc = window.document;
  // Read the page's own map: a second copy here could drift from the one the
  // panel actually renders.
  const groups = window.eval('TRIGGER_FIELDS');

  Object.entries(groups).forEach(([kind, fields]) => {
    const el = doc.createElement('button');
    el.className = 'element';
    el.setAttribute('data-type', 'button');
    el.setAttribute('data-trigger', kind);
    doc.body.appendChild(el);
    window.showElementProperties(el);

    fields.forEach((name) => {
      const field = doc.getElementById(name);
      const label = doc.querySelector(`label[data-trigger-field="${name}"]`);
      assert.ok(label, `${kind}: ${name} has a label`);
      assert.equal(label.getAttribute('for'), name, `${kind}: the label points at ${name}`);
      assert.ok(label.textContent.trim(), `${kind}: the label has text`);
      assert.equal(label.style.display, 'block', `${kind}: ${name} label is shown`);
      assert.equal(field.style.display, 'block', `${kind}: ${name} field is shown`);
    });

    const none = doc.createElement('button');
    none.className = 'element';
    none.setAttribute('data-type', 'button');
    doc.body.appendChild(none);
    window.showElementProperties(none);
    fields.forEach((name) => {
      assert.equal(doc.getElementById(name).style.display, 'none', `${name} hides for None`);
      assert.equal(doc.querySelector(`label[data-trigger-field="${name}"]`).style.display, 'none', `${name} label hides for None`);
    });

    el.remove();
    none.remove();
  });
});

test('typed setting fallback reads the real camelCase key, not a lowercased one', () => {
  const { window } = dom;

  // effectiveConfigValue resolves a setting in the player's order: Custom
  // override first, then live variables, then the imported config's typed
  // fields. The typed-field fallback used to look up a *lowercased* name
  // ("gridcolumns"), so a config that only declared the player's camelCase
  // "gridColumns" silently fell through and the panel showed a stale value.
  //
  // "gridColumns" is used as the probe because it is not one of the live
  // variables the page seeds at load (screenWidth/screenHeight are), so the
  // lookup exercises the imported-config branch rather than the live one.
  // importedConfig is module-scoped, so it is seeded through restoreSnapshot
  // (the real project-load path) rather than by assigning window.importedConfig.
  const snapshot = {
    scenes: {},
    variables: {},
    importedConfig: { top: {}, variables: { gridColumns: 7 }, scenes: {} },
  };
  window.restoreSnapshot(snapshot);

  // The imported config's camelCase key must be found as-is.
  assert.equal(window.effectiveConfigValue('gridColumns'), 7);

  // A key absent everywhere resolves to undefined rather than throwing.
  assert.equal(window.effectiveConfigValue('definitelyNotAKey'), undefined);
});

test('importing an oversized file is refused before it is read', () => {
  const { window } = dom;
  const toasts = () => [...window.document.querySelectorAll('#toastContainer .toast')].map(n => n.textContent);
  let read = false;
  const RealReader = window.FileReader;
  window.FileReader = class { readAsText() { read = true; } };
  try {
    window.eval("importConfigFile({ name: 'movie.json', size: 6 * 1024 * 1024 })");
  } finally {
    window.FileReader = RealReader;
  }
  assert.equal(read, false, 'the oversized file must not be read');
  assert.ok(toasts().some(t => /too large/i.test(t)), 'user is told why: ' + toasts().join(' | '));
});

test('a theme JSON made from an image can be imported in the builder', () => {
  const { window } = dom;
  const page = window.document;
  assert.ok(page.getElementById('loadThemeFile'), 'theme import input is on the toolbar');
  const roles = ['background', 'buttonColor', 'labelColor', 'inputColor',
    'surface', 'surfaceAlt', 'surfaceRaised', 'textPrimary', 'textSecondary',
    'textTertiary', 'borderSubtle', 'borderDefault', 'borderFocus',
    'success', 'warning', 'danger', 'info', 'overlay'];
  const theme = { name: 'Ocean' };
  for (const [i, role] of roles.entries()) theme[role] = '#' + i.toString(16).padStart(2, '0').repeat(3);
  const patch = window.eval(`themePatchFromImport(${JSON.stringify(theme)})`);
  assert.equal(patch.buttonColor, theme.buttonColor);
  assert.equal(patch.background, theme.background);
  assert.equal(patch.theme_import.name, 'Ocean');
  assert.equal(Object.keys(patch.theme_import.colours).length, 18);

  const broken = { ...theme, danger: 'not-a-colour' };
  assert.throws(() => window.eval(`themePatchFromImport(${JSON.stringify(broken)})`), /danger/);
  assert.throws(() => window.eval('themePatchFromImport({})'), /theme object|missing/i);

  // The file input drives the same import path with a real FileReader.
  let read = false;
  const RealReader = window.FileReader;
  window.FileReader = class {
    readAsText() {
      read = true;
      this.onload({ target: { result: JSON.stringify(theme) } });
    }
  };
  try {
    window.eval(`importThemeFile({ name: 'ocean.json', size: 100 })`);
  } finally {
    window.FileReader = RealReader;
  }
  assert.equal(read, true, 'the theme file must be read');
  assert.equal(window.variables.Custom.theme_import.name, 'Ocean');
});

test('the 60-second demo loads a controller-navigable shell in preview', async () => {
  const { window } = dom;
  const doc = window.document;
  // A visitor's first click: welcome card "60-second demo".
  const card = doc.querySelector('.welcome-card[data-start="demo"]');
  assert.ok(card, 'demo card exists');
  card.click();
  // The card enters preview on the next animation frame; give jsdom one.
  await new Promise(r => setTimeout(r, 60));

  // The demo config actually loaded onto the canvas.
  const labels = [...doc.querySelectorAll('.element')].map(el => el.textContent);
  assert.ok(labels.length >= 8, 'the demo home screen rendered multiple tiles, got ' + labels.length);
  assert.ok(labels.some(t => /Media/.test(t)) && labels.some(t => /JukaHub/.test(t)), 'the demo is JukaHub-shaped, not a blank canvas');

  // ...and the builder jumped straight into preview mode with the D-pad ring
  // on the first button, i.e. the person sees a working shell immediately.
  assert.equal(doc.body.classList.contains('preview-mode'), true, 'preview mode is on after the demo card');
  const focused = doc.querySelector('.element.preview-focus');
  assert.ok(focused, 'a D-pad focus ring is visible');
  const hint = doc.getElementById('previewBar')?.querySelector('.preview-hint');
  assert.ok(hint, 'the preview bar tells the arrows how to act');

  // "A" (Enter) on a scene-linked tile navigates, like the real device.
  const beforeScene = doc.getElementById('previewSceneLabel')?.textContent || '';
  window.eval("previewFocusEl && previewFocusEl.click()");
  const afterScene = doc.getElementById('previewSceneLabel')?.textContent || '';
  assert.ok(/Home/.test(beforeScene), 'the demo starts on Home: ' + beforeScene);
  assert.ok(/Media/.test(afterScene), 'A on Media moves to Media: ' + beforeScene + ' -> ' + afterScene);

  // "B" (Backspace) goes back one scene.
  window.eval("previewGoBack()");
  const backScene = doc.getElementById('previewSceneLabel')?.textContent || '';
  assert.ok(/Home/.test(backScene), 'B returns to Home: ' + backScene);

  // Cleanup for later tests: exit preview the ordinary way.
  window.eval("exitPreviewMode()");
  assert.equal(doc.body.classList.contains('preview-mode'), false, 'preview exits');

  // Leave the editor object overlay-free for subsequent tests.
  window.eval('clearAll()');
  await answerAskDialog(window);
});

// The builder stamps every export with the config schema version the player
// checks on load. The two constants live in different languages, so this is the
// only thing that stops them drifting apart.
test('the exported schemaVersion matches the player ConfigSchemaVersion', async () => {
  const go = fs.readFileSync(path.join(root, 'player/config_schema.go'), 'utf8');
  const playerVersion = Number(/const ConfigSchemaVersion\s*=\s*(\d+)/.exec(go)?.[1]);
  assert.ok(playerVersion >= 1, 'could not read ConfigSchemaVersion from player/config_schema.go');

  const { window } = dom;
  window.eval('clearAll()');
  await answerAskDialog(window);
  const exported = window.eval("buildEditorConfig()");
  assert.equal(exported.schemaVersion, playerVersion, 'builder export carries the player schema version');
});

// The canvas draws tiles with builder-icons.js and the player draws them with
// SDL primitives, so the two can only agree on which picture a name means. They
// did not: the canvas searched the label in its own order and ignored an
// explicit `icon`, which made the Tools card a grid here and sliders on the
// device, and drew Exit as a door where the player draws a power ring. These
// cases come from player/homelayout.go (drawHomeIconShapes, the home scene) and
// player/launcher.go (explicitTileIcon, tileIconKind, drawTileIcon).
test('tile icons follow the player home and launcher vocabularies', () => {
  const { window } = dom;
  const iconFor = (icon, text, trigger, layout) => window.eval(
    `tileIconName(${JSON.stringify(icon)}, ${JSON.stringify(text)}, ${JSON.stringify(trigger)}, ${JSON.stringify(layout)})`
  );

  // Home scene: the name alone decides what is drawn.
  const home = {
    continue: 'media',
    media: 'media',
    files: 'folder',
    packages: 'package',
    apps: 'apps',
    favorites: 'star',
    browser: 'globe',
    chat: 'chat',
    tools: 'sliders',
    settings: 'settings',
    clock: 'clock',
    emulator: 'gamepad',
    play: 'play',
    exit: 'power',
    back: 'back'
  };
  for (const [name, glyph] of Object.entries(home)) {
    assert.equal(iconFor(name, '', '', 'home'), glyph, `home tile ${name} should draw ${glyph}`);
  }
  // A home tile without its own icon keeps the card's built-in one.
  assert.equal(iconFor('', 'Tools', 'change_scene:Misc', 'home'), 'sliders');
  assert.equal(iconFor('not-a-glyph', 'Media', 'change_scene:Tube', 'home'), 'ring', 'unknown home name falls back to a ring, like drawHomeIconShapes');
  // Names every object has are not icon names (a plain lookup returned Object's
  // constructor here).
  assert.equal(iconFor('constructor', '', '', 'home'), 'ring');
  assert.equal(iconFor('', 'toString', '', 'home'), 'ring');
  assert.equal(iconFor('hasOwnProperty', 'Nothing in particular', '', ''), 'apps');

  // Ordinary scene: an explicit glyph name wins over what the label suggests.
  assert.equal(iconFor('disk', 'Disk Space', 'change_scene:DiskSpace', ''), 'disk');
  assert.equal(iconFor('cache', 'Clear Cache', 'cache_clear', ''), 'broom');
  assert.equal(iconFor('logs', 'Log Exporter', 'change_scene:LogExporter', ''), 'logs');

  // Otherwise the label and trigger are searched in tileIconKind's order:
  // apps/tools comes before anything else tool-like, and continue is last.
  assert.equal(iconFor('', 'Tools', 'change_scene:Misc', ''), 'apps');
  assert.equal(iconFor('', 'Continue', 'change_scene:Tube', ''), 'play');
  assert.equal(iconFor('', 'Weather', '', ''), 'cloud');
  assert.equal(iconFor('', 'Nothing in particular', '', ''), 'apps');

  // The tile the canvas builds carries the drawing, not just the helper: a home
  // card and an ordinary tools tile must end up with different pictures.
  const tileIcon = (data, layout) => {
    window.eval(`window.__tile = createElementFromData(${JSON.stringify(data)}, ${JSON.stringify(layout)})`);
    const svg = window.eval("window.__tile.querySelector('.tile-icon svg.ico')");
    const name = svg ? svg.getAttribute('data-icon') : null;
    const shapes = svg ? svg.querySelectorAll('path, circle, rect').length : 0;
    window.eval("window.__tile.remove(); delete window.__tile;");
    assert.ok(shapes > 0, `the ${name} tile icon draws nothing`);
    return name;
  };
  const tile = { type: 'button', style: 'tile', x: 0, y: 0, width: '120', height: '120' };
  assert.equal(tileIcon({ ...tile, icon: 'tools', text: 'Tools', trigger: 'change_scene:Misc' }, 'home'), 'sliders', 'a home Tools card draws sliders');
  assert.equal(tileIcon({ ...tile, icon: 'tools', text: 'Tools', trigger: 'change_scene:Misc' }, ''), 'apps', 'a Tools tile outside the home scene draws the app grid');
  assert.equal(tileIcon({ ...tile, icon: 'disk', text: 'Disk Space', trigger: 'change_scene:DiskSpace' }, ''), 'disk', 'a tile with an explicit glyph name keeps it');
});

// The shipped config's home screen is applied card by card, keyed on the tile's
// text (player/homelayout.go ApplyConfig + configItemFor): a tile whose text
// names no card is simply not drawn on the device while the canvas shows it.
// Its icon must also be one drawHomeIconShapes can paint, or the tile reads as
// the unknown-icon ring.
test('every home tile in the shipped configs is a card the player draws', () => {
  const go = fs.readFileSync(path.join(root, 'player/homelayout.go'), 'utf8');
  const cardTitles = [...go.matchAll(/card\(HomeFocus\w+,\s*"([^"]+)"/g)].map(m => m[1]);
  assert.ok(cardTitles.length >= 10, 'could not read the home card titles from player/homelayout.go');

  const { window } = dom;
  for (const file of ['player/jukaconfig.json', 'player/trimui/jukaconfig.device.json']) {
    const config = JSON.parse(fs.readFileSync(path.join(root, file), 'utf8'));
    const home = config.scenes.find(scene => String(scene.layout || '').toLowerCase() === 'home');
    assert.ok(home, `${file} has a home-layout scene`);
    for (const el of home.elements) {
      const text = String(el.text || '');
      // A home scene is drawn by the home layout, not by its element list: a
      // tile with no text names no card, so the device never draws it while the
      // canvas would (this is how a second Continue card got into the device
      // config).
      assert.ok(text.trim() !== '', `${file}: a ${el.type} with no text is drawn on the canvas but ignored by the player`);
      assert.ok(
        cardTitles.some(title => title.toLowerCase() === text.toLowerCase() || text.toLowerCase().includes('tools') && title === 'Tools'),
        `${file}: home tile ${JSON.stringify(text)} names no home card in player/homelayout.go`
      );
      const glyph = window.eval(
        `tileIconName(${JSON.stringify(el.icon || '')}, ${JSON.stringify(text)}, ${JSON.stringify(el.trigger || '')}, 'home')`
      );
      assert.notEqual(glyph, 'ring', `${file}: home tile ${text} would draw the unknown-icon ring`);
    }
  }
});

// Every form control needs an accessible name. Three trigger selects shipped
// without one (axe: select-name, critical) because they sit in a panel that is
// hidden until an element is selected, so a scan of the loaded page missed them.
test('every form control has an accessible name', () => {
  const { document: page } = dom.window;
  const unnamed = [];
  for (const control of page.querySelectorAll('select, textarea, input:not([type="hidden"])')) {
    const named =
      control.getAttribute('aria-label')?.trim() ||
      control.getAttribute('aria-labelledby') ||
      control.getAttribute('title')?.trim() ||
      control.closest('label') ||
      (control.id && page.querySelector(`label[for="${control.id}"]`));
    if (!named) unnamed.push(control.tagName.toLowerCase() + (control.id ? '#' + control.id : ''));
  }
  assert.deepEqual(unnamed, [], 'unnamed controls: ' + unnamed.join(', '));
});

// Preview resolves $variables on the canvas in place. The autosave that the
// repaint itself triggers used to capture that canvas half a second in, so the
// design permanently lost "$greeting" and exported "Hello" instead.
test('preview never writes resolved $variables back into the design', async () => {
  const { window } = dom;
  window.eval("variables.greeting = 'Hello'");
  const el = window.eval("addElement('label', 40, 40)");
  el.querySelector('.text-content').textContent = '$greeting';
  window.eval('enterPreviewMode()');
  await new Promise(r => setTimeout(r, 700)); // past the 500 ms autosave debounce
  assert.match(window.document.getElementById('canvas').textContent, /Hello/, 'preview shows the resolved value');
  window.eval('exitPreviewMode()');
  const texts = window.eval('buildEditorConfig().scenes.find(s => s.name === currentScene).elements.map(e => e.text)');
  assert.ok(texts.includes('$greeting'), 'the design keeps the reference: ' + JSON.stringify(texts));
  assert.ok(!texts.includes('Hello'), 'the resolved value never reaches the export');
});

// A phone has no arrow keys or Esc, but the preview bar always has a Back to
// editor button. The toast used to tell a touch user to press keys that are not
// on the device.
test('preview tells a touch user how to leave without naming keyboard keys', () => {
  const { window } = dom;
  const originalMedia = window.matchMedia;
  const originalToast = window.showToast;
  const original = window.eval('captureWorkspace("preview-toast-test")');
  const messages = [];
  try {
    window.showToast = message => messages.push(message);
    window.matchMedia = query => ({ matches: /pointer:\s*coarse/.test(query), addEventListener() {}, removeEventListener() {} });
    window.eval('enterPreviewMode()');
    const touchToast = messages.find(message => message.includes('Preview mode')) || '';
    assert.match(touchToast, /Back to editor/, 'the toast names the on-screen control');
    assert.doesNotMatch(touchToast, /arrow keys|Esc/, 'the toast names no keyboard key');
    window.eval('exitPreviewMode()');

    messages.length = 0;
    window.matchMedia = query => ({ matches: false, addEventListener() {}, removeEventListener() {} });
    window.eval('enterPreviewMode()');
    const desktopToast = messages.find(message => message.includes('Preview mode')) || '';
    assert.match(desktopToast, /arrow keys/, 'a keyboard still gets the key hints');
    assert.match(desktopToast, /Esc/);
  } finally {
    window.showToast = originalToast;
    window.matchMedia = originalMedia;
    if (window.eval('previewMode')) window.exitPreviewMode();
    window.restoreSnapshot(original);
  }
});

test('one Undo after Clear All brings the whole project back', async () => {
  const { window } = dom;
  // Load its own project: relying on whatever the previous test left behind
  // made this fail whenever that left a single scene.
  window.eval(`loadJukaApp({ Width: 1280, Height: 720, scenes: [
    { name: 'Home', elements: [{ type: 'button', text: 'A', x: 20, y: 20, width: 100, height: 40 }] },
    { name: 'Tube', elements: [] }
  ] })`);
  const before = window.eval('Object.keys(scenes).length');
  assert.ok(before > 1, 'the test needs a multi-scene project, got ' + before);
  window.eval('clearAll()');
  await answerAskDialog(window);
  assert.equal(window.eval('Object.keys(scenes).length'), 1);
  window.eval('undo()');
  assert.equal(window.eval('Object.keys(scenes).length'), before, 'Undo restores every scene, not just the new menu');
});

// Clear All is "start over": the metadata a config carries that the builder does
// not model (theme colours, font paths, the device Background) is written back on
// export, so it has to go with the rest, and the Check panel must stop showing
// the old import.
test('Clear All drops the last project\'s metadata, background and import report', async () => {
  const { window } = dom;
  window.eval(`loadJukaApp({ Width: 1280, Height: 720, Background: '#0f1115',
    FontPath: '/mnt/SDCARD/fonts/old.ttf',
    variables: { theme_preset: 'oled' },
    scenes: [{ name: 'Home', elements: [{ type: 'button', text: 'A', x: 20, y: 20, width: 100, height: 40 }] }] })`);
  assert.equal(window.eval('Boolean(lastImportReport)'), true, 'the import was reported first');
  window.eval('clearAll()');
  await answerAskDialog(window);
  const exported = window.eval('buildEditorConfig()');
  assert.equal(exported.Background, undefined, 'the previous device background is gone: ' + exported.Background);
  assert.equal(exported.FontPath, undefined, 'the previous font path is gone');
  assert.equal(exported.variables.theme_preset, undefined, 'the previous theme is gone');
  assert.equal(window.eval('canvas.style.backgroundColor'), '', 'the canvas is not painted with the old background');
  assert.equal(window.eval('lastImportReport'), null, 'the Check panel has no report of the old project');
});

// The Background field is its own control: Undo after a clear used to restore
// the picture on the canvas while the field stayed empty.
test('Undo after Clear All puts the background path back in its field', async () => {
  const { window } = dom;
  window.eval(`loadJukaApp({ Width: 1280, Height: 720,
    variables: { backgroundImage: '/mnt/SDCARD/wall.png' },
    scenes: [{ name: 'Home', elements: [{ type: 'label', text: 'A', x: 20, y: 20 }] }] })`);
  window.eval('clearAll()');
  await answerAskDialog(window);
  assert.equal(window.eval('document.getElementById("backgroundPathInput").value'), '', 'the field is empty after the clear');
  window.eval('undo()');
  assert.equal(window.eval('document.getElementById("backgroundPathInput").value'), '/mnt/SDCARD/wall.png', 'Undo shows the restored path');
});

test('scene bars share one clock timer instead of leaking one per menu', () => {
  const { window } = dom;
  const realSetInterval = window.setInterval;
  let started = 0;
  window.setInterval = (...args) => { started += 1; return realSetInterval.apply(window, args); };
  try {
    window.eval('addScene(); addScene();');
  } finally {
    window.setInterval = realSetInterval;
  }
  assert.equal(started, 0, 'adding scenes must not start timers');
  const clocks = [...window.document.querySelectorAll('#canvas .menu-clock')];
  assert.ok(clocks.length >= 1, 'the new scene has a scene bar');
  assert.match(clocks[0].textContent, /^\d{2}:\d{2}$/, 'the clock shows the time now');
});

test('the Element inspector shows controls only for a selection', () => {
  const { window } = dom;
  const doc = window.document;
  const original = window.eval('captureWorkspace("inspector-test")');
  const empty = doc.getElementById('noSelection');
  const geometry = doc.querySelector('.position-controls');
  try {
    window.clearSelectionState();
    window.switchTab('element-properties');
    assert.notEqual(window.getComputedStyle(empty).display, 'none');
    assert.equal(window.getComputedStyle(geometry).display, 'none');
    const el = window.addElement('button', 60, 60);
    el.click();
    assert.equal(window.getComputedStyle(empty).display, 'none');
    assert.equal(window.getComputedStyle(geometry).display, 'grid');
    window.enterPreviewMode();
    window.exitPreviewMode();
    window.switchTab('element-properties');
    assert.notEqual(window.getComputedStyle(empty).display, 'none', 'preview clears the selection');
    assert.equal(window.getComputedStyle(geometry).display, 'none');
  } finally {
    if (window.eval('previewMode')) window.exitPreviewMode();
    window.restoreSnapshot(original);
  }
});

test('switching scenes releases the element the Inspector was editing', () => {
  const { window } = dom;
  const doc = window.document;
  const el = window.eval("addElement('button', 60, 60)");
  el.click();
  assert.equal(window.eval('currentElement'), el);
  const other = window.eval('Object.keys(scenes).find(name => name !== currentScene)');
  doc.getElementById('sceneSelector').value = other;
  window.eval('changeScene()');
  assert.equal(window.eval('currentElement'), null, 'no edits may land on a detached element');
  assert.equal(doc.body.classList.contains('element-selected'), false);
});

// The geometry boxes used to copy whatever was in them straight into data-* and
// the inline style: an emptied Width wrote data-width="" (the export then
// invented a size), a 0 or a negative collapsed the layer under a canvas still
// drawing the old box, and no resize was ever autosaved.
test('the inspector geometry boxes commit a sane number or keep the old one', () => {
  const { window } = dom;
  const doc = window.document;
  const original = window.eval('captureWorkspace("geometry-boxes")');
  try {
    const el = window.addElement('button', 60, 60);
    el.click();
    const width = doc.getElementById('dataWidth');
    const x = doc.getElementById('datax');
    const before = { width: el.getAttribute('data-width'), x: el.getAttribute('data-x') };
    const setField = (input, value) => {
      input.value = value;
      input.dispatchEvent(new window.Event('input', { bubbles: true }));
    };

    setField(width, '');
    assert.equal(el.getAttribute('data-width'), before.width, 'an emptied box does not blank data-width');
    assert.equal(el.style.width, `${before.width}px`);

    width.dispatchEvent(new window.Event('change', { bubbles: true }));
    assert.equal(width.value, before.width, 'leaving the box empty shows the value the layer kept');

    setField(width, '0');
    assert.equal(el.getAttribute('data-width'), '1', 'a zero width becomes the 1px floor');
    assert.equal(width.value, '1', 'and the box shows what it committed');
    setField(x, '-40');
    assert.equal(el.getAttribute('data-x'), '0', 'a negative x is pulled back onto the canvas');
    assert.equal(x.value, '0');

    setField(width, '99999');
    assert.equal(el.getAttribute('data-width'), String(window.eval('canvasWidth')), 'a width cannot exceed the canvas');

    window.eval('if (autoSaveTimer) { clearTimeout(autoSaveTimer); autoSaveTimer = null; }');
    setField(x, '24');
    assert.equal(window.eval('autoSaveTimer !== null'), true, 'a geometry edit queues an autosave');
    void before.x;
  } finally {
    window.restoreSnapshot(original);
  }
});

// exportFontSizes writes a size whenever it differs from the default, so a 0 or
// a negative reached jukaconfig.json while the canvas kept drawing the fallback.
test('the App Info font size boxes refuse sizes the handheld cannot draw', () => {
  const { window } = dom;
  const doc = window.document;
  const medium = doc.getElementById('mediumSize');
  const original = medium.value;
  const exportedBefore = window.exportFontSizes().medium;
  const change = value => {
    medium.value = value;
    medium.dispatchEvent(new window.Event('change', { bubbles: true }));
  };
  try {
    change('0');
    assert.equal(medium.value, '8', 'a zero size is clamped to the 8px floor');
    assert.equal(window.getFontSize('medium'), 8);
    change('-40');
    assert.equal(medium.value, '8');
    change('400');
    assert.equal(medium.value, '96', 'and to the 96px ceiling');
    change('');
    assert.equal(medium.value, '24', 'an emptied box reverts to the default instead of exporting a blank');
    assert.equal(window.exportFontSizes().medium, exportedBefore, 'and the config keeps the size it had');
  } finally {
    medium.value = original;
    medium.dispatchEvent(new window.Event('change', { bubbles: true }));
  }
});

// The variables list is this panel's layer list: rows are added, edited through
// Edit and removed. Delete stopped the page with confirm() and neither add nor
// delete said anything beyond a row appearing.
test('variables are added and deleted without a blocking dialog, and say so', async () => {
  const { window } = dom;
  const doc = window.document;
  const original = window.eval('captureWorkspace("variable-panel")');
  const container = doc.getElementById('toastContainer');
  const messages = () => [...container.querySelectorAll('.toast')].map(t => t.textContent);
  try {
    container.innerHTML = '';
    const adding = window.addVariable();
    await answerAskDialog(window, { value: 'TileCount' });
    await adding;
    assert.ok(messages().some(t => t.includes('TileCount') && /added/.test(t)), 'adding a variable is confirmed');
    assert.equal(window.eval('variables.TileCount'), '');
    container.innerHTML = '';
    window.deleteVariable('TileCount');
    assert.equal(window.eval('typeof variables.TileCount'), 'undefined', 'the variable is gone without a confirm()');
    assert.ok(messages().some(t => t.includes('TileCount') && /deleted/.test(t)), 'the delete is reported');
    window.eval('undo()');
    assert.notEqual(window.eval('typeof variables.TileCount'), 'undefined', 'Undo puts the variable back');
  } finally {
    container.innerHTML = '';
    window.restoreSnapshot(original);
  }
});

// Bring to Front / Send to Back live only in the element menu, and that menu
// used to open on a right click alone: a keyboard user could not change the
// stacking order at all, and Escape would have left focus on a hidden button.
test('Shift+F10 opens the element menu from the keyboard and Escape returns focus', () => {
  const { window } = dom;
  const doc = window.document;
  const original = window.eval('captureWorkspace("context-menu-keyboard")');
  const menu = doc.getElementById('contextMenu');
  try {
    const el = window.eval("addElement('button', 90, 90)");
    el.focus();
    assert.equal(doc.activeElement, el, 'canvas elements take focus');
    doc.dispatchEvent(new window.KeyboardEvent('keydown', { key: 'F10', shiftKey: true, bubbles: true }));
    assert.equal(menu.style.display, 'flex', 'the menu opens from the keyboard');
    assert.ok(menu.contains(doc.activeElement), 'focus moves onto its first item');
    doc.dispatchEvent(new window.KeyboardEvent('keydown', { key: 'Escape', bubbles: true }));
    assert.equal(menu.style.display, 'none', 'Escape closes it');
    assert.equal(doc.activeElement, el, 'and the focus comes back to the element');
  } finally {
    menu.style.display = 'none';
    window.restoreSnapshot(original);
  }
});

// window.prompt and window.confirm are gone from the panels: one in-app dialog
// answers both, traps the keyboard, cancels on Escape and hands the focus back
// to whatever opened it.
test('the ask dialog keeps the keyboard, refuses bad input in place and cancels on Escape', async () => {
  const { window } = dom;
  const doc = window.document;
  const dialog = doc.getElementById('askDialog');
  const opener = doc.getElementById('addVariableButton');
  const form = doc.getElementById('askForm');
  const before = window.eval('Object.keys(variables).length');
  try {
    opener.focus();
    const pending = window.addVariable();
    assert.equal(dialog.hasAttribute('hidden'), false, 'the dialog opens instead of a native prompt');
    assert.equal(dialog.contains(doc.activeElement), true, 'focus moves into the dialog');
    assert.equal(doc.activeElement.id, 'askInput', 'and onto the field');

    // A name the player could never substitute is refused without closing.
    doc.getElementById('askInput').value = '9 bad name';
    form.dispatchEvent(new window.Event('submit', { bubbles: true, cancelable: true }));
    assert.equal(dialog.hasAttribute('hidden'), false, 'an invalid name keeps the dialog open');
    assert.equal(doc.getElementById('askError').hidden, false, 'and says why');
    assert.match(doc.getElementById('askError').textContent, /letters, digits or underscores/);
    assert.equal(window.eval('Object.keys(variables).length'), before, 'nothing was added');

    doc.getElementById('askInput').dispatchEvent(new window.KeyboardEvent('keydown', { key: 'Escape', bubbles: true }));
    await pending;
    assert.equal(dialog.hasAttribute('hidden'), true, 'Escape closes it');
    assert.equal(doc.activeElement, opener, 'focus returns to the control that opened it');
    assert.equal(window.eval('Object.keys(variables).length'), before, 'cancel leaves the panel untouched');
  } finally {
    window.closeAskDialog();
  }
});

// Layer rows: without this the pressed button was destroyed by the re-render
// and the focus fell to <body> after a single reorder.
test('the D-pad order list keeps the keyboard on the row it moved and selects it', () => {
  const { window } = dom;
  const doc = window.document;
  const original = window.eval('captureWorkspace("focus-order-keys")');
  try {
    window.eval("addElement('button', 40, 40)");
    window.eval("addElement('button', 40, 200)");
    window.switchTab('focus-properties');
    window.renderFocusOrder();
    const list = doc.getElementById('focusOrderList');
    const labels = [...list.querySelectorAll('button[data-focus-select]')];
    assert.ok(labels.length >= 2, 'the list shows the layers');
    assert.ok(labels[0].getAttribute('aria-label'), 'each row names what it selects');

    const orderBefore = window.eval('focusOrderForScene(currentScene).join(",")');
    labels[0].focus();
    labels[0].dispatchEvent(new window.KeyboardEvent('keydown', { key: 'ArrowDown', bubbles: true }));
    const orderAfter = window.eval('focusOrderForScene(currentScene).join(",")');
    assert.notEqual(orderAfter, orderBefore, 'ArrowDown moves the layer down the order');
    assert.ok(list.contains(doc.activeElement), 'focus stays in the list instead of falling to the body');
    assert.equal(doc.activeElement.dataset.focusSelect !== undefined, true, 'and stays on the moved row');

    const moved = list.querySelector('button[data-focus-select]');
    moved.click();
    assert.equal(
      window.eval(`currentElement === canvas.children[${moved.dataset.focusSelect}]`),
      true,
      'the row selects its layer on the canvas'
    );
  } finally {
    window.restoreSnapshot(original);
    window.switchTab('element-properties');
  }
});

// A clamped grid size has to appear in the box that set it, or the panel shows
// 99 while the layer and the export carry 8.
test('the search-results grid boxes show the size they actually commit', () => {
  const { window } = dom;
  const doc = window.document;
  const original = window.eval('captureWorkspace("grid-boxes")');
  try {
    const el = window.eval("addElement('searchresults', 40, 40)");
    el.click();
    const cols = doc.getElementById('gridColumns');
    const rows = doc.getElementById('gridRows');
    assert.ok(cols && rows, 'the grid boxes are there for a results list');
    cols.value = '99';
    cols.dispatchEvent(new window.Event('change', { bubbles: true }));
    assert.equal(el.getAttribute('data-columns'), '8', 'the layer takes the clamped column count');
    assert.equal(cols.value, '8', 'and the box shows it');
    rows.value = '0';
    rows.dispatchEvent(new window.Event('change', { bubbles: true }));
    assert.equal(el.getAttribute('data-rows'), '1', 'a zero row count is pulled up to one');
    assert.equal(rows.value, '1');
  } finally {
    window.restoreSnapshot(original);
  }
});

test('Export menus keep aria-expanded in step and close on Escape', () => {
  const { window } = dom;
  const doc = window.document;
  const btn = doc.getElementById('headerExportBtn');
  const menu = doc.getElementById('headerExportDropdown');
  btn.click();
  assert.equal(btn.getAttribute('aria-expanded'), 'true');
  assert.ok(menu.classList.contains('open'));
  doc.dispatchEvent(new window.KeyboardEvent('keydown', { key: 'Escape', bubbles: true }));
  assert.equal(btn.getAttribute('aria-expanded'), 'false');
  assert.ok(!menu.classList.contains('open'));
});

test('Delete from the context menu releases the Inspector', () => {
  const { window } = dom;
  const doc = window.document;
  const el = window.eval("addElement('button', 80, 80)");
  el.click();
  el.dispatchEvent(new window.MouseEvent('contextmenu', { bubbles: true, cancelable: true, clientX: 10, clientY: 10 }));
  doc.querySelector('#contextMenu [data-action="delete"]').click();
  assert.equal(el.isConnected, false);
  assert.equal(window.eval('currentElement'), null);
  assert.equal(doc.body.classList.contains('element-selected'), false, 'the Inspector no longer shows the deleted element');
});

// touchstart has to cancel its default so the page does not scroll under a
// drag, and that also cancels the click a tap would produce.
test('a tap selects an element on a touch screen', () => {
  const { window } = dom;
  const el = window.eval("addElement('label', 100, 100)");
  window.eval('clearSelectionState()');
  const touch = (type, target) => {
    const event = new window.Event(type, { bubbles: true, cancelable: true });
    Object.defineProperty(event, 'touches', { value: type === 'touchend' ? [] : [{ clientX: 5, clientY: 5 }] });
    target.dispatchEvent(event);
  };
  touch('touchstart', el);
  touch('touchend', el);
  assert.equal(window.eval('currentElement'), el);
});

test('a plain click records no undo step and a drag records one', () => {
  const { window } = dom;
  const doc = window.document;
  const el = window.eval("addElement('button', 120, 120)");
  const top = () => window.eval('undoStack[undoStack.length - 1]');
  const before = top();
  el.dispatchEvent(new window.MouseEvent('mousedown', { bubbles: true, clientX: 10, clientY: 10 }));
  doc.dispatchEvent(new window.MouseEvent('mouseup', { bubbles: true }));
  assert.equal(top(), before, 'selecting is not an edit');
  el.dispatchEvent(new window.MouseEvent('mousedown', { bubbles: true, clientX: 10, clientY: 10 }));
  doc.dispatchEvent(new window.MouseEvent('mousemove', { bubbles: true, clientX: 60, clientY: 40 }));
  doc.dispatchEvent(new window.MouseEvent('mouseup', { bubbles: true }));
  assert.notEqual(top(), before);
  assert.equal(top().label, 'move');
  assert.notEqual(el.getAttribute('data-x'), '120', 'the element moved');
});

test('component search hides empty categories and explains when nothing matches', () => {
  const { window } = dom;
  const doc = window.document;
  const search = doc.getElementById('componentSearch');
  const sections = [...doc.querySelectorAll('.left-sidebar .component-section')];
  const empty = doc.getElementById('componentSearchEmpty');
  const filter = value => {
    search.value = value;
    search.dispatchEvent(new window.Event('input', { bubbles: true }));
  };
  try {
    filter('search results');
    assert.deepEqual(sections.map(section => section.hidden), [true, true, false]);
    assert.equal(empty.hidden, true);
    filter('no such component');
    assert.ok(sections.every(section => section.hidden));
    assert.equal(empty.hidden, false);
    filter('');
    assert.ok(sections.every(section => !section.hidden));
    assert.ok([...doc.querySelectorAll('.left-sidebar .element[data-type]')].every(el => !el.hidden));
    assert.equal(empty.hidden, true);
  } finally {
    filter('');
  }
});

test('the mobile tab strip follows a drawer that closes on its own', () => {
  const { window } = dom;
  const doc = window.document;
  const own = Object.getOwnPropertyDescriptor(window, 'innerWidth');
  Object.defineProperty(window, 'innerWidth', { configurable: true, value: 400 });
  try {
    const tab = target => doc.querySelector(`.mobile-tab[data-target="${target}"]`);
    tab('left').click();
    assert.ok(doc.getElementById('leftSidebar').classList.contains('open'));
    assert.equal(tab('left').getAttribute('aria-selected'), 'true');
    doc.getElementById('canvas').click(); // a tap outside the drawer closes it
    assert.ok(!doc.getElementById('leftSidebar').classList.contains('open'));
    assert.equal(tab('canvas').getAttribute('aria-selected'), 'true', 'the strip is back on Canvas');
    assert.ok(tab('canvas').classList.contains('active'));
  } finally {
    if (own) Object.defineProperty(window, 'innerWidth', own);
    else delete window.innerWidth;
  }
});


test('snap to grid is optional and respects zoom, bounds and undo', () => {
  const { window } = dom;
  const doc = window.document;
  const toggle = doc.getElementById('snapGridBtn');
  const el = window.eval("addElement('button', 13, 17)");
  Object.defineProperties(el, {
    offsetLeft: { configurable: true, get: () => parseFloat(el.style.left) },
    offsetTop: { configurable: true, get: () => parseFloat(el.style.top) },
    offsetWidth: { configurable: true, value: 120 },
    offsetHeight: { configurable: true, value: 40 },
  });
  const previousScale = window.eval('canvasScale');
  window.eval('canvasScale = 0.5');
  const drag = (dx, dy) => {
    el.dispatchEvent(new window.MouseEvent('mousedown', { bubbles: true, clientX: 10, clientY: 10 }));
    doc.dispatchEvent(new window.MouseEvent('mousemove', { bubbles: true, clientX: 10 + dx, clientY: 10 + dy }));
    doc.dispatchEvent(new window.MouseEvent('mouseup', { bubbles: true }));
  };
  try {
    assert.equal(toggle.getAttribute('aria-pressed'), 'false');
    drag(2, 3);
    assert.equal(el.getAttribute('data-x'), '17');
    assert.equal(el.getAttribute('data-y'), '23');
    toggle.click();
    assert.equal(toggle.getAttribute('aria-pressed'), 'true');
    drag(0, 0);
    assert.equal(el.getAttribute('data-x'), '17', 'a click does not snap an off-grid item');
    drag(5, 5);
    assert.equal(el.getAttribute('data-x'), '24');
    assert.equal(el.getAttribute('data-y'), '32');
    assert.equal(window.eval('undoStack[undoStack.length - 1].label'), 'move');
    window.eval('undo()');
    assert.ok(doc.querySelector('#canvas .element[data-x="17"][data-y="23"]'), 'undo restores the unsnapped location');
    el.style.left = '13px';
    el.style.top = '17px';
    window.beginElementDrag(el, 0, 0);
    window.moveElementDrag(10000, 10000);
    assert.equal(Number(el.getAttribute('data-x')), window.eval('canvasWidth') - 120);
    assert.equal(Number(el.getAttribute('data-y')), window.eval('canvasHeight') - 40);
    window.endElementDrag();
  } finally {
    if (toggle.getAttribute('aria-pressed') === 'true') toggle.click();
    window.eval(`canvasScale = ${previousScale}`);
  }
});

// A canvas size change is an ordinary action (the picker sits above the
// canvas), and it used to damage the design: an auto-sized element (Text
// Browser, Search Results, Text Log carry data-width="auto") had its position
// turned into NaN, a menu dropped anywhere but the bottom edge was clamped
// back to where it was dropped instead of following the new height, and a
// canvas narrower than an element pushed that element to a negative position,
// off the visible area.
test('changing the canvas size keeps every element inside it', () => {
  const { window } = dom;
  const doc = window.document;
  const snapshot = window.eval('captureWorkspace("canvas-resize")');
  const sizeSelect = doc.getElementById('canvasSize');
  try {
    const auto = window.addElement('textbrowser', 1200, 700, false);
    const menu = window.addElement('menu', 40, 100, false);
    const wide = window.addElement('button', 1200, 660, false);

    sizeSelect.value = '1024x768';
    window.updateCanvasSize();
    assert.equal(auto.getAttribute('data-width'), 'auto', 'an auto-sized element keeps its auto width');
    assert.ok(Number.isFinite(Number(auto.getAttribute('data-x'))), `an auto-sized element's x became ${auto.getAttribute('data-x')}`);
    assert.ok(Number.isFinite(Number(auto.getAttribute('data-y'))), `an auto-sized element's y became ${auto.getAttribute('data-y')}`);
    assert.ok(Number(auto.getAttribute('data-x')) <= 1024 && Number(auto.getAttribute('data-y')) <= 768);

    assert.equal(Number(menu.getAttribute('data-y')), 768 - 50, 'the menu follows the new bottom edge');
    assert.equal(parseFloat(menu.style.top), 768 - 50);

    doc.getElementById('customWidth').value = '100';
    doc.getElementById('customHeight').value = '30';
    sizeSelect.value = 'custom';
    window.updateCanvasSize();
    assert.equal(Number(wide.getAttribute('data-x')), 0, 'an element wider than the canvas stays at its left edge');
    assert.equal(Number(wide.getAttribute('data-y')), 0, 'an element taller than the canvas stays at its top edge');
    assert.ok(window.eval('autoSaveTimer'), 'the new canvas size is queued for the autosave, so a reload keeps it');
  } finally {
    window.restoreSnapshot(snapshot);
    window.eval('syncCanvasSizeControls()');
  }
});

// A rename or duplicate onto a name that is already in the scene bar used to
// return without a word: the name was typed, confirmed and quietly dropped.
test('a scene name that is already taken is refused out loud', async () => {
  const { window } = dom;
  const doc = window.document;
  const snapshot = window.eval('captureWorkspace("scene-name-clash")');
  const container = doc.getElementById('toastContainer');
  const messages = () => [...container.querySelectorAll('.toast')].map(t => t.textContent);
  try {
    const scenesBefore = window.eval('Object.keys(scenes).length');
    const existing = window.eval('Object.keys(scenes).find(n => n !== currentScene) ?? currentScene');
    const renaming = window.renameScene();
    await answerAskDialog(window, { value: existing });
    await renaming;
    assert.ok(messages().some(t => t.includes(existing) && /already exists/.test(t)), 'the rename says why it did nothing');
    container.innerHTML = '';
    const duplicating = window.duplicateScene();
    await answerAskDialog(window, { value: existing });
    await duplicating;
    assert.ok(messages().some(t => t.includes(existing) && /already exists/.test(t)), 'the duplicate says why it did nothing');
    assert.equal(window.eval('Object.keys(scenes).length'), scenesBefore, 'no scene was replaced or added');
  } finally {
    container.innerHTML = '';
    window.restoreSnapshot(snapshot);
  }
});

// The property tabs are marked up as a tablist, so they have to behave like
// one: Left/Right move the selection and the list is a single Tab stop.
test('the inspector tablist answers arrow keys', () => {
  const { window } = dom;
  const doc = window.document;
  const tabs = [...doc.querySelectorAll('.properties-tab')];
  try {
    assert.equal(tabs.filter(t => t.tabIndex === 0).length, 1, 'one selected tab is the Tab stop');
    tabs[0].focus();
    tabs[0].dispatchEvent(new window.KeyboardEvent('keydown', { key: 'ArrowRight', bubbles: true }));
    assert.equal(doc.activeElement, tabs[1], 'Right moves to the next tab');
    assert.equal(tabs[1].getAttribute('aria-selected'), 'true');
    assert.equal(tabs[1].tabIndex, 0);
    assert.equal(tabs[0].tabIndex, -1);
    tabs[1].dispatchEvent(new window.KeyboardEvent('keydown', { key: 'ArrowLeft', bubbles: true }));
    assert.equal(doc.activeElement, tabs[0], 'Left wraps back');
  } finally {
    window.eval("switchTab('element-properties')");
  }
});

// Closing a panel that holds the keyboard used to drop the focus on the body,
// so the next Tab started again from the top of the page. The design check
// already returned focus to its own button.
test('closing the AI panel returns focus to the button that opened it', () => {
  const { window } = dom;
  const doc = window.document;
  try {
    window.setAiPanelOpen(true);
    const closeBtn = doc.getElementById('aiPanelToggle');
    closeBtn.focus();
    assert.equal(doc.activeElement, closeBtn, 'the panel takes the keyboard');
    window.setAiPanelOpen(false);
    assert.equal(doc.activeElement.id, 'aiToggleBtn', 'focus returns to the AI toggle, not the body');
  } finally {
    window.setAiPanelOpen(false);
  }
});

// A clean design left the dialog's fallback focus target as the backdrop, a div
// that cannot take focus, so the modal opened with the keyboard still on the
// toolbar behind it.
test('the design check takes the keyboard into the dialog even when nothing is wrong', () => {
  const { window } = dom;
  const doc = window.document;
  const panel = doc.getElementById('validatePanel');
  const opener = doc.getElementById('validateBtn');
  try {
    // A design with nothing wrong: no issue button to land on.
    window.eval('__realValidateProject = validateProject');
    window.eval('validateProject = () => ({ errors: 0, warnings: 0, issues: [] })');
    opener.focus();
    window.openValidationPanel();
    assert.equal(panel.hasAttribute('hidden'), false, 'the dialog opened');
    assert.notEqual(doc.activeElement, doc.body, 'focus did not fall back to the page');
    assert.ok(panel.contains(doc.activeElement), `focus is inside the dialog, got #${doc.activeElement && doc.activeElement.id}`);
  } finally {
    window.eval('validateProject = __realValidateProject');
    window.eval('delete globalThis.__realValidateProject');
    window.closeValidationPanel();
  }
});

// Voice dictation wrote the transcript straight into the textarea, which fires
// no input event, so the words sat in the box while Suggest and Generate stayed
// disabled; Clear left them enabled over an empty box.
test('the AI send buttons follow the composer text wherever it comes from', () => {
  const { window } = dom;
  const doc = window.document;
  const prompt = doc.getElementById('aiPrompt');
  const suggest = doc.getElementById('aiSuggestBtn');
  const generate = doc.getElementById('aiGenerateBtn');
  try {
    prompt.value = '';
    prompt.dispatchEvent(new window.Event('input', { bubbles: true }));
    assert.equal(suggest.disabled, true, 'an empty box has nothing to send');
    window.setAiPromptText('add a media tile and a search bar');
    assert.equal(prompt.value, 'add a media tile and a search bar');
    assert.equal(suggest.disabled, false, 'dictated words are sendable straight away');
    assert.equal(generate.disabled, false);
    doc.getElementById('aiClearBtn').click();
    assert.equal(prompt.value, '', 'Clear empties the composer');
    assert.equal(suggest.disabled, true, 'and turns the buttons off again');
  } finally {
    window.setAiPromptText('');
  }
});

// Every toast lived exactly three seconds, so the sentence an import or a
// failed share produces disappeared while it was still being read.
test('a long toast stays up long enough to read it', async () => {
  const { window } = dom;
  const container = window.document.getElementById('toastContainer');
  const long = 'Could not open shared design: ' + 'the link is truncated. '.repeat(9);
  try {
    container.innerHTML = '';
    window.showToast('Saved');
    window.showToast(long, 'error');
    await new Promise(resolve => setTimeout(resolve, 4200));
    const left = [...container.querySelectorAll('.toast')].map(t => t.textContent);
    assert.deepEqual(left, [long], 'the short toast is gone, the long one is still readable');
  } finally {
    container.innerHTML = '';
  }
});

test('alignment guides are optional, zoom-aware and never change or save the layout', () => {
  const { window } = dom;
  const doc = window.document;
  const canvas = doc.getElementById('canvas');
  const toggle = doc.getElementById('alignmentGuidesBtn');
  const overlay = doc.getElementById('alignmentGuides');
  const vertical = overlay.querySelector('.alignment-guide--vertical');
  const horizontal = overlay.querySelector('.alignment-guide--horizontal');
  const hidden = [...canvas.children].map(el => [el, el.hidden]);
  hidden.forEach(([el]) => { el.hidden = true; });
  const el = window.addElement('button', 60, 20);
  const target = window.addElement('button', 100, 40);
  const layout = (item, width, height) => Object.defineProperties(item, {
    offsetLeft: { configurable: true, get: () => parseFloat(item.style.left) },
    offsetTop: { configurable: true, get: () => parseFloat(item.style.top) },
    offsetWidth: { configurable: true, value: width },
    offsetHeight: { configurable: true, value: height },
  });
  layout(el, 20, 20);
  layout(target, 40, 20);
  const previousScale = window.eval('canvasScale');
  window.eval('canvasScale = 0.5');
  try {
    assert.equal(toggle.getAttribute('aria-pressed'), 'false');
    window.beginElementDrag(el, 0, 0);
    window.moveElementDrag(10.5, 11);
    assert.equal(overlay.hidden, true, 'guides are off by default');
    window.endElementDrag();
    el.style.left = '60px'; el.style.top = '20px';
    toggle.click();
    assert.equal(toggle.getAttribute('aria-pressed'), 'true');
    window.beginElementDrag(el, 0, 0);
    window.moveElementDrag(10.5, 11);
    assert.equal(el.getAttribute('data-x'), '81', 'guides do not snap the element');
    assert.equal(el.getAttribute('data-y'), '42');
    assert.equal(overlay.hidden, false);
    assert.equal(vertical.hidden, false);
    assert.equal(horizontal.hidden, false);
    assert.equal(vertical.style.left, '50px');
    assert.equal(horizontal.style.top, '20px');
    window.saveCurrentScene();
    assert.equal(window.eval('scenes[currentScene].some(el => el.id === "alignmentGuides")'), false);
    window.moveElementDrag(70, 90);
    assert.equal(overlay.hidden, true, 'no match hides the guides');
    window.moveElementDrag(10.5, 11);
    toggle.click();
    assert.equal(overlay.hidden, true, 'turning guides off clears them mid-drag');
    toggle.click();
    window.moveElementDrag(10.5, 11);
    window.endElementDrag();
    assert.equal(overlay.hidden, true, 'guides disappear on release');
  } finally {
    window.endElementDrag();
    if (toggle.getAttribute('aria-pressed') === 'true') toggle.click();
    window.eval(`canvasScale = ${previousScale}`);
    el.remove(); target.remove();
    hidden.forEach(([item, value]) => { item.hidden = value; });
    window.saveCurrentScene();
  }
});

test('safe-area guide is optional, zoom-aware and excluded from the design', () => {
  const { window } = dom;
  const doc = window.document;
  const toggle = doc.getElementById('safeAreaBtn');
  const overlay = doc.getElementById('safeAreaOverlay');
  const original = window.eval('captureWorkspace("safe-area-test")');
  const previousScale = window.eval('canvasScale');
  const previousManual = window.eval('zoomIsManual');
  try {
    window.eval('canvasWidth = 1280; canvasHeight = 720; syncCanvasSizeControls(); applyCanvasScale(1)');
    const before = JSON.stringify(window.eval('captureWorkspace("safe-area-test")'));
    const configBefore = JSON.stringify(window.buildEditorConfig());
    const undoCount = window.eval('undoStack.length');
    assert.equal(toggle.getAttribute('aria-pressed'), 'false');
    assert.equal(overlay.hidden, true);
    toggle.click();
    assert.equal(toggle.getAttribute('aria-pressed'), 'true');
    assert.equal(overlay.hidden, false);
    assert.equal(overlay.style.left, '32px');
    assert.equal(overlay.style.top, '32px');
    assert.equal(overlay.style.width, '1216px');
    assert.equal(overlay.style.height, '656px');
    window.applyCanvasScale(0.5);
    assert.equal(overlay.style.left, '16px');
    assert.equal(overlay.style.top, '16px');
    assert.equal(overlay.style.width, '608px');
    assert.equal(overlay.style.height, '328px');
    assert.equal(JSON.stringify(window.eval('captureWorkspace("safe-area-test")')), before);
    assert.equal(JSON.stringify(window.buildEditorConfig()), configBefore);
    assert.equal(window.eval('undoStack.length'), undoCount);
    window.eval('canvasWidth = 1024; canvasHeight = 768; syncCanvasSizeControls()');
    assert.equal(overlay.hidden, true, 'guide is hidden on another device size');
    assert.equal(toggle.getAttribute('aria-pressed'), 'true', 'choice is remembered');
    window.eval('canvasWidth = 1280; canvasHeight = 720; syncCanvasSizeControls()');
    assert.equal(overlay.hidden, false, 'guide returns on the handheld canvas');
    window.enterPreviewMode();
    assert.equal(overlay.hidden, true, 'guide is hidden in preview');
    window.exitPreviewMode();
    assert.equal(overlay.hidden, false, 'guide returns after preview');
    toggle.click();
    assert.equal(overlay.hidden, true);
    assert.equal(toggle.getAttribute('aria-pressed'), 'false');
  } finally {
    if (window.eval('previewMode')) window.exitPreviewMode();
    if (toggle.getAttribute('aria-pressed') === 'true') toggle.click();
    window.restoreSnapshot(original);
    window.eval(`zoomIsManual = ${previousManual}`);
    window.applyCanvasScale(previousScale);
  }
});

test('AI keys are session-only, legacy keys are removed and providers do not share keys', async () => {
  const { window } = dom;
  const doc = window.document;
  const provider = doc.getElementById('aiProvider');
  const key = doc.getElementById('aiApiKey');
  assert.equal(window.localStorage.getItem('jukahub-ai-key'), null);
  assert.equal(window.localStorage.getItem('jukahub-ai-provider'), null);
  provider.value = 'openai';
  provider.dispatchEvent(new window.Event('change'));
  key.value = 'temporary-test-key';
  const originalFetch = window.fetch;
  let request;
  window.fetch = async (url, options) => {
    request = { url, options };
    return { ok: true, json: async () => ({ choices: [{ message: { content: 'test reply' } }] }) };
  };
  try {
    const prompt = doc.getElementById('aiPrompt');
    prompt.value = 'add a tile';
    prompt.dispatchEvent(new window.Event('input', { bubbles: true }));
    doc.getElementById('aiSuggestBtn').click();
    await new Promise(resolve => setTimeout(resolve, 0));
    assert.equal(request.url, 'https://api.openai.com/v1/chat/completions');
    assert.equal(request.options.headers.Authorization, 'Bearer temporary-test-key');
    assert.equal(window.localStorage.getItem('jukahub-ai-key'), null);
    provider.value = 'anthropic';
    provider.dispatchEvent(new window.Event('change'));
    assert.equal(key.value, '', 'switching providers clears the old provider key');
    key.value = 'second-test-key';
    doc.getElementById('aiKeyClearBtn').click();
    assert.equal(key.value, '');
    assert.equal(window.localStorage.getItem('jukahub-ai-key'), null);
  } finally {
    window.fetch = originalFetch;
    provider.value = 'free';
    provider.dispatchEvent(new window.Event('change'));
  }
});

test('a missing or malformed AI key reports a sentence and keeps the request', async () => {
  const { window } = dom;
  const doc = window.document;
  const provider = doc.getElementById('aiProvider');
  const key = doc.getElementById('aiApiKey');
  const prompt = doc.getElementById('aiPrompt');
  const status = doc.getElementById('aiStatus');
  const originalFetch = window.fetch;
  let calls = 0;
  window.fetch = async () => { calls++; throw new Error('fetch must not run with a bad key'); };
  try {
    provider.value = 'openai';
    provider.dispatchEvent(new window.Event('change'));
    key.value = '';
    prompt.value = 'add a tile';
    prompt.dispatchEvent(new window.Event('input', { bubbles: true }));
    doc.getElementById('aiSuggestBtn').click();
    await new Promise(resolve => setTimeout(resolve, 0));
    assert.equal(calls, 0, 'an empty key must not reach the provider');
    assert.match(status.textContent, /required/i);
    assert.equal(prompt.value, 'add a tile', 'the request is kept for another try');

    key.value = 'bad\tkey';
    doc.getElementById('aiSuggestBtn').click();
    await new Promise(resolve => setTimeout(resolve, 0));
    assert.equal(calls, 0, 'a key with a line break must not reach the provider');
    assert.match(status.textContent, /line break|control character/i);
    assert.equal(prompt.value, 'add a tile');

    key.value = 'sk-test';
    window.fetch = async () => {
      calls++;
      return { ok: true, status: 200, json: async () => { throw new SyntaxError('Unexpected token <'); } };
    };
    doc.getElementById('aiSuggestBtn').click();
    await new Promise(resolve => setTimeout(resolve, 0));
    assert.equal(calls, 1);
    assert.match(status.textContent, /unreadable reply/i);
    assert.equal(prompt.value, 'add a tile', 'an HTML error page keeps the request');
  } finally {
    window.fetch = originalFetch;
    key.value = '';
    provider.value = 'free';
    provider.dispatchEvent(new window.Event('change'));
    prompt.value = '';
    prompt.dispatchEvent(new window.Event('input', { bubbles: true }));
  }
});

test('design check lints for the handheld panel, not the desktop canvas', () => {
  const result = dom.window.validateProject({
    scenes: [{
      name: 'Home',
      elements: [
        { type: 'label', text: 'tiny', x: 200, y: 200, width: 260, height: 40, font: 'small' },
        { type: 'button', text: 'Edge', x: 4, y: 4, width: 120, height: 48 },
      ],
    }],
    variables: { fontSizes: { small: 10, medium: 24 } },
  });
  const codes = result.issues.map(issue => issue.code);
  assert.ok(codes.includes('handheld-type'), `expected a handheld-type warning, got ${codes.join(', ')}`);
  assert.ok(codes.includes('safe-area'), `expected a safe-area warning, got ${codes.join(', ')}`);
});

test('a legible, inset design raises no handheld lint warnings', () => {
  const result = dom.window.validateProject({
    scenes: [{
      name: 'Home',
      elements: [{ type: 'button', text: 'Play', x: 120, y: 120, width: 220, height: 48 }],
    }],
    variables: { fontSizes: { medium: 24 } },
  });
  const offenders = result.issues.filter(issue => ['handheld-type', 'safe-area', 'scene-density'].includes(issue.code));
  // The issue list is a page-realm array, so compare its length rather than
  // deep-comparing across realms.
  assert.equal(offenders.length, 0, `unexpected warnings: ${offenders.map(issue => issue.code).join(', ')}`);
});

test('the corner warning fires only for controls that reach a rounded corner', () => {
  // Every control of a design with a 24 px gutter used to be called clipped,
  // including a search field 72 px below the top edge: only the four corner
  // squares are cut, so the test has to see both edges.
  const result = dom.window.validateProject({
    scenes: [{
      name: 'Tube',
      elements: [
        { type: 'input', text: '', x: 24, y: 72, width: 520, height: 48 },
        { type: 'button', text: 'Load Playlist', x: 24, y: 600, width: 220, height: 44 },
        { type: 'button', text: 'Corner', x: 24, y: 8, width: 220, height: 44 },
      ],
    }],
  });
  const flagged = result.issues.filter(issue => issue.code === 'safe-area');
  assert.equal(flagged.length, 1, `expected only the control in the corner to be flagged, got: ${flagged.map(issue => issue.where).join(' | ')}`);
  assert.match(flagged[0].where, /Corner/);
});

test('the shipped media and games screens raise no corner warnings', () => {
  const config = JSON.parse(fs.readFileSync(path.join(root, 'player/jukaconfig.json'), 'utf8'));
  const media = ['Tube', 'IPStream', 'LiveTV', 'Podcasts', 'Recordings', 'Tickers', 'Favorites', 'Games'];
  const result = dom.window.validateProject(config);
  const flagged = Array.from(result.issues)
    .filter(issue => issue.code === 'safe-area' && media.some(name => issue.where.startsWith(`Scene “${name}”`)));
  // A page-realm array, so compare the length rather than deep-equality.
  assert.equal(flagged.length, 0, `the app's own media and games controls reach a corner: ${flagged.map(issue => issue.where).join(' | ')}`);
});

test('no helper label on the media and games screens is drawn over another element', () => {
  // A label with no size in the config is laid out from its text, the same way
  // the canvas measures it (font size × 1.4 for a line). The hint above a list
  // used to start only 25 px below, so its descenders ran through the list's
  // top edge on the device and the canvas.
  const config = JSON.parse(fs.readFileSync(path.join(root, 'player/jukaconfig.json'), 'utf8'));
  const scenes = new Set(['Tube', 'IPStream', 'LiveTV', 'Podcasts', 'Recordings', 'Tickers', 'Favorites', 'Games']);
  const box = el => {
    const fontSize = dom.window.getFontSize(el.font || 'medium');
    const measured = dom.window.calculateTextDimensions(el.text || el.type, fontSize);
    const width = el.width === '' || el.width === null || el.width === undefined ? measured.width : Number(el.width);
    const height = el.height === '' || el.height === null || el.height === undefined ? measured.height : Number(el.height);
    return { x: Number(el.x) || 0, y: Number(el.y) || 0, width, height };
  };
  const problems = [];
  for (const scene of config.scenes) {
    if (!scenes.has(scene.name)) continue;
    const boxes = scene.elements.map(el => ({ type: el.type, text: String(el.text || ''), ...box(el) }));
    boxes.forEach((a, i) => {
      if (a.type !== 'label') return;
      boxes.forEach((b, j) => {
        if (i === j) return;
        const across = Math.min(a.x + a.width, b.x + b.width) - Math.max(a.x, b.x);
        const down = Math.min(a.y + a.height, b.y + b.height) - Math.max(a.y, b.y);
        if (across > 1 && down > 1) {
          problems.push(`${scene.name}: “${a.text.slice(0, 24)}…” covers the ${b.type} at y ${b.y} by ${down} px`);
        }
      });
    });
  }
  assert.deepEqual(problems, []);
});

test('a crowded scene says it will scroll on the handheld', () => {
  const elements = Array.from({ length: 26 }, (_, i) => ({
    type: 'button', text: `Row ${i + 1}`, x: 120, y: 40 + (i % 12) * 50, width: 220, height: 40,
  }));
  const result = dom.window.validateProject({ scenes: [{ name: 'Home', elements }] });
  assert.ok(result.issues.some(issue => issue.code === 'scene-density'), 'expected a scene-density warning');
});

// Icons are inline SVG drawn by builder-icons.js; Font Awesome is gone. Every
// placeholder the page ships must be drawn once the builder is up, as real SVG
// elements, and nothing may still carry an icon-font class.
test('every icon on the page is drawn from builder-icons.js', () => {
  const { document } = dom.window;
  assert.equal(document.querySelectorAll('i').length, 0, 'an <i> icon element is still in the page');
  const faClassed = [...document.querySelectorAll('[class]')]
    .filter(el => [...el.classList].some(cls => /^fa[srb]?$|^fa-/.test(cls)))
    .map(el => el.outerHTML.slice(0, 80));
  assert.deepEqual(faClassed, []);
  const icons = [...document.querySelectorAll('svg.ico')];
  assert.ok(icons.length >= 100, `only ${icons.length} icons on the page`);
  const blank = icons.filter(svg => !svg.querySelector('path, circle, rect')).map(svg => svg.outerHTML.slice(0, 80));
  assert.deepEqual(blank, [], 'icons left undrawn');
  for (const svg of icons) {
    assert.equal(svg.getAttribute('aria-hidden'), 'true', 'icons are decorative');
    assert.equal(svg.getAttribute('viewBox'), '0 0 24 24');
    assert.equal(svg.firstElementChild.namespaceURI, 'http://www.w3.org/2000/svg', 'icon shapes must be SVG elements, not HTML ones');
  }
});

test('the tables that pick icons only name drawings builder-icons.js has', () => {
  const { window } = dom;
  const known = new Set(window.eval('Object.keys(BUILDER_ICONS)'));
  const named = window.eval(`[
    ...Object.values(HOME_ICON_NAMES), ...Object.values(TILE_ICON_NAMES),
    ...TILE_ICON_NEEDLES.map(entry => entry[1]), TILE_ICON_FALLBACK, HOME_ICON_FALLBACK,
    ...MOBILE_COMPONENTS.map(component => component.icon),
    ...Object.values(TEXT_BROWSER_SOURCES).map(source => source.icon), textBrowserSource('web').icon
  ]`);
  assert.deepEqual([...new Set(named)].filter(name => !known.has(name)), []);
});

test('iconSvg keeps markup inert and draws nothing for a name it does not know', () => {
  const { window } = dom;
  const holder = window.document.createElement('template');
  holder.innerHTML = window.iconSvg('close', 'extra" onload="alert(1)');
  const svg = holder.content.firstElementChild;
  assert.deepEqual([...svg.classList], ['ico', 'extra', 'onloadalert1']);
  assert.equal(svg.getAttribute('onload'), null);
  assert.equal(svg.getAttribute('data-icon'), 'close');

  const before = iconWarnings.length;
  holder.innerHTML = window.iconSvg('no-such-icon');
  const empty = holder.content.firstElementChild;
  assert.equal(empty.getAttribute('data-icon'), null);
  assert.equal(empty.childElementCount, 0);
  assert.equal(window.createIcon('no-such-icon').childElementCount, 0);
  assert.deepEqual(iconWarnings.slice(before), ['builder-icons: no icon named "no-such-icon"'], 'an unknown name is reported once');
  iconWarnings.splice(before);
});

// Inter has no U+2715, no emoji and no U+2192: the remove badge, the Text
// Browser label and a few strings used to come out in a fallback font.
test('canvas badges and Text Browser labels draw icons, not fallback-font glyphs', () => {
  const { window } = dom;
  const el = window.addElement('textbrowser', 40, 40, false);
  try {
    const icon = el.querySelector('.tb-source-icon');
    assert.ok(icon, 'the Text Browser draws its source');
    assert.equal(icon.getAttribute('data-icon'), 'monitor');
    assert.equal(el.querySelector('.text-content').textContent, 'System');
    assert.equal(window.synthesizedTextFor(el), 'System');
    window.setTextBrowserLabel(el, 'json');
    assert.equal(el.querySelectorAll('.tb-source-icon').length, 1, 'switching the source replaces the icon');
    assert.equal(el.querySelector('.tb-source-icon').getAttribute('data-icon'), 'clipboard');
    assert.equal(el.querySelector('.text-content').textContent, 'JSON');
    const badge = el.querySelector('.remove-button');
    assert.ok(badge.querySelector('svg.ico[data-icon="close"]'), 'the remove badge draws the close icon');
    assert.equal(badge.textContent.trim(), '', 'no text glyph left in the badge');
  } finally {
    el.remove();
    window.eval('scenes[currentScene].pop()');
  }

  // Imported: the label is the canvas's, so the export keeps the config's text.
  const imported = window.createElementFromData({ type: 'textbrowser', x: 0, y: 0, width: 300, height: 200, source: 'zeroconf', text: 'Peers' }, '');
  assert.equal(imported.querySelector('.tb-source-icon').getAttribute('data-icon'), 'search');
  assert.equal(imported.querySelector('.text-content').textContent, 'Zeroconf');
  assert.equal(window.elementToConfig(imported).text, 'Peers');

  // Both states of the icon-only toggles.
  const toggle = window.document.getElementById('darkModeToggle');
  window.setThemeToggleLabel(true);
  assert.equal(toggle.querySelector('svg.ico').getAttribute('data-icon'), 'sun');
  window.setThemeToggleLabel(false);
  assert.equal(toggle.querySelector('svg.ico').getAttribute('data-icon'), 'moon');
  const preview = window.document.getElementById('previewToggle');
  window.setPreviewButtonLabel(true);
  assert.equal(preview.querySelector('svg.ico').getAttribute('data-icon'), 'close');
  window.setPreviewButtonLabel(false);
  assert.equal(preview.querySelector('svg.ico').getAttribute('data-icon'), 'eye');
});

test('the live builder sends the code as a header and reports a held design as waiting', async () => {
  const { window } = dom;
  const doc = window.document;
  const live = window.JukaLiveBuilder;
  assert.ok(live, 'the live builder module is loaded');
  const design = {
    AppName: 'JukaHub', Width: 1280, Height: 720,
    scenes: [{ name: 'Main', elements: [{ type: 'label', text: 'Hi', x: 10, y: 10, width: 200, height: 40 }] }],
  };
  const originalFetch = window.fetch;
  const calls = [];
  let pushAnswer = { status: 202, body: { ok: true, quarantined: true, message: 'This design waits for approval on the device.', details: ['“Play” on Main runs the program “sh x”'] } };
  window.fetch = async (url, options) => {
    const target = String(url);
    calls.push({ url: target, options: options || {} });
    if (target.endsWith('/api/health')) {
      return { ok: true, status: 200, json: async () => ({ ok: true, service: 'jukahub-live-builder', device: 'Smart Pro', schemaVersion: 1, pushes: 0 }) };
    }
    const answer = pushAnswer;
    return { ok: answer.status >= 200 && answer.status < 300, status: answer.status, json: async () => answer.body };
  };
  try {
    doc.getElementById('deviceUrl').value = '192.168.1.50:8422';
    doc.getElementById('deviceCode').value = '123456';
    assert.equal(await live.connect({ silent: true }), true);
    const before = live.getState().lastHash;

    assert.equal(await live.pushConfig(design, { silent: true }), true);
    const post = calls.find(c => c.options.method === 'POST');
    assert.ok(post, 'the design was posted');
    assert.equal(post.url, 'http://192.168.1.50:8422/api/design');
    // The code is the HMAC key, never a header: a capture cannot replay it.
    assert.ok(post.options.headers['X-Live-Builder-Signature'], 'the request is signed');
    assert.ok(post.options.headers['X-Live-Builder-Nonce'], 'the request has a nonce');
    assert.equal(post.options.headers['X-Live-Builder-Code'], undefined);
    assert.ok(calls.every(c => !/[?&]code=/.test(c.url)), 'the code never travels in the URL');
    assert.match(doc.getElementById('deviceStateText').textContent, /Waiting for approval/);
    assert.match(doc.getElementById('deviceMeta').textContent, /runs the program/);
    assert.equal(live.getState().lastHash, before, 'a held design does not count as synced');

    pushAnswer = { status: 409, body: { error: 'a design is already waiting for approval on the device — accept or reject it there first' } };
    assert.equal(await live.pushConfig(design, { silent: true }), false);
    assert.match(doc.getElementById('deviceStateText').textContent, /waiting on the handheld/);
    assert.match(doc.getElementById('deviceMeta').textContent, /already waiting/);

    pushAnswer = { status: 429, body: { error: 'too many wrong pairing codes — try again in 5 minutes' } };
    assert.equal(await live.pushConfig(design, { silent: true }), false);
    assert.match(doc.getElementById('deviceStateText').textContent, /Too many wrong codes/);
    assert.match(doc.getElementById('deviceMeta').textContent, /5 minutes/);
  } finally {
    window.fetch = originalFetch;
    window.localStorage.removeItem('jukahub-live-device');
  }
});

test('a link can suggest a device address but never receives the saved pairing code', async () => {
  const { window } = dom;
  const doc = window.document;
  const live = window.JukaLiveBuilder;
  const originalFetch = window.fetch;
  const calls = [];
  window.fetch = async (url, options) => {
    calls.push({ url: String(url), options: options || {} });
    return { ok: true, status: 200, json: async () => ({ ok: true, service: 'jukahub-live-builder', device: 'Smart Pro', schemaVersion: 1, pushes: 0 }) };
  };
  try {
    doc.getElementById('deviceUrl').value = '192.168.1.50:8422';
    doc.getElementById('deviceCode').value = '123456';
    assert.equal(await live.connect({ silent: true }), true);
    const saved = live.getState();
    assert.equal(saved.code, '123456');
    calls.length = 0;

    // A shared link names another host: nothing is saved and nothing connects.
    assert.equal(live.suggestFromLink('?device=https://attacker.example&code=999999'), 'https://attacker.example:8422');
    await new Promise(resolve => setTimeout(resolve, 0));
    assert.equal(calls.length, 0, 'a link alone contacts nothing');
    assert.equal(live.getState().url, saved.url);
    assert.equal(live.getState().code, '123456', 'a code in a link is ignored');

    // The panel offers the suggestion; Connect goes there, but without the
    // code saved for the other device.
    live.openPanel();
    assert.equal(doc.getElementById('deviceUrl').value, 'attacker.example:8422');
    calls.length = 0;
    assert.equal(await live.connect({ silent: true }), true);
    const toLink = calls.filter(c => c.url.includes('//attacker.example:8422/'));
    assert.ok(toLink.length > 0, 'Connect used the address in the field');
    assert.ok(calls.every(c => !(c.options.headers || {})['X-Live-Builder-Signature']), 'the saved code was not used');
    assert.equal(live.getState().code, '');
    assert.equal(doc.getElementById('deviceCode').value, '');
    live.closePanel();
  } finally {
    window.fetch = originalFetch;
    window.localStorage.removeItem('jukahub-live-device');
  }
});

test('a pairing code stays with the address it was saved for, even past an invalid one', async () => {
  const { window } = dom;
  const doc = window.document;
  const live = window.JukaLiveBuilder;
  const originalFetch = window.fetch;
  const calls = [];
  window.fetch = async (url, options) => {
    calls.push({ url: String(url), options: options || {} });
    return { ok: true, status: 200, json: async () => ({ ok: true, service: 'jukahub-live-builder', device: 'Smart Pro', schemaVersion: 1, pushes: 0 }) };
  };
  try {
    doc.getElementById('deviceUrl').value = '192.168.1.50:8422';
    doc.getElementById('deviceCode').value = '123456';
    assert.equal(await live.connect({ silent: true }), true);
    assert.equal(live.getState().codeUrl, 'http://192.168.1.50:8422');

    // Something that is not an address changes nothing and contacts nothing.
    doc.getElementById('deviceUrl').value = 'http://[bad';
    calls.length = 0;
    assert.equal(await live.connect({ silent: true }), false);
    assert.equal(await live.push(), false);
    assert.equal(calls.length, 0, 'an invalid address contacts nothing');
    assert.match(doc.getElementById('deviceStateText').textContent, /not valid/);
    assert.equal(live.getState().url, 'http://192.168.1.50:8422');
    assert.equal(live.getState().code, '123456');
    assert.equal(live.getState().codeUrl, 'http://192.168.1.50:8422');

    // The next valid address is still another device: the code stays behind.
    doc.getElementById('deviceUrl').value = '192.168.1.99:8422';
    assert.equal(await live.connect({ silent: true }), true);
    assert.ok(calls.some(c => c.url.includes('//192.168.1.99:8422/')), 'Connect used the new address');
    assert.ok(calls.every(c => !(c.options.headers || {})['X-Live-Builder-Signature']), 'the code was not used for the other device');
    assert.equal(live.getState().code, '');
    assert.equal(doc.getElementById('deviceCode').value, '');

    // A code typed for the new address belongs to it.
    doc.getElementById('deviceCode').value = '654321';
    calls.length = 0;
    assert.equal(await live.connect({ silent: true }), true);
    assert.ok(calls[0].options.headers['X-Live-Builder-Signature'], 'the newly typed code signed the request');
    assert.equal(calls[0].options.headers['X-Live-Builder-Code'], undefined);
    assert.equal(live.getState().codeUrl, 'http://192.168.1.99:8422');
    const saved = JSON.parse(window.localStorage.getItem('jukahub-live-device'));
    assert.equal(saved.code, '654321');
    assert.equal(saved.codeUrl, 'http://192.168.1.99:8422');
  } finally {
    window.fetch = originalFetch;
    window.localStorage.removeItem('jukahub-live-device');
  }
});

// Last on purpose: every test above builds icons, so any name builder-icons.js
// does not draw has had its chance to warn by now.
test('nothing asked builder-icons.js for an icon it does not draw', () => {
  assert.deepEqual(iconWarnings, []);
});
