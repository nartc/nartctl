import { Effect, Schema } from "effect";

export class ControllerClientError extends Schema.TaggedErrorClass<ControllerClientError>()(
  "ControllerClientError",
  {
    operation: Schema.String,
    detail: Schema.String,
  },
) {}

export class ControllerHealth extends Schema.Class<ControllerHealth>("ControllerHealth")({
  status: Schema.Literal("ok"),
  incarnationId: Schema.String,
}) {}

export interface ControllerClient {
  readonly health: Effect.Effect<ControllerHealth, ControllerClientError>;
}

export const makeControllerClient = (baseUrl: URL): ControllerClient => ({
  health: Effect.tryPromise({
    try: () =>
      fetch(new URL("health", baseUrl), {
        credentials: "omit",
        headers: { Accept: "application/json" },
        method: "GET",
      }),
    catch: (cause) => ControllerClientError.make({ operation: "health", detail: String(cause) }),
  }).pipe(
    Effect.flatMap((response) =>
      response.ok
        ? Effect.tryPromise({
            try: (): Promise<unknown> => response.json(),
            catch: (cause) =>
              ControllerClientError.make({ operation: "health", detail: String(cause) }),
          })
        : Effect.fail(
            ControllerClientError.make({
              operation: "health",
              detail: `Controller returned HTTP ${response.status}`,
            }),
          ),
    ),
    Effect.flatMap((body) =>
      Schema.decodeUnknownEffect(ControllerHealth)(body, { onExcessProperty: "error" }).pipe(
        Effect.mapError((error) =>
          ControllerClientError.make({ operation: "health", detail: error.message }),
        ),
      ),
    ),
  ),
});
