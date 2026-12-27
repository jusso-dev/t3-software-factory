package types

import (
	"bytes"
	"encoding/json"
	"time"
)

// ISO8601Milli is the exact JavaScript Date.prototype.toISOString() timestamp format
// (UTC millisecond precision with trailing 'Z'), guaranteeing identical JSON formatting
// and lexicographical SQLite sorting with the TypeScript implementation.
const ISO8601Milli = "2006-01-02T15:04:05.000Z"

// FormatISO returns t formatted in UTC using ISO8601Milli (matching JS toISOString()).
func FormatISO(t time.Time) string {
	return t.UTC().Format(ISO8601Milli)
}

// NowISO returns the current UTC time formatted using ISO8601Milli.
func NowISO() string {
	return FormatISO(time.Now())
}

// ParseTimestampInLocation parses an RFC3339/ISO-8601 timestamp or browser datetime-local
// string ("2006-01-02T15:04" / "2006-01-02T15:04:05") using loc when no timezone is present.
func ParseTimestampInLocation(s string, loc *time.Location) (time.Time, error) {
	if loc == nil {
		loc = time.Local
	}
	if t, err := time.Parse(time.RFC3339Nano, s); err == nil {
		return t, nil
	}
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t, nil
	}
	for _, layout := range []string{
		"2006-01-02T15:04:05",
		"2006-01-02T15:04",
		"2006-01-02 15:04:05",
		"2006-01-02 15:04",
	} {
		if t, err := time.ParseInLocation(layout, s, loc); err == nil {
			return t, nil
		}
	}
	return time.Parse(time.RFC3339, s)
}

// ParseISO parses an ISO-8601 / RFC3339 or datetime-local timestamp string into time.Time.
func ParseISO(s string) (time.Time, error) {
	return ParseTimestampInLocation(s, time.Local)
}

// StrPtr returns a pointer to s.
func StrPtr(s string) *string { return &s }

// BoolPtr returns a pointer to b.
func BoolPtr(b bool) *bool { return &b }

// IntPtr returns a pointer to v.
func IntPtr(v int) *int { return &v }

// Int64Ptr returns a pointer to v.
func Int64Ptr(v int64) *int64 { return &v }

// DerefStr returns *p or "" if p is nil.
func DerefStr(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

// NullableString represents a tri-state JSON string field:
//   - Set == false: field was omitted (TypeScript `undefined`)
//   - Set == true, Value == nil: field was explicitly `null`
//   - Set == true, Value != nil: field was set to a string value
type NullableString struct {
	Set   bool
	Value *string
}

// SetString returns a NullableString with an explicit non-null string value.
func SetString(s string) NullableString {
	return NullableString{Set: true, Value: &s}
}

// SetStringPtr returns a NullableString with Set=true and Value=p.
func SetStringPtr(p *string) NullableString {
	return NullableString{Set: true, Value: p}
}

// SetNullString returns a NullableString explicitly set to null.
func SetNullString() NullableString {
	return NullableString{Set: true, Value: nil}
}

// IsZero reports whether the field was omitted, allowing Go 1.24's json `omitzero`
// tag to omit unset NullableString fields while still serializing explicit null values.
func (n NullableString) IsZero() bool {
	return !n.Set
}

func (n *NullableString) UnmarshalJSON(data []byte) error {
	n.Set = true
	trimmed := bytes.TrimSpace(data)
	if bytes.Equal(trimmed, []byte("null")) {
		n.Value = nil
		return nil
	}
	var s string
	if err := json.Unmarshal(trimmed, &s); err != nil {
		return err
	}
	n.Value = &s
	return nil
}

func (n NullableString) MarshalJSON() ([]byte, error) {
	if !n.Set || n.Value == nil {
		return []byte("null"), nil
	}
	return json.Marshal(*n.Value)
}

// T3ConnectionMode matches shared/types.ts T3ConnectionMode.
type T3ConnectionMode string

const (
	T3ModeMCPAndCLI    T3ConnectionMode = "mcp+cli"
	T3ModeMCP          T3ConnectionMode = "mcp"
	T3ModeCLI          T3ConnectionMode = "cli"
	T3ModeDisconnected T3ConnectionMode = "disconnected"
)

// T3ConnectionStatus matches shared/types.ts T3ConnectionStatus.
type T3ConnectionStatus struct {
	Mode             T3ConnectionMode `json:"mode"`
	T3BaseURL        string           `json:"t3BaseUrl"`
	MCPURL           string           `json:"mcpUrl"`
	MCPConnected     bool             `json:"mcpConnected"`
	MCPServerName    *string          `json:"mcpServerName"`
	MCPExpiresAt     *string          `json:"mcpExpiresAt"`
	MCPToolCount     int              `json:"mcpToolCount"`
	CLIAvailable     bool             `json:"cliAvailable"`
	CLIVersion       *string          `json:"cliVersion"`
	ServiceInstalled *bool            `json:"serviceInstalled"`
	ConnectEnabled   *bool            `json:"connectEnabled"`
	LANEnabled       *bool            `json:"lanEnabled"`
	WorkflowsEnabled *bool            `json:"workflowsEnabled"`
	LastCheckedAt    string           `json:"lastCheckedAt"`
	LastError        *string          `json:"lastError"`
}

// RepoSource matches RepoSummary['source'] in shared/types.ts.
type RepoSource string

const (
	RepoSourceMCP           RepoSource = "mcp"
	RepoSourceLocalRegistry RepoSource = "local-registry"
)

// RepoSummary matches shared/types.ts RepoSummary.
type RepoSummary struct {
	ID                    string     `json:"id"`
	Title                 string     `json:"title"`
	WorkspaceRoot         string     `json:"workspaceRoot"`
	RepositoryDisplayName *string    `json:"repositoryDisplayName"`
	RemoteURL             *string    `json:"remoteUrl"`
	Provider              *string    `json:"provider"`
	DefaultThreadEnvMode  *string    `json:"defaultThreadEnvMode"`
	AutoPull              bool       `json:"autoPull"`
	Pinned                bool       `json:"pinned"`
	Archived              bool       `json:"archived"`
	ActiveThreadCount     int        `json:"activeThreadCount"`
	OpenPRCount           int        `json:"openPrCount"`
	ScheduleCount         int        `json:"scheduleCount"`
	Source                RepoSource `json:"source"`
}

// T3ThreadSummary matches shared/types.ts T3ThreadSummary.
type T3ThreadSummary struct {
	ThreadID             string  `json:"threadId"`
	ProjectID            *string `json:"projectId"`
	ProjectName          *string `json:"projectName,omitempty"`
	Title                string  `json:"title"`
	Link                 *string `json:"link"`
	CreatedBy            *string `json:"createdBy"`
	CreationSource       *string `json:"creationSource"`
	Status               string  `json:"status"`
	LatestRunID          *string `json:"latestRunId"`
	ProviderInstanceID   *string `json:"providerInstanceId"`
	Model                *string `json:"model"`
	RuntimeMode          *string `json:"runtimeMode"`
	InteractionMode      *string `json:"interactionMode"`
	Branch               *string `json:"branch"`
	WorktreePath         *string `json:"worktreePath"`
	PullRequestCount     int     `json:"pullRequestCount"`
	OpenPullRequestCount int     `json:"openPullRequestCount"`
	Settled              bool    `json:"settled"`
	Snoozed              bool    `json:"snoozed"`
	Pinned               bool    `json:"pinned"`
	WaitingForInput      bool    `json:"waitingForInput"`
	BlockedOnThreadWait  bool    `json:"blockedOnThreadWait"`
	ItemCount            int     `json:"itemCount"`
	CreatedAt            *string `json:"createdAt"`
	UpdatedAt            *string `json:"updatedAt"`
}

// T3ThreadMessage matches shared/types.ts T3ThreadMessage.
type T3ThreadMessage struct {
	ID        *string `json:"id"`
	Role      string  `json:"role"`
	Type      *string `json:"type"`
	RunID     *string `json:"runId"`
	Text      string  `json:"text"`
	Timestamp *string `json:"timestamp"`
	Status    *string `json:"status"`
	Truncated bool    `json:"truncated,omitempty"`
}

// ThreadDetailSource matches T3ThreadDetail['source'].
type ThreadDetailSource string

const (
	ThreadDetailSourceMCP ThreadDetailSource = "mcp"
	ThreadDetailSourceCLI ThreadDetailSource = "cli"
)

// T3ThreadDetail matches shared/types.ts T3ThreadDetail.
type T3ThreadDetail struct {
	Thread     T3ThreadSummary    `json:"thread"`
	Messages   []T3ThreadMessage  `json:"messages"`
	RecentRuns []map[string]any   `json:"recentRuns"`
	Source     ThreadDetailSource `json:"source"`
}

// RuntimeMode matches BlueprintStage['runtimeMode'].
type RuntimeMode string

const (
	RuntimeModeApprovalRequired RuntimeMode = "approval-required"
	RuntimeModeAutoAcceptEdits  RuntimeMode = "auto-accept-edits"
	RuntimeModeAuto             RuntimeMode = "auto"
	RuntimeModeFullAccess       RuntimeMode = "full-access"
)

// InteractionMode matches BlueprintStage['interactionMode'].
type InteractionMode string

const (
	InteractionModeDefault InteractionMode = "default"
	InteractionModePlan    InteractionMode = "plan"
)

// BlueprintCategory matches Blueprint['category'].
type BlueprintCategory string

const (
	BlueprintCategoryDelivery    BlueprintCategory = "delivery"
	BlueprintCategoryMaintenance BlueprintCategory = "maintenance"
	BlueprintCategorySecurity    BlueprintCategory = "security"
	BlueprintCategoryReview      BlueprintCategory = "review"
	BlueprintCategoryCustom      BlueprintCategory = "custom"
)

// BlueprintStage matches shared/types.ts BlueprintStage.
type BlueprintStage struct {
	ID                 string          `json:"id"`
	Name               string          `json:"name"`
	Description        string          `json:"description"`
	PromptTemplate     string          `json:"promptTemplate"`
	UseWorktree        *bool           `json:"useWorktree,omitempty"`
	FreshThread        *bool           `json:"freshThread,omitempty"`
	ProviderInstanceID *string         `json:"providerInstanceId,omitempty"`
	Model              *string         `json:"model,omitempty"`
	ModelOptions       map[string]any  `json:"modelOptions,omitempty"`
	RuntimeMode        RuntimeMode     `json:"runtimeMode,omitempty"`
	InteractionMode    InteractionMode `json:"interactionMode,omitempty"`
	OutputSchema       map[string]any  `json:"outputSchema,omitempty"`
}

// Blueprint matches shared/types.ts Blueprint.
type Blueprint struct {
	ID              string            `json:"id"`
	Name            string            `json:"name"`
	Description     string            `json:"description"`
	Category        BlueprintCategory `json:"category"`
	BuiltIn         bool              `json:"builtIn"`
	DefaultWorktree bool              `json:"defaultWorktree"`
	Stages          []BlueprintStage  `json:"stages"`
	CreatedAt       string            `json:"createdAt"`
	UpdatedAt       string            `json:"updatedAt"`
}

// JobStatus matches shared/types.ts JobStatus.
type JobStatus string

const (
	JobStatusQueued       JobStatus = "queued"
	JobStatusDispatching  JobStatus = "dispatching"
	JobStatusRunning      JobStatus = "running"
	JobStatusWaitingInput JobStatus = "waiting_input"
	JobStatusSucceeded    JobStatus = "succeeded"
	JobStatusFailed       JobStatus = "failed"
	JobStatusCancelled    JobStatus = "cancelled"
)

// IsTerminal reports whether the job status is a terminal state.
func (s JobStatus) IsTerminal() bool {
	return s == JobStatusSucceeded || s == JobStatusFailed || s == JobStatusCancelled
}

// JobSource matches FactoryJob['source'].
type JobSource string

const (
	JobSourceUI       JobSource = "ui"
	JobSourceCLI      JobSource = "cli"
	JobSourceMCP      JobSource = "mcp"
	JobSourceSchedule JobSource = "schedule"
	JobSourceWebhook  JobSource = "webhook"
	JobSourceSweep    JobSource = "sweep"
)

// FactoryJobStageRun matches shared/types.ts FactoryJobStageRun.
type FactoryJobStageRun struct {
	StageID            string    `json:"stageId"`
	StageName          string    `json:"stageName"`
	StageIndex         int       `json:"stageIndex"`
	Status             JobStatus `json:"status"`
	ThreadID           *string   `json:"threadId"`
	ThreadLink         *string   `json:"threadLink"`
	ProviderInstanceID *string   `json:"providerInstanceId"`
	Model              *string   `json:"model"`
	StartedAt          *string   `json:"startedAt"`
	CompletedAt        *string   `json:"completedAt"`
	OutputSummary      *string   `json:"outputSummary"`
	StructuredOutput   any       `json:"structuredOutput"`
	Error              *string   `json:"error"`
}

// FactoryJob matches shared/types.ts FactoryJob.
type FactoryJob struct {
	ID                 string               `json:"id"`
	Title              string               `json:"title"`
	RepoID             *string              `json:"repoId"`
	RepoName           string               `json:"repoName"`
	RepoPath           *string              `json:"repoPath"`
	BlueprintID        *string              `json:"blueprintId"`
	BlueprintName      *string              `json:"blueprintName"`
	Prompt             string               `json:"prompt"`
	Status             JobStatus            `json:"status"`
	Source             JobSource            `json:"source"`
	SourceRef          *string              `json:"sourceRef"`
	EnvironmentID      *string              `json:"environmentId"`
	WorktreeBase       *string              `json:"worktreeBase"`
	Branch             *string              `json:"branch"`
	ProviderInstanceID *string              `json:"providerInstanceId"`
	Model              *string              `json:"model"`
	ModelOptions       map[string]any       `json:"modelOptions"`
	RuntimeMode        *string              `json:"runtimeMode"`
	CurrentStageIndex  int                  `json:"currentStageIndex"`
	Stages             []FactoryJobStageRun `json:"stages"`
	ThreadID           *string              `json:"threadId"`
	ThreadLink         *string              `json:"threadLink"`
	OutputSummary      *string              `json:"outputSummary"`
	StructuredOutput   any                  `json:"structuredOutput"`
	Error              *string              `json:"error"`
	CreatedAt          string               `json:"createdAt"`
	StartedAt          *string              `json:"startedAt"`
	CompletedAt        *string              `json:"completedAt"`
	UpdatedAt          string               `json:"updatedAt"`
}

// ScheduleTriggerType discriminates ScheduleTrigger variants.
type ScheduleTriggerType string

const (
	TriggerTypeCron      ScheduleTriggerType = "cron"
	TriggerTypeInterval  ScheduleTriggerType = "interval"
	TriggerTypeFixedTime ScheduleTriggerType = "fixed_time"
	TriggerTypeOnce      ScheduleTriggerType = "once"
	TriggerTypeWebhook   ScheduleTriggerType = "webhook"
)

// WebhookFilter matches webhook trigger filter entries in shared/types.ts.
type WebhookFilter struct {
	Path  string `json:"path"`
	Op    string `json:"op"`
	Value any    `json:"value,omitempty"` // string | []string
}

// ScheduleTrigger matches the discriminated union ScheduleTrigger in shared/types.ts.
type ScheduleTrigger struct {
	Type             ScheduleTriggerType `json:"type"`
	Expression       string              `json:"expression,omitempty"`
	Timezone         string              `json:"timezone,omitempty"`
	EveryMs          int64               `json:"everyMs,omitempty"`
	TimeOfDay        string              `json:"timeOfDay,omitempty"`
	Weekdays         []int               `json:"weekdays,omitempty"`
	RunAt            string              `json:"runAt,omitempty"`
	SecretConfigured *bool               `json:"secretConfigured,omitempty"`
	SignatureHeader  string              `json:"signatureHeader,omitempty"`
	Filters          []WebhookFilter     `json:"filters,omitempty"`
}

// ScheduleBackend matches UnifiedSchedule['backend'].
type ScheduleBackend string

const (
	ScheduleBackendFactory ScheduleBackend = "factory"
	ScheduleBackendT3      ScheduleBackend = "t3"
)

// UnifiedSchedule matches shared/types.ts UnifiedSchedule.
type UnifiedSchedule struct {
	ID                 string          `json:"id"`
	Backend            ScheduleBackend `json:"backend"`
	Title              string          `json:"title"`
	Enabled            bool            `json:"enabled"`
	RepoID             *string         `json:"repoId"`
	RepoName           *string         `json:"repoName"`
	RepoPath           *string         `json:"repoPath"`
	BlueprintID        *string         `json:"blueprintId"`
	Prompt             string          `json:"prompt"`
	Trigger            ScheduleTrigger `json:"trigger"`
	WorktreeBase       *string         `json:"worktreeBase"`
	BranchPrefix       *string         `json:"branchPrefix"`
	ProviderInstanceID *string         `json:"providerInstanceId"`
	Model              *string         `json:"model"`
	RuntimeMode        *string         `json:"runtimeMode"`
	EnvironmentID      *string         `json:"environmentId"`
	NextRunAt          *string         `json:"nextRunAt"`
	LastRunAt          *string         `json:"lastRunAt"`
	LastRunStatus      *string         `json:"lastRunStatus"`
	LastJobID          *string         `json:"lastJobId"`
	BoundThreadID      *string         `json:"boundThreadId"`
	WebhookURL         *string         `json:"webhookUrl"`
	CreatedAt          *string         `json:"createdAt"`
	UpdatedAt          *string         `json:"updatedAt"`
}

// EventSeverity matches FactoryEvent['severity'].
type EventSeverity string

const (
	EventSeverityInfo    EventSeverity = "info"
	EventSeveritySuccess EventSeverity = "success"
	EventSeverityWarn    EventSeverity = "warn"
	EventSeverityError   EventSeverity = "error"
)

// FactoryEvent matches shared/types.ts FactoryEvent.
type FactoryEvent struct {
	ID         int64         `json:"id"`
	Type       string        `json:"type"`
	Severity   EventSeverity `json:"severity"`
	Title      string        `json:"title"`
	Detail     *string       `json:"detail"`
	JobID      *string       `json:"jobId"`
	ScheduleID *string       `json:"scheduleId"`
	ThreadID   *string       `json:"threadId"`
	RepoName   *string       `json:"repoName"`
	CreatedAt  string        `json:"createdAt"`
}

// APIKeyRole matches FactoryApiKeySummary['role'].
type APIKeyRole string

const (
	APIKeyRoleAdmin    APIKeyRole = "admin"
	APIKeyRoleOperator APIKeyRole = "operator"
	APIKeyRoleReader   APIKeyRole = "reader"
)

// IsValid reports whether r is a supported API key role.
func (r APIKeyRole) IsValid() bool {
	return r == APIKeyRoleAdmin || r == APIKeyRoleOperator || r == APIKeyRoleReader
}

// FactoryAPIKeySummary matches shared/types.ts FactoryApiKeySummary.
type FactoryAPIKeySummary struct {
	ID         string     `json:"id"`
	Label      string     `json:"label"`
	Prefix     string     `json:"prefix"`
	Role       APIKeyRole `json:"role"`
	CreatedAt  string     `json:"createdAt"`
	LastUsedAt *string    `json:"lastUsedAt"`
	RevokedAt  *string    `json:"revokedAt"`
}

// ProviderModelOption matches ProviderModelInfo['options'] elements in shared/types.ts.
type ProviderModelOption struct {
	ID      string `json:"id"`
	Values  []any  `json:"values,omitempty"`
	Default any    `json:"default,omitempty"`
}

// ProviderModelInfo matches shared/types.ts ProviderModelInfo.
type ProviderModelInfo struct {
	ID       string                `json:"id"`
	Label    string                `json:"label,omitempty"`
	Favorite *bool                 `json:"favorite,omitempty"`
	Options  []ProviderModelOption `json:"options,omitempty"`
}

// ProviderCapabilitySummary matches shared/types.ts ProviderCapabilitySummary.
type ProviderCapabilitySummary struct {
	ProviderInstanceID string              `json:"providerInstanceId"`
	DriverKind         string              `json:"driverKind"`
	DisplayName        string              `json:"displayName"`
	Models             []ProviderModelInfo `json:"models"`
	CanRunChildTask    bool                `json:"canRunChildTask"`
	Constraints        []string            `json:"constraints"`
}

// LinkedEnvironmentSummary matches shared/types.ts LinkedEnvironmentSummary.
type LinkedEnvironmentSummary struct {
	EnvironmentID string  `json:"environmentId"`
	Label         string  `json:"label"`
	Status        string  `json:"status"`
	Access        *string `json:"access"`
	ExpiresAt     *string `json:"expiresAt"`
	URL           *string `json:"url,omitempty"`
	LastError     *string `json:"lastError,omitempty"`
}

// WorkflowRunSummary matches shared/types.ts WorkflowRunSummary.
type WorkflowRunSummary struct {
	ID        string         `json:"id"`
	Workflow  string         `json:"workflow"`
	Key       *string        `json:"key,omitempty"`
	Status    string         `json:"status"`
	CreatedAt *string        `json:"createdAt,omitempty"`
	UpdatedAt *string        `json:"updatedAt,omitempty"`
	Subject   *string        `json:"subject,omitempty"`
	Tags      []string       `json:"tags,omitempty"`
	Raw       map[string]any `json:"raw,omitempty"`
}

// FactoryConfigSummary matches shared/types.ts FactoryConfigSummary.
type FactoryConfigSummary struct {
	T3BaseURL                   string `json:"t3BaseUrl"`
	FactoryBaseURL              string `json:"factoryBaseUrl"`
	MaxConcurrency              int    `json:"maxConcurrency"`
	SerializePerRepo            bool   `json:"serializePerRepo"`
	PollIntervalMs              int    `json:"pollIntervalMs"`
	RequireAuth                 bool   `json:"requireAuth"`
	AllowLocalhostUIWithoutAuth bool   `json:"allowLocalhostUiWithoutAuth"`
	HasAPIKeys                  bool   `json:"hasApiKeys"`
}

// FactoryOverviewCounts matches FactoryOverview['counts'] in shared/types.ts.
type FactoryOverviewCounts struct {
	ActiveJobs              int `json:"activeJobs"`
	QueuedJobs              int `json:"queuedJobs"`
	WaitingJobs             int `json:"waitingJobs"`
	FailedJobs24h           int `json:"failedJobs24h"`
	SucceededJobs24h        int `json:"succeededJobs24h"`
	ActiveT3Threads         int `json:"activeT3Threads"`
	WaitingT3Threads        int `json:"waitingT3Threads"`
	TotalT3Threads          int `json:"totalT3Threads"`
	ReposCount              int `json:"reposCount"`
	EnabledSchedulesCount   int `json:"enabledSchedulesCount"`
	LinkedEnvironmentsCount int `json:"linkedEnvironmentsCount"`
}

// FactoryOverview matches shared/types.ts FactoryOverview.
type FactoryOverview struct {
	Connection T3ConnectionStatus    `json:"connection"`
	Config     FactoryConfigSummary  `json:"config"`
	Counts     FactoryOverviewCounts `json:"counts"`
	Jobs       []FactoryJob          `json:"jobs"`
	Threads    []T3ThreadSummary     `json:"threads"`
	Schedules  []UnifiedSchedule     `json:"schedules"`
	Events     []FactoryEvent        `json:"events"`
	Repos      []RepoSummary         `json:"repos"`
}
