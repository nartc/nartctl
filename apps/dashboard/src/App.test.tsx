import { render, screen } from "@solidjs/testing-library";
import { describe, expect, it } from "vitest";

import { App } from "./App.js";

describe("App", () => {
  it("renders the Phase 0 dashboard shell", () => {
    render(() => <App />);
    expect(screen.getByRole("heading", { name: "nartctl" })).toBeInTheDocument();
    expect(screen.getByText(/Phase 0 establishes/)).toBeInTheDocument();
  });
});
