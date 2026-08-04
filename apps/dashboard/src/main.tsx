import { makeControllerClient } from "@nartctl/controller-client";
import { Effect } from "effect";
import { render } from "solid-js/web";

import { App } from "./App.js";
import { loadDashboardConfig } from "./config.js";
import "./tokens.css";

const root = document.getElementById("root");
if (root === null) {
  throw new Error("Missing dashboard root element");
}

Effect.runPromise(loadDashboardConfig(new URL(window.location.href))).then(({ controllerUrl }) => {
  makeControllerClient(controllerUrl);
  render(() => <App />, root);
});
