import { HostId, NonEmptyString, Platform, Timestamp } from "@nartctl/domain";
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

export class EnrollHostRequest extends Schema.Class<EnrollHostRequest>("EnrollHostRequest")({
	hostId: HostId,
	name: NonEmptyString,
	tailscaleNodeId: NonEmptyString,
	platform: Platform,
}) {}

export class UnenrollHostRequest extends Schema.Class<UnenrollHostRequest>("UnenrollHostRequest")({
	name: NonEmptyString,
}) {}

export class ControllerHostEnrollment extends Schema.Class<ControllerHostEnrollment>(
	"ControllerHostEnrollment",
)({
	hostId: HostId,
	name: NonEmptyString,
	tailscaleNodeId: NonEmptyString,
	platform: Platform,
	enrollmentState: Schema.Literals(["enrolled", "cordoned", "revoked"]),
	createdAt: Timestamp,
	updatedAt: Timestamp,
}) {}

export interface ControllerClient {
	readonly health: Effect.Effect<ControllerHealth, ControllerClientError>;
	readonly enrollHost: (
		input: EnrollHostRequest,
	) => Effect.Effect<ControllerHostEnrollment, ControllerClientError>;
	readonly unenrollHost: (
		input: UnenrollHostRequest,
	) => Effect.Effect<ControllerHostEnrollment, ControllerClientError>;
}

const requestJson = Effect.fn("ControllerClient.requestJson")(function* (
	request: Request,
	operation: string,
) {
	const response = yield* Effect.tryPromise({
		try: () => fetch(request),
		catch: (cause) => ControllerClientError.make({ operation, detail: String(cause) }),
	});
	if (!response.ok) {
		return yield* ControllerClientError.make({
			operation,
			detail: `Controller returned HTTP ${response.status}`,
		});
	}
	return yield* Effect.tryPromise({
		try: (): Promise<unknown> => response.json(),
		catch: (cause) => ControllerClientError.make({ operation, detail: String(cause) }),
	});
});

const decodeHostEnrollment = (operation: string) => (body: unknown) =>
	Schema.decodeUnknownEffect(ControllerHostEnrollment)(body, {
		onExcessProperty: "error",
	}).pipe(
		Effect.mapError((error) =>
			ControllerClientError.make({
				operation,
				detail: error.message,
			}),
		),
	);

export const makeControllerClient = (baseUrl: URL): ControllerClient => ({
	health: requestJson(
		new Request(new URL("health", baseUrl), {
			credentials: "omit",
			headers: { Accept: "application/json" },
			method: "GET",
		}),
		"health",
	).pipe(
		Effect.flatMap((body) =>
			Schema.decodeUnknownEffect(ControllerHealth)(body, { onExcessProperty: "error" }).pipe(
				Effect.mapError((error) =>
					ControllerClientError.make({ operation: "health", detail: error.message }),
				),
			),
		),
	),
	enrollHost: (input) =>
		requestJson(
			new Request(new URL("v1/hosts/enroll", baseUrl), {
				credentials: "omit",
				headers: {
					Accept: "application/json",
					"Content-Type": "application/json",
				},
				method: "POST",
				body: JSON.stringify(input),
			}),
			"enroll-host",
		).pipe(Effect.flatMap(decodeHostEnrollment("enroll-host"))),
	unenrollHost: (input) =>
		requestJson(
			new Request(new URL("v1/hosts/unenroll", baseUrl), {
				credentials: "omit",
				headers: {
					Accept: "application/json",
					"Content-Type": "application/json",
				},
				method: "POST",
				body: JSON.stringify(input),
			}),
			"unenroll-host",
		).pipe(Effect.flatMap(decodeHostEnrollment("unenroll-host"))),
});
