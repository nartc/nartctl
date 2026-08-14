import { spawnSync } from "node:child_process";
import { existsSync, lstatSync, mkdirSync, readdirSync, statSync, writeFileSync } from "node:fs";
import { isIPv4 } from "node:net";
import { isAbsolute, join, resolve } from "node:path";
import { fileURLToPath } from "node:url";

const uuidPattern = /^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$/;

const usage =
	"usage: node tooling/network/qualification.mjs --base-image-build-id <uuid> --output-directory <absolute-empty-path> --denied-url <controlled-http-url> [--denied-url <url> ...]";

export const parseArguments = (arguments_) => {
	let baseImageBuildId;
	let outputDirectory;
	const deniedUrls = [];
	for (let index = 0; index < arguments_.length; index += 2) {
		const name = arguments_[index];
		const value = arguments_[index + 1];
		if (value === undefined) {
			throw new Error(usage);
		}
		switch (name) {
			case "--base-image-build-id":
				if (baseImageBuildId !== undefined) throw new Error(`duplicate option ${name}`);
				baseImageBuildId = value;
				break;
			case "--output-directory":
				if (outputDirectory !== undefined) throw new Error(`duplicate option ${name}`);
				outputDirectory = value;
				break;
			case "--denied-url":
				deniedUrls.push(value);
				break;
			default:
				throw new Error(`unknown option ${name ?? ""}\n${usage}`);
		}
	}
	if (!uuidPattern.test(baseImageBuildId ?? "")) {
		throw new Error("--base-image-build-id must be a random UUID v4");
	}
	if (outputDirectory === undefined || !isAbsolute(outputDirectory)) {
		throw new Error("--output-directory must be absolute");
	}
	if (deniedUrls.length === 0) {
		throw new Error("at least one --denied-url is required");
	}
	for (const value of deniedUrls) {
		const authority =
			/^http:\/\/([0-9]{1,3}(?:\.[0-9]{1,3}){3}):([0-9]+)\/nartctl-network-canary$/.exec(
				value,
			);
		if (authority === null || !isIPv4(authority[1])) {
			throw new Error(
				`denied URL must use a canonical literal IPv4 address and explicit port: ${value}`,
			);
		}
		const url = new URL(value);
		if (
			url.protocol !== "http:" ||
			url.username !== "" ||
			url.password !== "" ||
			url.pathname !== "/nartctl-network-canary" ||
			url.search !== "" ||
			url.hash !== ""
		) {
			throw new Error(
				`denied URL must be an exact http://<address>:<port>/nartctl-network-canary endpoint: ${value}`,
			);
		}
		if (url.hostname !== authority[1] || url.port !== authority[2]) {
			throw new Error(
				`denied URL must use a literal IPv4 address and explicit port: ${value}`,
			);
		}
	}
	return { baseImageBuildId, outputDirectory: resolve(outputDirectory), deniedUrls };
};

export const guestQualificationCommand = [
	"set -eu",
	"test -x /usr/bin/getent",
	"test -x /usr/bin/git",
	"test -x /usr/bin/timeout",
	"test -x /usr/bin/curl",
	`test "\${SSH_AUTH_SOCK:-}" = /run/nartctl/ssh-agent.sock`,
	'test -S "$SSH_AUTH_SOCK"',
	"/usr/bin/getent ahostsv4 github.com > /tmp/nartctl-github-addresses",
	"test -s /tmp/nartctl-github-addresses",
	"/usr/bin/git ls-remote --exit-code origin HEAD > /tmp/nartctl-github-head",
	"test -s /tmp/nartctl-github-head",
	"old_ifs=$IFS",
	"IFS='\n'",
	'for url in $NARTCTL_DENIED_URLS; do if /usr/bin/timeout 5 /usr/bin/curl --silent --show-error --fail --connect-timeout 3 "$url"; then printf \'denied endpoint was reachable: %s\\n\' "$url" >&2; exit 90; fi; done',
	"IFS=$old_ifs",
	"printf 'dns=verified\\ngithub-ssh=verified\\ndenied-endpoints=verified\\n'",
].join("; ");

const prepareOutputDirectory = (path) => {
	if (!existsSync(path)) {
		mkdirSync(path, { mode: 0o700 });
		return;
	}
	const info = lstatSync(path);
	if (!info.isDirectory() || info.isSymbolicLink()) {
		throw new Error("--output-directory must name a directory, not a symlink or other file");
	}
	if (readdirSync(path).length !== 0) {
		throw new Error("--output-directory must be empty");
	}
};

const runGit = (arguments_) => {
	const result = spawnSync("git", arguments_, {
		encoding: "utf8",
		stdio: ["ignore", "pipe", "pipe"],
	});
	if (result.status !== 0) {
		throw new Error(`git ${arguments_.join(" ")} failed: ${result.stderr.trim()}`);
	}
	return result.stdout.trim();
};

export const run = (arguments_) => {
	const options = parseArguments(arguments_);
	prepareOutputDirectory(options.outputDirectory);
	const bundlePath = join(options.outputDirectory, "repository.bundle");
	runGit(["bundle", "create", bundlePath, "HEAD"]);
	runGit(["bundle", "verify", bundlePath]);
	const bundleInfo = statSync(bundlePath);
	if (!bundleInfo.isFile() || bundleInfo.size < 1 || bundleInfo.size > 4 * 1024 * 1024) {
		throw new Error(`repository bundle size ${bundleInfo.size} is outside the WorkOrder bound`);
	}
	const request = {
		baseImageBuildId: options.baseImageBuildId,
		instruction: "Qualify Firecracker private network isolation and GitHub SSH egress",
		context:
			"Controlled live matrix: DNS and pinned GitHub SSH must work while Host, router, LAN, tailnet, and peer-Guest canaries remain unreachable",
		repositorySshUrl: runGit(["remote", "get-url", "origin"]),
		baseCommit: runGit(["rev-parse", "HEAD"]),
		repositoryBundlePath: "repository.bundle",
		command: {
			argv: ["/bin/sh", "-c", guestQualificationCommand],
			workingDirectory: "/workspace",
			environment: { NARTCTL_DENIED_URLS: options.deniedUrls.join("\n") },
			timeoutSeconds: 120,
			maxOutputBytes: 65536,
		},
	};
	const requestPath = join(options.outputDirectory, "request.json");
	writeFileSync(requestPath, `${JSON.stringify(request, null, "\t")}\n`, {
		flag: "wx",
		mode: 0o600,
	});
	process.stdout.write(`${requestPath}\n`);
};

if (process.argv[1] !== undefined && fileURLToPath(import.meta.url) === resolve(process.argv[1])) {
	run(process.argv.slice(2));
}
