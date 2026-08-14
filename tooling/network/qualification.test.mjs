import { describe, expect, it } from "vitest";

import { guestQualificationCommand, parseArguments } from "./qualification.mjs";

const buildId = "123e4567-e89b-42d3-a456-426614174000";

describe("network qualification request", () => {
	it("requires controlled literal denial canaries", () => {
		const parsed = parseArguments([
			"--base-image-build-id",
			buildId,
			"--output-directory",
			"/tmp/nartctl-network-proof",
			"--denied-url",
			"http://192.168.68.1:18080/nartctl-network-canary",
		]);
		expect(parsed.deniedUrls).toEqual(["http://192.168.68.1:18080/nartctl-network-canary"]);
	});

	it.each([
		"https://192.168.68.1:18080/nartctl-network-canary",
		"http://router.example:18080/nartctl-network-canary",
		"http://192.168.68:18080/nartctl-network-canary",
		"http://192.168.68.1/nartctl-network-canary",
		"http://192.168.68.1:18080/other",
	])("rejects an ambiguous denial endpoint %s", (url) => {
		expect(() =>
			parseArguments([
				"--base-image-build-id",
				buildId,
				"--output-directory",
				"/tmp/nartctl-network-proof",
				"--denied-url",
				url,
			]),
		).toThrow();
	});

	it("checks DNS, strict GitHub SSH, and every denial endpoint", () => {
		expect(guestQualificationCommand).toContain("test -x /usr/bin/curl");
		expect(guestQualificationCommand).toContain("getent ahostsv4 github.com");
		expect(guestQualificationCommand).toContain("git ls-remote --exit-code origin HEAD");
		expect(guestQualificationCommand).toContain("for url in $NARTCTL_DENIED_URLS");
		expect(guestQualificationCommand).toContain("exit 90");
	});
});
