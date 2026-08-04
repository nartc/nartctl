import { describe, expect, it } from "vitest";

describe("MSW request policy", () => {
  it("rejects an unhandled dashboard request", async () => {
    await expect(fetch("http://unhandled.invalid/nartctl")).rejects.toThrow();
  });
});
