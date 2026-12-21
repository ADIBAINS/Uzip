import { test, expect } from "@playwright/test";
import { randomUUID } from "node:crypto";

test("workspace lifecycle", async ({ page, isMobile }, info) => {
  const alias = "example-" + randomUUID().slice(0, 8);
  const errors: string[] = [];
  page.on("pageerror", error => errors.push(error.message));
  async function snapshot(name: string) {
    await expect.poll(() => page.evaluate(() => document.documentElement.scrollWidth - window.innerWidth)).toBeLessThanOrEqual(1);
    if (process.env.UZIP_SCREENSHOTS) {
      await page.screenshot({ path: `${process.env.UZIP_SCREENSHOTS}/${info.project.name}-${name}.png`, fullPage: true });
    }
  }
  async function navigate(name: string) {
    if (isMobile && ["Analytics", "Links", "Notifications"].includes(name)) {
      await page.getByRole("navigation", { name: "Quick navigation" }).getByRole("link", { name, exact: true }).click();
      return;
    }
    if (isMobile) await page.getByLabel("Toggle navigation").click();
    await page.getByRole("navigation").getByRole("link", { name, exact: true }).click();
  }
  await page.goto("/");
  const login = page.getByRole("button", { name: "Enter demo workspace" });
  await expect(login).toBeVisible();
  await snapshot("welcome");
  await login.click();
  await expect(page.getByRole("heading", { name: "Click activity" })).toBeVisible();
  await snapshot("overview");
  await page.getByRole("link", { name: "New link" }).click();
  await page.getByLabel("Destination URL").fill("https://example.org/news");
  await page.getByLabel("Custom alias").fill(alias);
  await page.getByRole("button", { name: "Create link" }).click();
  const row = page.getByRole("article").filter({ hasText: alias });
  await expect(row).toContainText("https://example.org/news");
  await snapshot("links");
  await row.getByLabel("QR code for /" + alias).click();
  const download = page.waitForEvent("download");
  await page.getByRole("button", { name: "Download SVG" }).click();
  expect((await download).suggestedFilename()).toBe(alias + ".svg");
  await page.keyboard.press("Escape");
  await row.getByLabel("Edit /" + alias).click();
  await page.getByLabel("Destination URL").fill("https://example.org/events");
  await page.getByLabel("Redirect type").selectOption("301");
  await page.getByRole("button", { name: "Save changes" }).click();
  await expect(row).toContainText("https://example.org/events");
  await row.getByLabel("Analytics for /" + alias).click();
  await expect(page.getByRole("heading", { name: "/" + alias })).toBeVisible();
  await page.getByLabel("Date range").selectOption("7");
  await page.getByLabel("Breakdown").selectOption("Browser");
  await expect(page.getByRole("button", { name: / UTC, / })).toHaveCount(7);
  await navigate("Analytics");
  await expect(page.getByRole("heading", { name: "Analytics" })).toBeVisible();
  await expect(page.getByText("Loading breakdown…")).toHaveCount(0);
  await snapshot("analytics");
  await navigate("Links");
  await page.getByLabel("Search links").fill(alias);
  await page.getByRole("button", { name: "Search", exact: true }).click();
  page.once("dialog", d => d.accept());
  await row.getByLabel("Archive /" + alias).click();
  await expect(row).toContainText("Archived");
  await navigate("Notifications");
  await expect(page.getByRole("article").filter({ hasText: alias })).toBeVisible();
  await navigate("API keys");
  await page.getByLabel("Key name").fill(alias);
  await page.getByRole("button", { name: "Create key" }).click();
  await expect(page.locator(".secret")).toBeVisible();
  await page.getByRole("button", { name: "Done" }).click();
  await expect(page.locator(".secret")).toHaveCount(0);
  page.once("dialog", d => d.accept());
  await row.getByRole("button", { name: "Revoke" }).click();
  await expect(row).toContainText("Revoked");
  await navigate("Activity log");
  await expect(page.getByText("Link archived · " + alias)).toBeVisible();
  if (isMobile) await page.getByLabel("Toggle navigation").click();
  await page.getByRole("button", { name: "Sign out" }).click();
  await expect(login).toBeVisible();
  expect(errors).toEqual([]);
});
