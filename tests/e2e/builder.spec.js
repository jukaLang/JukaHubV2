import { expect, test } from "@playwright/test";
import { readFile, writeFile } from "node:fs/promises";

// A design round trips through the builder's own JSON export and import. The
// test uses the real drop handler and the real file input, not internal
// functions, so a regression in either path fails here.

// Only the parts of the config this test authored. Raw deep equality would be
// brittle: the importer fills defaults and drops values the player derives.
function designShape(config) {
  return {
    width: config.Width,
    height: config.Height,
    title: config.title,
    scenes: (config.scenes || []).map((scene) => ({
      name: scene.name,
      elements: (scene.elements || []).map((el) => ({
        type: el.type,
        x: el.x,
        y: el.y,
        width: el.width,
        height: el.height,
      })),
    })),
  };
}

const canvasElements = () => document.querySelectorAll("#canvas .element").length;

test.beforeEach(async ({ page }) => {
  // Any uncaught error in the builder's own scripts fails the test. (Inter and
  // the icons ship with the page, so there is no third-party load to wait on.)
  page.on("pageerror", (error) => {
    throw new Error(`uncaught page error: ${error.message}`);
  });
  await page.goto("/index.html");
  await page.waitForSelector('#canvas');
  await page.waitForFunction(() => typeof buildEditorConfig === "function");
});

test("adds an element by dropping a palette component on the canvas", async ({ page }) => {
  const before = await page.evaluate(canvasElements);

  await page.evaluate(() => {
    const source = document.querySelector('.left-sidebar .element[data-type="button"]');
    const canvas = document.getElementById("canvas");
    const rect = canvas.getBoundingClientRect();
    const data = new DataTransfer();
    source.dispatchEvent(new DragEvent("dragstart", { bubbles: true, cancelable: true, dataTransfer: data }));
    canvas.dispatchEvent(
      new DragEvent("drop", {
        bubbles: true,
        cancelable: true,
        dataTransfer: data,
        clientX: rect.left + 160,
        clientY: rect.top + 120,
      })
    );
  });

  await expect.poll(() => page.evaluate(canvasElements)).toBe(before + 1);
  // Adding a layer used to be silent: the toast container is a live region, so
  // this is also what a screen reader announces.
  await expect(page.locator("#toastContainer .toast").last()).toContainText("added to");
  const config = await page.evaluate(() => buildEditorConfig());
  const element = config.scenes[0].elements.at(-1);
  expect(element.type).toBe("button");
  expect(element.width).toBeGreaterThan(0);
  expect(element.height).toBeGreaterThan(0);
});

test("undo removes the element and redo puts it back", async ({ page }) => {
  const before = await page.evaluate(canvasElements);
  await page.evaluate(() => addElement("label", 200, 200));
  await expect.poll(() => page.evaluate(canvasElements)).toBe(before + 1);

  await page.locator("#undoBtn").click();
  await expect.poll(() => page.evaluate(canvasElements)).toBe(before);

  await page.locator("#redoBtn").click();
  await expect.poll(() => page.evaluate(canvasElements)).toBe(before + 1);
});

test("the fitted canvas keeps pointer coordinates on the device", async ({ page }) => {
  // The canvas is scaled down to fit the pane. A regression here makes every
  // drop and drag land at the wrong spot, which is easy to miss by eye.
  const start = await page.evaluate(() => {
    const canvas = document.getElementById("canvas").getBoundingClientRect();
    const host = document.getElementById("canvasWrapper").getBoundingClientRect();
    return {
      scale: canvasScale,
      readout: document.getElementById("zoomReadout").textContent,
      fits: canvas.left >= host.left - 1 && canvas.right <= host.right + 1 &&
        canvas.top >= host.top - 1 && canvas.bottom <= host.bottom + 1,
    };
  });
  expect(start.scale).toBeLessThan(1);
  expect(start.fits).toBe(true);
  expect(start.readout).toBe(`${Math.round(start.scale * 100)}%`);

  const drop = await page.evaluate(() => {
    const canvas = document.getElementById("canvas");
    const rect = canvas.getBoundingClientRect();
    const data = new DataTransfer();
    data.setData("type", "label");
    canvas.dispatchEvent(
      new DragEvent("drop", {
        bubbles: true,
        cancelable: true,
        dataTransfer: data,
        clientX: rect.left + 200,
        clientY: rect.top + 100,
      })
    );
    const element = [...document.querySelectorAll("#canvas .element")].at(-1);
    return {
      x: Number(element.getAttribute("data-x")),
      y: Number(element.getAttribute("data-y")),
      expectedX: Math.round(200 / canvasScale),
      expectedY: Math.round(100 / canvasScale),
    };
  });
  expect(Math.abs(drop.x - drop.expectedX)).toBeLessThanOrEqual(2);
  expect(Math.abs(drop.y - drop.expectedY)).toBeLessThanOrEqual(2);

  await page.locator("#zoomInBtn").click();
  const zoomed = await page.evaluate(() => canvasScale);
  expect(zoomed).toBeGreaterThan(start.scale);
  await page.locator("#zoomFitBtn").click();
  await expect
    .poll(() => page.evaluate(() => canvasScale))
    .toBeCloseTo(start.scale, 3);
});

test("the AI assistant opens as a visible floating panel", async ({ page }) => {
  await page.locator("#aiToggleBtn").click();
  const panel = page.locator("#aiPanel");
  await expect(panel).toBeVisible();

  // `display:flex` plus the old closed-state transform left the panel off-screen
  // at opacity 0: the button lit up and nothing appeared.
  const state = await panel.evaluate((node) => {
    const style = getComputedStyle(node);
    const rect = node.getBoundingClientRect();
    return {
      opacity: Number(style.opacity),
      transform: style.transform,
      onScreen: rect.top >= 0 && rect.left >= 0 && rect.bottom <= innerHeight + 1 && rect.right <= innerWidth + 1,
    };
  });
  expect(state.opacity).toBe(1);
  expect(state.transform === "none" || state.transform.startsWith("matrix(1, 0, 0, 1")).toBe(true);
  expect(state.onScreen).toBe(true);
});

test("exported JSON re-imports as the same design", async ({ page }, testInfo) => {
  await page.evaluate(() => {
    addElement("button", 100, 100);
    addElement("label", 100, 260);
  });

  const exported = await page.evaluate(() => buildEditorConfig());
  expect(exported.scenes[0].elements.length).toBeGreaterThanOrEqual(2);

  const file = testInfo.outputPath("design.json");
  await writeFile(file, JSON.stringify(exported, null, 2), "utf8");

  // A fresh page has the default empty scene, so a successful import is
  // observable as the element count and scene list changing.
  await page.reload();
  await page.waitForFunction(() => typeof buildEditorConfig === "function");
  await page.locator("#loadFile").setInputFiles(file);

  await expect
    .poll(() => page.evaluate(canvasElements))
    .toBe(exported.scenes[0].elements.length);

  const reimported = await page.evaluate(() => buildEditorConfig());
  expect(designShape(reimported)).toEqual(designShape(exported));

  // The file on disk is what a user would hand to the player: valid JSON with
  // the canvas size the builder shows.
  const saved = JSON.parse(await readFile(file, "utf8"));
  expect(saved.Width).toBe(exported.Width);
  expect(saved.Height).toBe(exported.Height);
});

// Deleting, undoing and Escape must agree on what is selected. Before the fix,
// Delete left the inspector in element mode with nothing selected, and Undo
// brought the element back highlighted (the saved HTML carried its "selected"
// class) while the editor held no selection, so Escape could not clear it.
test("delete, undo and Escape keep the selection state consistent", async ({ page }) => {
  const state = () =>
    page.evaluate(() => ({
      highlighted: document.querySelectorAll("#canvas .element.selected").length,
      current: Boolean(currentElement),
      inspector: document.body.classList.contains("element-selected"),
    }));
  const none = { highlighted: 0, current: false, inspector: false };

  await page.locator("#canvas .element").first().click({ force: true });
  expect(await state()).toEqual({ highlighted: 1, current: true, inspector: true });

  await page.keyboard.press("Delete");
  expect(await state()).toEqual(none);

  await page.keyboard.press("Control+z");
  expect(await state()).toEqual(none);

  await page.locator("#canvas .element").first().click({ force: true });
  await page.keyboard.press("Escape");
  expect(await state()).toEqual(none);
});

// Scene names are what links, menus and exports are keyed on, so add, rename and
// delete have to keep them unique, safe to look up and consistent.
test("adding a scene after a delete never replaces an existing scene", async ({ page }) => {
  const result = await page.evaluate(async () => {
    loadJukaApp({
      Width: 1280,
      Height: 720,
      scenes: [
        { name: "Scene 1", elements: [] },
        { name: "Scene 2", elements: [{ type: "label", text: "keep me", x: 5, y: 5, width: 100, height: 20 }] },
        { name: "Scene 3", elements: [{ type: "label", text: "me too", x: 5, y: 5, width: 100, height: 20 }] },
      ],
    });
    sceneSelector.value = "Scene 1";
    changeScene();
    // The delete is confirmed in the app's own dialog now, not window.confirm.
    const deleting = deleteScene();
    document.getElementById("askConfirm").click();
    await deleting; // two scenes left, so "Scene N+1" would be "Scene 3" again
    addScene();
    return {
      names: Object.keys(scenes),
      options: [...sceneSelector.options].map((o) => o.value),
      scene3: scenes["Scene 3"].map((el) => el.textContent.replace("✕", "").trim()),
    };
  });
  expect(result.names).toEqual(["Scene 2", "Scene 3", "Scene 4"]);
  expect(result.options).toEqual(result.names);
  expect(result.scene3).toEqual(["me too"]);
});

test("renaming a scene carries the links to it, and quoted names are safe", async ({ page }) => {
  const result = await page.evaluate(async () => {
    loadJukaApp({
      Width: 1280,
      Height: 720,
      scenes: [
        {
          name: "Main",
          elements: [
            { type: "button", text: "Go", x: 10, y: 10, width: 100, height: 40, trigger: "change_scene:Tube" },
            { type: "button", text: "Also", x: 10, y: 60, width: 100, height: 40, trigger: "", sceneChange: "Tube" },
          ],
        },
        { name: 'The "Tube"', elements: [] },
        { name: "Tube", elements: [] },
      ],
    });
    sceneSelector.value = "Tube";
    changeScene();
    // Renames and the delete answer through the in-app dialog now.
    const renaming = renameScene();
    document.getElementById("askInput").value = "Videos";
    document.getElementById("askForm").requestSubmit();
    await renaming;
    const links = buildEditorConfig().scenes[0].elements.map((el) => el.trigger || el.sceneChange);
    // A quote in the name used to throw from the option selector.
    sceneSelector.value = 'The "Tube"';
    changeScene();
    const renaming2 = renameScene();
    document.getElementById("askInput").value = "Plain";
    document.getElementById("askForm").requestSubmit();
    await renaming2;
    const deleting = deleteScene();
    document.getElementById("askConfirm").click();
    await deleting;
    return { links, names: Object.keys(scenes) };
  });
  expect(result.links).toEqual(["change_scene:Videos", "Videos"]);
  expect(result.names).toEqual(["Main", "Videos"]);
});

// Resizing must stop at the device edge just like dragging does.
test("resizing an element cannot stretch it past the canvas", async ({ page }) => {
  const size = await page.evaluate(() => {
    loadJukaApp({
      Width: 1280,
      Height: 720,
      scenes: [{ name: "T", elements: [{ type: "button", text: "B", x: 1000, y: 600, width: 100, height: 60 }] }],
    });
    const el = document.querySelector("#canvas .element");
    handleResize(el, { clientX: 0, clientY: 0 });
    document.dispatchEvent(new MouseEvent("mousemove", { clientX: 100000, clientY: 100000 }));
    document.dispatchEvent(new MouseEvent("mouseup"));
    return { w: parseFloat(el.style.width), h: parseFloat(el.style.height), x: parseFloat(el.style.left), y: parseFloat(el.style.top) };
  });
  expect(size.x + size.w).toBeLessThanOrEqual(1280);
  expect(size.y + size.h).toBeLessThanOrEqual(720);
  expect(size).toMatchObject({ w: 280, h: 120 });
});

// Every element used to add its own mousemove/mouseup/touchmove/touchend
// listeners to the document and never remove them, so each scene switch leaked
// the elements it replaced and every mouse move ran one handler per element
// ever loaded. The listeners are now shared: loading many elements and dragging
// several of them must register at most one of each.
test("dragging shares one set of document listeners however many elements load", async ({ page }) => {
  const added = await page.evaluate(() => {
    const counts = (window.__docListeners = {});
    const original = document.addEventListener.bind(document);
    document.addEventListener = (type, ...rest) => {
      counts[type] = (counts[type] || 0) + 1;
      return original(type, ...rest);
    };
    const elements = Array.from({ length: 30 }, (_, i) => ({
      type: "button", text: "B" + i, x: (i % 6) * 150, y: Math.floor(i / 6) * 90, width: 120, height: 60,
    }));
    for (let round = 0; round < 3; round++) {
      loadJukaApp({ Width: 1280, Height: 720, scenes: [{ name: "A", elements }, { name: "B", elements }] });
    }
    return counts;
  });
  expect(added.mousemove || 0).toBe(0);
  expect(added.mouseup || 0).toBe(0);

  const nodes = page.locator("#canvas .element");
  for (const index of [0, 7, 21]) {
    const box = await nodes.nth(index).boundingBox();
    await page.mouse.move(box.x + box.width / 2, box.y + box.height / 2);
    await page.mouse.down();
    await page.mouse.move(box.x + box.width / 2 + 30, box.y + box.height / 2 + 20, { steps: 3 });
    await page.mouse.up();
  }
  const after = await page.evaluate(() => window.__docListeners);
  expect(after.mousemove).toBe(1);
  expect(after.mouseup).toBe(1);
});

test("a mouse drag moves the element by the pointer delta and undo puts it back", async ({ page }) => {
  await page.evaluate(() => {
    loadJukaApp({ Width: 1280, Height: 720, scenes: [{ name: "T", elements: [{ type: "button", text: "Drag", x: 100, y: 100, width: 120, height: 60 }] }] });
  });
  const el = page.locator("#canvas .element").first();
  const scale = await page.evaluate(() => canvasScale);
  const box = await el.boundingBox();
  await page.mouse.move(box.x + box.width / 2, box.y + box.height / 2);
  await page.mouse.down();
  await page.mouse.move(box.x + box.width / 2 + 60 * scale, box.y + box.height / 2 + 40 * scale, { steps: 4 });
  await page.mouse.up();
  const moved = await page.evaluate(() => {
    const e = document.querySelector("#canvas .element");
    return [Number(e.dataset.x), Number(e.dataset.y)];
  });
  expect(moved[0]).toBeGreaterThan(100);
  expect(moved[1]).toBeGreaterThan(100);

  await page.keyboard.press("Control+z");
  const restored = await page.evaluate(() => {
    const e = document.querySelector("#canvas .element");
    return [Number(e.dataset.x), Number(e.dataset.y)];
  });
  expect(restored).toEqual([100, 100]);
});

// A full or blocked browser store used to swallow the autosave error, so a
// reload silently lost the design. It must be said out loud, once.
test("a failing autosave warns once instead of failing silently", async ({ page }) => {
  await page.evaluate(() => {
    Storage.prototype.setItem = function () { throw new DOMException("full", "QuotaExceededError"); };
    scheduleAutoSave();
  });
  await expect(page.locator(".toast", { hasText: "not letting this page save" })).toHaveCount(1);

  await page.evaluate(() => { persistAutoSave(); persistAutoSave(); });
  await expect(page.locator(".toast", { hasText: "not letting this page save" })).toHaveCount(1);
});

test("Ctrl+C / Ctrl+V copies an element, even into another scene, and undo removes the paste", async ({ page }) => {
  await page.evaluate(() => {
    loadJukaApp({
      Width: 1280,
      Height: 720,
      scenes: [
        { name: "A", elements: [{ type: "button", text: "Copy me", x: 100, y: 100, width: 120, height: 60, trigger: "change_scene", triggerTarget: "B" }] },
        { name: "B", elements: [{ type: "label", text: "Other", x: 500, y: 400 }] },
      ],
    });
  });
  await page.locator("#canvas .element").first().click({ position: { x: 5, y: 5 } });
  await page.keyboard.press("Control+c");

  await page.evaluate(() => {
    const s = document.getElementById("sceneSelector");
    s.value = "B";
    s.dispatchEvent(new Event("change", { bubbles: true }));
  });
  await expect(page.locator("#canvas .element")).toHaveCount(1);

  await page.keyboard.press("Control+v");
  await expect(page.locator("#canvas .element")).toHaveCount(2);
  const pasted = await page.evaluate(() => {
    const el = [...document.querySelectorAll("#canvas .element")].find((e) => e.dataset.type === "button");
    return { x: Number(el.dataset.x), y: Number(el.dataset.y), text: el.textContent.replace("✕", "").trim(), selected: el.classList.contains("selected") };
  });
  expect(pasted).toMatchObject({ x: 120, y: 120, text: "Copy me", selected: true });

  // A second paste steps further so copies never stack exactly.
  await page.keyboard.press("Control+v");
  await expect(page.locator("#canvas .element")).toHaveCount(3);

  await page.keyboard.press("Control+z");
  await expect(page.locator("#canvas .element")).toHaveCount(2);
  await page.keyboard.press("Control+z");
  await expect(page.locator("#canvas .element")).toHaveCount(1);

  // The original in scene A is untouched.
  const original = await page.evaluate(() => {
    const s = document.getElementById("sceneSelector");
    s.value = "A";
    s.dispatchEvent(new Event("change", { bubbles: true }));
    return document.querySelectorAll("#canvas .element").length;
  });
  expect(original).toBe(1);
});

test("paste does nothing while typing in a field", async ({ page }) => {
  await page.evaluate(() => {
    loadJukaApp({ Width: 1280, Height: 720, scenes: [{ name: "A", elements: [{ type: "button", text: "X", x: 10, y: 10, width: 100, height: 50 }] }] });
  });
  await page.locator("#canvas .element").first().click({ position: { x: 5, y: 5 } });
  await page.keyboard.press("Control+c");
  await page.locator("#componentSearch").focus();
  await expect(page.locator("#componentSearch")).toBeFocused();
  await page.keyboard.press("Control+v");
  await expect(page.locator("#canvas .element")).toHaveCount(1);
});

// The geometry boxes are the only way to type an exact size, and a real number
// input refuses half-typed text: the box and the layer have to end up agreeing,
// or the canvas and the exported config disagree.
test("the Inspector's size boxes commit a drawable number in a real browser", async ({ page }) => {
  await page.evaluate(() => {
    addElement("button", 120, 120).click();
  });
  const width = page.locator("#dataWidth");
  const x = page.locator("#datax");
  const geometry = () =>
    page.evaluate(() => ({
      width: currentElement.getAttribute("data-width"),
      styleWidth: currentElement.style.width,
      x: currentElement.getAttribute("data-x"),
    }));
  const before = await geometry();

  await width.fill("0");
  await expect(width).toHaveValue("1");
  expect(await geometry()).toEqual({ width: "1", styleWidth: "1px", x: before.x });

  // Emptying the box must not blank the layer; leaving it shows the real value.
  await width.fill("");
  await width.blur();
  await expect(width).toHaveValue("1");

  await x.fill("-40");
  await expect(x).toHaveValue("0");
  expect((await geometry()).x).toBe("0");
});

// A phone is a supported editing surface (the builder ships a mobile tab strip),
// so the Inspector it opens must not push its own controls off-screen.
test("the Inspector fits a 360px phone without clipping its controls", async ({ page }) => {
  await page.setViewportSize({ width: 360, height: 640 });
  await page.evaluate(() => {
    addElement("button", 40, 40).click();
  });
  await page.locator('.mobile-tab[data-target="right"]').click();
  // The drawer slides in; measure it once it has stopped, not mid-transition.
  await page.waitForFunction(() => {
    const drawer = document.getElementById("rightSidebar");
    const r = drawer.getBoundingClientRect();
    return r.left >= -1 && r.right <= innerWidth + 1;
  });
  const result = await page.evaluate(() => {
    const panel = document.getElementById("elementPropertiesPanel");
    const offenders = [];
    panel.querySelectorAll("input, select, button, label").forEach((el) => {
      const r = el.getBoundingClientRect();
      if (!r.width || !r.height) return;
      if (r.right > innerWidth + 1 || r.left < -1) {
        offenders.push(`${el.id || el.tagName} ${Math.round(r.left)}..${Math.round(r.right)}`);
      }
    });
    return { offenders, scrollsSideways: document.scrollingElement.scrollWidth > innerWidth + 1 };
  });
  expect(result.offenders).toEqual([]);
  expect(result.scrollsSideways).toBe(false);
});

// At 320 px the five scene controls wrap onto two rows. They used to be spread
// with space-between, leaving Delete scene at the far left and Duplicate scene
// at the far right; the wrapped actions stay together now.
test("a 320px phone keeps the wrapped scene actions together", async ({ page }) => {
  await page.setViewportSize({ width: 320, height: 640 });
  await page.waitForFunction(() => innerWidth === 320);
  const result = await page.evaluate(() => {
    const rect = (name) => document.querySelector(`.scene-controls [aria-label="${name}"]`).getBoundingClientRect();
    const del = rect("Delete scene");
    const dup = rect("Duplicate scene");
    return {
      del: { left: del.left, right: del.right, top: del.top },
      dup: { left: dup.left, right: dup.right, top: dup.top },
      width: innerWidth,
      scrollWidth: document.scrollingElement.scrollWidth,
    };
  });
  expect(result.del.right).toBeLessThanOrEqual(result.width);
  expect(result.dup.right).toBeLessThanOrEqual(result.width);
  expect(Math.abs(result.del.top - result.dup.top)).toBeLessThan(2);
  expect(result.dup.left - result.del.right).toBeLessThan(16);
  expect(result.scrollWidth).toBeLessThanOrEqual(result.width);
});

// The gallery miniature must show the whole layout, not a fixed-size crop. Every
// element has to sit inside its thumb and every label has to fit its own tile at
// desktop and phone card widths; the old fixed-role font sizes clipped both.
async function assertGalleryFraming(page, expectedCards, label) {
  await page.setViewportSize({ width: 1440, height: 900 });
  await page.waitForFunction(() => innerWidth === 1440);
  await page.waitForTimeout(100);
  const sample = () => page.evaluate(() => {
    const problems = [];
    const cards = [...document.querySelectorAll(".gallery-card")];
    for (const card of cards) {
      const thumb = card.querySelector(".gallery-thumb");
      const tr = thumb.getBoundingClientRect();
      const name = card.querySelector("h3")?.textContent || "layout";
      for (const el of card.querySelectorAll(".gallery-thumb-el")) {
        if (!el.textContent.trim()) continue;
        const r = el.getBoundingClientRect();
        if (r.left < tr.left - 1 || r.right > tr.right + 1 || r.top < tr.top - 1 || r.bottom > tr.bottom + 1) {
          problems.push(`${name}: "${el.textContent}" is outside its thumbnail`);
        }
        const range = document.createRange();
        range.selectNodeContents(el);
        const textWidth = range.getBoundingClientRect().width;
        const style = getComputedStyle(el);
        const room = el.clientWidth - parseFloat(style.paddingLeft) - parseFloat(style.paddingRight);
        if (textWidth > room + 1) {
          problems.push(`${name}: "${el.textContent}" needs ${Math.ceil(textWidth)}px in ${Math.floor(room)}px`);
        }
      }
    }
    return { problems, cards: cards.length, scrollWidth: document.scrollingElement.scrollWidth, width: innerWidth };
  });

  const desktop = await sample();
  expect(desktop.cards, `${label}: desktop card count`).toBe(expectedCards);
  expect(desktop.problems, `${label}: desktop framing`).toEqual([]);
  expect(desktop.scrollWidth).toBeLessThanOrEqual(desktop.width + 1);

  // A fitted label must also be the whole label, not a character slice. The
  // expected text is the layout's own element text, never a shortened copy.
  const textMismatch = await page.evaluate(() => {
    const layouts = window.JukaGallery.layouts();
    const cards = [...document.querySelectorAll(".gallery-card")];
    const problems = [];
    cards.forEach((card, index) => {
      const scene = layouts[index]?.config?.scenes?.[0];
      if (!scene) return;
      const expected = (scene.elements || [])
        .filter((element) => String(element.type || "").toLowerCase() !== "menu")
        .map((element) => String(element.text || element.placeholder || ""));
      const actual = [...card.querySelectorAll(".gallery-thumb-el")].map((element) => element.textContent);
      if (JSON.stringify(actual) !== JSON.stringify(expected)) {
        problems.push((card.querySelector("h3")?.textContent || "layout") + ": thumbnail text does not match the layout");
      }
    });
    return problems;
  });
  expect(textMismatch, `${label}: thumbnail text`).toEqual([]);

  await page.setViewportSize({ width: 390, height: 844 });
  await page.waitForFunction(() => innerWidth === 390);
  await page.waitForTimeout(150);
  const phone = await sample();
  expect(phone.problems, `${label}: phone framing`).toEqual([]);
  expect(phone.scrollWidth).toBeLessThanOrEqual(phone.width + 1);

  // At 320 px the tag cloud is one row, so the first thumbnail must fit inside
  // the scrolled gallery body rather than start and end behind the footer.
  await page.setViewportSize({ width: 320, height: 640 });
  await page.waitForFunction(() => innerWidth === 320);
  await page.waitForTimeout(150);
  const narrow = await sample();
  expect(narrow.problems, `${label}: narrow framing`).toEqual([]);
  const firstThumb = await page.evaluate(() => {
    const body = document.querySelector(".gallery-body").getBoundingClientRect();
    const thumb = document.querySelector(".gallery-thumb").getBoundingClientRect();
    return { bodyTop: body.top, bodyBottom: body.bottom, thumbTop: thumb.top, thumbBottom: thumb.bottom };
  });
  expect(firstThumb.thumbTop).toBeGreaterThanOrEqual(firstThumb.bodyTop - 1);
  expect(firstThumb.thumbBottom).toBeLessThanOrEqual(firstThumb.bodyBottom + 1);
}

test("every gallery thumbnail shows the whole layout without clipping a label", async ({ page }) => {
  await page.evaluate(() => document.getElementById("galleryBtn").click());
  // Let the community index settle. If it is slow or absent, the same
  // assertion runs on the bundled cards; the blocked case below proves that
  // branch on purpose.
  await page.waitForTimeout(600);
  const expectedCards = await page.evaluate(() => window.JukaGallery.layouts().length);
  await assertGalleryFraming(page, expectedCards, "community gallery");
});

test("the gallery frames only the bundled layouts when the community index is blocked", async ({ page }) => {
  // A service worker can serve the index from its cache, so block the page's
  // own fetch instead of intercepting the network request.
  await page.evaluate(() => {
    const originalFetch = window.fetch;
    window.fetch = (input, init) => {
      if (String(input).includes("gallery/community.json")) {
        return Promise.reject(new Error("community index blocked"));
      }
      return originalFetch.call(window, input, init);
    };
  });
  await page.evaluate(() => document.getElementById("galleryBtn").click());
  await page.waitForFunction(() => /could not be loaded/i.test(document.getElementById("galleryStatus")?.textContent || ""));
  const expectedCards = await page.evaluate(() => window.JukaGallery.layouts().length);
  await assertGalleryFraming(page, expectedCards, "bundled gallery");
});

// The variable panel replaces window.prompt with the app's own dialog, so it has
// to behave like the other modals in a real browser: focus inside, Tab trapped,
// Escape cancels, and the focus comes back to the button that opened it.
test("the ask dialog traps the keyboard and Escape returns focus to its opener", async ({ page }) => {
  const variablesBefore = await page.evaluate(() => Object.keys(variables));
  await page.evaluate(() => {
    switchTab("app-properties");
    document.getElementById("addVariableButton").focus();
  });
  await page.keyboard.press("Enter");
  await expect(page.locator("#askDialog")).toBeVisible();
  await expect(page.locator("#askInput")).toBeFocused();

  for (let press = 1; press <= 8; press += 1) {
    await page.keyboard.press("Tab");
    const inside = await page.evaluate(() => document.getElementById("askDialog").contains(document.activeElement));
    expect(inside, `Tab ${press} left the dialog`).toBe(true);
  }

  await page.keyboard.press("Escape");
  await expect(page.locator("#askDialog")).toBeHidden();
  await expect(page.locator("#addVariableButton")).toBeFocused();
  expect(await page.evaluate(() => Object.keys(variables))).toEqual(variablesBefore);
});

// Clear All is "start over": the cleared project is what the next open must
// restore. The shipped jukaconfig.json used to win over the auto-save, so a
// reload brought the demo back over the cleared project, with no Undo left.
test("a reload after Clear All keeps the cleared project", async ({ page }) => {
  // Wait for the shipped design first, or its own load could land after this
  // test's project and replace it.
  await page.waitForFunction(() => typeof scenes === "object" && Object.keys(scenes).length > 5);
  await page.evaluate(() => {
    loadJukaApp({ Width: 1280, Height: 720, scenes: [
      { name: "Mine", elements: [{ type: "button", text: "A", x: 20, y: 20, width: 100, height: 40 }] },
      { name: "Other", elements: [] },
    ] });
  });
  await page.waitForTimeout(700); // past the 500 ms autosave debounce
  await page.locator("#clearButton").click();
  await page.locator("#askConfirm").click();
  await page.waitForTimeout(700);

  await page.reload();
  await page.waitForSelector("#canvas");
  await page.waitForFunction(() => typeof buildEditorConfig === "function" && Object.keys(scenes).length > 0);
  const names = await page.evaluate(() => Object.keys(scenes));
  expect(names, "the reload restored the cleared project").toEqual(["Scene 1"]);
  await page.waitForFunction(() => document.getElementById("validateCount").textContent !== "0");
});

// A reload is a load: it has to leave the design's own device Background on
// the canvas, its Background path in the field and its count on the Check
// badge, as loadJukaApp did and loadAutoSave did not.
test("a reload restores the design's paint, Background field and Check count", async ({ page }) => {
  await page.waitForFunction(() => typeof scenes === "object" && Object.keys(scenes).length > 5);
  await page.evaluate(() => {
    loadJukaApp({ Width: 1280, Height: 720, Background: "#0f1115",
      variables: { backgroundImage: "/mnt/SDCARD/wall.png" },
      scenes: [{ name: "Mine", elements: [{ type: "button", text: "A", x: 20, y: 20, width: 100, height: 40 }] }] });
  });
  await page.waitForTimeout(700); // past the 500 ms autosave debounce
  await page.reload();
  await page.waitForSelector("#canvas");
  await page.waitForFunction(() => typeof buildEditorConfig === "function" && Object.keys(scenes).length > 0);
  const after = await page.evaluate(() => ({
    scenes: Object.keys(scenes),
    paint: document.getElementById("canvas").style.backgroundColor,
    field: document.getElementById("backgroundPathInput").value,
  }));
  expect(after.scenes, "the edited design is back").toEqual(["Mine"]);
  expect(after.paint, "the design's own device Background is painted").toBe("rgb(15, 17, 21)");
  expect(after.field, "the Background field shows the restored path").toBe("/mnt/SDCARD/wall.png");
  await page.waitForFunction(() => document.getElementById("validateCount").textContent !== "0");
});

// Every Inspector panel is a phone surface too: nothing may be pushed off the
// side of a 360px screen or make the page scroll sideways.
test("all three Inspector panels fit a 360px phone", async ({ page }) => {
  await page.setViewportSize({ width: 360, height: 640 });
  await page.evaluate(() => {
    addElement("button", 40, 40).click();
  });
  await page.locator('.mobile-tab[data-target="right"]').click();
  await page.waitForFunction(() => {
    const r = document.getElementById("rightSidebar").getBoundingClientRect();
    return r.left >= -1 && r.right <= innerWidth + 1;
  });

  const panels = {
    "element-properties": "elementPropertiesPanel",
    "focus-properties": "focusPropertiesPanel",
    "app-properties": "appInfoPanel",
  };
  for (const [tab, panelId] of Object.entries(panels)) {
    await page.evaluate((id) => switchTab(id), tab);
    const result = await page.evaluate((id) => {
      const panel = document.getElementById(id);
      const offenders = [];
      panel.querySelectorAll("input, select, button, textarea, label").forEach((el) => {
        const r = el.getBoundingClientRect();
        if (!r.width || !r.height) return;
        if (r.right > innerWidth + 1 || r.left < -1) {
          offenders.push(`${el.id || el.tagName} ${Math.round(r.left)}..${Math.round(r.right)}`);
        }
      });
      return { offenders, scrollsSideways: document.scrollingElement.scrollWidth > innerWidth + 1 };
    }, panelId);
    expect(result.offenders, `${tab} clips at 360px`).toEqual([]);
    expect(result.scrollsSideways, `${tab} makes the page scroll sideways`).toBe(false);
  }
});
