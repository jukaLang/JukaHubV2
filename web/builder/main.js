// web/builder/main.js — the ES-module entry point for the web builder.
//
// Each concern below is a separate file. Browsers with module support load this
// graph; the classic fallback in index.html loads the same files in the same
// order for jsdom and older browsers. The concern files publish the original
// top-level functions and state through live globalThis properties so the
// existing editor tests and the other concerns keep the same public surface.

import './core.js';
import './history.js';
import './canvas.js';
import './events.js';
import './scenes.js';
import './elements.js';
import './inspector.js';
import './io.js';
import './validation.js';
import './exporting.js';
import './sharing.js';
import './loading.js';
import './settings.js';
import './widgets.js';
import './ai.js';
import './ai-prompts.js';
import './actions.js';
import '../../builder-device.js';
import '../../builder-gallery.js';

// Useful to the page and to tests that want to assert the split stayed split.
export const BUILDER_CONCERNS = Object.freeze([
  'core',
  'history',
  'canvas',
  'events',
  'scenes',
  'elements',
  'inspector',
  'io',
  'validation',
  'exporting',
  'sharing',
  'loading',
  'settings',
  'widgets',
  'ai',
  'ai-prompts',
  'actions',
]);
