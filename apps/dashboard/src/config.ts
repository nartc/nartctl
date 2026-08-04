import { Effect, Schema } from "effect";

export class DashboardConfig extends Schema.Class<DashboardConfig>("DashboardConfig")({
  controllerBaseUrl: Schema.String,
}) {}

export class DashboardConfigError extends Schema.TaggedErrorClass<DashboardConfigError>()(
  "DashboardConfigError",
  {
    detail: Schema.String,
  },
) {}

export const loadDashboardConfig = Effect.fn("Dashboard.loadConfig")(function* (pageUrl: URL) {
  const response = yield* Effect.tryPromise({
    try: () => fetch(new URL("/nartctl-config.json", pageUrl), { credentials: "omit" }),
    catch: (cause) => DashboardConfigError.make({ detail: String(cause) }),
  });
  if (!response.ok) {
    return yield* DashboardConfigError.make({
      detail: `Runtime configuration returned HTTP ${response.status}`,
    });
  }
  const body: unknown = yield* Effect.tryPromise({
    try: (): Promise<unknown> => response.json(),
    catch: (cause) => DashboardConfigError.make({ detail: String(cause) }),
  });
  const config = yield* Schema.decodeUnknownEffect(DashboardConfig)(body, {
    onExcessProperty: "error",
  }).pipe(Effect.mapError((error) => DashboardConfigError.make({ detail: error.message })));
  const controllerUrl = new URL(config.controllerBaseUrl, pageUrl);
  if (
    controllerUrl.protocol !== "https:" &&
    controllerUrl.hostname !== "127.0.0.1" &&
    controllerUrl.hostname !== "localhost"
  ) {
    return yield* DashboardConfigError.make({
      detail: "A non-local Controller URL must use HTTPS",
    });
  }
  return { config, controllerUrl };
});
