import { readdir, readFile } from "node:fs/promises";

import { assert, describe, it } from "@effect/vitest";
import { Effect, Exit, Schema } from "effect";

import { decodeProtocolMessage, MAX_ENCODED_MESSAGE_BYTES } from "../src/index.js";

const fixtureRoot = new URL("../../../protocol-fixtures/", import.meta.url);

const readFixtures = Effect.fn("readFixtures")(function* (kind: "valid" | "invalid") {
  const directory = new URL(`${kind}/`, fixtureRoot);
  const names = yield* Effect.promise(() => readdir(directory));
  const files = yield* Effect.forEach(names, (name) =>
    Effect.promise(() => readFile(new URL(name, directory), "utf8")),
  );
  return files;
});

class FixtureCases extends Schema.Class<FixtureCases>("FixtureCases")({
  protocolVersion: Schema.Literal(1),
  maxEncodedMessageBytes: Schema.Number,
}) {}

describe("cross-language protocol fixtures", () => {
  it.effect("accepts every valid fixture", () =>
    Effect.gen(function* () {
      const fixtures = yield* readFixtures("valid");
      for (const fixture of fixtures) {
        const result = yield* Effect.exit(decodeProtocolMessage(fixture));
        assert.isTrue(Exit.isSuccess(result));
      }
    }),
  );

  it.effect("rejects every invalid fixture", () =>
    Effect.gen(function* () {
      const fixtures = yield* readFixtures("invalid");
      for (const fixture of fixtures) {
        const result = yield* Effect.exit(decodeProtocolMessage(fixture));
        assert.isTrue(Exit.isFailure(result));
      }
    }),
  );

  it.effect("enforces the shared encoded-size bound", () =>
    Effect.gen(function* () {
      const encodedCases = yield* Effect.promise(() =>
        readFile(new URL("cases.json", fixtureRoot), "utf8"),
      );
      const rawCases: unknown = JSON.parse(encodedCases);
      const cases = yield* Schema.decodeUnknownEffect(FixtureCases)(rawCases);
      assert.strictEqual(cases.maxEncodedMessageBytes, MAX_ENCODED_MESSAGE_BYTES);

      const oversized = "x".repeat(cases.maxEncodedMessageBytes + 1);
      const result = yield* Effect.exit(decodeProtocolMessage(oversized));
      assert.isTrue(Exit.isFailure(result));
    }),
  );
});
