const maxInspectionBytes = 1024 * 1024;

export const parseBuildxDriver = (inspection) => {
	if (typeof inspection !== "string" || inspection.length > maxInspectionBytes) {
		throw new Error("Docker Buildx inspection must be bounded text");
	}

	const drivers = Array.from(inspection.matchAll(/^Driver:\s*(\S+)\s*$/gm), (match) => match[1]);
	if (drivers.length !== 1) {
		throw new Error("Docker Buildx inspection must contain exactly one Driver line");
	}

	return drivers[0];
};
