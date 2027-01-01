// web/builder/ai.js — the AI assistant panel and provider/voice integration.
//
// Loaded by web/builder/main.js as an ES module in browsers, and by the classic
// fallback script.js (for jsdom and older browsers) in the same order. The
// original editor's globals stay reachable through the live properties below:
// tests and the other concerns use the same public surface.

const AI = (() => {
  const $ = (id) => document.getElementById(id);
  const providerEl = $('aiProvider');
  const keyEl = $('aiApiKey');
  const keyClearBtn = $('aiKeyClearBtn');
  const keyRowEl = $('aiKeyRow');
  const promptEl = $('aiPrompt');
  const suggestBtn = $('aiSuggestBtn');
  const generateBtn = $('aiGenerateBtn');
  const clearBtn = $('aiClearBtn');
  const outputEl = $('aiOutput');
  const copyBtn = $('aiCopyBtn');
  const applyBtn = $('aiApplyBtn');
  const statusEl = $('aiStatus');

  const LEGACY_KEY_NAME = 'jukahub-ai-key';
  const LEGACY_PROVIDER_NAME = 'jukahub-ai-provider';

  const FREE_PROVIDER = 'free';
  const CHROME_PROVIDER = 'chrome';
  const SUPPORTED_PROVIDERS = new Set([FREE_PROVIDER, CHROME_PROVIDER, 'openrouter', 'openai', 'anthropic']);

  // Chrome on-device Gemini Nano (Prompt API). This is a progressive enhancement:
  // it only appears as an option when the browser exposes LanguageModel and the
  // model is (or can become) available. No API key, no network for inference.
  let chromeAvailability = null; // 'available' | 'downloaded' | 'downloading' | 'unavailable' | null
  let chromeSession = null;

  function status(msg, kind = '') {
    if (!statusEl) return;
    statusEl.textContent = msg;
    statusEl.className = 'ai-status' + (kind ? ' ' + kind : '');
  }

  // Providers without a key keep the row hidden. The row itself carries the
  // inline display:none, so it has to be the element we toggle -- toggling the
  // input's parent left the key field unreachable behind a hidden row.
  function syncKeyRowVisibility() {
    if (!keyRowEl) return;
    const p = provider();
    keyRowEl.style.display = (p === FREE_PROVIDER || p === CHROME_PROVIDER) ? 'none' : 'flex';
  }

  const modelStatusEl = $('aiModelStatus');
  const modelStatusRowEl = $('aiModelStatusRow');

  function setModelStatus(kind, msg) {
    if (!modelStatusEl) return;
    modelStatusEl.className = 'ai-model-status' + (kind ? ' ' + kind : '');
    modelStatusEl.textContent = '';
    if (msg) {
      // The stylesheet styles a .ai-model-dot status indicator; build it here.
      const dot = document.createElement('span');
      dot.className = 'ai-model-dot';
      dot.setAttribute('aria-hidden', 'true');
      modelStatusEl.appendChild(dot);
      modelStatusEl.appendChild(document.createTextNode(msg));
    }
    if (modelStatusRowEl) {
      modelStatusRowEl.style.display = msg ? 'flex' : 'none';
    }
  }

  function chromeStatusMessage(avail) {
    if (avail === 'available') return 'On-device AI ready — runs Gemini Nano locally, no key needed.';
    if (avail === 'downloaded') return 'On-device AI model downloaded — ready to use.';
    if (avail === 'downloading') return 'On-device AI model is downloading (this can take a few minutes).';
    if (avail === 'unavailable') return 'On-device AI is not available in this browser or on this device.';
    return '';
  }

  function kil(msg) { throw new Error(msg); }

  // The Send buttons follow the composer text. Everything that writes the box
  // has to go through these two: voice dictation used to assign .value
  // directly, which fires no input event, so the transcript appeared in the
  // box while Suggest and Generate stayed disabled from the empty box they
  // were disabled for. Clear had the mirror problem, leaving them enabled over
  // an empty box. setPromptText is what the speech handlers call, and what a
  // test can call to stand in for them.
  function syncComposer() {
    if (!promptEl) return;
    const empty = !promptEl.value.trim();
    [suggestBtn, generateBtn].forEach((btn) => { if (btn) btn.disabled = empty; });
  }
  function setPromptText(text) {
    if (!promptEl) return;
    promptEl.value = text == null ? '' : String(text);
    promptEl.dispatchEvent(new Event('input', { bubbles: true }));
    syncComposer();
  }
  globalThis.setAiPromptText = setPromptText;

  function provider() {
    const val = (providerEl && providerEl.value) || FREE_PROVIDER;
    if (!SUPPORTED_PROVIDERS.has(val)) kil('Unsupported provider: ' + val);
    // Hide the Chrome option if the browser does not expose LanguageModel at all.
    if (val === CHROME_PROVIDER && !isChromePromptApiPresent()) {
      // Best-effort: fall back to free mode rather than failing.
      if (providerEl) providerEl.value = FREE_PROVIDER;
    }
    return val;
  }

  // cleanKey trims a pasted key and refuses text that cannot go into an HTTP
  // header (a line break, a control character, a whole page). Without this a
  // bad paste reached fetch as a TypeError instead of a readable sentence.
  function cleanKey(raw) {
    const key = String(raw == null ? '' : raw).trim();
    if (!key) return '';
    if (key.length > 8192) kil('That is too long to be an API key - paste just the key.');
    if (/[\u0000-\u001f\u007f]/.test(key)) {
      kil('The API key has a line break or a control character in it - paste just the key.');
    }
    return key;
  }

  function apiKey() {
    const p = provider();
    if (p === FREE_PROVIDER || p === CHROME_PROVIDER) return null;
    return cleanKey(keyEl && keyEl.value) || null;
  }

  // Earlier versions saved credentials in localStorage. Remove the old entry
  // without reading or restoring it; users can enter a new key for this page.
  function clearLegacyKey() {
    try {
      localStorage.removeItem(LEGACY_KEY_NAME);
      localStorage.removeItem(LEGACY_PROVIDER_NAME);
    } catch (e) { /* private mode can deny localStorage */ }
  }

  let lastReplyText = '';

  // Append one chat bubble. The transcript is a message list so the panel reads
  // as a conversation instead of a single result box.
  function bubble(role, text, kind) {
    if (!outputEl) return;
    const placeholder = outputEl.querySelector('.ai-msg-placeholder');
    if (placeholder) placeholder.remove();

    const msg = document.createElement('div');
    msg.className = 'ai-msg ai-msg-' + role;

    const b = document.createElement('div');
    b.className = 'ai-bubble' + (kind ? ' is-' + kind : '');
    b.textContent = text == null ? '' : String(text);
    msg.appendChild(b);
    outputEl.appendChild(msg);
    outputEl.scrollTop = outputEl.scrollHeight;

    if (role === 'ai') lastReplyText = b.textContent;
  }

  function showWelcome() {
    if (!outputEl) return;
    outputEl.textContent = '';
    const msg = document.createElement('div');
    msg.className = 'ai-msg ai-msg-ai ai-msg-placeholder';
    const b = document.createElement('div');
    b.className = 'ai-bubble';
    b.textContent = 'Hi! Tell me what to build \u2014 for example \u201cadd a Media tile, a Files tile, and a search bar at the top\u201d. I can suggest a layout or generate a scene config you can Apply.';
    msg.appendChild(b);
    outputEl.appendChild(msg);
    lastReplyText = '';
  }

  function showOutput(text) {
    if (text == null) return;
    const isError = /^\/\/\s*Error/i.test(String(text));
    bubble('ai', text, isError ? 'error' : '');
  }

  // One-line human summary of a generated config, so the reply is readable
  // before the raw JSON is unfolded.
  function describeConfig(parsed) {
    const { elements, name } = configElements(parsed);
    let what;
    if (elements) {
      what = 'Generated ' + elements.length + ' element' + (elements.length === 1 ? '' : 's');
      if (name) what += ' for \u201c' + name.slice(0, 40) + '\u201d';
    } else {
      what = 'Generated a config';
    }
    return what + '. Click Apply to import it into this scene.';
  }

  // A generated config can be thousands of characters, which would flood the
  // transcript, so show the summary and fold the JSON behind a disclosure.
  function showConfigOutput(parsed) {
    if (!outputEl) return;
    const summary = describeConfig(parsed);
    let json = '';
    try { json = JSON.stringify(parsed, null, 2); } catch (e) { json = String(parsed); }

    const placeholder = outputEl.querySelector('.ai-msg-placeholder');
    if (placeholder) placeholder.remove();

    const msg = document.createElement('div');
    msg.className = 'ai-msg ai-msg-ai';

    const b = document.createElement('div');
    b.className = 'ai-bubble';
    b.appendChild(document.createTextNode(summary));

    const det = document.createElement('details');
    det.className = 'ai-json';
    const sum = document.createElement('summary');
    sum.textContent = 'Show config JSON';
    const pre = document.createElement('pre');
    pre.className = 'ai-json-code';
    pre.textContent = json;
    det.appendChild(sum);
    det.appendChild(pre);
    b.appendChild(det);

    msg.appendChild(b);
    outputEl.appendChild(msg);
    outputEl.scrollTop = outputEl.scrollHeight;

    lastReplyText = summary + '\n\n' + json;
  }

  function extractJson(text) {
    if (typeof text !== 'string' || !text) return null;
    const candidates = [];
    const seen = new Set();
    const parsedCache = new Map();

    const addCandidate = (chunk) => {
      if (!chunk) return;
      const trimmed = chunk.trim();
      // Skip markdown-fenced or obviously non-JSON wrappers.
      if (/^```/.test(trimmed)) return;
      if (!trimmed || seen.has(trimmed)) return;
      seen.add(trimmed);
      candidates.push({ text: trimmed, length: trimmed.length });
    };

    // Prefer the largest balanced object near the end of the message, since
    // provider replies often include explanation text before the JSON.
    const objectMatches = [...text.matchAll(/\{(?:[^{}]|(?:\{[^{}]*\}))*\}/g)].map((m) => m[0]);
    objectMatches.sort((a, b) => b.length - a.length);
    objectMatches.forEach(addCandidate);

    const arrayMatches = [...text.matchAll(/\[(?:[^[\]]|(?:\[[^[\]]*\]))*\]/g)].map((m) => m[0]);
    arrayMatches.sort((a, b) => b.length - a.length);
    arrayMatches.forEach(addCandidate);

    // Also try the whole response trimmed, in case the model returned only JSON.
    addCandidate(text);

    // Score a parsed value by how well it matches the shape we expect.
    function shapeScore(parsed) {
      if (!parsed || typeof parsed !== 'object') return 0;
      if (Array.isArray(parsed)) {
        if (parsed.length && typeof parsed[0] === 'object' && parsed[0].type) return 60;
        if (parsed.length && typeof parsed[0] === 'object' && parsed[0].scenes) return 100;
        return 5;
      }
      if (Array.isArray(parsed.scenes)) return 100;
      if (Array.isArray(parsed.elements)) return 50;
      return 10;
    }

    // Prefer bigger candidates, then better-shaped ones.
    candidates.sort((a, b) => {
      const sa = shapeScore(parsedCache.get(a.text));
      const sb = shapeScore(parsedCache.get(b.text));
      if (sb !== sa) return sb - sa;
      return b.length - a.length;
    });

    for (const candidate of candidates) {
      try {
        const parsed = JSON.parse(candidate.text);
        parsedCache.set(candidate.text, parsed);
        if (parsed && typeof parsed === 'object') return parsed;
      } catch (e) { /* not JSON */ }
    }
    return null;
  }

  function sanitizePromptForProvider(promptText) {
    // Keep the prompt readable but avoid sending control characters that can
    // confuse JSON-bodied HTTP requests or the provider parser.
    if (typeof promptText !== 'string') return '';
    return promptText.replace(/[\x00-\x08\x0b\x0c\x0e-\x1f]/g, ' ').slice(0, 4000);
  }


  async function freeGenerate(promptText) { return localSuggest(promptText); }

  function isChromePromptApiPresent() {
    try {
      // The Prompt API global is LanguageModel (a WICG proposal, currently Chrome-only).
      return Boolean(window.LanguageModel && typeof window.LanguageModel.create === 'function');
    } catch (e) {
      return false;
    }
  }

  async function detectChromeAvailability() {
    if (!isChromePromptApiPresent()) {
      chromeAvailability = 'unavailable';
      return chromeAvailability;
    }
    try {
      chromeAvailability = await window.LanguageModel.availability();
      return chromeAvailability;
    } catch (e) {
      chromeAvailability = 'unavailable';
      return chromeAvailability;
    }
  }

  async function ensureChromeSession() {
    if (!isChromePromptApiPresent()) return null;
    if (chromeSession) {
      try {
        return chromeSession;
      } catch (e) {
        chromeSession = null;
      }
    }
    try {
      chromeSession = await window.LanguageModel.create({
        systemPrompt: AI_SYSTEM,
      });
      return chromeSession;
    } catch (e) {
      chromeSession = null;
      return null;
    }
  }

  async function chromeGenerate(promptText) {
    if (!isChromePromptApiPresent()) kil('On-device AI is not available in this browser.');
    const avail = await detectChromeAvailability();
    if (avail === 'unavailable') kil('On-device AI is not available on this device (unsupported hardware, or the model is disabled in chrome://flags).');
    if (avail === 'downloading') {
      // The model is still downloading. Try once more after a short wait; if still
      // downloading, give a helpful error pointing at chrome://on-device-internals.
      await new Promise((r) => setTimeout(r, 3500));
      const recheck = await detectChromeAvailability();
      if (recheck === 'downloading' || recheck === 'unavailable') {
        kil('On-device AI model is still downloading. Wait a few minutes and try again, or visit chrome://on-device-internals to check progress.');
      }
    }
    const session = await ensureChromeSession();
    if (!session) kil('Could not create an on-device AI session.');
    try {
      const answer = await session.prompt(promptText);
      if (!answer || !answer.trim()) kil('Empty response from on-device AI.');
      return answer;
    } finally {
      // Free the session and its GPU memory now rather than whenever it is
      // garbage-collected (dropping the reference alone kept it alive). The
      // next call creates a fresh one.
      try { if (typeof session.destroy === 'function') session.destroy(); } catch (e) { /* ignore */ }
      chromeSession = null;
    }
  }

  async function openrouterGenerate(promptText, key) {
    if (!key) kil('OpenRouter key is required for this provider.');
    return callJsonChat({
      url: 'https://openrouter.ai/api/v1/chat/completions',
      headers: {
        Authorization: 'Bearer ' + key,
        'Content-Type': 'application/json',
        'HTTP-Referer': window.location.href || 'https://generate.jukalang.com',
        'X-Title': 'JukaHub Generator',
      },
      body: {
        model: 'openai/gpt-oss-120b',
        messages: [
          { role: 'system', content: AI_SYSTEM },
          { role: 'user', content: promptText },
        ],
        max_tokens: 2000,
        temperature: 0.2,
      },
    });
  }

  async function openaiGenerate(promptText, key) {
    if (!key) kil('OpenAI key is required for this provider.');
    return callJsonChat({
      url: 'https://api.openai.com/v1/chat/completions',
      headers: {
        Authorization: 'Bearer ' + key,
        'Content-Type': 'application/json',
      },
      body: {
        model: 'gpt-4o-mini',
        messages: [
          { role: 'system', content: AI_SYSTEM },
          { role: 'user', content: promptText },
        ],
        max_tokens: 2000,
        temperature: 0.2,
      },
    });
  }


  async function anthropicGenerate(promptText, key) {
    if (!key) kil('Anthropic key is required for this provider.');
    return callJsonChat({
      url: 'https://api.anthropic.com/v1/messages',
      headers: {
        'x-api-key': key,
        'anthropic-version': '2023-06-01',
        // Required by Anthropic for calls made straight from a browser; without
        // it the request is blocked by CORS before it reaches the API.
        'anthropic-dangerous-direct-browser-access': 'true',
        'Content-Type': 'application/json',
      },
      body: {
        model: 'claude-haiku-5-5',
        max_tokens: 2000,
        temperature: 0.2,
        system: AI_SYSTEM,
        messages: [
          { role: 'user', content: promptText },
        ],
      },
    });
  }

  // A provider body is read as Anthropic's only when the host really is
  // anthropic.com. A substring test would also accept
  // https://evil.example/anthropic.com, whose body has another shape.
  function isAnthropicEndpoint(url) {
    try {
      const host = new URL(url).hostname.toLowerCase();
      return host === 'anthropic.com' || host.endsWith('.anthropic.com');
    } catch (e) {
      return false;
    }
  }

  async function callJsonChat(req) {
    const res = await fetch(req.url, { method: 'POST', headers: req.headers, body: JSON.stringify(req.body) });
    if (!res.ok) {
      let detail = res.statusText;
      try {
        const errBody = await res.json();
        if (errBody && errBody.error && errBody.error.message) detail = errBody.error.message;
      } catch (e) { /* fallback to status text */ }
      kil('Provider error: ' + detail);
    }
    let data;
    try {
      data = await res.json();
    } catch (e) {
      // A provider (or a proxy in front of it) answered with HTML, not JSON.
      kil('Provider sent an unreadable reply (HTTP ' + res.status + '). Check the key and try again.');
    }
    const answer =
      isAnthropicEndpoint(req.url)
        ? (data.content && Array.isArray(data.content) && data.content[0] && data.content[0].text) || ''
        : (data.choices && data.choices[0] && data.choices[0].message && data.choices[0].message.content) || '';
    if (!answer.trim()) kil('Empty response from provider.');
    return answer;
  }


  function localSuggest(promptText) {
    const raw = promptText || '';
    const lower = raw.toLowerCase();

    // --- Title extraction (handles 'title: X', 'call it X', 'named X', 'rename to X',
    // 'app name is X', quoted titles, and 'JukaHub' style names) ---
    function extractTitleText(text) {
      if (!text) return '';
      const t = text.trim();
      // Explicit label: 'title: ...' or 'title is ...'
      const explicit = /^(?:title|app name|named|call it|rename(?:d?)\s*to|name is|caption)\b\s*[:=]?\s*/i.exec(t);
      if (explicit) {
        const after = t.slice(explicit[0].length).trim();
        // Stop the title at the first separator so "title: X, add tiles" -> "X".
        const namePart = after.split(/[,;.\u2022]|\s+(?:add|plus|with|then)\s+/i)[0].trim();
        const q = namePart.match(/^["']?([^"']+)["']?$/);
        if (q && q[1].trim()) return q[1].trim().slice(0, 80);
      return namePart.slice(0, 80);
      }
      // Quoted title anywhere: "My App" or 'My App'
      const quoted = t.match(/"([^"]{1,80})"|'([^']{1,80})'/);
      if (quoted) return (quoted[1] || quoted[2] || '').trim();
      // 'Name: rest of the request' -> treat the leading segment as the title.
      const colonMatch = t.match(/^([^:]{2,40}):\s+\S/);
      if (colonMatch) {
        const leading = colonMatch[1].trim();
        if (leading && !/^\d+$/.test(leading)) return leading.slice(0, 80);
      }
      return '';
    }

    const titleText = extractTitleText(raw);
    const hasTitle = titleText.length > 0 || /title|app name|rename|named|call it|caption/i.test(lower);

    // --- Intent detection (richer patterns) ---
    const hasMedia = /media|video|youtube|player|watch|films?|movie|stream|tube|trending|shorts?/i.test(lower);
    const hasShorts = /shorts?/i.test(lower);
    const hasIptv = /iptv|live tv|live tv|tv channel|m3u|channel list/i.test(lower);
    const hasPodcast = /podcast|podcasts|rss feed/i.test(lower);
    const hasFiles = /file|browse|explorer|folder|images?|gallery|photos?|samba|smb|file manager/i.test(lower);
    const hasSearch = /search|search bar|searchbox|search field|search box|search input|searchbar|paste link|url|link/i.test(lower);
    const hasSmartSearch = /smart|smart search|ai search|search with ai|auto|auto search/i.test(lower);
    const hasSettings = /setting|config|gear|preferences?|preference|options?|general|appearance|theme/i.test(lower);
    const hasChat = /chat|message|talk|assistant|ask|qa|copilot|discord|slack/i.test(lower);
    const hasTools = /tool|terminal|net speed|benchmark|hardware|disk|log|shell|command|console/i.test(lower);
    const hasFavorites = /favorite|recent|saves?|bookmark|continue|resume|history/i.test(lower);
    const hasPackages = /package|update|repair|patch|install|upgrade|apt/i.test(lower);
    const hasApps = /app|apps|launcher|open|run|start|launch/i.test(lower);
    const hasHome = /home|main|landing|welcome|hello|good (morning|afternoon|evening)/i.test(lower);
    const hasGrid = /grid|tiles?|rows?|columns?|panel|cards?/i.test(lower);
    const wantsCompact = /compact|small|density|dense|narrow/i.test(lower);
    const wantsRows = /row|single row|one row/i.test(lower);
    const wantsTwoRows = /two rows?|2 row|top and bottom|double row/i.test(lower);
    const wantsGrid = /grid|tiles?/i.test(lower) || hasGrid;
    const addTop = /top|above|header|search bar|near the top|first|up top/i.test(lower);
    const addBottom = /bottom|footer|below|underneath|at the bottom|footer/i.test(lower);

    // --- Ask-AI / chatbot intent: if user wants an assistant in the scene, add a Chat tile ---
    const hasAskAi = /ask (the )?ai|ai assistant|ask ai|chat with ai|ai chat|copilot|hey ai/i.test(lower);

    const elements = [];
    const suggestions = [];

    let titleY = 44;
    let contentTopY = 128;
    const canvasW = 1280;
    const canvasH = 720;
    const leftMargin = 36;
    const rightMargin = 36;

    // --- Title (only when explicitly requested, or as a last-resort fallback) ---
    if (hasTitle && titleText.length) {
      elements.push(makeElement('label', titleText, '#F8FAFC', 'none', 'title', 'center', canvasW - leftMargin - rightMargin, 64, leftMargin, titleY, ''));
      suggestions.push('Added a centered title "' + titleText + '" near the top.');
      contentTopY = 136;
    } else if (hasTitle) {
      elements.push(makeElement('label', 'My Retro GUI', '#F8FAFC', 'none', 'title', 'center', canvasW - leftMargin - rightMargin, 64, leftMargin, titleY, ''));
      suggestions.push('Added a centered title near the top.');
      contentTopY = 136;
    }

    // --- Search bar (smart vs plain) ---
    if (addTop && hasSearch) {
      const inputW = wantsCompact ? 560 : 720;
      const btnW = 120;
      const rowY = contentTopY;
      const placeholder = hasSmartSearch ? 'Search or paste a link' : 'Search or paste YouTube link';
      const trigger = hasSmartSearch ? 'youtube_smart' : 'youtube_search';
      elements.push(makeElement('input', '', '#F8FAFC', '#0F1420', 'medium', 'left', inputW, 46, leftMargin, rowY, placeholder));
      elements.push(makeElement('button', 'Search', '#F8FAFC', '#1E3A8A', 'medium', 'left', btnW, 46, leftMargin + inputW + 12, rowY, '', trigger));
      suggestions.push('Added a search input + Search button near the top' + (hasSmartSearch ? ' (smart search mode)' : '') + '.');
      contentTopY = rowY + 70;
    }

    // --- Tile catalog (expanded: IPTV, podcasts, shorts, home) ---
    const tileCatalog = [
      { text: 'Media', trigger: 'change_scene:Tube', fg: '#F8FAFC', bg: '#1E3A8A', keywords: ['media','video','youtube','player','watch','films','movie','stream','tube'] },
      { text: 'Shorts', trigger: 'change_scene:Shorts', fg: '#F8FAFC', bg: '#7C3AED', keywords: ['shorts'] },
      { text: 'Live TV', trigger: 'change_scene:IPTV', fg: '#F8FAFC', bg: '#0E7490', keywords: ['iptv','live tv','tv channel','m3u','channel list'] },
      { text: 'Podcasts', trigger: 'change_scene:Podcasts', fg: '#F8FAFC', bg: '#B45309', keywords: ['podcast','podcasts','rss feed'] },
      { text: 'Files', trigger: 'change_scene:FileExplorer', fg: '#F8FAFC', bg: '#0F766E', keywords: ['file','browse','explorer','folder','images','gallery','photos','samba','smb'] },
      { text: 'Packages', trigger: 'change_scene:Packages', fg: '#F8FAFC', bg: '#9A3412', keywords: ['package','update','repair','patch','install','upgrade'] },
      { text: 'Chat', trigger: 'change_scene:Chat', fg: '#F8FAFC', bg: '#5B21B6', keywords: ['chat','message','talk','discord','slack'] },
      { text: 'Favorites', trigger: 'change_scene:Favorites', fg: '#F8FAFC', bg: '#9D174D', keywords: ['favorite','recent','saves','bookmark','continue','resume','history'] },
      { text: 'Apps', trigger: 'change_scene:Apps', fg: '#F8FAFC', bg: '#334155', keywords: ['app','apps','launcher','open','run','start','launch'] },
      { text: 'Settings', trigger: 'change_scene:Settings', fg: '#F8FAFC', bg: '#475569', keywords: ['setting','config','gear','preferences','preference','options','general','appearance','theme'] },
      { text: 'Tools', trigger: 'change_scene:Misc', fg: '#F8FAFC', bg: '#0E7490', keywords: ['tool','terminal','net speed','benchmark','hardware','disk','log','shell','command'] },
      { text: 'Ask AI', trigger: 'change_scene:Chat', fg: '#F8FAFC', bg: '#16A34A', keywords: ['ask ai','ai assistant','ai chat','copilot','hey ai'] },
    ];

    // --- Dedupe tile catalog into a priority list based on what the user asked for.
    // Each requested keyword picks the matching tile; the first match wins so we don't
    // add the same tile twice.
    const chosenCatalog = [];
    const usedIndices = new Set();
    function tryAddTileByKeywords(keywords) {
      for (let i = 0; i < tileCatalog.length; i++) {
        if (usedIndices.has(i)) continue;
        if (keywords.some(kw => tileCatalog[i].keywords.includes(kw))) {
          usedIndices.add(i);
          chosenCatalog.push(i);
          return true;
        }
      }
      return false;
    }

    // Priority order: most-specific first. Each helper returns true if it added a tile.
    if (hasShorts && tryAddTileByKeywords(['shorts'])) suggestions.push('Added a Shorts tile.');
    if (hasIptv && tryAddTileByKeywords(['iptv','live tv','tv channel','m3u','channel list'])) suggestions.push('Added a Live TV tile.');
    if (hasPodcast && tryAddTileByKeywords(['podcast','rss feed'])) suggestions.push('Added a Podcasts tile.');
    if (hasMedia && tryAddTileByKeywords(['media','video','youtube','player','watch','films','movie','stream','tube'])) suggestions.push('Added a Media tile.');
    if (hasFiles && tryAddTileByKeywords(['file','browse','explorer','folder','images','gallery','photos','samba','smb'])) suggestions.push('Added a Files tile.');
    if (hasPackages && tryAddTileByKeywords(['package','update','repair','patch','install','upgrade'])) suggestions.push('Added a Packages tile.');
    if (hasChat && !hasAskAi && tryAddTileByKeywords(['chat','message','talk','discord','slack'])) suggestions.push('Added a Chat tile.');
    if (hasAskAi && tryAddTileByKeywords(['ask ai','ai assistant','ai chat','copilot','hey ai'])) suggestions.push('Added an Ask AI tile (opens Chat).');
    if (hasFavorites && tryAddTileByKeywords(['favorite','recent','saves','bookmark','continue','resume','history'])) suggestions.push('Added a Favorites tile.');
    if (hasApps && tryAddTileByKeywords(['app','apps','launcher','open','run','start','launch'])) suggestions.push('Added an Apps tile.');
    if (hasSettings && tryAddTileByKeywords(['setting','config','gear','preferences','preference','options','general','appearance','theme'])) suggestions.push('Added a Settings tile.');
    if (hasTools && tryAddTileByKeywords(['tool','terminal','net speed','benchmark','hardware','disk','log','shell','command'])) suggestions.push('Added a Tools tile.');

    // --- Determine layout style ---
    function selectedTileStyle() {
      if (wantsCompact) return { w: 180, h: 120, perRow: 6, gapX: 16, gapY: 18 };
      if (wantsRows) return { w: 220, h: 132, perRow: 5, gapX: 18, gapY: 20 };
      if (wantsTwoRows) return { w: 260, h: 158, perRow: 4, gapX: 22, gapY: 24 };
      if (wantsGrid || hasGrid) return { w: 300, h: 180, perRow: 3, gapX: 26, gapY: 26 };
      return { w: 260, h: 158, perRow: 4, gapX: 22, gapY: 24 };
    }

    const style = selectedTileStyle();
    const tileW = style.w;
    const tileH = style.h;
    const perRow = style.perRow;
    const tGapX = style.gapX;
    const tGapY = style.gapY;

    // --- Place tiles ---
    let placed = 0;
    function planTile(catalogIndex, rowOffset = 0) {
      const catalog = tileCatalog[catalogIndex];
      if (!catalog) return;
      const col = placed % perRow;
      const row = Math.floor(placed / perRow) + rowOffset;
      const x = leftMargin + col * (tileW + tGapX);
      const y = contentTopY + row * (tileH + tGapY);
      if (y + tileH > canvasH - 8) {
        suggestions.push('Not enough vertical space for every requested tile, so I dropped a few lower tiles.');
        return;
      }
      elements.push(makeElement('button', catalog.text, catalog.fg, catalog.bg, 'big', 'left', tileW, tileH, x, y, '', catalog.trigger));
      placed++;
    }

    chosenCatalog.forEach((idx) => planTile(idx, 0));

    // --- Fallback: if nothing was placed, give a minimal sensible home screen ---
    if (chosenCatalog.length === 0) {
      if (wantsTwoRows || wantsRows) {
        // Fill a balanced grid with the most common home actions
        [0, 4, 7, 5, 6, 3].forEach((idx) => {
          if (placed < perRow * 2) planTile(idx, 0);
        });
        suggestions.push('No specific tiles mentioned, so I filled a balanced grid with common home actions.');
      } else if (hasHome) {
        // Home/landing: Media + Files + Settings + Chat
        [0, 4, 6, 3].forEach((idx) => planTile(idx, 0));
        suggestions.push('Added a small home set: Media, Files, Settings, Chat.');
      } else {
        // Smallest meaningful screen: Media + Files + Settings
        [0, 4, 6].forEach((idx) => planTile(idx, 0));
        suggestions.push('Added a minimal set: Media, Files, Settings.');
      }
    }

    // --- Control hint at the bottom ---
    if (addBottom && elements.length) {
      const hintText = 'Use D-Pad to navigate \u00b7 A to open \u00b7 B to back';
      elements.push(makeElement('label', hintText, '#9AA6B6', 'none', 'small', 'center', canvasW - leftMargin - rightMargin, 30, leftMargin, canvasH - 44, ''));
      suggestions.push('Added a small control hint near the bottom.');
    }

    // --- If still empty (shouldn't happen now), force a title ---
    if (elements.length === 0) {
      suggestions.push('I couldn\u2019t place anything from that request, so I added a minimal centered title so the scene isn\u2019t empty.');
      elements.push(makeElement('label', titleText || 'My Retro GUI', '#F8FAFC', 'none', 'title', 'center', canvasW - leftMargin - rightMargin, 64, leftMargin, contentTopY, ''));
    }

    // --- Build output ---
    // Rendered as a short chat reply: the per-element coordinates used to be
    // dumped here too, which buried the answer in developer noise.
    const lines = [];
    if (suggestions.length) {
      lines.push('Here\u2019s what I\u2019d add:');
      suggestions.forEach((s) => lines.push('\u2022 ' + s));
    } else {
      lines.push('I didn\u2019t spot a specific layout in that request. Things you can say:');
      lines.push('\u2022 \u201cadd a Media tile\u201d to drop one tile.');
      lines.push('\u2022 \u201csearch bar at the top\u201d to add an input + button.');
      lines.push('\u2022 \u201ctitle: JukaHub\u201d to set the title text.');
      lines.push('\u2022 \u201ctwo rows of tiles\u201d for a denser grid.');
      lines.push('\u2022 \u201cask ai\u201d to add an Ask AI tile.');
      lines.push('\u2022 Pick another provider under Settings for more varied layouts.');
    }
    lines.push('');
    lines.push(elements.length + ' element' + (elements.length === 1 ? '' : 's') +
      ' ready \u2014 click Apply to add them to this scene.');

    showOutput(lines.join('\n'));
    status('Suggestion ready \u2014 click Apply to add these elements to the current scene.', 'success');
    lastSuggestion = elements;
    return elements;
  }


  function makeElement(type, text, color, bgColor, font, align, w, h, x, y, variableOrPlaceholder, trigger) {
    return {
      type: type,
      text: text,
      color: color,
      bgColor: bgColor,
      font: font,
      align: align,
      w: String(w),
      h: String(h),
      x: String(x),
      y: String(y),
      variable: variableOrPlaceholder || '',
      placeholder: variableOrPlaceholder || '',
      trigger: trigger || '',
    };
  }

  function suggest() { return run('suggest'); }

  function generate() {
    const promptText = promptEl.value.trim();
    if (!promptText) kil('Write what you want the scene to look like first.');
    return run('generate');
  }

  async function run(mode) {
    const providerName = provider();
    const key = apiKey();
    const promptText = promptEl.value.trim();
    if (!promptText) kil('Write what you want first (for example: "add a Media tile and a search bar at the top").');
    // Echo the request into the transcript and clear the composer, chat-style.
    bubble('user', promptText);
    promptEl.value = '';
    const safePromptText = sanitizePromptForProvider(promptText);
    const builtPrompt = mode === 'suggest' ? SUGGEST_PROMPT(safePromptText) : GENERATE_PROMPT(safePromptText);

    let answer;
    try {
      status('Thinking\u2026', '');
      if (providerName === FREE_PROVIDER) {
        // localSuggest() is a keyword matcher, so it must see the user's own words
        // (not the instruction prompt, whose example JSON would match everything).
        // It also returns element objects and already rendered a readable summary
        // into the output pane, so don't overwrite it with the raw array.
        answer = await freeGenerate(safePromptText);
        if (!answer) kil('Local suggestion returned nothing.');
        status('Suggestion ready \u2014 click Apply to add these elements to the current scene.', 'success');
        return;
      }

      answer = await providerRoute(providerName, builtPrompt, key);
      const parsed = extractJson(answer);
      if (parsed && (parsed.scene || parsed.elements || parsed.scenes || Array.isArray(parsed))) {
        showConfigOutput(parsed);
        status('Config JSON generated \u2014 click Apply to import it.', 'success');
        lastGenerated = parsed;
        return;
      }
      showOutput(answer);
      status('Got a text response \u2014 I tried to extract JSON, but it may need a manual copy.', 'warning');
    } catch (err) {
      // A missing or bad key must not throw the request away: put it back so
      // the user can fix the key and press Suggest again.
      if (promptEl && !promptEl.value.trim()) setPromptText(promptText);
      status('AI error: ' + err.message, 'error');
      showOutput('// Error\n' + err.message);
      throw err;
    }
  }

  async function providerRoute(providerName, promptText, key) {
    if (providerName === CHROME_PROVIDER) return chromeGenerate(promptText);
    if (providerName === 'openrouter') return openrouterGenerate(promptText, key);
    if (providerName === 'openai') return openaiGenerate(promptText, key);
    if (providerName === 'anthropic') return anthropicGenerate(promptText, key);
    return freeGenerate(promptText);
  }


  function clear() {
    setPromptText('');
    status('');
    lastSuggestion = null;
    lastGenerated = null;
    showWelcome();
    if (promptEl) promptEl.focus();
  }

  function apply() {
    const suggestion = lastSuggestion;
    const generated = lastGenerated;

    if (suggestion && Array.isArray(suggestion) && suggestion.length) {
      const applied = addSuggestedElements(suggestion) || [];
      if (applied.length) {
        status('Applied ' + applied.length + ' of ' + suggestion.length +
          (suggestion.length === 1 ? ' element' : ' elements') + ' to the current scene.', 'success');
      } else {
        status('Those elements are already in this scene \u2014 nothing new to add.', 'warning');
      }
      return;
    }

    if (generated && typeof generated === 'object') {
      applyGeneratedConfig(generated);
      return;
    }

    kil('Nothing to apply \u2014 run Suggest Layout or Generate Config first.');
  }

  function addSuggestedElements(elements) {
    if (!elements || !elements.length) return;
    const canvasEl = document.getElementById('canvas');
    if (!canvasEl) kil('Canvas not found.');

    const applied = [];
    const batch = { undoPushed: false };
    elements.forEach((spec) => {
      if (!spec || !spec.type) return;
      const type = String(spec.type).toLowerCase();
      if (!['button', 'label', 'input'].includes(type)) return;

      const x = clampPos(parseInt(spec.x, 10) || 0, 1280);
      const y = clampPos(parseInt(spec.y, 10) || 0, 720);
      const w = Math.max(60, parseInt(spec.w, 10) || parseInt(spec.width, 10) || 120);
      const h = Math.max(36, parseInt(spec.h, 10) || parseInt(spec.height, 10) || 48);

      const existing = canvasEl.querySelector(
        '.element[data-type="' + type + '"][data-text="' + escapeAttribute((spec.text || '').slice(0, 120)) + '"]'
      ) ||
        canvasEl.querySelector(
          '.element[data-type="' + type + '"][data-text=""]'
        );
      if (existing) return;

      const el = document.createElement('div');
      el.className = 'element';
      el.style.position = 'absolute';
      el.style.left = x + 'px';
      el.style.top = y + 'px';
      el.style.width = w + 'px';
      el.style.height = h + 'px';
      el.setAttribute('data-x', x);
      el.setAttribute('data-y', y);
      el.setAttribute('data-width', w);
      el.setAttribute('data-height', h);

      const textColor = (spec.color || '').trim() || '#F8FAFC';
      const bgColor = (spec.bgColor || '').trim() || 'transparent';

      if (type === 'label') {
        el.style.background = 'none';
        el.style.color = textColor;
      } else if (type === 'button') {
        el.style.background = bgColor;
        el.style.color = textColor;
      } else if (type === 'input') {
        el.style.background = bgColor || '#0F1420';
        el.style.color = textColor || '#F8FAFC';
        const input = document.createElement('input');
        input.type = 'text';
        input.className = 'element-input';
        input.value = (spec.placeholder || '').slice(0, 200);
        input.placeholder = (spec.placeholder || '').slice(0, 200);
        el.appendChild(input);
      } else {
        el.style.background = bgColor || '#111';
        el.style.color = textColor || '#F8FAFC';
      }

      // Persist what the assistant chose. The exporter reads these attributes
      // rather than the inline CSS, so without them an imported element lost
      // its colours on export, and the duplicate check below never matched.
      el.setAttribute('data-color', textColor);
      const declaredBg = (spec.bgColor || '').trim();
      if (declaredBg && declaredBg !== 'transparent') el.setAttribute('data-bg-color', declaredBg);
      el.setAttribute('data-text', (spec.text || '').slice(0, 120));

      const textSpan = document.createElement('span');
      textSpan.className = 'text-content';
      textSpan.textContent = (spec.text || '').slice(0, 120) || type;
      el.appendChild(textSpan);

      const removeButton = document.createElement('span');
      removeButton.className = 'remove-button';
      removeButton.innerHTML = iconSvg('close');
      el.appendChild(removeButton);

      el.setAttribute('data-type', type);
      if (spec.trigger) el.setAttribute('data-trigger', String(spec.trigger).slice(0, 120));
      if (spec.variable) el.setAttribute('data-variable', String(spec.variable).slice(0, 120));
      if (spec.font) el.setAttribute('data-font', String(spec.font).slice(0, 40));

      commitAssistantElement(canvasEl, el, spec, batch);
      applied.push(el);
    });

    finishAssistantBatch(batch);
    return applied;
  }

  // Shared tail of both Apply paths. The whole batch is one undo step, taken
  // before the first element lands (Apply could not be undone at all before),
  // and each element gets the font size its role maps to like every other
  // canvas element instead of the canvas's inherited default.
  function commitAssistantElement(canvasEl, el, spec, batch) {
    if (!batch.undoPushed) {
      pushUndo('apply AI suggestion');
      batch.undoPushed = true;
    }
    if (spec.font) el.style.fontSize = getFontSize(String(spec.font).toLowerCase()) + 'px';
    canvasEl.appendChild(el);
    setupElementEvents(el);
    if (!scenes[currentScene]) scenes[currentScene] = [];
    scenes[currentScene].push(el.cloneNode(true));
  }

  function finishAssistantBatch(batch) {
    if (!batch.undoPushed) return;
    scheduleAutoSave();
    scheduleValidationRefresh();
  }

  function escapeAttribute(value) {
    return String(value)
      .replace(/&/g, '&amp;')
      .replace(/</g, '&lt;')
      .replace(/>/g, '&gt;')
      .replace(/"/g, '&quot;')
      .replace(/'/g, '&#39;');
  }

  function clampPos(pos, max) { return Math.max(0, Math.min(pos, max - 60)); }


  // The generate prompt asks for { "scenes": [ { "name", "elements": [...] } ] },
  // but a reply can also be { "scene": {...} }, { "elements": [...] } or a bare
  // array. Normalise all of those so Apply always has something to import -- the
  // scenes shape used to be rejected with "did not include any elements".
  function configElements(generated) {
    if (!generated) return { elements: null, name: '' };
    if (Array.isArray(generated)) return { elements: generated, name: '' };
    if (Array.isArray(generated.scenes)) {
      const scene = generated.scenes.find((s) => s && Array.isArray(s.elements));
      if (!scene) return { elements: null, name: '' };
      return { elements: scene.elements, name: scene.name ? String(scene.name) : '' };
    }
    if (generated.scene && Array.isArray(generated.scene.elements)) {
      const scene = generated.scene;
      return { elements: scene.elements, name: scene.name ? String(scene.name) : '' };
    }
    if (Array.isArray(generated.elements)) {
      return { elements: generated.elements, name: generated.name ? String(generated.name) : '' };
    }
    return { elements: null, name: '' };
  }

  function applyGeneratedConfig(generated) {
    const { elements, name } = configElements(generated);
    if (!elements || !elements.length) kil('That reply had no elements to import \u2014 ask the assistant to generate a scene config.');

    const canvasEl = document.getElementById('canvas');
    if (!canvasEl) kil('Canvas not found.');

    let added = 0;
    const batch = { undoPushed: false };
    elements.forEach((spec) => {
      if (!spec || !spec.type) return;
      const existing = canvasEl.querySelector(
        '.element[data-type="' + String(spec.type).toLowerCase() + '"][data-text="' + escapeAttribute((spec.text || '').slice(0, 120)) + '"]'
      ) ||
        canvasEl.querySelector(
          '.element[data-type="' + String(spec.type).toLowerCase() + '"][data-text=""]'
        );
      if (existing) return;

      const x = clampPos(parseInt(spec.x, 10) || 0, 1280);
      const y = clampPos(parseInt(spec.y, 10) || 0, 720);
      const w = Math.max(60, parseInt(spec.width, 10) || parseInt(spec.w, 10) || 120);
      const h = Math.max(36, parseInt(spec.height, 10) || parseInt(spec.h, 10) || 48);

      const el = document.createElement('div');
      el.className = 'element';
      el.style.position = 'absolute';
      el.style.left = x + 'px';
      el.style.top = y + 'px';
      el.style.width = w + 'px';
      el.style.height = h + 'px';
      el.setAttribute('data-x', x);
      el.setAttribute('data-y', y);
      el.setAttribute('data-width', w);
      el.setAttribute('data-height', h);

      const type = String(spec.type).toLowerCase();
      if (type === 'label') {
        el.style.background = 'none';
        el.style.color = (spec.color || '').trim() || '#F8FAFC';
      } else if (type === 'button') {
        el.style.background = (spec.bgColor || '').trim() || '#1E3A8A';
        el.style.color = (spec.color || '').trim() || '#F8FAFC';
      } else if (type === 'input') {
        el.style.background = (spec.bgColor || '').trim() || '#0F1420';
        el.style.color = (spec.color || '').trim() || '#F8FAFC';
        const input = document.createElement('input');
        input.type = 'text';
        input.className = 'element-input';
        input.value = (spec.text || spec.placeholder || '').slice(0, 200);
        input.placeholder = (spec.placeholder || spec.text || '').slice(0, 200);
        el.appendChild(input);
      } else {
        el.style.background = (spec.bgColor || '').trim() || '#111';
        el.style.color = (spec.color || '').trim() || '#F8FAFC';
      }

      // See addSuggestedElements(): keep the colours in the attributes the
      // exporter reads, and give the element a text hook for de-duplication.
      el.setAttribute('data-color', (spec.color || '').trim() || '#F8FAFC');
      const declaredBg = (spec.bgColor || '').trim();
      if (declaredBg && declaredBg !== 'transparent') el.setAttribute('data-bg-color', declaredBg);
      el.setAttribute('data-text', (spec.text || '').slice(0, 120));

      const textSpan = document.createElement('span');
      textSpan.className = 'text-content';
      textSpan.textContent = (spec.text || '').slice(0, 120) || type;
      el.appendChild(textSpan);

      const removeButton = document.createElement('span');
      removeButton.className = 'remove-button';
      removeButton.innerHTML = iconSvg('close');
      el.appendChild(removeButton);

      el.setAttribute('data-type', type);
      if (spec.trigger) el.setAttribute('data-trigger', String(spec.trigger).slice(0, 120));
      if (spec.variable) el.setAttribute('data-variable', String(spec.variable).slice(0, 120));
      if (spec.font) el.setAttribute('data-font', String(spec.font).slice(0, 40));
      if (spec.placeholder) el.setAttribute('data-placeholder', String(spec.placeholder).slice(0, 200));

      commitAssistantElement(canvasEl, el, spec, batch);
      added++;
    });

    finishAssistantBatch(batch);
    if (!added) {
      status('Those elements are already in this scene \u2014 nothing new to add.', 'warning');
      return;
    }
    status('Imported ' + added + (added === 1 ? ' element' : ' elements') + ' into this scene' +
      (name ? ' (from \u201c' + name + '\u201d)' : '') + '.', 'success');
  }


  function copyOutput() {
    const text = lastReplyText || (outputEl ? outputEl.textContent : '');
    if (!text || !String(text).trim()) { status('Nothing to copy yet.', 'warning'); return; }
    try {
      navigator.clipboard.writeText(text).then(
        () => status('Copied to clipboard.', 'success'),
        () => fallbackCopy(text)
      );
    } catch (e) { fallbackCopy(text); }
  }

  function fallbackCopy(text) {
    const ta = document.createElement('textarea');
    ta.value = text;
    ta.style.position = 'fixed';
    ta.style.opacity = '0';
    document.body.appendChild(ta);
    ta.select();
    try {
      document.execCommand('copy');
      status('Copied to clipboard.', 'success');
    } catch (e) { status('Copy failed \u2014 select the result text manually.', 'warning'); }
    document.body.removeChild(ta);
  }

  let lastSuggestion = null;
  let lastGenerated = null;

  function init() {
    clearLegacyKey();
    showWelcome();

    if (providerEl && keyEl) {
      syncKeyRowVisibility();
      providerEl.addEventListener('change', () => {
        // A key for one provider must not be sent to a different provider.
        keyEl.value = '';
        syncKeyRowVisibility();
        const p = provider();
        if (p !== FREE_PROVIDER && p !== CHROME_PROVIDER) {
          status('Paste your ' + p + ' key above. It stays in this page only.', 'warning');
        }
      });
      if (keyClearBtn) keyClearBtn.addEventListener('click', () => {
        keyEl.value = '';
        status('API key cleared.', 'success');
      });
    }

    // Click handlers report failures through the status line instead of leaving
    // an unhandled promise rejection in the console.
    const guard = (fn) => () => {
      try {
        const result = fn();
        if (result && typeof result.catch === 'function') {
          result.catch((err) => { if (err && err.message) status('AI error: ' + err.message, 'error'); });
        }
      } catch (err) {
        if (err && err.message) status('AI error: ' + err.message, 'error');
      }
    };

    if (suggestBtn) suggestBtn.addEventListener('click', guard(suggest));
    if (generateBtn) generateBtn.addEventListener('click', guard(generate));
    if (clearBtn) clearBtn.addEventListener('click', guard(clear));
    if (copyBtn) copyBtn.addEventListener('click', guard(copyOutput));
    if (applyBtn) applyBtn.addEventListener('click', guard(apply));

    // Chat composer behaviour: Enter sends, Shift+Enter adds a line, and the
    // send buttons stay disabled while there is nothing to send.
    if (promptEl) {
      promptEl.addEventListener('input', syncComposer);
      promptEl.addEventListener('keydown', (e) => {
        if (e.key === 'Enter' && !e.shiftKey) {
          e.preventDefault();
          if (promptEl.value.trim()) guard(suggest)();
        }
      });
      syncComposer();
    }

    // Wire the voice controls (static markup in the Settings section) if the
    // browser supports speech recognition.
    if (!voiceSupported) {
      voiceSupported = detectVoiceSupport();
    }
    wireVoiceUI();
    if (!voiceSupported) {
      const micBtn = document.getElementById('aiMicBtn');
      if (micBtn) micBtn.style.display = 'none';
      status('Voice input is not available in this browser.', 'warning');
    }

    // Chrome on-device AI (Prompt API): detect availability and surface it.
    const chromePresent = isChromePromptApiPresent();
    if (chromePresent) {
      // Show the status row and probe availability in the background.
      setModelStatus('downloading', 'Checking on-device AI availability…');
      detectChromeAvailability().then((avail) => {
        // Keep the option enabled whenever the API surface exists; the generate step
        // will still give a clear error if the model is unavailable/unsupported.
        if (avail === 'available' || avail === 'downloaded') {
          setModelStatus('ready', chromeStatusMessage(avail));
        } else if (avail === 'downloading') {
          setModelStatus('downloading', chromeStatusMessage(avail));
          // Keep enabled so a user can pick it and wait, or switch away.
        } else {
          setModelStatus('unavailable', chromeStatusMessage(avail));
        }
      }).catch(() => {
        setModelStatus('unavailable', chromeStatusMessage('unavailable'));
      });
    } else {
      setModelStatus('unavailable', 'On-device AI (Chrome Gemini Nano) is not available in this browser.');
    }

    // Disable the Chrome option when the Prompt API isn't exposed at all, so users
    // don't pick a provider that can't work. Re-evaluate on provider change too.
    function updateChromeOptionDisabled() {
      if (!providerEl) return;
      const opt = providerEl.querySelector('option[value="' + CHROME_PROVIDER + '"]');
      if (opt) opt.disabled = !isChromePromptApiPresent();
    }
    updateChromeOptionDisabled();
    providerEl.addEventListener('change', updateChromeOptionDisabled);

    // Re-probe whenever the user picks the Chrome provider, since download state
    // can change between visits.
    if (providerEl) {
      providerEl.addEventListener('change', () => {
        if (provider() === CHROME_PROVIDER) {
          detectChromeAvailability().then((avail) => {
            if (avail === 'available' || avail === 'downloaded') {
              setModelStatus('ready', chromeStatusMessage(avail));
            } else if (avail === 'downloading') {
              setModelStatus('downloading', chromeStatusMessage(avail));
            } else {
              setModelStatus('unavailable', chromeStatusMessage(avail));
            }
          }).catch(() => {
            setModelStatus('unavailable', chromeStatusMessage('unavailable'));
          });
        }
      });
    }

    if (promptEl) {
      promptEl.addEventListener('focus', () => {
        if (!promptEl.value) promptEl.placeholder = 'e.g. Add a Media tile and a search bar at the top';
      });
    }

  }

  // ---- Voice control (builder-only, browser speech recognition) ----
  // This is intentionally optional. If the browser does not expose a speech
  // recognition API, the mic button stays hidden and voice is a no-op.

  function isSpeechAvailable() {
    const SR = window.SpeechRecognition || window.webkitSpeechRecognition;
    return Boolean(SR);
  }

  function detectVoiceSupport() {
    if (!isSpeechAvailable()) return false;
    try {
      const SR = window.SpeechRecognition || window.webkitSpeechRecognition;
      new SR(); // constructing it is the support check: some browsers throw here
      // Some environments throw on construction or on start without a user gesture.
      return true;
    } catch (e) {
      return false;
    }
  }

  let voiceSupported = null;
  let voiceSession = null;
  let voiceListening = false;

  function getSpeechFactory() {
    return (window.SpeechRecognition || window.webkitSpeechRecognition);
  }

  // The mic button shows that it is live (the stylesheet's pulsing
  // .ai-mic-btn-listening state was never applied) and names its next action.
  function setMicListening(on) {
    voiceListening = on;
    const micBtn = document.getElementById('aiMicBtn');
    if (!micBtn) return;
    micBtn.classList.toggle('ai-mic-btn-listening', on);
    micBtn.setAttribute('aria-pressed', String(on));
    micBtn.title = on ? 'Stop voice input' : 'Start voice input';
  }

  function startVoiceSession(autoRunSuggest) {
    if (!voiceSupported) return false;
    if (voiceListening) return false;

    const SR = getSpeechFactory();
    if (!SR) return false;

    try {
      const recognition = new SR();
      recognition.continuous = false;
      recognition.interimResults = true;
      recognition.lang = 'en-US';
      recognition.maxAlternatives = 1;

      let finalTranscript = '';
      let interimTranscript = '';

      recognition.onresult = (event) => {
        interimTranscript = '';
        finalTranscript = '';
        for (let i = event.resultIndex; i < event.results.length; i++) {
          const result = event.results[i];
          if (result.isFinal) {
            finalTranscript += result[0].transcript;
          } else {
            interimTranscript += result[0].transcript;
          }
        }

        if (finalTranscript) {
          setPromptText(finalTranscript);
          status('Heard: ' + finalTranscript, 'success');
        } else {
          setPromptText(interimTranscript);
          status('Listening\u2026 ' + interimTranscript, 'listening');
        }
      };

      recognition.onerror = (event) => {
        setMicListening(false);
        if (event.error === 'no-speech') {
          status('No speech heard \u2014 try again.', 'warning');
        } else if (event.error === 'aborted') {
          status('Voice input cancelled.', 'warning');
        } else {
          status('Voice error: ' + event.error, 'error');
        }
        voiceSession = null;
      };

      recognition.onend = () => {
        setMicListening(false);
        voiceSession = null;
        if (finalTranscript) {
          setPromptText(finalTranscript);
          status('Voice input ready \u2014 edit or send.', 'success');
          if (autoRunSuggest) {
            try {
              AI.suggest();
            } catch (e) {
              status('Voice auto-run failed: ' + e.message, 'error');
            }
          }
        } else if (!finalTranscript && interimTranscript) {
          // Session ended before a final result; keep what we heard so far.
          status('Voice input ended early \u2014 edit what was heard.', 'warning');
        } else {
          status('Voice input finished.', '');
        }
      };

      recognition.start();
      voiceSession = recognition;
      setMicListening(true);
      status('Listening\u2026', 'listening');
      return true;
    } catch (e) {
      status('Voice start failed: ' + e.message, 'error');
      setMicListening(false);
      voiceSession = null;
      return false;
    }
  }

  function stopVoiceSession() {
    if (!voiceSession) return;
    try {
      voiceSession.stop();
    } catch (e) { /* ignore */ }
    voiceSession = null;
    setMicListening(false);
  }

  function toggleVoice(autoRunSuggest) {
    if (voiceListening) {
      stopVoiceSession();
      return;
    }
    if (!voiceSupported) {
      status('Voice input is not available in this browser.', 'warning');
      return;
    }
    return startVoiceSession(autoRunSuggest);
  }

  function wireVoiceUI() {
    const micBtn = document.getElementById('aiMicBtn');
    const voiceToggleEl = document.getElementById('aiVoiceToggle');
    const autoRunEl = document.getElementById('aiVoiceAutoRun');

    if (micBtn) {
      micBtn.setAttribute('aria-pressed', 'false');
      micBtn.addEventListener('click', () => {
        // The Auto-run box was never read here, so it did nothing.
        toggleVoice(Boolean(autoRunEl && autoRunEl.checked));
      });
    }

    if (voiceToggleEl) {
      voiceToggleEl.addEventListener('change', () => {
        if (!voiceToggleEl.checked) {
          // Unticking used to report "Voice input enabled."
          stopVoiceSession();
          status('Voice input off.', '');
          return;
        }
        voiceSupported = detectVoiceSupport();
        if (!voiceSupported) {
          voiceToggleEl.checked = false;
          if (micBtn) micBtn.style.display = 'none';
          status('Voice input unavailable on this browser.', 'warning');
        } else {
          if (micBtn) micBtn.style.display = '';
          status('Voice input enabled.', 'success');
        }
      });
    }

    // If the user opts into auto-run, keep behavior explicit: one tap to listen,
    // and if speech is recognized, AI.suggest() runs automatically.
    if (autoRunEl) {
      autoRunEl.addEventListener('change', () => {
        // No immediate action; next voice session will respect this setting.
        status(autoRunEl.checked ? 'Voice auto-run on.' : 'Voice auto-run off.', '');
      });
    }
  }

  return { init, suggest, generate, clear, apply, copyOutput };
})();

// Keep the original global binding live for the other concerns and tests.
Object.defineProperty(globalThis, "AI", {
  configurable: true,
  enumerable: true,
  get: () => AI,
  set: (value) => { AI = value; },
});
