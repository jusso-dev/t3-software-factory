package types

// SendMode matches the thread/job send mode union in web/src/lib/api.ts and server/app.ts.
type SendMode string

const (
	SendModeAuto    SendMode = "auto"
	SendModeQueue   SendMode = "queue"
	SendModeSteer   SendMode = "steer"
	SendModeRestart SendMode = "restart"
)

// OrganizeAction matches thread organize actions in server/app.ts and web/src/lib/api.ts.
type OrganizeAction string

const (
	OrganizePin       OrganizeAction = "pin"
	OrganizeUnpin     OrganizeAction = "unpin"
	OrganizeSnooze    OrganizeAction = "snooze"
	OrganizeUnsnooze  OrganizeAction = "unsnooze"
	OrganizeSettle    OrganizeAction = "settle"
	OrganizeUnsettle  OrganizeAction = "unsettle"
	OrganizeArchive   OrganizeAction = "archive"
	OrganizeUnarchive OrganizeAction = "unarchive"
)

// StoredT3OAuth matches StoredT3OAuth in server/t3/mcp-client.ts.
type StoredT3OAuth struct {
	T3BaseURL          string  `json:"t3BaseUrl"`
	MCPURL             string  `json:"mcpUrl"`
	AccessToken        string  `json:"accessToken"`
	RefreshToken       *string `json:"refreshToken,omitempty"`
	TokenType          string  `json:"tokenType"`
	Scope              *string `json:"scope,omitempty"`
	ExpiresAt          *string `json:"expiresAt,omitempty"`
	ClientID           string  `json:"clientId"`
	TokenEndpoint      string  `json:"tokenEndpoint"`
	RevocationEndpoint *string `json:"revocationEndpoint,omitempty"`
	ConnectedAt        string  `json:"connectedAt"`
}

// ---- HTTP API Request / Response DTOs (parity with web/src/lib/api.ts & server/app.ts) ----

type ErrorResponse struct {
	Error string `json:"error"`
}

type OKResponse struct {
	OK     bool   `json:"ok"`
	Result any    `json:"result,omitempty"`
	Output string `json:"output,omitempty"`
}

type DeletedResponse struct {
	Deleted bool `json:"deleted"`
}

type HealthResponse struct {
	OK           bool             `json:"ok"`
	Service      string           `json:"service"`
	Version      string           `json:"version"`
	T3Mode       T3ConnectionMode `json:"t3Mode"`
	MCPConnected bool             `json:"mcpConnected"`
	CLIAvailable bool             `json:"cliAvailable"`
	TS           string           `json:"ts"`
}

type StatusResponse struct {
	Connection T3ConnectionStatus   `json:"connection"`
	Config     FactoryConfigSummary `json:"config"`
}

type ConfigPatchRequest struct {
	T3BaseURL        *string `json:"t3BaseUrl,omitempty"`
	MaxConcurrency   *int    `json:"maxConcurrency,omitempty"`
	SerializePerRepo *bool   `json:"serializePerRepo,omitempty"`
	PollIntervalMs   *int    `json:"pollIntervalMs,omitempty"`
}

type ConfigResponse struct {
	Config FactoryConfigSummary `json:"config"`
}

type EventsResponse struct {
	Events []FactoryEvent `json:"events"`
}

type OAuthStartRequest struct {
	T3BaseURL string `json:"t3BaseUrl,omitempty"`
}

type OAuthStartResponse struct {
	AuthorizeURL string `json:"authorizeUrl"`
	State        string `json:"state"`
	MCPURL       string `json:"mcpUrl"`
}

type ReposResponse struct {
	Repos []RepoSummary `json:"repos"`
}

type RepoResponse struct {
	Repo RepoSummary `json:"repo"`
}

type RegisterRepoRequest struct {
	Title           string `json:"title"`
	WorkspaceRoot   string `json:"workspaceRoot"`
	CreateIfMissing bool   `json:"createIfMissing,omitempty"`
	EnvironmentID   string `json:"environmentId,omitempty"`
}

type CloneRepoRequest struct {
	RemoteURL       string `json:"remoteUrl,omitempty"`
	Repository      string `json:"repository,omitempty"`
	DestinationPath string `json:"destinationPath"`
	Title           string `json:"title,omitempty"`
	EnvironmentID   string `json:"environmentId,omitempty"`
}

type CapabilitiesResponse struct {
	Providers    []ProviderCapabilitySummary `json:"providers"`
	Features     map[string]any              `json:"features"`
	Environments []LinkedEnvironmentSummary  `json:"environments"`
	Cached       bool                        `json:"cached"`
}

type EnvironmentsResponse struct {
	Environments []LinkedEnvironmentSummary `json:"environments"`
}

type JobsResponse struct {
	Jobs []FactoryJob `json:"jobs"`
}

type JobResponse struct {
	Job FactoryJob `json:"job"`
}

type DispatchJobRequest struct {
	Title              string         `json:"title,omitempty"`
	RepoID             *string        `json:"repoId,omitempty"`
	RepoName           *string        `json:"repoName,omitempty"`
	RepoPath           *string        `json:"repoPath,omitempty"`
	BlueprintID        *string        `json:"blueprintId,omitempty"`
	Prompt             string         `json:"prompt"`
	Source             JobSource      `json:"source,omitempty"`
	SourceRef          *string        `json:"sourceRef,omitempty"`
	EnvironmentID      *string        `json:"environmentId,omitempty"`
	WorktreeBase       NullableString `json:"worktreeBase,omitempty"`
	Branch             *string        `json:"branch,omitempty"`
	ProviderInstanceID *string        `json:"providerInstanceId,omitempty"`
	Model              *string        `json:"model,omitempty"`
	ModelOptions       map[string]any `json:"modelOptions,omitempty"`
	RuntimeMode        *string        `json:"runtimeMode,omitempty"`
}

type SweepReposRequest struct {
	RepoIDs            []string       `json:"repoIds"`
	Prompt             string         `json:"prompt"`
	BlueprintID        *string        `json:"blueprintId,omitempty"`
	TitlePrefix        string         `json:"titlePrefix,omitempty"`
	WorktreeBase       NullableString `json:"worktreeBase,omitempty"`
	ProviderInstanceID *string        `json:"providerInstanceId,omitempty"`
	Model              *string        `json:"model,omitempty"`
	RuntimeMode        *string        `json:"runtimeMode,omitempty"`
	Source             JobSource      `json:"source,omitempty"`
}

type SweepReposResponse struct {
	Count int          `json:"count"`
	Jobs  []FactoryJob `json:"jobs"`
}

type JobLogsResponse struct {
	Job        FactoryJob         `json:"job"`
	Thread     *T3ThreadSummary   `json:"thread"`
	Messages   []T3ThreadMessage  `json:"messages"`
	RecentRuns []map[string]any   `json:"recentRuns,omitempty"`
	Source     ThreadDetailSource `json:"source,omitempty"`
}

type SendMessageRequest struct {
	Message      string   `json:"message"`
	Mode         SendMode `json:"mode,omitempty"`
	FreshContext bool     `json:"freshContext,omitempty"`
}

type CancelJobRequest struct {
	Reason string `json:"reason,omitempty"`
}

type InterruptThreadRequest struct {
	Reason string `json:"reason,omitempty"`
}

type OrganizeThreadRequest struct {
	Action OrganizeAction `json:"action"`
}

type ThreadsResponse struct {
	Threads []T3ThreadSummary `json:"threads"`
	Total   int               `json:"total"`
}

type SchedulesResponse struct {
	Schedules []UnifiedSchedule `json:"schedules"`
}

type ScheduleResponse struct {
	Schedule UnifiedSchedule `json:"schedule"`
}

type CreateScheduleRequest struct {
	Backend            ScheduleBackend `json:"backend,omitempty"`
	Title              string          `json:"title"`
	Enabled            *bool           `json:"enabled,omitempty"`
	RepoID             *string         `json:"repoId,omitempty"`
	RepoName           *string         `json:"repoName,omitempty"`
	RepoPath           *string         `json:"repoPath,omitempty"`
	BlueprintID        *string         `json:"blueprintId,omitempty"`
	Prompt             string          `json:"prompt"`
	Trigger            ScheduleTrigger `json:"trigger"`
	WorktreeBase       NullableString  `json:"worktreeBase,omitempty"`
	BranchPrefix       *string         `json:"branchPrefix,omitempty"`
	ProviderInstanceID *string         `json:"providerInstanceId,omitempty"`
	Model              *string         `json:"model,omitempty"`
	RuntimeMode        *string         `json:"runtimeMode,omitempty"`
	EnvironmentID      *string         `json:"environmentId,omitempty"`
}

type CreateScheduleResponse struct {
	Schedule      UnifiedSchedule `json:"schedule"`
	WebhookSecret string          `json:"webhookSecret,omitempty"`
}

type UpdateScheduleRequest struct {
	Backend            ScheduleBackend  `json:"backend,omitempty"`
	Title              *string          `json:"title,omitempty"`
	Enabled            *bool            `json:"enabled,omitempty"`
	Prompt             *string          `json:"prompt,omitempty"`
	BlueprintID        NullableString   `json:"blueprintId,omitempty"`
	Trigger            *ScheduleTrigger `json:"trigger,omitempty"`
	WorktreeBase       NullableString   `json:"worktreeBase,omitempty"`
	ProviderInstanceID NullableString   `json:"providerInstanceId,omitempty"`
	Model              NullableString   `json:"model,omitempty"`
}

type TriggerScheduleRequest struct {
	Backend ScheduleBackend `json:"backend,omitempty"`
}

type TriggerScheduleResponse struct {
	Job      *FactoryJob    `json:"job,omitempty"`
	T3Result map[string]any `json:"t3Result,omitempty"`
}

type WebhookTriggerResponse struct {
	OK     bool      `json:"ok"`
	JobID  string    `json:"jobId"`
	Status JobStatus `json:"status"`
}

type BlueprintsResponse struct {
	Blueprints []Blueprint `json:"blueprints"`
}

type BlueprintResponse struct {
	Blueprint Blueprint `json:"blueprint"`
}

type SaveBlueprintRequest struct {
	ID              string            `json:"id,omitempty"`
	Name            string            `json:"name"`
	Description     string            `json:"description"`
	Category        BlueprintCategory `json:"category,omitempty"`
	DefaultWorktree *bool             `json:"defaultWorktree,omitempty"`
	Stages          []BlueprintStage  `json:"stages"`
}

type WorkflowsResponse struct {
	Enabled   bool                 `json:"enabled"`
	Runs      []WorkflowRunSummary `json:"runs"`
	Questions []map[string]any     `json:"questions"`
	Message   string               `json:"message,omitempty"`
}

type StartWorkflowRequest struct {
	Workflow string         `json:"workflow"`
	Key      string         `json:"key"`
	Input    map[string]any `json:"input,omitempty"`
}

type StartWorkflowResponse struct {
	Result map[string]any `json:"result"`
}

type SignalWorkflowRequest struct {
	RunID string `json:"runId"`
	Wait  string `json:"wait"`
	Value any    `json:"value"`
	ID    string `json:"id,omitempty"`
}

type APIKeysResponse struct {
	Keys []FactoryAPIKeySummary `json:"keys"`
}

type CreateAPIKeyRequest struct {
	Label string     `json:"label,omitempty"`
	Role  APIKeyRole `json:"role,omitempty"`
}

type CreateAPIKeyResponse struct {
	Key            FactoryAPIKeySummary `json:"key"`
	PlaintextToken string               `json:"plaintextToken"`
}

type RevokeAPIKeyResponse struct {
	Revoked bool `json:"revoked"`
}
