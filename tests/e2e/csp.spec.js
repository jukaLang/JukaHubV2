import { expect, test } from "@playwright/test";

// The site ships a strict Content-Security-Policy (see _headers; serve.mjs sends
// the same header here). This drives the parts of the UI that bind handlers,
// build markup and open dialogs, and fails if the browser reports any blocked
// resource, which is how an inline handler or eval would show up in production.

test("the builder runs under the site's Content-Security-Policy without violations", async ({ page }) => {
  await page.addInitScript(() => {
    window.__cspViolations = [];
    document.addEventListener("securitypolicyviolation", (event) => {
      window.__cspViolations.push(`${event.violatedDirective} blocked ${event.blockedURI || "inline"}`);
    });
  });
  const response = await page.goto("/index.html");
  expect(response.headers()["content-security-policy"]).toContain("script-src 'self'");
  await page.waitForFunction(() => typeof buildEditorConfig === "function");

  // Declarative handlers, dialogs and generated markup.
  await page.evaluate(async () => {
    openGuide();
    closeGuideFn();
    addScene();
    document.querySelectorAll("[data-click]").forEach((el) => {
      if (!/export|copy|reload|load/i.test(el.getAttribute("data-click") || "")) el.click();
    });
    // One of those is Clear All, which now waits in the app's own confirm dialog
    // (a native confirm was auto-dismissed). Close it so the page stays clickable.
    closeAskDialog();
    // The phone overflow menu proxies the real controls, so this sweep also
    // opens Check, Share, Live builder and the gallery (sharing builds its link
    // asynchronously). Close whichever is on top before the next app-bar click.
    await new Promise((resolve) => setTimeout(resolve, 500));
    closeValidationPanel();
    closeShareModal();
    closeGuideFn();
    window.JukaGallery?.close();
    window.JukaLiveBuilder?.closePanel();
  });
  await page.locator("#darkModeToggle").click();
  await page.keyboard.press("Control+Shift+K");
  await page.waitForTimeout(300);

  expect(await page.evaluate(() => window.__cspViolations)).toEqual([]);
});
