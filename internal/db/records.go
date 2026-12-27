package db

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"time"

	"github.com/jusso-dev/t3-software-factory/internal/types"
)

// LocalRepoRecord matches LocalRepoRecord in server/db.ts.
type LocalRepoRecord struct {
	ID                    string  `json:"id"`
	Title                 string  `json:"title"`
	WorkspaceRoot         string  `json:"workspaceRoot"`
	RepositoryDisplayName *string `json:"repositoryDisplayName"`
	RemoteURL             *string `json:"remoteUrl"`
	CreatedAt             string  `json:"createdAt"`
}

// UpsertLocalRepoInput holds fields for UpsertLocalRepo.
type UpsertLocalRepoInput struct {
	ID                    string
	Title                 string
	WorkspaceRoot         string
	RepositoryDisplayName *string
	RemoteURL             *string
}

// SaveBlueprintInput holds fields for SaveBlueprint.
type SaveBlueprintInput struct {
	ID              string
	Name            string
	Description     string
	Category        types.BlueprintCategory
	DefaultWorktree bool
	Stages          []types.BlueprintStage
}

// ListJobsOptions controls filtering and limits for ListJobs.
type ListJobsOptions struct {
	Status []types.JobStatus
	RepoID string
	Limit  int
}

// FactoryScheduleRecord matches FactoryScheduleRecord in server/db.ts.
// WebhookSecret is tagged json:"-" so it cannot accidentally leak in API responses.
type FactoryScheduleRecord struct {
	types.UnifiedSchedule
	WebhookSecret *string `json:"-"`
}

// StripWebhookSecret returns the public UnifiedSchedule view without the secret.
func (r FactoryScheduleRecord) StripWebhookSecret() types.UnifiedSchedule {
	return r.UnifiedSchedule
}

// InsertScheduleInput holds fields for InsertFactorySchedule.
type InsertScheduleInput struct {
	ID                 string
	Title              string
	Enabled            bool
	RepoID             *string
	RepoName           *string
	RepoPath           *string
	BlueprintID        *string
	Prompt             string
	Trigger            types.ScheduleTrigger
	WorktreeBase       *string
	BranchPrefix       *string
	ProviderInstanceID *string
	Model              *string
	RuntimeMode        *string
	EnvironmentID      *string
	NextRunAt          *string
	WebhookSecret      *string
}

// UpdateSchedulePatch specifies fields to update in UpdateFactorySchedule.
// Nullable columns use types.NullableString so callers can distinguish omitted vs explicit NULL.
type UpdateSchedulePatch struct {
	Title              *string
	Enabled            *bool
	Prompt             *string
	BlueprintID        types.NullableString
	Trigger            *types.ScheduleTrigger
	WorktreeBase       types.NullableString
	BranchPrefix       types.NullableString
	ProviderInstanceID types.NullableString
	Model              types.NullableString
	RuntimeMode        types.NullableString
	NextRunAt          types.NullableString
	LastRunAt          types.NullableString
	LastRunStatus      types.NullableString
	LastJobID          types.NullableString
}

// AddEventInput holds fields for AddEvent.
type AddEventInput struct {
	Type       string
	Severity   types.EventSeverity
	Title      string
	Detail     *string
	JobID      *string
	ScheduleID *string
	ThreadID   *string
	RepoName   *string
}

// CreateAPIKeyResult is returned once when an API key is created.
type CreateAPIKeyResult struct {
	Key            types.FactoryAPIKeySummary `json:"key"`
	PlaintextToken string                     `json:"plaintextToken"`
}

// VerifiedAPIKey holds identity details for an authenticated API key.
type VerifiedAPIKey struct {
	ID    string
	Label string
	Role  types.APIKeyRole
}

// PendingOAuthFlow represents an in-flight OAuth 2.1 + PKCE authorization request.
type PendingOAuthFlow struct {
	State              string  `json:"state"`
	CodeVerifier       string  `json:"codeVerifier"`
	T3BaseURL          string  `json:"t3BaseUrl"`
	MCPURL             string  `json:"mcpUrl"`
	RedirectURI        string  `json:"redirectUri"`
	ClientID           string  `json:"clientId"`
	TokenEndpoint      string  `json:"tokenEndpoint"`
	RevocationEndpoint *string `json:"revocationEndpoint,omitempty"`
	CreatedAt          string  `json:"createdAt"`
	ExpiresAt          string  `json:"expiresAt"`
}

// HostRecord stores metadata for a registered T3 Code host.
type HostRecord struct {
	ID        string  `json:"id"`
	Name      string  `json:"name"`
	BaseURL   string  `json:"baseUrl"`
	MCPURL    *string `json:"mcpUrl"`
	AuthMode  *string `json:"authMode"`
	Notes     *string `json:"notes"`
	IsDefault bool    `json:"isDefault"`
	CreatedAt string  `json:"createdAt"`
	UpdatedAt string  `json:"updatedAt"`
}

// UpsertHostInput holds fields for UpsertHost.
type UpsertHostInput struct {
	ID        string
	Name      string
	BaseURL   string
	MCPURL    *string
	AuthMode  *string
	Notes     *string
	IsDefault bool
}

// NewUUID generates a random RFC 4122 version 4 UUID string.
func NewUUID() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		// Fallback should never happen on supported OSes.
		now := time.Now().UnixNano()
		return fmt.Sprintf("%08x-%04x-4%03x-8%03x-%012x",
			uint32(now>>32), uint16(now>>16), uint16(now)&0x0fff, uint16(now>>4)&0x0fff, uint64(now)&0xffffffffffff)
	}
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	var dst [36]byte
	hex.Encode(dst[0:8], b[0:4])
	dst[8] = '-'
	hex.Encode(dst[9:13], b[4:6])
	dst[13] = '-'
	hex.Encode(dst[14:18], b[6:8])
	dst[18] = '-'
	hex.Encode(dst[19:23], b[8:10])
	dst[23] = '-'
	hex.Encode(dst[24:36], b[10:16])
	return string(dst[:])
}

// NewPrefixedID creates an ID like "job_a1b2c3d4e5" matching the TypeScript server's
// `${prefix}_${crypto.randomUUID().slice(0, n)}` format.
func NewPrefixedID(prefix string, n int) string {
	u := NewUUID()
	if n > len(u) {
		n = len(u)
	}
	if n <= 0 {
		n = 8
	}
	return fmt.Sprintf("%s_%s", prefix, u[:n])
}

// NewSecretToken generates a cryptographically random base64url token with prefix
// (e.g. "t3f_..." or "whsec_..."), matching `crypto.randomBytes(numBytes).toString('base64url')`.
func NewSecretToken(prefix string, numBytes int) (string, error) {
	if numBytes <= 0 {
		numBytes = 24
	}
	buf := make([]byte, numBytes)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("generate random token: %w", err)
	}
	return prefix + base64.RawURLEncoding.EncodeToString(buf), nil
}
