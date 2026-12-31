// The web builder used to be one 8,000-line script.js. These checks keep the
// split real: the page must select the ES-module entry in modern browsers and
// the same concern files as classic nomodule fallbacks for jsdom, while the
// module entry must import every concern in the fallback's order. Run with
// BUILDER_ROOT pointing at a checkout to make the same check against another
// tree (useful for the red half of the red/green proof).
import { test } from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

const repoRoot = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '../..');
const root = process.env.BUILDER_ROOT ? path.resolve(process.env.BUILDER_ROOT) : repoRoot;
const read = rel => fs.readFileSync(path.join(root, rel), 'utf8');

const concerns = [
  'core', 'history', 'canvas', 'events', 'scenes', 'elements', 'inspector',
  'io', 'validation', 'exporting', 'sharing', 'loading', 'settings', 'widgets',
  'ai', 'ai-prompts', 'actions',
];

test('the web builder loads concern modules, with the classic fallback kept', () => {
  const html = read('index.html');
  const mainTag = /<script src="([^"]+)" type="module"><\/script>/.exec(html);
  assert.ok(mainTag, 'index.html has no module entry');
  assert.equal(mainTag[1], 'web/builder/main.js');

  const fallback = [...html.matchAll(/<script src="web\/builder\/([^"]+)\.js" nomodule><\/script>/g)].map(m => m[1]);
  assert.deepEqual(fallback, concerns, 'the nomodule fallback must load the same concerns in module order');

  const boot = [...html.matchAll(/<script src="script\.js"([^>]*)><\/script>/g)];
  assert.equal(boot.length, 1, 'the shared bootstrap must be loaded exactly once');
  assert.doesNotMatch(boot[0][1], /nomodule/, 'the bootstrap is shared by both paths');
  assert.doesNotMatch(read('web/builder/core.js'), /serviceWorker\.register/, 'core must not register the worker a second time');

  const main = read('web/builder/main.js');
  const imports = [...main.matchAll(/^import '\.\/([^']+)\.js';/gm)].map(m => m[1]);
  assert.deepEqual(imports, concerns, 'main.js must import every concern in the fallback order');
  assert.match(main, /export const BUILDER_CONCERNS/);

  // jsdom cannot execute module scripts, so the concern files must exist and
  // must not accidentally become module-only syntax. The shared bootstrap
  // remains the only service-worker registration in both paths.
  const fallbackEntry = read('script.js');
  assert.match(fallbackEntry, /serviceWorker\.register\('\.\/sw\.js'\)/);
  assert.doesNotMatch(fallbackEntry, /function createVariableItem/, 'script.js is still carrying builder code');
  assert.ok(fallbackEntry.split(/\r?\n/).length < 80, 'script.js should only be the shared bootstrap');
  assert.equal([...fallbackEntry.matchAll(/serviceWorker\.register\('\.\/sw\.js'\)/g)].length, 1);

  for (const name of concerns) {
    const source = read(`web/builder/${name}.js`);
    assert.ok(source.length > 100, `${name}.js is empty`);
    assert.doesNotMatch(source, /^\s*(?:import|export)\s/m, `${name}.js cannot run in the classic fallback`);
  }

  // Spot-check that the old concerns moved, rather than being copied into a
  // still-monolithic entry point.
  assert.match(read('web/builder/inspector.js'), /function showElementProperties/);
  assert.match(read('web/builder/canvas.js'), /function enterPreviewMode/);
  assert.match(read('web/builder/ai.js'), /const AI = \(\(\) =>/);
  assert.match(read('web/builder/scenes.js'), /function loadScene/);
  assert.match(read('web/builder/io.js'), /function elementRawData/);
  assert.match(read('web/builder/validation.js'), /function createVariableItem/);
  assert.match(main, /import '\.\.\/\.\.\/builder-gallery\.js';/);

  const csp = /Content-Security-Policy:([^\r\n]+)/.exec(read('_headers'))?.[1] || '';
  assert.match(csp, /script-src 'self'/);
  assert.doesNotMatch(csp, /script-src[^;]*(?:unsafe-eval|unsafe-inline)/);
});
