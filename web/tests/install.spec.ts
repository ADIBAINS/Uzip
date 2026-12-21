import { test, expect } from "@playwright/test";

test("installable app and offline recovery", async ({ page, context }) => {
  await page.goto("/");
  await expect(page.getByRole("button", { name: "Enter demo workspace" })).toBeInViewport();
  const url = await page.locator('link[rel="manifest"]').getAttribute("href");
  expect(url).toBe("/manifest.webmanifest");
  const manifest = await (await page.request.get(url!)).json();
  expect(manifest).toMatchObject({ display: "standalone", start_url: "/", scope: "/" });
  expect(manifest.icons).toEqual(expect.arrayContaining([
    expect.objectContaining({ sizes: "192x192" }),
    expect.objectContaining({ sizes: "512x512", purpose: "maskable" }),
  ]));
  for (const icon of [...manifest.icons, { src: "/link-180.png", sizes: "180x180" }]) {
    expect(await page.evaluate(async src => {
      const img = new Image();
      img.src = src;
      await img.decode();
      return img.naturalWidth + "x" + img.naturalHeight;
    }, String(icon.src))).toBe(icon.sizes);
  }
  await expect(page.locator('link[rel="apple-touch-icon"]')).toHaveAttribute("href", "/link-180.png");
  await expect(page.locator('meta[property="og:image"]')).toHaveAttribute("content", /\/preview\.jpg$/);
  await page.waitForFunction(() => Boolean(navigator.serviceWorker.controller));
  await context.setOffline(true);
  try {
    await page.goto("/links");
    await expect(page.getByRole("heading", { name: "You’re offline" })).toBeVisible();
    const paths = await page.evaluate(async () => {
      const cache = (await caches.keys()).find(key => key.startsWith("uzip-offline-"));
      return (await (await caches.open(cache!)).keys()).map(req => new URL(req.url).pathname).sort();
    });
    expect(paths).toEqual(["/link-192.png", "/offline.html"]);
  } finally {
    await context.setOffline(false);
  }
  await page.getByRole("link", { name: "Try again" }).click();
  await expect(page.getByRole("button", { name: "Enter demo workspace" })).toBeVisible();
});
