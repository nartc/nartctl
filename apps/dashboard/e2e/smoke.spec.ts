import { expect, test } from "@playwright/test";

test("opens the Phase 0 dashboard", async ({ page }) => {
  await page.goto("/");
  await expect(page.getByRole("heading", { name: "nartctl" })).toBeVisible();
});
