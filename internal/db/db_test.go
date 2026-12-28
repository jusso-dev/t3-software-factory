package db

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jusso-dev/t3-software-factory/internal/types"
)

func openTestDB(t *testing.T) *DB {
	t.Helper()
	dbPath := filepath.Join(t.TempDir(), "factory.db")
	d, err := Open(dbPath)
	if err != nil {
		t.Fatalf("Open(%q): %v", dbPath, err)
	}
	t.Cleanup(func() { _ = d.Close() })
	return d
}

func TestOpenPragmasAndSeedBlueprints(t *testing.T) {
	d := openTestDB(t)

	var journalMode string
	if err := d.SQL().QueryRow(`PRAGMA journal_mode;`).Scan(&journalMode); err != nil {
		t.Fatalf("pragma journal_mode: %v", err)
	}
	if strings.ToLower(journalMode) != "wal" {
		t.Fatalf("expected WAL journal_mode, got %q", journalMode)
	}

	var fk int
	if err := d.SQL().QueryRow(`PRAGMA foreign_keys;`).Scan(&fk); err != nil {
		t.Fatalf("pragma foreign_keys: %v", err)
	}
	if fk != 1 {
		t.Fatalf("expected foreign_keys=1, got %d", fk)
	}

	var busyTimeout int
	if err := d.SQL().QueryRow(`PRAGMA busy_timeout;`).Scan(&busyTimeout); err != nil {
		t.Fatalf("pragma busy_timeout: %v", err)
	}
	if busyTimeout < 5000 {
		t.Fatalf("expected busy_timeout>=5000, got %d", busyTimeout)
	}

	bps, err := d.ListBlueprints()
	if err != nil {
		t.Fatalf("ListBlueprints: %v", err)
	}
	if len(bps) != 5 {
		t.Fatalf("expected 5 built-in blueprints, got %d", len(bps))
	}
	for _, bp := range bps {
		if !bp.BuiltIn {
			t.Errorf("expected seeded blueprint %q to have BuiltIn=true", bp.ID)
		}
	}

	// Built-in blueprint cannot be deleted
	deleted, err := d.DeleteBlueprint("feature-to-pr")
	if err != nil || deleted {
		t.Fatalf("expected built-in blueprint deletion to return false, got deleted=%v err=%v", deleted, err)
	}
}

func TestSettingsAndLocalReposCRUD(t *testing.T) {
	d := openTestDB(t)

	val, err := d.GetSetting("t3BaseUrl")
	if err != nil || val != nil {
		t.Fatalf("expected nil missing setting, got %v %v", val, err)
	}
	if err := d.SetSetting("t3BaseUrl", "http://127.0.0.1:3773"); err != nil {
		t.Fatalf("SetSetting: %v", err)
	}
	if err := d.SetSetting("t3BaseUrl", "http://127.0.0.1:3883"); err != nil {
		t.Fatalf("SetSetting update: %v", err)
	}
	val, err = d.GetSetting("t3BaseUrl")
	if err != nil || val == nil || *val != "http://127.0.0.1:3883" {
		t.Fatalf("unexpected setting value: %v %v", val, err)
	}

	// Local repos upsert preserves ID & coalesces nullable fields
	repo1, err := d.UpsertLocalRepo(UpsertLocalRepoInput{
		Title:                 "Demo Repo",
		WorkspaceRoot:         "/repos/demo",
		RepositoryDisplayName: types.StrPtr("acme/demo"),
		RemoteURL:             types.StrPtr("https://github.com/acme/demo.git"),
	})
	if err != nil {
		t.Fatalf("UpsertLocalRepo: %v", err)
	}
	if !strings.HasPrefix(repo1.ID, "repo_") {
		t.Fatalf("expected repo_ prefix, got %q", repo1.ID)
	}

	repo1Updated, err := d.UpsertLocalRepo(UpsertLocalRepoInput{
		Title:         "Demo Repo Renamed",
		WorkspaceRoot: "/repos/demo",
	})
	if err != nil {
		t.Fatalf("UpsertLocalRepo update: %v", err)
	}
	if repo1Updated.ID != repo1.ID {
		t.Fatalf("expected ID preserved on conflict: %q != %q", repo1Updated.ID, repo1.ID)
	}
	if repo1Updated.Title != "Demo Repo Renamed" {
		t.Fatalf("expected updated title, got %q", repo1Updated.Title)
	}
	if types.DerefStr(repo1Updated.RemoteURL) != "https://github.com/acme/demo.git" {
		t.Fatalf("expected remoteUrl coalesced, got %v", repo1Updated.RemoteURL)
	}

	repos, err := d.ListLocalRepos()
	if err != nil || len(repos) != 1 {
		t.Fatalf("expected 1 local repo, got %d %v", len(repos), err)
	}

	if err := d.DeleteLocalRepo(repo1.ID); err != nil {
		t.Fatalf("DeleteLocalRepo: %v", err)
	}
	repos, _ = d.ListLocalRepos()
	if len(repos) != 0 {
		t.Fatalf("expected 0 repos after delete, got %d", len(repos))
	}
}

func TestCustomBlueprintsCRUD(t *testing.T) {
	d := openTestDB(t)

	saved, err := d.SaveBlueprint(SaveBlueprintInput{
		Name:            "Release Verification!",
		Description:     "Run release checks",
		Category:        types.BlueprintCategoryCustom,
		DefaultWorktree: true,
		Stages: []types.BlueprintStage{
			{
				ID:             "verify",
				Name:           "Verify",
				Description:    "Run checks",
				PromptTemplate: "Check {{repo}}",
				UseWorktree:    types.BoolPtr(true),
			},
		},
	})
	if err != nil {
		t.Fatalf("SaveBlueprint: %v", err)
	}
	if saved.ID != "release-verification" {
		t.Fatalf("expected slug id 'release-verification', got %q", saved.ID)
	}
	if saved.BuiltIn {
		t.Fatalf("expected BuiltIn=false for custom blueprint")
	}

	ok, err := d.DeleteBlueprint(saved.ID)
	if err != nil || !ok {
		t.Fatalf("DeleteBlueprint custom failed: ok=%v err=%v", ok, err)
	}
}

func TestJobsAndStagesCRUD(t *testing.T) {
	d := openTestDB(t)
	now := types.NowISO()
	job := &types.FactoryJob{
		ID:                 NewPrefixedID("job", 10),
		Title:              "Implement feature",
		RepoID:             types.StrPtr("repo_1"),
		RepoName:           "acme/web",
		RepoPath:           types.StrPtr("/repos/web"),
		BlueprintID:        types.StrPtr("feature-to-pr"),
		BlueprintName:      types.StrPtr("Feature to PR"),
		Prompt:             "Add healthcheck",
		Status:             types.JobStatusQueued,
		Source:             types.JobSourceCLI,
		WorktreeBase:       types.StrPtr("main"),
		Branch:             types.StrPtr("factory/abc"),
		ModelOptions:       map[string]any{"thinking": true, "effort": "high"},
		RuntimeMode:        types.StrPtr("full-access"),
		CurrentStageIndex:  0,
		Stages: []types.FactoryJobStageRun{
			{StageID: "implement", StageName: "Implement & Test", StageIndex: 0, Status: types.JobStatusQueued},
			{StageID: "review", StageName: "Independent Review", StageIndex: 1, Status: types.JobStatusQueued},
		},
		CreatedAt: now,
		UpdatedAt: now,
	}

	if _, err := d.InsertJob(job); err != nil {
		t.Fatalf("InsertJob: %v", err)
	}

	got, err := d.GetJob(job.ID)
	if err != nil || got == nil {
		t.Fatalf("GetJob: got=%v err=%v", got, err)
	}
	if len(got.Stages) != 2 || got.ModelOptions["effort"] != "high" {
		t.Fatalf("unexpected job fields: %+v", got)
	}

	// Update via UpdateJobStage + UpdateJob
	updated, err := d.UpdateJobStage(job.ID, 0, func(s *types.FactoryJobStageRun) {
		s.Status = types.JobStatusRunning
		s.ThreadID = types.StrPtr("thr_123")
	})
	if err != nil {
		t.Fatalf("UpdateJobStage: %v", err)
	}
	if updated.Stages[0].Status != types.JobStatusRunning || types.DerefStr(updated.Stages[0].ThreadID) != "thr_123" {
		t.Fatalf("stage update not persisted: %+v", updated.Stages[0])
	}

	updated.Status = types.JobStatusSucceeded
	updated.StructuredOutput = map[string]any{"approved": true}
	if _, err := d.UpdateJob(updated); err != nil {
		t.Fatalf("UpdateJob: %v", err)
	}

	// Filter by status & repo
	list, err := d.ListJobs(ListJobsOptions{
		Status: []types.JobStatus{types.JobStatusSucceeded},
		RepoID: "acme/web",
	})
	if err != nil || len(list) != 1 {
		t.Fatalf("ListJobs filtered: len=%d err=%v", len(list), err)
	}
	if list[0].StructuredOutput == nil {
		t.Fatalf("expected structuredOutput persisted")
	}
}

func TestSchedulesAndWebhooksCRUD(t *testing.T) {
	d := openTestDB(t)
	baseURL := "http://127.0.0.1:4377/"

	secret, err := NewSecretToken("whsec_", 24)
	if err != nil {
		t.Fatal(err)
	}
	wh, err := d.InsertFactorySchedule(InsertScheduleInput{
		ID:            NewPrefixedID("sched", 10),
		Title:         "PR Webhook",
		Enabled:       true,
		RepoName:      types.StrPtr("demo-repo"),
		Prompt:        "Inspect PR",
		Trigger:       types.ScheduleTrigger{Type: types.TriggerTypeWebhook},
		WebhookSecret: &secret,
	}, baseURL)
	if err != nil {
		t.Fatalf("InsertFactorySchedule webhook: %v", err)
	}
	if wh.WebhookSecret == nil || *wh.WebhookSecret != secret {
		t.Fatalf("expected webhook secret persisted")
	}
	if wh.WebhookURL == nil || *wh.WebhookURL != "http://127.0.0.1:4377/api/webhooks/"+wh.ID {
		t.Fatalf("unexpected webhookUrl: %v", wh.WebhookURL)
	}
	if wh.Trigger.SecretConfigured == nil || !*wh.Trigger.SecretConfigured {
		t.Fatalf("expected trigger.secretConfigured=true")
	}

	// Ensure WebhookSecret never marshals into JSON
	raw, err := json.Marshal(wh)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), secret) {
		t.Fatalf("webhookSecret leaked into marshaled JSON: %s", raw)
	}

	// Cron schedule with NextRunAt cleared to NULL on pause
	dueAt := types.FormatISO(time.Now().Add(-time.Minute))
	cronSched, err := d.InsertFactorySchedule(InsertScheduleInput{
		Title:     "Nightly",
		Enabled:   true,
		Prompt:    "Sweep",
		Trigger:   types.ScheduleTrigger{Type: types.TriggerTypeCron, Expression: "0 7 * * *"},
		NextRunAt: &dueAt,
	}, baseURL)
	if err != nil {
		t.Fatalf("InsertFactorySchedule cron: %v", err)
	}

	due, err := d.ListDueFactorySchedules(time.Now(), baseURL)
	if err != nil || len(due) != 1 || due[0].ID != cronSched.ID {
		t.Fatalf("expected 1 due schedule, got %d err=%v", len(due), err)
	}

	paused, err := d.UpdateFactorySchedule(cronSched.ID, UpdateSchedulePatch{
		Enabled:   types.BoolPtr(false),
		NextRunAt: types.SetNullString(),
	}, baseURL)
	if err != nil || paused == nil {
		t.Fatalf("UpdateFactorySchedule pause: %v", err)
	}
	if paused.Enabled || paused.NextRunAt != nil {
		t.Fatalf("expected enabled=false and nextRunAt=nil, got enabled=%v nextRunAt=%v", paused.Enabled, paused.NextRunAt)
	}

	deleted, err := d.DeleteFactorySchedule(cronSched.ID)
	if err != nil || !deleted {
		t.Fatalf("DeleteFactorySchedule failed: %v %v", deleted, err)
	}
}

func TestEventsAPIKeysBootstrapOAuthAndHosts(t *testing.T) {
	d := openTestDB(t)

	// Events
	ev1, err := d.AddEvent(AddEventInput{
		Type:     "job.queued",
		Severity: types.EventSeverityInfo,
		Title:    "First event",
		RepoName: types.StrPtr("demo"),
	})
	if err != nil || ev1.ID <= 0 {
		t.Fatalf("AddEvent: %v %v", ev1, err)
	}
	ev2, _ := d.AddEvent(AddEventInput{Type: "job.succeeded", Severity: types.EventSeveritySuccess, Title: "Second"})
	events, err := d.ListEvents(10)
	if err != nil || len(events) != 2 || events[0].ID != ev2.ID {
		t.Fatalf("expected newest-first events, got %+v err=%v", events, err)
	}

	// Bootstrap admin key & API keys
	hasKeys, err := d.HasActiveAPIKeys()
	if err != nil || hasKeys {
		t.Fatalf("expected no active API keys initially")
	}

	bootRes, created, err := d.EnsureBootstrapAdminKey("initial-admin")
	if err != nil || !created || bootRes == nil {
		t.Fatalf("EnsureBootstrapAdminKey first call: created=%v err=%v", created, err)
	}
	if !strings.HasPrefix(bootRes.PlaintextToken, "t3f_") || bootRes.Key.Role != types.APIKeyRoleAdmin {
		t.Fatalf("unexpected bootstrap key: %+v", bootRes)
	}

	// Second call must be a no-op
	bootRes2, created2, err := d.EnsureBootstrapAdminKey("initial-admin")
	if err != nil || created2 || bootRes2 != nil {
		t.Fatalf("expected second EnsureBootstrapAdminKey to be no-op")
	}

	verified, err := d.VerifyAPIKey(bootRes.PlaintextToken)
	if err != nil || verified == nil || verified.Role != types.APIKeyRoleAdmin {
		t.Fatalf("VerifyAPIKey failed: %+v err=%v", verified, err)
	}

	// ImportBootstrapAdminKey is idempotent
	imp1, impCreated1, err := d.ImportBootstrapAdminKey("env-admin", "t3f_custom_bootstrap_secret_token_123456")
	if err != nil || !impCreated1 || imp1 == nil {
		t.Fatalf("ImportBootstrapAdminKey first: created=%v err=%v", impCreated1, err)
	}
	_, impCreated2, err := d.ImportBootstrapAdminKey("env-admin", "t3f_custom_bootstrap_secret_token_123456")
	if err != nil || impCreated2 {
		t.Fatalf("ImportBootstrapAdminKey second should be idempotent: created=%v err=%v", impCreated2, err)
	}

	// Revoke
	revoked, err := d.RevokeAPIKey(bootRes.Key.ID)
	if err != nil || !revoked {
		t.Fatalf("RevokeAPIKey failed: %v %v", revoked, err)
	}
	verifiedAfter, err := d.VerifyAPIKey(bootRes.PlaintextToken)
	if err != nil || verifiedAfter != nil {
		t.Fatalf("expected revoked key to fail verification, got %+v", verifiedAfter)
	}

	// OAuth state & pending flows
	oauthState := &types.StoredT3OAuth{
		T3BaseURL:     "http://127.0.0.1:3773",
		MCPURL:        "http://127.0.0.1:3773/mcp",
		AccessToken:   "tok_abc",
		TokenType:     "Bearer",
		ClientID:      "client_1",
		TokenEndpoint: "http://127.0.0.1:3773/oauth/token",
		ConnectedAt:   types.NowISO(),
	}
	if err := d.SaveOAuthState("default", oauthState); err != nil {
		t.Fatalf("SaveOAuthState: %v", err)
	}
	gotOAuth, err := d.GetOAuthState("default")
	if err != nil || gotOAuth == nil || gotOAuth.AccessToken != "tok_abc" {
		t.Fatalf("GetOAuthState: %+v err=%v", gotOAuth, err)
	}
	if err := d.DeleteOAuthState("default"); err != nil {
		t.Fatalf("DeleteOAuthState: %v", err)
	}

	if err := d.SavePendingOAuthFlow(&PendingOAuthFlow{
		State:         "st_123",
		CodeVerifier:  "ver_abc",
		T3BaseURL:     "http://127.0.0.1:3773",
		MCPURL:        "http://127.0.0.1:3773/mcp",
		RedirectURI:   "http://127.0.0.1:4377/api/t3/oauth/callback",
		ClientID:      "client_1",
		TokenEndpoint: "http://127.0.0.1:3773/oauth/token",
	}); err != nil {
		t.Fatalf("SavePendingOAuthFlow: %v", err)
	}
	consumed, err := d.ConsumePendingOAuthFlow("st_123")
	if err != nil || consumed == nil || consumed.CodeVerifier != "ver_abc" {
		t.Fatalf("ConsumePendingOAuthFlow: %+v err=%v", consumed, err)
	}
	consumedAgain, err := d.ConsumePendingOAuthFlow("st_123")
	if err != nil || consumedAgain != nil {
		t.Fatalf("expected pending flow consumed once, got %+v err=%v", consumedAgain, err)
	}

	// Hosts
	host, err := d.UpsertHost(UpsertHostInput{
		Name:      "EC2 T3 Host",
		BaseURL:   "http://127.0.0.1:3773/",
		MCPURL:    types.StrPtr("http://127.0.0.1:3773/mcp"),
		IsDefault: true,
	})
	if err != nil || host.BaseURL != "http://127.0.0.1:3773" || !host.IsDefault {
		t.Fatalf("UpsertHost: %+v err=%v", host, err)
	}
	hosts, err := d.ListHosts()
	if err != nil || len(hosts) != 1 {
		t.Fatalf("ListHosts: len=%d err=%v", len(hosts), err)
	}
	hostDel, err := d.DeleteHost(host.ID)
	if err != nil || !hostDel {
		t.Fatalf("DeleteHost: %v %v", hostDel, err)
	}
}

func TestPruneEventsAndIndexes(t *testing.T) {
	d := openTestDB(t)

	// Verify due-schedules and job-thread indexes exist.
	for _, idxName := range []string{"idx_schedules_due", "idx_jobs_thread_id"} {
		var name string
		err := d.SQL().QueryRow(`SELECT name FROM sqlite_master WHERE type = 'index' AND name = ?`, idxName).Scan(&name)
		if err != nil || name != idxName {
			t.Fatalf("expected index %q to exist, got name=%q err=%v", idxName, name, err)
		}
	}

	for i := 0; i < 12; i++ {
		if _, err := d.AddEvent(AddEventInput{
			Type:  "test.event",
			Title: "Event",
		}); err != nil {
			t.Fatalf("AddEvent %d: %v", i, err)
		}
	}

	deleted, err := d.PruneEvents(5)
	if err != nil {
		t.Fatalf("PruneEvents: %v", err)
	}
	if deleted != 7 {
		t.Fatalf("expected 7 pruned rows, got %d", deleted)
	}
	remaining, err := d.ListEvents(50)
	if err != nil {
		t.Fatalf("ListEvents: %v", err)
	}
	if len(remaining) != 5 {
		t.Fatalf("expected 5 retained events, got %d", len(remaining))
	}
}
