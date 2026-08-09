package protocol

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strings"
	"time"
)

const (
	Version                  = 10
	MaxEncodedMessageBytes   = 8 * 1024 * 1024
	MaxRepositoryBundleBytes = 4 * 1024 * 1024
	MaxSSHAgentPacketBytes   = 256 * 1024
)

var (
	uuidV4Pattern             = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)
	gitCommitRegex            = regexp.MustCompile(`^[0-9a-f]{40}$`)
	sha256Pattern             = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)
	baseImageIDPattern        = regexp.MustCompile(`^[0-9a-f]{64}$`)
	digestImageReferenceRegex = regexp.MustCompile(`^[a-z0-9][a-z0-9./:_-]*@sha256:[0-9a-f]{64}$`)
	releaseVersionPattern     = regexp.MustCompile(`^v[0-9]+\.[0-9]+\.[0-9]+(?:-[0-9A-Za-z.-]+)?$`)
	gitSSHRemotePattern       = regexp.MustCompile(`^(?:ssh://[^\s\x00]+|[^@\s/:]+@[^\s/:]+:[^\s\x00]+)$`)
)

type Message interface {
	messageTag() string
}

type RandomID string

func (id *RandomID) UnmarshalJSON(data []byte) error {
	var value string
	if err := json.Unmarshal(data, &value); err != nil {
		return err
	}
	if !uuidV4Pattern.MatchString(value) {
		return fmt.Errorf("invalid random UUID v4: %q", value)
	}
	*id = RandomID(value)
	return nil
}

type Timestamp string

func (timestamp *Timestamp) UnmarshalJSON(data []byte) error {
	var value string
	if err := json.Unmarshal(data, &value); err != nil {
		return err
	}
	parsed, err := time.Parse(time.RFC3339Nano, value)
	if err != nil || parsed.Location() != time.UTC {
		return fmt.Errorf("invalid UTC timestamp: %q", value)
	}
	*timestamp = Timestamp(value)
	return nil
}

type GitCommit string

func (commit *GitCommit) UnmarshalJSON(data []byte) error {
	var value string
	if err := json.Unmarshal(data, &value); err != nil {
		return err
	}
	if !gitCommitRegex.MatchString(value) {
		return fmt.Errorf("invalid full Git commit: %q", value)
	}
	*commit = GitCommit(value)
	return nil
}

type Sha256Digest string

func (digest *Sha256Digest) UnmarshalJSON(data []byte) error {
	var value string
	if err := json.Unmarshal(data, &value); err != nil {
		return err
	}
	if !sha256Pattern.MatchString(value) {
		return fmt.Errorf("invalid SHA-256 digest: %q", value)
	}
	*digest = Sha256Digest(value)
	return nil
}

type ControllerHello struct {
	Tag              string   `json:"_tag"`
	ProtocolVersion  int      `json:"protocolVersion"`
	ControllerNodeID string   `json:"controllerNodeId"`
	IncarnationID    RandomID `json:"incarnationId"`
	AgentVersion     string   `json:"agentVersion"`
}

func (ControllerHello) messageTag() string { return "ControllerHello" }

type Capacity struct {
	MaxVMs    uint64 `json:"maxVms"`
	ActiveVMs uint64 `json:"activeVms"`
}

type GitSSHIdentity struct {
	DisplayName          string `json:"displayName"`
	PublicKeyFingerprint string `json:"publicKeyFingerprint"`
	Readiness            string `json:"readiness"`
}

type HostHello struct {
	Tag                      string          `json:"_tag"`
	ProtocolVersion          int             `json:"protocolVersion"`
	HostID                   RandomID        `json:"hostId"`
	TailscaleNodeID          string          `json:"tailscaleNodeId"`
	BootID                   RandomID        `json:"bootId"`
	AgentVersion             string          `json:"agentVersion"`
	Platform                 string          `json:"platform"`
	Capacity                 Capacity        `json:"capacity"`
	Dependencies             map[string]bool `json:"dependencies"`
	GitSSHIdentity           GitSSHIdentity  `json:"gitSshIdentity"`
	FirstAvailableSequence   uint64          `json:"firstAvailableSequence"`
	LastProducedSequence     uint64          `json:"lastProducedSequence"`
	LastAcknowledgedSequence uint64          `json:"lastAcknowledgedSequence"`
}

func (HostHello) messageTag() string { return "HostHello" }

type BaseImageBuildIntent struct {
	BuildID               RandomID        `json:"buildId"`
	EnvironmentRevisionID RandomID        `json:"environmentRevisionId"`
	SourceImage           string          `json:"sourceImage"`
	Platform              string          `json:"platform"`
	Architecture          string          `json:"architecture"`
	GuestVersion          string          `json:"guestVersion"`
	DiskSizeBytes         uint64          `json:"diskSizeBytes"`
	Resources             ResourceRequest `json:"resources"`
}

type ResourceRequest struct {
	VCPUs     uint64 `json:"vcpus"`
	MemoryMiB uint64 `json:"memoryMiB"`
	DiskGiB   uint64 `json:"diskGiB"`
}

type ObservedBaseImage struct {
	BuildID               RandomID      `json:"buildId"`
	EnvironmentRevisionID RandomID      `json:"environmentRevisionId"`
	Status                string        `json:"status"`
	BaseImageID           string        `json:"baseImageId,omitempty"`
	DiskDigest            *Sha256Digest `json:"diskDigest,omitempty"`
	Cached                bool          `json:"cached"`
	Detail                string        `json:"detail"`
}

type SandboxExerciseIntent struct {
	ExerciseID                   RandomID        `json:"exerciseId"`
	BaseImageID                  string          `json:"baseImageId"`
	DiskDigest                   Sha256Digest    `json:"diskDigest"`
	Platform                     string          `json:"platform"`
	PreparedImageRevision        RandomID        `json:"preparedImageRevision"`
	ConfiguredTemplateRevisionID RandomID        `json:"configuredTemplateRevisionId"`
	GuestVersion                 string          `json:"guestVersion"`
	Resources                    ResourceRequest `json:"resources"`
}

type SandboxCommandOutput struct {
	Sequence   uint64 `json:"sequence"`
	Stream     string `json:"stream"`
	DataBase64 string `json:"dataBase64"`
}

type SandboxCommandObservation struct {
	Output          []SandboxCommandOutput `json:"output"`
	ExitCode        int                    `json:"exitCode"`
	Signal          string                 `json:"signal,omitempty"`
	TimedOut        bool                   `json:"timedOut"`
	OutputTruncated bool                   `json:"outputTruncated"`
}

type WorkOrderCommand struct {
	Argv             []string          `json:"argv"`
	WorkingDirectory string            `json:"workingDirectory"`
	Environment      map[string]string `json:"environment"`
	TimeoutSeconds   uint64            `json:"timeoutSeconds"`
	MaxOutputBytes   uint64            `json:"maxOutputBytes"`
}

type RepositoryMaterializationIntent struct {
	RepositorySSHURL string       `json:"repositorySshUrl"`
	BaseCommit       GitCommit    `json:"baseCommit"`
	BundleDigest     Sha256Digest `json:"bundleDigest"`
	BundleSizeBytes  uint64       `json:"bundleSizeBytes"`
	BundleBase64     string       `json:"bundleBase64"`
	WorkspacePath    string       `json:"workspacePath"`
}

type RepositoryMaterializationObservation struct {
	RepositorySSHURL string       `json:"repositorySshUrl"`
	BaseCommit       GitCommit    `json:"baseCommit"`
	BundleDigest     Sha256Digest `json:"bundleDigest"`
	BundleSizeBytes  uint64       `json:"bundleSizeBytes"`
	WorkspacePath    string       `json:"workspacePath"`
}

type WorkOrderLaunchIntent struct {
	WorkOrderID                  RandomID                         `json:"workOrderId"`
	SandboxID                    RandomID                         `json:"sandboxId"`
	BaseImageID                  string                           `json:"baseImageId"`
	DiskDigest                   Sha256Digest                     `json:"diskDigest"`
	Platform                     string                           `json:"platform"`
	PreparedImageRevision        RandomID                         `json:"preparedImageRevision"`
	ConfiguredTemplateRevisionID RandomID                         `json:"configuredTemplateRevisionId"`
	GuestVersion                 string                           `json:"guestVersion"`
	Resources                    ResourceRequest                  `json:"resources"`
	Repository                   *RepositoryMaterializationIntent `json:"repository,omitempty"`
	Command                      WorkOrderCommand                 `json:"command"`
}

type ObservedWorkOrderExecution struct {
	WorkOrderID RandomID                              `json:"workOrderId"`
	SandboxID   RandomID                              `json:"sandboxId"`
	Status      string                                `json:"status"`
	GuestBootID *RandomID                             `json:"guestBootId,omitempty"`
	Repository  *RepositoryMaterializationObservation `json:"repository,omitempty"`
	Command     *SandboxCommandObservation            `json:"command,omitempty"`
	Detail      string                                `json:"detail"`
}

type ObservedSandboxExercise struct {
	ExerciseID       RandomID                   `json:"exerciseId"`
	Status           string                     `json:"status"`
	FirstGuestBootID *RandomID                  `json:"firstGuestBootId,omitempty"`
	ColdGuestBootID  *RandomID                  `json:"coldGuestBootId,omitempty"`
	FirstCommand     *SandboxCommandObservation `json:"firstCommand,omitempty"`
	ColdCommand      *SandboxCommandObservation `json:"coldCommand,omitempty"`
	Detail           string                     `json:"detail"`
}

type WorkOrder struct {
	ID                    RandomID          `json:"id"`
	CreatedAt             Timestamp         `json:"createdAt"`
	Instruction           string            `json:"instruction"`
	Context               *string           `json:"context,omitempty"`
	RepositorySSHURL      string            `json:"repositorySshUrl"`
	BaseCommit            GitCommit         `json:"baseCommit"`
	PatchDigest           *Sha256Digest     `json:"patchDigest,omitempty"`
	TemplateRevisionID    RandomID          `json:"templateRevisionId"`
	PlatformConstraints   []string          `json:"platformConstraints"`
	PreferredHostID       *RandomID         `json:"preferredHostId,omitempty"`
	RuntimeOverrides      map[string]string `json:"runtimeOverrides"`
	RecoveryPolicy        string            `json:"recoveryPolicy"`
	RequestedPreviewPorts []uint64          `json:"requestedPreviewPorts"`
	RetentionHours        uint64            `json:"retentionHours"`
	Phase                 string            `json:"phase"`
	Pinned                bool              `json:"pinned"`
}

type Sandbox struct {
	ID                 RandomID  `json:"id"`
	WorkOrderID        RandomID  `json:"workOrderId"`
	HostID             RandomID  `json:"hostId"`
	TemplateRevisionID RandomID  `json:"templateRevisionId"`
	DesiredState       string    `json:"desiredState"`
	DesiredRevision    uint64    `json:"desiredRevision"`
	ObservedLifecycle  string    `json:"observedLifecycle"`
	CurrentAttemptID   *RandomID `json:"currentAttemptId,omitempty"`
	CurrentEpochID     *RandomID `json:"currentEpochId,omitempty"`
	GuestBootID        *RandomID `json:"guestBootId,omitempty"`
}

type AgentRun struct {
	ID          RandomID   `json:"id"`
	WorkOrderID RandomID   `json:"workOrderId"`
	AttemptIDs  []RandomID `json:"attemptIds"`
}

type PlacementAttempt struct {
	ID         RandomID   `json:"id"`
	AgentRunID RandomID   `json:"agentRunId"`
	HostID     RandomID   `json:"hostId"`
	SandboxID  RandomID   `json:"sandboxId"`
	StartedAt  Timestamp  `json:"startedAt"`
	EndedAt    *Timestamp `json:"endedAt,omitempty"`
	State      string     `json:"state"`
	EpochIDs   []RandomID `json:"epochIds"`
}

type ExecutionEpoch struct {
	ID               RandomID   `json:"id"`
	AttemptID        RandomID   `json:"attemptId"`
	ParentEpochID    *RandomID  `json:"parentEpochId,omitempty"`
	MintedBy         string     `json:"mintedBy"`
	FencingToken     RandomID   `json:"fencingToken"`
	HostBootID       RandomID   `json:"hostBootId"`
	HarnessSessionID *string    `json:"harnessSessionId,omitempty"`
	StartedAt        Timestamp  `json:"startedAt"`
	EndedAt          *Timestamp `json:"endedAt,omitempty"`
	State            string     `json:"state"`
}

type DesiredState struct {
	Tag                string                  `json:"_tag"`
	ProtocolVersion    int                     `json:"protocolVersion"`
	IncarnationID      RandomID                `json:"incarnationId"`
	Mode               string                  `json:"mode"`
	Revision           uint64                  `json:"revision"`
	AcceptedWorkOrders []WorkOrder             `json:"acceptedWorkOrders"`
	Sandboxes          []Sandbox               `json:"sandboxes"`
	AgentRuns          []AgentRun              `json:"agentRuns"`
	PlacementAttempts  []PlacementAttempt      `json:"placementAttempts"`
	ExecutionEpochs    []ExecutionEpoch        `json:"executionEpochs"`
	Cancellations      []RandomID              `json:"cancellations"`
	InputEnvelopeRefs  []string                `json:"inputEnvelopeRefs"`
	BaseImageBuilds    []BaseImageBuildIntent  `json:"baseImageBuilds"`
	SandboxExercises   []SandboxExerciseIntent `json:"sandboxExercises"`
	WorkOrderLaunches  []WorkOrderLaunchIntent `json:"workOrderLaunches"`
}

func (DesiredState) messageTag() string { return "DesiredState" }

type HostProcessIdentity struct {
	PID            uint64 `json:"pid"`
	StartTimeTicks uint64 `json:"startTimeTicks"`
	ExecutablePath string `json:"executablePath"`
}

type ObservedSandboxInventory struct {
	SandboxID            RandomID             `json:"sandboxId"`
	DiskState            string               `json:"diskState"`
	DiskSizeBytes        *uint64              `json:"diskSizeBytes,omitempty"`
	RecoveryState        string               `json:"recoveryState"`
	GuestProtocolVersion *int                 `json:"guestProtocolVersion,omitempty"`
	RuntimeState         string               `json:"runtimeState"`
	Process              *HostProcessIdentity `json:"process,omitempty"`
	RuntimeReason        string               `json:"runtimeReason"`
}

type HostRestartEvidence struct {
	Classification string    `json:"classification"`
	PreviousBootID *RandomID `json:"previousBootId,omitempty"`
}

type ObservedSnapshot struct {
	Tag                      string                       `json:"_tag"`
	ProtocolVersion          int                          `json:"protocolVersion"`
	HostID                   RandomID                     `json:"hostId"`
	BootID                   RandomID                     `json:"bootId"`
	RestartEvidence          HostRestartEvidence          `json:"restartEvidence"`
	AcceptedWorkOrderIDs     []RandomID                   `json:"acceptedWorkOrderIds"`
	Sandboxes                []Sandbox                    `json:"sandboxes"`
	AgentRuns                []AgentRun                   `json:"agentRuns"`
	PlacementAttempts        []PlacementAttempt           `json:"placementAttempts"`
	ExecutionEpochs          []ExecutionEpoch             `json:"executionEpochs"`
	SandboxInventory         []ObservedSandboxInventory   `json:"sandboxInventory"`
	FreeDiskBytes            uint64                       `json:"freeDiskBytes"`
	FirstAvailableSequence   uint64                       `json:"firstAvailableSequence"`
	LastProducedSequence     uint64                       `json:"lastProducedSequence"`
	LastAcknowledgedSequence uint64                       `json:"lastAcknowledgedSequence"`
	BaseImages               []ObservedBaseImage          `json:"baseImages"`
	SandboxExercises         []ObservedSandboxExercise    `json:"sandboxExercises"`
	WorkOrderExecutions      []ObservedWorkOrderExecution `json:"workOrderExecutions"`
}

func (ObservedSnapshot) messageTag() string { return "ObservedSnapshot" }

type GuestHello struct {
	Tag                          string   `json:"_tag"`
	ProtocolVersion              int      `json:"protocolVersion"`
	SandboxID                    RandomID `json:"sandboxId"`
	GuestBootID                  RandomID `json:"guestBootId"`
	AgentVersion                 string   `json:"agentVersion"`
	PreparedImageRevision        string   `json:"preparedImageRevision"`
	ConfiguredTemplateRevisionID RandomID `json:"configuredTemplateRevisionId"`
}

func (GuestHello) messageTag() string { return "GuestHello" }

const (
	MaxGuestCommandTimeoutSeconds = 3600
	MaxGuestCommandOutputBytes    = 16 * 1024 * 1024
	MaxGuestCommandChunkBytes     = 64 * 1024
)

type GuestCommandRequest struct {
	Tag              string            `json:"_tag"`
	ProtocolVersion  int               `json:"protocolVersion"`
	RequestID        RandomID          `json:"requestId"`
	SandboxID        RandomID          `json:"sandboxId"`
	Argv             []string          `json:"argv"`
	WorkingDirectory string            `json:"workingDirectory,omitempty"`
	Environment      map[string]string `json:"environment"`
	TimeoutSeconds   uint64            `json:"timeoutSeconds"`
	MaxOutputBytes   uint64            `json:"maxOutputBytes"`
	SSHAgentEnabled  bool              `json:"sshAgentEnabled"`
}

func (GuestCommandRequest) messageTag() string { return "GuestCommandRequest" }

type GuestCommandOutput struct {
	Tag             string   `json:"_tag"`
	ProtocolVersion int      `json:"protocolVersion"`
	RequestID       RandomID `json:"requestId"`
	SandboxID       RandomID `json:"sandboxId"`
	Sequence        uint64   `json:"sequence"`
	Stream          string   `json:"stream"`
	DataBase64      string   `json:"dataBase64"`
}

func (GuestCommandOutput) messageTag() string { return "GuestCommandOutput" }

type GuestCommandResult struct {
	Tag             string   `json:"_tag"`
	ProtocolVersion int      `json:"protocolVersion"`
	RequestID       RandomID `json:"requestId"`
	SandboxID       RandomID `json:"sandboxId"`
	ExitCode        int      `json:"exitCode"`
	Signal          string   `json:"signal,omitempty"`
	TimedOut        bool     `json:"timedOut"`
	OutputTruncated bool     `json:"outputTruncated"`
}

func (GuestCommandResult) messageTag() string { return "GuestCommandResult" }

type GuestRepositoryMaterializeRequest struct {
	Tag             string                          `json:"_tag"`
	ProtocolVersion int                             `json:"protocolVersion"`
	RequestID       RandomID                        `json:"requestId"`
	SandboxID       RandomID                        `json:"sandboxId"`
	Repository      RepositoryMaterializationIntent `json:"repository"`
	TimeoutSeconds  uint64                          `json:"timeoutSeconds"`
}

func (GuestRepositoryMaterializeRequest) messageTag() string {
	return "GuestRepositoryMaterializeRequest"
}

type GuestRepositoryMaterializeResult struct {
	Tag             string                                `json:"_tag"`
	ProtocolVersion int                                   `json:"protocolVersion"`
	RequestID       RandomID                              `json:"requestId"`
	SandboxID       RandomID                              `json:"sandboxId"`
	Status          string                                `json:"status"`
	Repository      *RepositoryMaterializationObservation `json:"repository,omitempty"`
	Detail          string                                `json:"detail"`
}

func (GuestRepositoryMaterializeResult) messageTag() string {
	return "GuestRepositoryMaterializeResult"
}

type GuestSSHAgentRequest struct {
	Tag              string   `json:"_tag"`
	ProtocolVersion  int      `json:"protocolVersion"`
	CommandRequestID RandomID `json:"commandRequestId"`
	AgentRequestID   RandomID `json:"agentRequestId"`
	SandboxID        RandomID `json:"sandboxId"`
	DataBase64       string   `json:"dataBase64"`
}

func (GuestSSHAgentRequest) messageTag() string { return "GuestSshAgentRequest" }

type GuestSSHAgentResponse struct {
	Tag              string   `json:"_tag"`
	ProtocolVersion  int      `json:"protocolVersion"`
	CommandRequestID RandomID `json:"commandRequestId"`
	AgentRequestID   RandomID `json:"agentRequestId"`
	SandboxID        RandomID `json:"sandboxId"`
	Status           string   `json:"status"`
	DataBase64       string   `json:"dataBase64,omitempty"`
	Detail           string   `json:"detail,omitempty"`
}

func (GuestSSHAgentResponse) messageTag() string { return "GuestSshAgentResponse" }

type HostEvent struct {
	Tag              string            `json:"_tag"`
	ProtocolVersion  int               `json:"protocolVersion"`
	HostID           RandomID          `json:"hostId"`
	HostBootID       RandomID          `json:"hostBootId"`
	IncarnationID    RandomID          `json:"incarnationId"`
	Sequence         uint64            `json:"sequence"`
	WorkOrderID      *RandomID         `json:"workOrderId,omitempty"`
	SandboxID        *RandomID         `json:"sandboxId,omitempty"`
	AgentRunID       *RandomID         `json:"agentRunId,omitempty"`
	AttemptID        *RandomID         `json:"attemptId,omitempty"`
	ExecutionEpochID *RandomID         `json:"executionEpochId,omitempty"`
	EventType        string            `json:"eventType"`
	Timestamp        Timestamp         `json:"timestamp"`
	Reason           string            `json:"reason"`
	DesiredRevision  *uint64           `json:"desiredRevision,omitempty"`
	FencingToken     *RandomID         `json:"fencingToken,omitempty"`
	Data             map[string]string `json:"data"`
}

func (HostEvent) messageTag() string { return "HostEvent" }

type InputIntent struct {
	Tag              string       `json:"_tag"`
	ProtocolVersion  int          `json:"protocolVersion"`
	InputID          RandomID     `json:"inputId"`
	WorkOrderID      RandomID     `json:"workOrderId"`
	AttemptID        RandomID     `json:"attemptId"`
	ExecutionEpochID RandomID     `json:"executionEpochId"`
	FencingToken     RandomID     `json:"fencingToken"`
	Sequence         uint64       `json:"sequence"`
	PayloadDigest    Sha256Digest `json:"payloadDigest"`
	Body             string       `json:"body"`
}

func (InputIntent) messageTag() string { return "InputIntent" }

type DialRequest struct {
	Tag             string   `json:"_tag"`
	ProtocolVersion int      `json:"protocolVersion"`
	SandboxID       RandomID `json:"sandboxId"`
	ApprovedService string   `json:"approvedService"`
	Port            uint64   `json:"port"`
	StreamID        RandomID `json:"streamId"`
}

func (DialRequest) messageTag() string { return "DialRequest" }

type SandboxAttemptSubject struct {
	Tag              string   `json:"_tag"`
	SandboxID        RandomID `json:"sandboxId"`
	AttemptID        RandomID `json:"attemptId"`
	ExecutionEpochID RandomID `json:"executionEpochId"`
	FencingToken     RandomID `json:"fencingToken"`
}

type PrepareAttemptSubject struct {
	Tag                string   `json:"_tag"`
	TemplateRevisionID RandomID `json:"templateRevisionId"`
	AttemptID          RandomID `json:"attemptId"`
}

type SSHAgentSubject struct {
	SandboxAttempt *SandboxAttemptSubject
	PrepareAttempt *PrepareAttemptSubject
}

func (subject *SSHAgentSubject) UnmarshalJSON(data []byte) error {
	var header struct {
		Tag string `json:"_tag"`
	}
	if err := json.Unmarshal(data, &header); err != nil {
		return err
	}
	switch header.Tag {
	case "SandboxAttempt":
		value, err := decodeExact[SandboxAttemptSubject](data)
		if err != nil {
			return err
		}
		subject.SandboxAttempt = &value
	case "PrepareAttempt":
		value, err := decodeExact[PrepareAttemptSubject](data)
		if err != nil {
			return err
		}
		subject.PrepareAttempt = &value
	default:
		return fmt.Errorf("unknown SSH-agent subject tag %q", header.Tag)
	}
	return nil
}

type SSHAgentOpen struct {
	Tag                       string          `json:"_tag"`
	ProtocolVersion           int             `json:"protocolVersion"`
	Subject                   SSHAgentSubject `json:"subject"`
	GitIdentityFingerprint    string          `json:"gitIdentityFingerprint"`
	GitIdentityConfigRevision uint64          `json:"gitIdentityConfigRevision"`
	StreamID                  RandomID        `json:"streamId"`
}

func (SSHAgentOpen) messageTag() string { return "SshAgentOpen" }

func Decode(data []byte) (Message, error) {
	if len(data) > MaxEncodedMessageBytes {
		return nil, fmt.Errorf("encoded message exceeds %d bytes", MaxEncodedMessageBytes)
	}
	var header struct {
		Tag             string `json:"_tag"`
		ProtocolVersion int    `json:"protocolVersion"`
	}
	if err := json.Unmarshal(data, &header); err != nil {
		return nil, fmt.Errorf("decode message header: %w", err)
	}
	if header.ProtocolVersion != Version {
		return nil, fmt.Errorf("unsupported protocol version %d", header.ProtocolVersion)
	}

	var message Message
	var err error
	switch header.Tag {
	case "ControllerHello":
		message, err = decodeExact[ControllerHello](data)
	case "HostHello":
		message, err = decodeExact[HostHello](data)
	case "DesiredState":
		message, err = decodeExact[DesiredState](data)
	case "ObservedSnapshot":
		message, err = decodeExact[ObservedSnapshot](data)
	case "GuestHello":
		message, err = decodeExact[GuestHello](data)
	case "GuestCommandRequest":
		message, err = decodeExact[GuestCommandRequest](data)
		if err == nil {
			err = requireJSONFields(data, "_tag", "protocolVersion", "requestId", "sandboxId", "argv", "environment", "timeoutSeconds", "maxOutputBytes", "sshAgentEnabled")
		}
	case "GuestCommandOutput":
		message, err = decodeExact[GuestCommandOutput](data)
		if err == nil {
			err = requireJSONFields(data, "_tag", "protocolVersion", "requestId", "sandboxId", "sequence", "stream", "dataBase64")
		}
	case "GuestCommandResult":
		message, err = decodeExact[GuestCommandResult](data)
		if err == nil {
			err = requireJSONFields(data, "_tag", "protocolVersion", "requestId", "sandboxId", "exitCode", "timedOut", "outputTruncated")
		}
	case "GuestRepositoryMaterializeRequest":
		message, err = decodeExact[GuestRepositoryMaterializeRequest](data)
		if err == nil {
			err = requireJSONFields(data, "_tag", "protocolVersion", "requestId", "sandboxId", "repository", "timeoutSeconds")
		}
	case "GuestRepositoryMaterializeResult":
		message, err = decodeExact[GuestRepositoryMaterializeResult](data)
		if err == nil {
			err = requireJSONFields(data, "_tag", "protocolVersion", "requestId", "sandboxId", "status", "detail")
		}
	case "GuestSshAgentRequest":
		message, err = decodeExact[GuestSSHAgentRequest](data)
		if err == nil {
			err = requireJSONFields(data, "_tag", "protocolVersion", "commandRequestId", "agentRequestId", "sandboxId", "dataBase64")
		}
	case "GuestSshAgentResponse":
		message, err = decodeExact[GuestSSHAgentResponse](data)
		if err == nil {
			err = requireJSONFields(data, "_tag", "protocolVersion", "commandRequestId", "agentRequestId", "sandboxId", "status")
		}
	case "HostEvent":
		message, err = decodeExact[HostEvent](data)
	case "InputIntent":
		message, err = decodeExact[InputIntent](data)
	case "DialRequest":
		message, err = decodeExact[DialRequest](data)
	case "SshAgentOpen":
		message, err = decodeExact[SSHAgentOpen](data)
	default:
		return nil, fmt.Errorf("unknown message tag %q", header.Tag)
	}
	if err != nil {
		return nil, err
	}
	if err := validate(message); err != nil {
		return nil, err
	}
	return message, nil
}

func decodeExact[T any](data []byte) (T, error) {
	var value T
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&value); err != nil {
		return value, err
	}
	if err := decoder.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return value, errors.New("message contains trailing JSON values")
	}
	return value, nil
}

func requireJSONFields(data []byte, fields ...string) error {
	var object map[string]json.RawMessage
	if err := json.Unmarshal(data, &object); err != nil {
		return err
	}
	for _, field := range fields {
		if _, present := object[field]; !present {
			return fmt.Errorf("message is missing required field %q", field)
		}
	}
	return nil
}

func validate(message Message) error {
	switch value := message.(type) {
	case ControllerHello:
		if value.ControllerNodeID == "" || value.AgentVersion == "" {
			return errors.New("ControllerHello identity or runtime metadata is incomplete")
		}
	case HostHello:
		if value.TailscaleNodeID == "" || value.AgentVersion == "" {
			return errors.New("HostHello identity or runtime metadata is incomplete")
		}
		if value.Platform != "linux-amd64-firecracker-v1" && value.Platform != "darwin-arm64-vfkit-v1" {
			return fmt.Errorf("unsupported Host platform %q", value.Platform)
		}
		if value.Capacity.MaxVMs == 0 {
			return errors.New("maxVms must be positive")
		}
		if value.GitSSHIdentity.DisplayName == "" || value.GitSSHIdentity.PublicKeyFingerprint == "" {
			return errors.New("HostHello Git SSH identity metadata is incomplete")
		}
		switch value.GitSSHIdentity.Readiness {
		case "ready", "unavailable", "needs-owner-unlock":
		default:
			return fmt.Errorf("unsupported Git SSH readiness %q", value.GitSSHIdentity.Readiness)
		}
		return validateSequences(
			value.FirstAvailableSequence,
			value.LastProducedSequence,
			value.LastAcknowledgedSequence,
		)
	case GuestHello:
		if value.AgentVersion == "" || value.PreparedImageRevision == "" {
			return errors.New("GuestHello runtime metadata is incomplete")
		}
	case GuestCommandRequest:
		if len(value.Argv) == 0 || value.Argv[0] == "" {
			return errors.New("Guest command argv must not be empty")
		}
		for _, argument := range value.Argv {
			if argument == "" || strings.ContainsRune(argument, 0) {
				return errors.New("Guest command arguments must be nonempty and contain no NUL bytes")
			}
		}
		if value.TimeoutSeconds == 0 || value.TimeoutSeconds > MaxGuestCommandTimeoutSeconds {
			return errors.New("Guest command timeout is outside the supported range")
		}
		if value.MaxOutputBytes == 0 || value.MaxOutputBytes > MaxGuestCommandOutputBytes {
			return errors.New("Guest command output bound is outside the supported range")
		}
		if value.WorkingDirectory != "" && !strings.HasPrefix(value.WorkingDirectory, "/") {
			return errors.New("Guest command working directory must be absolute")
		}
		if value.Environment == nil {
			return errors.New("Guest command environment must be an object")
		}
		for name, item := range value.Environment {
			if name == "" || strings.ContainsAny(name, "=\x00") || strings.ContainsRune(item, 0) {
				return errors.New("Guest command environment contains an invalid name or value")
			}
		}
	case GuestCommandOutput:
		if value.Sequence == 0 || (value.Stream != "stdout" && value.Stream != "stderr") {
			return errors.New("Guest command output metadata is invalid")
		}
		decoded, err := base64.StdEncoding.DecodeString(value.DataBase64)
		if err != nil || len(decoded) == 0 || len(decoded) > MaxGuestCommandChunkBytes {
			return errors.New("Guest command output is not nonempty base64 data")
		}
	case GuestRepositoryMaterializeRequest:
		if value.TimeoutSeconds == 0 || value.TimeoutSeconds > 600 {
			return errors.New("Guest repository materialization timeout is outside the supported range")
		}
		return validateRepositoryMaterializationIntent(value.Repository)
	case GuestRepositoryMaterializeResult:
		if value.Detail == "" || len(value.Detail) > 4096 {
			return errors.New("Guest repository materialization detail is invalid")
		}
		switch value.Status {
		case "succeeded":
			if value.Repository == nil {
				return errors.New("successful Guest repository materialization is missing evidence")
			}
			return validateRepositoryMaterializationObservation(*value.Repository)
		case "failed":
			if value.Repository != nil {
				return errors.New("failed Guest repository materialization contains success evidence")
			}
		default:
			return fmt.Errorf("unsupported Guest repository materialization status %q", value.Status)
		}
	case GuestSSHAgentRequest:
		decoded, err := base64.StdEncoding.DecodeString(value.DataBase64)
		if err != nil || len(decoded) == 0 || len(decoded) > MaxSSHAgentPacketBytes {
			return errors.New("Guest SSH-agent request is not bounded nonempty base64 data")
		}
	case GuestSSHAgentResponse:
		switch value.Status {
		case "succeeded":
			decoded, err := base64.StdEncoding.DecodeString(value.DataBase64)
			if err != nil || len(decoded) == 0 || len(decoded) > MaxSSHAgentPacketBytes || value.Detail != "" {
				return errors.New("successful Guest SSH-agent response is invalid")
			}
		case "failed":
			if value.DataBase64 != "" || value.Detail == "" || len(value.Detail) > 1024 {
				return errors.New("failed Guest SSH-agent response is invalid")
			}
		default:
			return fmt.Errorf("unsupported Guest SSH-agent response status %q", value.Status)
		}
	case ObservedSnapshot:
		if err := validateHostRestartEvidence(value.BootID, value.RestartEvidence); err != nil {
			return err
		}
		if value.AcceptedWorkOrderIDs == nil || value.Sandboxes == nil || value.AgentRuns == nil ||
			value.PlacementAttempts == nil || value.ExecutionEpochs == nil {
			return errors.New("ObservedSnapshot execution ownership must use arrays")
		}
		if err := ValidateExecutionOwnership(
			value.AcceptedWorkOrderIDs,
			value.Sandboxes,
			value.AgentRuns,
			value.PlacementAttempts,
			value.ExecutionEpochs,
		); err != nil {
			return fmt.Errorf("invalid ObservedSnapshot execution ownership: %w", err)
		}
		if value.SandboxInventory == nil {
			return errors.New("ObservedSnapshot sandboxInventory must be an array")
		}
		if value.BaseImages == nil {
			return errors.New("ObservedSnapshot baseImages must be an array")
		}
		if value.SandboxExercises == nil {
			return errors.New("ObservedSnapshot sandboxExercises must be an array")
		}
		if value.WorkOrderExecutions == nil {
			return errors.New("ObservedSnapshot workOrderExecutions must be an array")
		}
		seenSandboxes := make(map[RandomID]struct{}, len(value.SandboxInventory))
		for _, inventory := range value.SandboxInventory {
			if _, duplicate := seenSandboxes[inventory.SandboxID]; duplicate {
				return fmt.Errorf("ObservedSnapshot repeats Sandbox inventory %s", inventory.SandboxID)
			}
			seenSandboxes[inventory.SandboxID] = struct{}{}
			if err := validateObservedSandboxInventory(inventory); err != nil {
				return err
			}
		}
		for _, image := range value.BaseImages {
			if err := validateObservedBaseImage(image); err != nil {
				return err
			}
		}
		for _, exercise := range value.SandboxExercises {
			if err := validateObservedSandboxExercise(exercise); err != nil {
				return err
			}
		}
		if err := validateObservedWorkOrderExecutions(value); err != nil {
			return err
		}
		return validateSequences(
			value.FirstAvailableSequence,
			value.LastProducedSequence,
			value.LastAcknowledgedSequence,
		)
	case DesiredState:
		if value.Mode != "inventory" && value.Mode != "reconcile" {
			return fmt.Errorf("unsupported DesiredState mode %q", value.Mode)
		}
		if value.BaseImageBuilds == nil {
			return errors.New("DesiredState baseImageBuilds must be an array")
		}
		if value.SandboxExercises == nil {
			return errors.New("DesiredState sandboxExercises must be an array")
		}
		if value.WorkOrderLaunches == nil {
			return errors.New("DesiredState workOrderLaunches must be an array")
		}
		if value.AcceptedWorkOrders == nil || value.Sandboxes == nil || value.AgentRuns == nil ||
			value.PlacementAttempts == nil || value.ExecutionEpochs == nil {
			return errors.New("DesiredState execution ownership must use arrays")
		}
		workOrderIDs := make([]RandomID, 0, len(value.AcceptedWorkOrders))
		for _, workOrder := range value.AcceptedWorkOrders {
			if workOrder.Phase != "accepted" {
				return fmt.Errorf("accepted WorkOrder %s has phase %q", workOrder.ID, workOrder.Phase)
			}
			if workOrder.RecoveryPolicy != "continue-existing" && workOrder.RecoveryPolicy != "pause-for-review" {
				return fmt.Errorf("accepted WorkOrder %s has unsupported recovery policy %q", workOrder.ID, workOrder.RecoveryPolicy)
			}
			if workOrder.PlatformConstraints == nil || workOrder.RuntimeOverrides == nil || workOrder.RequestedPreviewPorts == nil {
				return fmt.Errorf("accepted WorkOrder %s contains missing collections", workOrder.ID)
			}
			workOrderIDs = append(workOrderIDs, workOrder.ID)
		}
		if err := ValidateExecutionOwnership(
			workOrderIDs,
			value.Sandboxes,
			value.AgentRuns,
			value.PlacementAttempts,
			value.ExecutionEpochs,
		); err != nil {
			return fmt.Errorf("invalid DesiredState execution ownership: %w", err)
		}
		for _, build := range value.BaseImageBuilds {
			if err := validateBaseImageBuildIntent(build); err != nil {
				return err
			}
		}
		for _, exercise := range value.SandboxExercises {
			if err := validateSandboxExerciseIntent(exercise); err != nil {
				return err
			}
		}
		if err := validateWorkOrderLaunches(value); err != nil {
			return err
		}
		if value.Mode == "inventory" && (value.Revision != 0 || len(value.AcceptedWorkOrders) != 0 ||
			len(value.Sandboxes) != 0 || len(value.AgentRuns) != 0 || len(value.PlacementAttempts) != 0 || len(value.ExecutionEpochs) != 0 ||
			len(value.Cancellations) != 0 || len(value.InputEnvelopeRefs) != 0 ||
			len(value.BaseImageBuilds) != 0 || len(value.SandboxExercises) != 0 || len(value.WorkOrderLaunches) != 0) {
			return errors.New("inventory DesiredState must use revision zero and contain no actionable intents")
		}
	case DialRequest:
		if value.Port == 0 {
			return errors.New("port must be positive")
		}
	}
	return nil
}

// ValidateExecutionOwnership verifies the complete WorkOrder, AgentRun,
// placement-attempt, Sandbox, and execution-epoch ownership graph shared by
// desired and observed Host-session messages.
func ValidateExecutionOwnership(
	workOrderIDs []RandomID,
	sandboxes []Sandbox,
	runs []AgentRun,
	attempts []PlacementAttempt,
	epochs []ExecutionEpoch,
) error {
	if len(workOrderIDs) != len(runs) || len(sandboxes) != len(attempts) {
		return errors.New("execution ownership cardinality is incomplete")
	}
	workOrderSet := make(map[RandomID]struct{}, len(workOrderIDs))
	for _, id := range workOrderIDs {
		if _, duplicate := workOrderSet[id]; duplicate {
			return fmt.Errorf("duplicate WorkOrder %s", id)
		}
		workOrderSet[id] = struct{}{}
	}
	runsByID := make(map[RandomID]AgentRun, len(runs))
	runByWorkOrder := make(map[RandomID]RandomID, len(runs))
	declaredAttemptOwner := make(map[RandomID]RandomID, len(attempts))
	for _, run := range runs {
		if _, duplicate := runsByID[run.ID]; duplicate {
			return fmt.Errorf("duplicate AgentRun %s", run.ID)
		}
		if _, accepted := workOrderSet[run.WorkOrderID]; !accepted {
			return fmt.Errorf("AgentRun %s belongs to an unaccepted WorkOrder", run.ID)
		}
		if _, duplicate := runByWorkOrder[run.WorkOrderID]; duplicate {
			return fmt.Errorf("WorkOrder %s has more than one AgentRun", run.WorkOrderID)
		}
		if len(run.AttemptIDs) == 0 {
			return fmt.Errorf("AgentRun %s has no placement attempt", run.ID)
		}
		for _, attemptID := range run.AttemptIDs {
			if _, duplicate := declaredAttemptOwner[attemptID]; duplicate {
				return fmt.Errorf("placement attempt %s is declared more than once", attemptID)
			}
			declaredAttemptOwner[attemptID] = run.ID
		}
		runsByID[run.ID] = run
		runByWorkOrder[run.WorkOrderID] = run.ID
	}
	if len(runByWorkOrder) != len(workOrderSet) || len(declaredAttemptOwner) != len(attempts) {
		return errors.New("AgentRun attempt ownership is incomplete")
	}
	sandboxesByID := make(map[RandomID]Sandbox, len(sandboxes))
	for _, sandbox := range sandboxes {
		if _, duplicate := sandboxesByID[sandbox.ID]; duplicate {
			return fmt.Errorf("duplicate Sandbox %s", sandbox.ID)
		}
		if _, accepted := workOrderSet[sandbox.WorkOrderID]; !accepted {
			return fmt.Errorf("Sandbox %s belongs to an unaccepted WorkOrder", sandbox.ID)
		}
		if sandbox.CurrentAttemptID == nil || sandbox.CurrentEpochID == nil {
			return fmt.Errorf("Sandbox %s lacks current attempt or epoch ownership", sandbox.ID)
		}
		sandboxesByID[sandbox.ID] = sandbox
	}
	attemptsByID := make(map[RandomID]PlacementAttempt, len(attempts))
	declaredEpochOwner := make(map[RandomID]RandomID, len(epochs))
	for _, attempt := range attempts {
		if _, duplicate := attemptsByID[attempt.ID]; duplicate {
			return fmt.Errorf("duplicate placement attempt %s", attempt.ID)
		}
		if declaredAttemptOwner[attempt.ID] != attempt.AgentRunID {
			return fmt.Errorf("placement attempt %s is not owned by AgentRun %s", attempt.ID, attempt.AgentRunID)
		}
		switch attempt.State {
		case "pending", "running", "succeeded", "failed", "fenced":
		default:
			return fmt.Errorf("placement attempt %s has unsupported state %q", attempt.ID, attempt.State)
		}
		run, ok := runsByID[attempt.AgentRunID]
		if !ok {
			return fmt.Errorf("placement attempt %s references a missing AgentRun", attempt.ID)
		}
		sandbox, ok := sandboxesByID[attempt.SandboxID]
		if !ok || sandbox.WorkOrderID != run.WorkOrderID || sandbox.HostID != attempt.HostID ||
			sandbox.CurrentAttemptID == nil || *sandbox.CurrentAttemptID != attempt.ID {
			return fmt.Errorf("placement attempt %s does not match its current Sandbox ownership", attempt.ID)
		}
		if len(attempt.EpochIDs) == 0 {
			return fmt.Errorf("placement attempt %s has no execution epoch", attempt.ID)
		}
		for _, epochID := range attempt.EpochIDs {
			if _, duplicate := declaredEpochOwner[epochID]; duplicate {
				return fmt.Errorf("execution epoch %s is declared more than once", epochID)
			}
			declaredEpochOwner[epochID] = attempt.ID
		}
		attemptsByID[attempt.ID] = attempt
	}
	if len(declaredEpochOwner) != len(epochs) {
		return errors.New("placement-attempt epoch ownership is incomplete")
	}
	epochsByID := make(map[RandomID]ExecutionEpoch, len(epochs))
	for _, epoch := range epochs {
		if _, duplicate := epochsByID[epoch.ID]; duplicate {
			return fmt.Errorf("duplicate execution epoch %s", epoch.ID)
		}
		if declaredEpochOwner[epoch.ID] != epoch.AttemptID {
			return fmt.Errorf("execution epoch %s is not owned by attempt %s", epoch.ID, epoch.AttemptID)
		}
		if epoch.MintedBy != "controller" && epoch.MintedBy != "host-recovery" {
			return fmt.Errorf("execution epoch %s has unsupported minter %q", epoch.ID, epoch.MintedBy)
		}
		switch epoch.State {
		case "pending", "running", "succeeded", "failed", "interrupted", "fenced":
		default:
			return fmt.Errorf("execution epoch %s has unsupported state %q", epoch.ID, epoch.State)
		}
		epochsByID[epoch.ID] = epoch
	}
	for _, sandbox := range sandboxes {
		attempt := attemptsByID[*sandbox.CurrentAttemptID]
		epoch, ok := epochsByID[*sandbox.CurrentEpochID]
		if attempt.ID == "" || !ok || epoch.AttemptID != attempt.ID {
			return fmt.Errorf("Sandbox %s current attempt and epoch do not agree", sandbox.ID)
		}
	}
	return nil
}

func validateSandboxExerciseIntent(exercise SandboxExerciseIntent) error {
	if !baseImageIDPattern.MatchString(exercise.BaseImageID) {
		return errors.New("Sandbox exercise base-image ID is invalid")
	}
	if exercise.Platform != "linux-amd64-firecracker-v1" {
		return fmt.Errorf("unsupported Sandbox exercise platform %q", exercise.Platform)
	}
	if !releaseVersionPattern.MatchString(exercise.GuestVersion) {
		return errors.New("Sandbox exercise Guest version is invalid")
	}
	if exercise.Resources.VCPUs == 0 || exercise.Resources.MemoryMiB == 0 || exercise.Resources.DiskGiB == 0 {
		return errors.New("Sandbox exercise resources must be positive")
	}
	return nil
}

func validateHostRestartEvidence(currentBootID RandomID, evidence HostRestartEvidence) error {
	switch evidence.Classification {
	case "unknown":
		if evidence.PreviousBootID != nil {
			return errors.New("unknown Host restart evidence contains a previous boot ID")
		}
	case "same-host-boot":
		if evidence.PreviousBootID == nil || *evidence.PreviousBootID != currentBootID {
			return errors.New("same-boot Host restart evidence does not match the current boot ID")
		}
	case "clean-host-restart", "unclean-host-restart":
		if evidence.PreviousBootID == nil || *evidence.PreviousBootID == currentBootID {
			return errors.New("Host restart evidence lacks a distinct previous boot ID")
		}
	default:
		return fmt.Errorf("unsupported Host restart classification %q", evidence.Classification)
	}
	return nil
}

func validateObservedSandboxInventory(inventory ObservedSandboxInventory) error {
	switch inventory.DiskState {
	case "present":
		if inventory.DiskSizeBytes == nil || *inventory.DiskSizeBytes == 0 {
			return errors.New("present Sandbox inventory disk requires a positive size")
		}
	case "missing":
		if inventory.DiskSizeBytes != nil {
			return errors.New("missing Sandbox inventory disk contains a size")
		}
	default:
		return fmt.Errorf("unsupported Sandbox inventory disk state %q", inventory.DiskState)
	}
	switch inventory.RecoveryState {
	case "ready":
		if inventory.DiskState != "present" {
			return errors.New("ready Sandbox recovery metadata lacks a retained disk")
		}
		if inventory.GuestProtocolVersion != nil {
			return errors.New("ready Sandbox recovery metadata unexpectedly contains a Guest protocol")
		}
	case "missing":
		if inventory.GuestProtocolVersion != nil {
			return errors.New("missing Sandbox recovery metadata contains a Guest protocol")
		}
	case "incompatible":
		if inventory.DiskState != "present" || inventory.GuestProtocolVersion == nil ||
			*inventory.GuestProtocolVersion <= 0 || *inventory.GuestProtocolVersion == Version {
			return errors.New("incompatible Sandbox recovery metadata lacks a distinct positive Guest protocol and retained disk")
		}
	default:
		return fmt.Errorf("unsupported Sandbox inventory recovery state %q", inventory.RecoveryState)
	}

	switch inventory.RuntimeState {
	case "absent":
		if inventory.Process != nil || inventory.RuntimeReason != "runtime-state-absent" {
			return errors.New("absent Sandbox runtime contains process evidence")
		}
	case "running":
		if inventory.Process == nil || inventory.RuntimeReason != "process-identity-matched" {
			return errors.New("running Sandbox runtime lacks matching process evidence")
		}
	case "stopped":
		if inventory.Process == nil || (inventory.RuntimeReason != "process-absent" && inventory.RuntimeReason != "process-identity-mismatch") {
			return errors.New("stopped Sandbox runtime lacks prior process evidence")
		}
	default:
		return fmt.Errorf("unsupported Sandbox inventory runtime state %q", inventory.RuntimeState)
	}
	if inventory.Process != nil {
		if inventory.Process.PID == 0 || inventory.Process.StartTimeTicks == 0 ||
			!strings.HasPrefix(inventory.Process.ExecutablePath, "/") ||
			strings.ContainsRune(inventory.Process.ExecutablePath, 0) || len(inventory.Process.ExecutablePath) > 4096 {
			return errors.New("Sandbox inventory process identity is incomplete")
		}
	}
	return nil
}

func validateObservedSandboxExercise(exercise ObservedSandboxExercise) error {
	if exercise.Detail == "" || len(exercise.Detail) > 4096 {
		return errors.New("observed Sandbox exercise detail is empty or exceeds 4096 bytes")
	}
	switch exercise.Status {
	case "succeeded":
		if exercise.FirstGuestBootID == nil || exercise.ColdGuestBootID == nil || exercise.FirstCommand == nil || exercise.ColdCommand == nil {
			return errors.New("successful Sandbox exercise is missing boot or command evidence")
		}
		if *exercise.FirstGuestBootID == *exercise.ColdGuestBootID {
			return errors.New("successful Sandbox exercise reused a Guest boot ID")
		}
		if err := validateSandboxCommandObservation(*exercise.FirstCommand); err != nil {
			return fmt.Errorf("invalid first-boot command observation: %w", err)
		}
		if err := validateSandboxCommandObservation(*exercise.ColdCommand); err != nil {
			return fmt.Errorf("invalid cold-boot command observation: %w", err)
		}
	case "failed":
		if exercise.FirstGuestBootID != nil || exercise.ColdGuestBootID != nil || exercise.FirstCommand != nil || exercise.ColdCommand != nil {
			return errors.New("failed Sandbox exercise contains success evidence")
		}
	default:
		return fmt.Errorf("unsupported observed Sandbox exercise status %q", exercise.Status)
	}
	return nil
}

func validateWorkOrderLaunches(desired DesiredState) error {
	workOrders := make(map[RandomID]WorkOrder, len(desired.AcceptedWorkOrders))
	for _, workOrder := range desired.AcceptedWorkOrders {
		workOrders[workOrder.ID] = workOrder
	}
	sandboxes := make(map[RandomID]Sandbox, len(desired.Sandboxes))
	for _, sandbox := range desired.Sandboxes {
		sandboxes[sandbox.ID] = sandbox
	}
	seen := make(map[RandomID]struct{}, len(desired.WorkOrderLaunches))
	for _, launch := range desired.WorkOrderLaunches {
		if _, duplicate := seen[launch.WorkOrderID]; duplicate {
			return fmt.Errorf("DesiredState repeats WorkOrder launch %s", launch.WorkOrderID)
		}
		seen[launch.WorkOrderID] = struct{}{}
		workOrder, accepted := workOrders[launch.WorkOrderID]
		if !accepted {
			return fmt.Errorf("WorkOrder launch %s is not accepted", launch.WorkOrderID)
		}
		sandbox, present := sandboxes[launch.SandboxID]
		if !present || sandbox.WorkOrderID != launch.WorkOrderID || sandbox.TemplateRevisionID != launch.ConfiguredTemplateRevisionID {
			return fmt.Errorf("WorkOrder launch %s ownership identity is inconsistent", launch.WorkOrderID)
		}
		if !baseImageIDPattern.MatchString(launch.BaseImageID) || !releaseVersionPattern.MatchString(launch.GuestVersion) {
			return fmt.Errorf("WorkOrder launch %s image identity is invalid", launch.WorkOrderID)
		}
		if launch.Platform != "linux-amd64-firecracker-v1" && launch.Platform != "darwin-arm64-vfkit-v1" {
			return fmt.Errorf("WorkOrder launch %s platform is unsupported", launch.WorkOrderID)
		}
		if launch.Resources.VCPUs == 0 || launch.Resources.MemoryMiB == 0 || launch.Resources.DiskGiB == 0 {
			return fmt.Errorf("WorkOrder launch %s resources must be positive", launch.WorkOrderID)
		}
		if launch.Repository != nil {
			if err := validateRepositoryMaterializationIntent(*launch.Repository); err != nil {
				return fmt.Errorf("WorkOrder launch %s repository is invalid: %w", launch.WorkOrderID, err)
			}
			if launch.Repository.RepositorySSHURL != workOrder.RepositorySSHURL || launch.Repository.BaseCommit != workOrder.BaseCommit {
				return fmt.Errorf("WorkOrder launch %s repository identity differs from its accepted WorkOrder", launch.WorkOrderID)
			}
		}
		if err := validateWorkOrderCommand(launch.Command); err != nil {
			return fmt.Errorf("WorkOrder launch %s command is invalid: %w", launch.WorkOrderID, err)
		}
	}
	return nil
}

func validateRepositoryMaterializationIntent(repository RepositoryMaterializationIntent) error {
	if !gitSSHRemotePattern.MatchString(repository.RepositorySSHURL) {
		return errors.New("repository remote must use SSH")
	}
	if repository.WorkspacePath != "/workspace" {
		return errors.New("repository workspace path must be /workspace")
	}
	if repository.BundleSizeBytes == 0 || repository.BundleSizeBytes > MaxRepositoryBundleBytes {
		return errors.New("repository bundle size is outside the supported range")
	}
	decoded, err := base64.StdEncoding.DecodeString(repository.BundleBase64)
	if err != nil || uint64(len(decoded)) != repository.BundleSizeBytes {
		return errors.New("repository bundle bytes do not match their declared size")
	}
	digest := sha256.Sum256(decoded)
	if string(repository.BundleDigest) != fmt.Sprintf("sha256:%x", digest[:]) {
		return errors.New("repository bundle bytes do not match their declared digest")
	}
	return nil
}

func validateRepositoryMaterializationObservation(repository RepositoryMaterializationObservation) error {
	if !gitSSHRemotePattern.MatchString(repository.RepositorySSHURL) {
		return errors.New("repository materialization remote must use SSH")
	}
	if repository.WorkspacePath != "/workspace" {
		return errors.New("repository materialization workspace path must be /workspace")
	}
	if repository.BundleSizeBytes == 0 || repository.BundleSizeBytes > MaxRepositoryBundleBytes {
		return errors.New("repository materialization bundle size is outside the supported range")
	}
	return nil
}

func validateWorkOrderCommand(command WorkOrderCommand) error {
	if len(command.Argv) == 0 || len(command.Argv) > 256 {
		return errors.New("argv must contain between 1 and 256 arguments")
	}
	for _, argument := range command.Argv {
		if argument == "" || len(argument) > 16*1024 || strings.ContainsRune(argument, 0) {
			return errors.New("argv contains an invalid argument")
		}
	}
	if !strings.HasPrefix(command.WorkingDirectory, "/") || strings.ContainsRune(command.WorkingDirectory, 0) {
		return errors.New("working directory must be an absolute NUL-free path")
	}
	if command.Environment == nil {
		return errors.New("environment must be an object")
	}
	for name, value := range command.Environment {
		if name == "" || strings.ContainsAny(name, "=\x00") || strings.ContainsRune(value, 0) {
			return errors.New("environment contains an invalid name or value")
		}
	}
	if command.TimeoutSeconds == 0 || command.TimeoutSeconds > MaxGuestCommandTimeoutSeconds ||
		command.MaxOutputBytes == 0 || command.MaxOutputBytes > 512*1024 {
		return errors.New("timeout or output bound is outside the supported range")
	}
	return nil
}

func validateObservedWorkOrderExecutions(observed ObservedSnapshot) error {
	accepted := make(map[RandomID]struct{}, len(observed.AcceptedWorkOrderIDs))
	for _, workOrderID := range observed.AcceptedWorkOrderIDs {
		accepted[workOrderID] = struct{}{}
	}
	sandboxes := make(map[RandomID]Sandbox, len(observed.Sandboxes))
	for _, sandbox := range observed.Sandboxes {
		sandboxes[sandbox.ID] = sandbox
	}
	seen := make(map[RandomID]struct{}, len(observed.WorkOrderExecutions))
	for _, execution := range observed.WorkOrderExecutions {
		if _, duplicate := seen[execution.WorkOrderID]; duplicate {
			return fmt.Errorf("ObservedSnapshot repeats WorkOrder execution %s", execution.WorkOrderID)
		}
		seen[execution.WorkOrderID] = struct{}{}
		sandbox, present := sandboxes[execution.SandboxID]
		if _, ok := accepted[execution.WorkOrderID]; !ok || !present || sandbox.WorkOrderID != execution.WorkOrderID {
			return fmt.Errorf("observed WorkOrder execution %s ownership is inconsistent", execution.WorkOrderID)
		}
		if execution.Detail == "" || len(execution.Detail) > 4096 {
			return fmt.Errorf("observed WorkOrder execution %s detail is invalid", execution.WorkOrderID)
		}
		switch execution.Status {
		case "succeeded":
			if execution.GuestBootID == nil || execution.Command == nil {
				return errors.New("successful WorkOrder execution is missing Guest or command evidence")
			}
			if err := validateSandboxCommandObservation(*execution.Command); err != nil {
				return fmt.Errorf("successful WorkOrder execution command is invalid: %w", err)
			}
			if execution.Repository != nil {
				if err := validateRepositoryMaterializationObservation(*execution.Repository); err != nil {
					return fmt.Errorf("successful WorkOrder repository materialization is invalid: %w", err)
				}
			}
		case "failed":
			if execution.Command != nil {
				if execution.GuestBootID == nil {
					return errors.New("failed WorkOrder command evidence is missing its Guest boot ID")
				}
				if err := validateSandboxCommandObservationShape(*execution.Command); err != nil {
					return fmt.Errorf("failed WorkOrder execution command is invalid: %w", err)
				}
			}
		default:
			return fmt.Errorf("unsupported WorkOrder execution status %q", execution.Status)
		}
	}
	return nil
}

func validateSandboxCommandObservation(command SandboxCommandObservation) error {
	if err := validateSandboxCommandObservationShape(command); err != nil {
		return err
	}
	if command.ExitCode != 0 || command.TimedOut || command.OutputTruncated || command.Signal != "" {
		return errors.New("Sandbox exercise command did not complete successfully")
	}
	return nil
}

func validateSandboxCommandObservationShape(command SandboxCommandObservation) error {
	if command.Output == nil {
		return errors.New("Sandbox command output must be an array")
	}
	for index, output := range command.Output {
		if output.Sequence != uint64(index+1) || (output.Stream != "stdout" && output.Stream != "stderr") {
			return errors.New("Sandbox command output sequence or stream is invalid")
		}
		decoded, err := base64.StdEncoding.DecodeString(output.DataBase64)
		if err != nil || len(decoded) == 0 || len(decoded) > MaxGuestCommandChunkBytes {
			return errors.New("Sandbox command output is not nonempty bounded base64 data")
		}
	}
	return nil
}

func validateBaseImageBuildIntent(build BaseImageBuildIntent) error {
	if !digestImageReferenceRegex.MatchString(build.SourceImage) {
		return errors.New("base-image source must be a lowercase repository@sha256 digest reference")
	}
	if !releaseVersionPattern.MatchString(build.GuestVersion) {
		return errors.New("base-image Guest version is invalid")
	}
	switch build.Platform {
	case "linux-amd64-firecracker-v1":
		if build.Architecture != "amd64" {
			return errors.New("Firecracker base-image intent requires amd64")
		}
	case "darwin-arm64-vfkit-v1":
		if build.Architecture != "arm64" {
			return errors.New("vfkit base-image intent requires arm64")
		}
	default:
		return fmt.Errorf("unsupported base-image platform %q", build.Platform)
	}
	const maximumDiskBytes = uint64(256 * 1024 * 1024 * 1024)
	if build.DiskSizeBytes < 64*1024*1024 || build.DiskSizeBytes > maximumDiskBytes {
		return errors.New("base-image disk size is outside the supported range")
	}
	if build.Resources.VCPUs == 0 || build.Resources.MemoryMiB == 0 || build.Resources.DiskGiB == 0 {
		return errors.New("base-image resources must be positive")
	}
	return nil
}

func validateObservedBaseImage(image ObservedBaseImage) error {
	if image.Detail == "" || len(image.Detail) > 4096 {
		return errors.New("observed base-image detail is empty or exceeds 4096 bytes")
	}
	switch image.Status {
	case "succeeded":
		if !baseImageIDPattern.MatchString(image.BaseImageID) || image.DiskDigest == nil {
			return errors.New("successful observed base image has an invalid identity")
		}
	case "failed":
		if image.BaseImageID != "" || image.DiskDigest != nil || image.Cached {
			return errors.New("failed observed base image contains success metadata")
		}
	default:
		return fmt.Errorf("unsupported observed base-image status %q", image.Status)
	}
	return nil
}

func validateSequences(first, produced, acknowledged uint64) error {
	if first > produced || acknowledged > produced {
		return errors.New("Host sequence cursors are inconsistent")
	}
	return nil
}
