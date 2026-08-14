package networkhelper

import "context"

const StatusSchemaVersion = 1

type Status struct {
	SchemaVersion int    `json:"schemaVersion"`
	Readiness     string `json:"readiness"`
	Detail        string `json:"detail"`
}

func InspectStatus(ctx context.Context, client Client) Status {
	if err := client.Probe(ctx); err != nil {
		return Status{
			SchemaVersion: StatusSchemaVersion,
			Readiness:     "unavailable",
			Detail:        "privileged network-helper probe failed: " + err.Error(),
		}
	}
	return Status{
		SchemaVersion: StatusSchemaVersion,
		Readiness:     "ready",
		Detail:        "privileged network-helper accepted the closed probe",
	}
}
