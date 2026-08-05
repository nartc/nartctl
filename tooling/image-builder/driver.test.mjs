import { describe, expect, it } from "vitest";

import { parseBuildxDriver } from "./driver.mjs";

const githubRunnerInspection = `Name:          nartctl-release-arm64
Driver:        docker-container
Last Activity: 2026-08-05 17:44:23 +0000 UTC

Nodes:
Name:                  nartctl-release-arm640
Endpoint:              unix:///var/run/docker.sock
Status:                running
BuildKit daemon flags: --allow-insecure-entitlement=network.host
BuildKit version:      v0.31.2
Platforms:             linux/arm64, linux/arm/v7, linux/arm/v6
Labels:
 org.mobyproject.buildkit.worker.executor:         oci
 org.mobyproject.buildkit.worker.hostname:         5e3265f11eb4
 org.mobyproject.buildkit.worker.network:          host
 org.mobyproject.buildkit.worker.oci.process-mode: sandbox
 org.mobyproject.buildkit.worker.selinux.enabled:  false
 org.mobyproject.buildkit.worker.snapshotter:      overlayfs
GC Policy rule#0:
 All:            false
 Filters:        type==source.local type==exec.cachemount type==source.git.checkout
 Keep Duration:  48h0m0s
 Max Used Space: 488.3MiB
GC Policy rule#1:
 All:            false
 Keep Duration:  1440h0m0s
 Reserved Space: 7.451GiB
 Max Used Space: 54.02GiB
 Min Free Space: 13.97GiB
GC Policy rule#2:
 All:            false
 Reserved Space: 7.451GiB
 Max Used Space: 54.02GiB
 Min Free Space: 13.97GiB
GC Policy rule#3:
 All:            true
 Reserved Space: 7.451GiB
 Max Used Space: 54.02GiB
 Min Free Space: 13.97GiB
`;

describe("Docker Buildx driver inspection", () => {
	it("reads the driver from GitHub's Buildx 0.35 inspection output", () => {
		expect(parseBuildxDriver(githubRunnerInspection)).toBe("docker-container");
	});

	it.each([
		["missing", "Name: builder\nStatus: running\n"],
		["duplicate", "Driver: docker-container\nDriver: docker\n"],
	])("refuses a %s Driver line", (_description, inspection) => {
		expect(() => parseBuildxDriver(inspection)).toThrow(
			"Docker Buildx inspection must contain exactly one Driver line",
		);
	});
});
