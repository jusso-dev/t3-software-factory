package db

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	_ "modernc.org/sqlite"

	"github.com/jusso-dev/t3-software-factory/internal/blueprints"
	"github.com/jusso-dev/t3-software-factory/internal/types"
)

var slugNonAlnumRE = regexp.MustCompile(`[^a-z0-9]+`)

const (
	defaultMaxRetainedEvents = 5000
	eventPruneEveryInserts   = 250
)

// DB wraps a pure-Go SQLite database implementing full schema and query parity with server/db.ts.
type DB struct {
	sql          *sql.DB
	mu           sync.Mutex // guards multi-statement atomic operations such as bootstrap key creation
	eventInserts atomic.Int64
}

// Open opens (or creates) the SQLite database at dbPath, enables WAL mode, busy_timeout=5000,
// foreign_keys=ON, runs migrations, and seeds built-in blueprints.
func Open(dbPath string) (*DB, error) {
	if dbPath == "" {
		return nil, fmt.Errorf("dbPath must not be empty")
	}
	if dbPath != ":memory:" && !strings.HasPrefix(dbPath, "file::memory:") {
		if err := os.MkdirAll(filepath.Dir(dbPath), 0o700); err != nil {
			return nil, fmt.Errorf("create db directory: %w", err)
		}
	}

	sqlDB, err := sql.Open("sqlite", dbPath)
	if err != nil {
		return nil, fmt.Errorf("open sqlite %q: %w", dbPath, err)
	}
	// SQLite works best with a single writer connection in database/sql; this also guarantees
	// per-connection PRAGMAs and :memory: databases stay consistent across goroutines.
	sqlDB.SetMaxOpenConns(1)
	sqlDB.SetMaxIdleConns(1)

	for _, pragma := range []string{
		"PRAGMA journal_mode = WAL;",
		"PRAGMA busy_timeout = 5000;",
		"PRAGMA foreign_keys = ON;",
	} {
		if _, err := sqlDB.Exec(pragma); err != nil {
			_ = sqlDB.Close()
			return nil, fmt.Errorf("exec %q: %w", pragma, err)
		}
	}

	d := &DB{sql: sqlDB}
	if err := d.migrate(); err != nil {
		_ = sqlDB.Close()
		return nil, fmt.Errorf("migrate sqlite schema: %w", err)
	}
	if err := d.seedBlueprints(); err != nil {
		_ = sqlDB.Close()
		return nil, fmt.Errorf("seed built-in blueprints: %w", err)
	}
	return d, nil
}

// Close closes the underlying SQLite connection.
func (d *DB) Close() error {
	if d == nil || d.sql == nil {
		return nil
	}
	return d.sql.Close()
}

// SQL returns the underlying *sql.DB handle for diagnostics or custom queries.
func (d *DB) SQL() *sql.DB {
	return d.sql
}

func (d *DB) migrate() error {
	const schema = `
		CREATE TABLE IF NOT EXISTS settings (
			key TEXT PRIMARY KEY,
			value TEXT NOT NULL,
			updated_at TEXT NOT NULL
		);

		CREATE TABLE IF NOT EXISTS local_repos (
			id TEXT PRIMARY KEY,
			title TEXT NOT NULL,
			workspace_root TEXT NOT NULL UNIQUE,
			repository_display_name TEXT,
			remote_url TEXT,
			created_at TEXT NOT NULL
		);

		CREATE TABLE IF NOT EXISTS blueprints (
			id TEXT PRIMARY KEY,
			name TEXT NOT NULL,
			description TEXT NOT NULL,
			category TEXT NOT NULL,
			built_in INTEGER NOT NULL DEFAULT 0,
			default_worktree INTEGER NOT NULL DEFAULT 1,
			stages_json TEXT NOT NULL,
			created_at TEXT NOT NULL,
			updated_at TEXT NOT NULL
		);

		CREATE TABLE IF NOT EXISTS jobs (
			id TEXT PRIMARY KEY,
			title TEXT NOT NULL,
			repo_id TEXT,
			repo_name TEXT NOT NULL,
			repo_path TEXT,
			blueprint_id TEXT,
			blueprint_name TEXT,
			prompt TEXT NOT NULL,
			status TEXT NOT NULL,
			source TEXT NOT NULL,
			source_ref TEXT,
			environment_id TEXT,
			worktree_base TEXT,
			branch TEXT,
			provider_instance_id TEXT,
			model TEXT,
			model_options_json TEXT,
			runtime_mode TEXT,
			current_stage_index INTEGER NOT NULL DEFAULT 0,
			stages_json TEXT NOT NULL,
			thread_id TEXT,
			thread_link TEXT,
			output_summary TEXT,
			structured_output_json TEXT,
			error TEXT,
			created_at TEXT NOT NULL,
			started_at TEXT,
			completed_at TEXT,
			updated_at TEXT NOT NULL
		);

		CREATE INDEX IF NOT EXISTS idx_jobs_status ON jobs(status);
		CREATE INDEX IF NOT EXISTS idx_jobs_created_at ON jobs(created_at DESC);
		CREATE INDEX IF NOT EXISTS idx_jobs_thread_id ON jobs(thread_id);

		CREATE TABLE IF NOT EXISTS schedules (
			id TEXT PRIMARY KEY,
			title TEXT NOT NULL,
			enabled INTEGER NOT NULL DEFAULT 1,
			repo_id TEXT,
			repo_name TEXT,
			repo_path TEXT,
			blueprint_id TEXT,
			prompt TEXT NOT NULL,
			trigger_json TEXT NOT NULL,
			worktree_base TEXT,
			branch_prefix TEXT,
			provider_instance_id TEXT,
			model TEXT,
			runtime_mode TEXT,
			environment_id TEXT,
			next_run_at TEXT,
			last_run_at TEXT,
			last_run_status TEXT,
			last_job_id TEXT,
			webhook_secret TEXT,
			created_at TEXT NOT NULL,
			updated_at TEXT NOT NULL
		);

		CREATE INDEX IF NOT EXISTS idx_schedules_due ON schedules(enabled, next_run_at);

		CREATE TABLE IF NOT EXISTS events (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			type TEXT NOT NULL,
			severity TEXT NOT NULL,
			title TEXT NOT NULL,
			detail TEXT,
			job_id TEXT,
			schedule_id TEXT,
			thread_id TEXT,
			repo_name TEXT,
			created_at TEXT NOT NULL
		);

		CREATE INDEX IF NOT EXISTS idx_events_created_at ON events(id DESC);

		CREATE TABLE IF NOT EXISTS api_keys (
			id TEXT PRIMARY KEY,
			label TEXT NOT NULL,
			prefix TEXT NOT NULL,
			key_hash TEXT NOT NULL UNIQUE,
			role TEXT NOT NULL,
			created_at TEXT NOT NULL,
			last_used_at TEXT,
			revoked_at TEXT
		);

		CREATE TABLE IF NOT EXISTS oauth_state (
			key TEXT PRIMARY KEY,
			data_json TEXT NOT NULL,
			updated_at TEXT NOT NULL
		);

		CREATE TABLE IF NOT EXISTS oauth_pending (
			state TEXT PRIMARY KEY,
			data_json TEXT NOT NULL,
			expires_at TEXT NOT NULL,
			created_at TEXT NOT NULL
		);

		CREATE TABLE IF NOT EXISTS hosts (
			id TEXT PRIMARY KEY,
			name TEXT NOT NULL,
			base_url TEXT NOT NULL UNIQUE,
			mcp_url TEXT,
			auth_mode TEXT,
			notes TEXT,
			is_default INTEGER NOT NULL DEFAULT 0,
			created_at TEXT NOT NULL,
			updated_at TEXT NOT NULL
		);
	`
	_, err := d.sql.Exec(schema)
	return err
}

func (d *DB) seedBlueprints() error {
	now := types.NowISO()
	stmt, err := d.sql.Prepare(`
		INSERT OR IGNORE INTO blueprints
		(id, name, description, category, built_in, default_worktree, stages_json, created_at, updated_at)
		VALUES (?, ?, ?, ?, 1, ?, ?, ?, ?)
	`)
	if err != nil {
		return err
	}
	defer stmt.Close()

	for _, bp := range blueprints.BuiltinBlueprints() {
		stagesJSON, err := json.Marshal(bp.Stages)
		if err != nil {
			return fmt.Errorf("marshal stages for blueprint %q: %w", bp.ID, err)
		}
		if _, err := stmt.Exec(
			bp.ID,
			bp.Name,
			bp.Description,
			string(bp.Category),
			boolToInt(bp.DefaultWorktree),
			string(stagesJSON),
			now,
			now,
		); err != nil {
			return fmt.Errorf("seed blueprint %q: %w", bp.ID, err)
		}
	}
	return nil
}

// ---- Settings ----

func (d *DB) GetSetting(key string) (*string, error) {
	var val string
	err := d.sql.QueryRow(`SELECT value FROM settings WHERE key = ?`, key).Scan(&val)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &val, nil
}

func (d *DB) SetSetting(key, value string) error {
	now := types.NowISO()
	_, err := d.sql.Exec(
		`INSERT INTO settings (key, value, updated_at) VALUES (?, ?, ?)
		 ON CONFLICT(key) DO UPDATE SET value = excluded.value, updated_at = excluded.updated_at`,
		key, value, now,
	)
	return err
}

func (d *DB) DeleteSetting(key string) error {
	_, err := d.sql.Exec(`DELETE FROM settings WHERE key = ?`, key)
	return err
}

func (d *DB) ListSettings() (map[string]string, error) {
	rows, err := d.sql.Query(`SELECT key, value FROM settings ORDER BY key ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make(map[string]string)
	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err != nil {
			return nil, err
		}
		out[k] = v
	}
	return out, rows.Err()
}

// ---- Local Repos ----

func (d *DB) ListLocalRepos() ([]LocalRepoRecord, error) {
	rows, err := d.sql.Query(`
		SELECT id, title, workspace_root, repository_display_name, remote_url, created_at
		FROM local_repos
		ORDER BY title COLLATE NOCASE ASC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]LocalRepoRecord, 0)
	for rows.Next() {
		rec, err := scanLocalRepo(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, rec)
	}
	return out, rows.Err()
}

func (d *DB) GetLocalRepo(idOrPath string) (*LocalRepoRecord, error) {
	row := d.sql.QueryRow(`
		SELECT id, title, workspace_root, repository_display_name, remote_url, created_at
		FROM local_repos
		WHERE id = ? OR workspace_root = ?
		LIMIT 1
	`, idOrPath, idOrPath)
	rec, err := scanLocalRepo(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &rec, nil
}

func (d *DB) UpsertLocalRepo(input UpsertLocalRepoInput) (*LocalRepoRecord, error) {
	d.mu.Lock()
	defer d.mu.Unlock()

	existing, err := d.GetLocalRepo(input.WorkspaceRoot)
	if err != nil {
		return nil, err
	}

	id := input.ID
	now := types.NowISO()
	if existing != nil {
		id = existing.ID
		now = existing.CreatedAt
	} else if strings.TrimSpace(id) == "" {
		id = NewPrefixedID("repo", 8)
	}

	_, err = d.sql.Exec(`
		INSERT INTO local_repos (id, title, workspace_root, repository_display_name, remote_url, created_at)
		VALUES (?, ?, ?, ?, ?, ?)
		ON CONFLICT(workspace_root) DO UPDATE SET
			title = excluded.title,
			repository_display_name = COALESCE(excluded.repository_display_name, local_repos.repository_display_name),
			remote_url = COALESCE(excluded.remote_url, local_repos.remote_url)
	`, id, input.Title, input.WorkspaceRoot, nullableStrArg(input.RepositoryDisplayName), nullableStrArg(input.RemoteURL), now)
	if err != nil {
		return nil, err
	}
	return d.GetLocalRepo(input.WorkspaceRoot)
}

func (d *DB) DeleteLocalRepo(idOrPath string) error {
	_, err := d.sql.Exec(`DELETE FROM local_repos WHERE id = ? OR workspace_root = ?`, idOrPath, idOrPath)
	return err
}

// ---- Blueprints ----

func (d *DB) ListBlueprints() ([]types.Blueprint, error) {
	rows, err := d.sql.Query(`
		SELECT id, name, description, category, built_in, default_worktree, stages_json, created_at, updated_at
		FROM blueprints
		ORDER BY built_in DESC, name COLLATE NOCASE ASC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]types.Blueprint, 0)
	for rows.Next() {
		bp, err := scanBlueprint(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, bp)
	}
	return out, rows.Err()
}

func (d *DB) GetBlueprint(id string) (*types.Blueprint, error) {
	row := d.sql.QueryRow(`
		SELECT id, name, description, category, built_in, default_worktree, stages_json, created_at, updated_at
		FROM blueprints
		WHERE id = ?
	`, id)
	bp, err := scanBlueprint(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &bp, nil
}

func (d *DB) SaveBlueprint(input SaveBlueprintInput) (*types.Blueprint, error) {
	d.mu.Lock()
	defer d.mu.Unlock()

	now := types.NowISO()
	id := strings.TrimSpace(input.ID)
	if id == "" {
		slug := slugNonAlnumRE.ReplaceAllString(strings.ToLower(input.Name), "-")
		slug = strings.Trim(slug, "-")
		if slug != "" {
			id = slug
		} else {
			id = fmt.Sprintf("bp-%s", NewUUID()[:8])
		}
	}

	existing, err := d.GetBlueprint(id)
	if err != nil {
		return nil, err
	}

	builtIn := 0
	createdAt := now
	if existing != nil {
		if existing.BuiltIn {
			builtIn = 1
		}
		createdAt = existing.CreatedAt
	}

	stages := input.Stages
	if stages == nil {
		stages = []types.BlueprintStage{}
	}
	stagesJSON, err := json.Marshal(stages)
	if err != nil {
		return nil, fmt.Errorf("marshal blueprint stages: %w", err)
	}

	category := input.Category
	if category == "" {
		category = types.BlueprintCategoryCustom
	}

	_, err = d.sql.Exec(`
		INSERT INTO blueprints
			(id, name, description, category, built_in, default_worktree, stages_json, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET
			name = excluded.name,
			description = excluded.description,
			category = excluded.category,
			default_worktree = excluded.default_worktree,
			stages_json = excluded.stages_json,
			updated_at = excluded.updated_at
	`, id, input.Name, input.Description, string(category), builtIn, boolToInt(input.DefaultWorktree), string(stagesJSON), createdAt, now)
	if err != nil {
		return nil, err
	}

	return d.GetBlueprint(id)
}

func (d *DB) DeleteBlueprint(id string) (bool, error) {
	d.mu.Lock()
	defer d.mu.Unlock()

	bp, err := d.GetBlueprint(id)
	if err != nil {
		return false, err
	}
	if bp == nil || bp.BuiltIn {
		return false, nil
	}
	res, err := d.sql.Exec(`DELETE FROM blueprints WHERE id = ?`, id)
	if err != nil {
		return false, err
	}
	affected, _ := res.RowsAffected()
	return affected > 0, nil
}

// ---- Jobs & Stages ----

func (d *DB) InsertJob(job *types.FactoryJob) (*types.FactoryJob, error) {
	if job == nil {
		return nil, fmt.Errorf("job must not be nil")
	}
	if job.Stages == nil {
		job.Stages = []types.FactoryJobStageRun{}
	}
	stagesJSON, err := json.Marshal(job.Stages)
	if err != nil {
		return nil, fmt.Errorf("marshal job stages: %w", err)
	}

	var modelOptsJSON any
	if job.ModelOptions != nil {
		raw, err := json.Marshal(job.ModelOptions)
		if err != nil {
			return nil, fmt.Errorf("marshal modelOptions: %w", err)
		}
		modelOptsJSON = string(raw)
	}

	var structuredJSON any
	if job.StructuredOutput != nil {
		raw, err := json.Marshal(job.StructuredOutput)
		if err != nil {
			return nil, fmt.Errorf("marshal structuredOutput: %w", err)
		}
		structuredJSON = string(raw)
	}

	_, err = d.sql.Exec(`
		INSERT INTO jobs (
			id, title, repo_id, repo_name, repo_path, blueprint_id, blueprint_name,
			prompt, status, source, source_ref, environment_id, worktree_base, branch,
			provider_instance_id, model, model_options_json, runtime_mode,
			current_stage_index, stages_json, thread_id, thread_link,
			output_summary, structured_output_json, error,
			created_at, started_at, completed_at, updated_at
		) VALUES (
			?, ?, ?, ?, ?, ?, ?,
			?, ?, ?, ?, ?, ?, ?,
			?, ?, ?, ?,
			?, ?, ?, ?,
			?, ?, ?,
			?, ?, ?, ?
		)
	`,
		job.ID,
		job.Title,
		nullableStrArg(job.RepoID),
		job.RepoName,
		nullableStrArg(job.RepoPath),
		nullableStrArg(job.BlueprintID),
		nullableStrArg(job.BlueprintName),
		job.Prompt,
		string(job.Status),
		string(job.Source),
		nullableStrArg(job.SourceRef),
		nullableStrArg(job.EnvironmentID),
		nullableStrArg(job.WorktreeBase),
		nullableStrArg(job.Branch),
		nullableStrArg(job.ProviderInstanceID),
		nullableStrArg(job.Model),
		modelOptsJSON,
		nullableStrArg(job.RuntimeMode),
		job.CurrentStageIndex,
		string(stagesJSON),
		nullableStrArg(job.ThreadID),
		nullableStrArg(job.ThreadLink),
		nullableStrArg(job.OutputSummary),
		structuredJSON,
		nullableStrArg(job.Error),
		job.CreatedAt,
		nullableStrArg(job.StartedAt),
		nullableStrArg(job.CompletedAt),
		job.UpdatedAt,
	)
	if err != nil {
		return nil, err
	}
	return job, nil
}

func (d *DB) UpdateJob(job *types.FactoryJob) (*types.FactoryJob, error) {
	if job == nil {
		return nil, fmt.Errorf("job must not be nil")
	}
	if job.Stages == nil {
		job.Stages = []types.FactoryJobStageRun{}
	}
	job.UpdatedAt = types.NowISO()

	stagesJSON, err := json.Marshal(job.Stages)
	if err != nil {
		return nil, fmt.Errorf("marshal job stages: %w", err)
	}

	var structuredJSON any
	if job.StructuredOutput != nil {
		raw, err := json.Marshal(job.StructuredOutput)
		if err != nil {
			return nil, fmt.Errorf("marshal structuredOutput: %w", err)
		}
		structuredJSON = string(raw)
	}

	_, err = d.sql.Exec(`
		UPDATE jobs SET
			status = ?, current_stage_index = ?, stages_json = ?,
			thread_id = ?, thread_link = ?, output_summary = ?,
			structured_output_json = ?, error = ?,
			started_at = ?, completed_at = ?, updated_at = ?
		WHERE id = ?
	`,
		string(job.Status),
		job.CurrentStageIndex,
		string(stagesJSON),
		nullableStrArg(job.ThreadID),
		nullableStrArg(job.ThreadLink),
		nullableStrArg(job.OutputSummary),
		structuredJSON,
		nullableStrArg(job.Error),
		nullableStrArg(job.StartedAt),
		nullableStrArg(job.CompletedAt),
		job.UpdatedAt,
		job.ID,
	)
	if err != nil {
		return nil, err
	}
	return job, nil
}

// UpdateJobStage loads a job, mutates the specified stage run, and persists the updated job.
func (d *DB) UpdateJobStage(jobID string, stageIndex int, fn func(*types.FactoryJobStageRun)) (*types.FactoryJob, error) {
	d.mu.Lock()
	defer d.mu.Unlock()

	job, err := d.GetJob(jobID)
	if err != nil {
		return nil, err
	}
	if job == nil {
		return nil, fmt.Errorf("job %q not found", jobID)
	}
	if stageIndex < 0 || stageIndex >= len(job.Stages) {
		return nil, fmt.Errorf("stage index %d out of range [0,%d)", stageIndex, len(job.Stages))
	}
	fn(&job.Stages[stageIndex])
	return d.UpdateJob(job)
}

func (d *DB) GetJob(id string) (*types.FactoryJob, error) {
	row := d.sql.QueryRow(`SELECT `+jobSelectColumns+` FROM jobs WHERE id = ?`, id)
	job, err := scanJob(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &job, nil
}

func (d *DB) ListJobs(opts ListJobsOptions) ([]types.FactoryJob, error) {
	clauses := make([]string, 0, 2)
	args := make([]any, 0, len(opts.Status)+4)

	if len(opts.Status) > 0 {
		placeholders := make([]string, len(opts.Status))
		for i, s := range opts.Status {
			placeholders[i] = "?"
			args = append(args, string(s))
		}
		clauses = append(clauses, "status IN ("+strings.Join(placeholders, ", ")+")")
	}
	if strings.TrimSpace(opts.RepoID) != "" {
		clauses = append(clauses, "(repo_id = ? OR repo_path = ? OR repo_name = ?)")
		args = append(args, opts.RepoID, opts.RepoID, opts.RepoID)
	}

	where := ""
	if len(clauses) > 0 {
		where = "WHERE " + strings.Join(clauses, " AND ")
	}

	limit := opts.Limit
	if limit <= 0 {
		limit = 100
	}
	if limit > 500 {
		limit = 500
	}
	args = append(args, limit)

	rows, err := d.sql.Query(`SELECT `+jobSelectColumns+` FROM jobs `+where+` ORDER BY created_at DESC LIMIT ?`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]types.FactoryJob, 0)
	for rows.Next() {
		job, err := scanJob(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, job)
	}
	return out, rows.Err()
}

// ---- Factory Schedules & Webhooks ----

func (d *DB) ListFactorySchedules(factoryBaseURL string) ([]FactoryScheduleRecord, error) {
	rows, err := d.sql.Query(`SELECT ` + scheduleSelectColumns + ` FROM schedules ORDER BY created_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]FactoryScheduleRecord, 0)
	for rows.Next() {
		rec, err := scanSchedule(rows, factoryBaseURL)
		if err != nil {
			return nil, err
		}
		out = append(out, rec)
	}
	return out, rows.Err()
}

func (d *DB) GetFactorySchedule(id, factoryBaseURL string) (*FactoryScheduleRecord, error) {
	row := d.sql.QueryRow(`SELECT `+scheduleSelectColumns+` FROM schedules WHERE id = ?`, id)
	rec, err := scanSchedule(row, factoryBaseURL)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &rec, nil
}

// ListDueFactorySchedules returns enabled schedules whose next_run_at <= now.
func (d *DB) ListDueFactorySchedules(now time.Time, factoryBaseURL string) ([]FactoryScheduleRecord, error) {
	cutoff := types.FormatISO(now)
	rows, err := d.sql.Query(`
		SELECT `+scheduleSelectColumns+`
		FROM schedules
		WHERE enabled = 1 AND next_run_at IS NOT NULL AND next_run_at <= ?
		ORDER BY next_run_at ASC
	`, cutoff)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]FactoryScheduleRecord, 0)
	for rows.Next() {
		rec, err := scanSchedule(rows, factoryBaseURL)
		if err != nil {
			return nil, err
		}
		if rec.Trigger.Type == types.TriggerTypeWebhook {
			continue
		}
		out = append(out, rec)
	}
	return out, rows.Err()
}

func (d *DB) InsertFactorySchedule(input InsertScheduleInput, factoryBaseURL string) (*FactoryScheduleRecord, error) {
	now := types.NowISO()
	id := strings.TrimSpace(input.ID)
	if id == "" {
		id = NewPrefixedID("sched", 10)
	}
	triggerJSON, err := json.Marshal(input.Trigger)
	if err != nil {
		return nil, fmt.Errorf("marshal schedule trigger: %w", err)
	}

	_, err = d.sql.Exec(`
		INSERT INTO schedules (
			id, title, enabled, repo_id, repo_name, repo_path, blueprint_id,
			prompt, trigger_json, worktree_base, branch_prefix,
			provider_instance_id, model, runtime_mode, environment_id,
			next_run_at, last_run_at, last_run_status, last_job_id,
			webhook_secret, created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, NULL, NULL, NULL, ?, ?, ?)
	`,
		id,
		input.Title,
		boolToInt(input.Enabled),
		nullableStrArg(input.RepoID),
		nullableStrArg(input.RepoName),
		nullableStrArg(input.RepoPath),
		nullableStrArg(input.BlueprintID),
		input.Prompt,
		string(triggerJSON),
		nullableStrArg(input.WorktreeBase),
		nullableStrArg(input.BranchPrefix),
		nullableStrArg(input.ProviderInstanceID),
		nullableStrArg(input.Model),
		nullableStrArg(input.RuntimeMode),
		nullableStrArg(input.EnvironmentID),
		nullableStrArg(input.NextRunAt),
		nullableStrArg(input.WebhookSecret),
		now,
		now,
	)
	if err != nil {
		return nil, err
	}
	return d.GetFactorySchedule(id, factoryBaseURL)
}

func (d *DB) UpdateFactorySchedule(id string, patch UpdateSchedulePatch, factoryBaseURL string) (*FactoryScheduleRecord, error) {
	d.mu.Lock()
	defer d.mu.Unlock()

	existing, err := d.GetFactorySchedule(id, factoryBaseURL)
	if err != nil {
		return nil, err
	}
	if existing == nil {
		return nil, nil
	}

	title := existing.Title
	if patch.Title != nil {
		title = *patch.Title
	}
	enabled := existing.Enabled
	if patch.Enabled != nil {
		enabled = *patch.Enabled
	}
	prompt := existing.Prompt
	if patch.Prompt != nil {
		prompt = *patch.Prompt
	}
	trigger := existing.Trigger
	if patch.Trigger != nil {
		trigger = *patch.Trigger
	}
	triggerJSON, err := json.Marshal(trigger)
	if err != nil {
		return nil, fmt.Errorf("marshal updated trigger: %w", err)
	}

	resolveNullable := func(p types.NullableString, cur *string) *string {
		if p.Set {
			return p.Value
		}
		return cur
	}

	now := types.NowISO()
	_, err = d.sql.Exec(`
		UPDATE schedules SET
			title = ?, enabled = ?, prompt = ?, blueprint_id = ?, trigger_json = ?,
			worktree_base = ?, branch_prefix = ?, provider_instance_id = ?, model = ?,
			runtime_mode = ?, next_run_at = ?, last_run_at = ?, last_run_status = ?,
			last_job_id = ?, updated_at = ?
		WHERE id = ?
	`,
		title,
		boolToInt(enabled),
		prompt,
		nullableStrArg(resolveNullable(patch.BlueprintID, existing.BlueprintID)),
		string(triggerJSON),
		nullableStrArg(resolveNullable(patch.WorktreeBase, existing.WorktreeBase)),
		nullableStrArg(resolveNullable(patch.BranchPrefix, existing.BranchPrefix)),
		nullableStrArg(resolveNullable(patch.ProviderInstanceID, existing.ProviderInstanceID)),
		nullableStrArg(resolveNullable(patch.Model, existing.Model)),
		nullableStrArg(resolveNullable(patch.RuntimeMode, existing.RuntimeMode)),
		nullableStrArg(resolveNullable(patch.NextRunAt, existing.NextRunAt)),
		nullableStrArg(resolveNullable(patch.LastRunAt, existing.LastRunAt)),
		nullableStrArg(resolveNullable(patch.LastRunStatus, existing.LastRunStatus)),
		nullableStrArg(resolveNullable(patch.LastJobID, existing.LastJobID)),
		now,
		id,
	)
	if err != nil {
		return nil, err
	}
	return d.GetFactorySchedule(id, factoryBaseURL)
}

func (d *DB) DeleteFactorySchedule(id string) (bool, error) {
	res, err := d.sql.Exec(`DELETE FROM schedules WHERE id = ?`, id)
	if err != nil {
		return false, err
	}
	affected, _ := res.RowsAffected()
	return affected > 0, nil
}

// ---- Events ----

func (d *DB) AddEvent(input AddEventInput) (*types.FactoryEvent, error) {
	now := types.NowISO()
	severity := input.Severity
	if severity == "" {
		severity = types.EventSeverityInfo
	}
	res, err := d.sql.Exec(`
		INSERT INTO events (type, severity, title, detail, job_id, schedule_id, thread_id, repo_name, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
	`,
		input.Type,
		string(severity),
		input.Title,
		nullableStrArg(input.Detail),
		nullableStrArg(input.JobID),
		nullableStrArg(input.ScheduleID),
		nullableStrArg(input.ThreadID),
		nullableStrArg(input.RepoName),
		now,
	)
	if err != nil {
		return nil, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return nil, err
	}
	if d.eventInserts.Add(1)%eventPruneEveryInserts == 0 {
		_, _ = d.PruneEvents(defaultMaxRetainedEvents)
	}
	return &types.FactoryEvent{
		ID:         id,
		Type:       input.Type,
		Severity:   severity,
		Title:      input.Title,
		Detail:     input.Detail,
		JobID:      input.JobID,
		ScheduleID: input.ScheduleID,
		ThreadID:   input.ThreadID,
		RepoName:   input.RepoName,
		CreatedAt:  now,
	}, nil
}

// PruneEvents deletes older event rows while keeping the newest maxKeep rows.
// Returns the number of deleted rows.
func (d *DB) PruneEvents(maxKeep int) (int64, error) {
	if maxKeep < 1 {
		maxKeep = defaultMaxRetainedEvents
	}
	res, err := d.sql.Exec(`
		DELETE FROM events
		WHERE id NOT IN (
			SELECT id FROM events ORDER BY id DESC LIMIT ?
		)
	`, maxKeep)
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	return n, nil
}

func (d *DB) ListEvents(limit int) ([]types.FactoryEvent, error) {
	if limit <= 0 {
		limit = 60
	}
	if limit > 250 {
		limit = 250
	}
	rows, err := d.sql.Query(`
		SELECT id, type, severity, title, detail, job_id, schedule_id, thread_id, repo_name, created_at
		FROM events
		ORDER BY id DESC
		LIMIT ?
	`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]types.FactoryEvent, 0)
	for rows.Next() {
		var (
			ev                                           types.FactoryEvent
			sev                                          string
			detail, jobID, scheduleID, threadID, repoNam sql.NullString
		)
		if err := rows.Scan(&ev.ID, &ev.Type, &sev, &ev.Title, &detail, &jobID, &scheduleID, &threadID, &repoNam, &ev.CreatedAt); err != nil {
			return nil, err
		}
		ev.Severity = types.EventSeverity(sev)
		ev.Detail = nullStrPtr(detail)
		ev.JobID = nullStrPtr(jobID)
		ev.ScheduleID = nullStrPtr(scheduleID)
		ev.ThreadID = nullStrPtr(threadID)
		ev.RepoName = nullStrPtr(repoNam)
		out = append(out, ev)
	}
	return out, rows.Err()
}

// ---- API Keys & Bootstrap Admin Key ----

func hashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

func (d *DB) CreateAPIKey(label string, role types.APIKeyRole) (*CreateAPIKeyResult, error) {
	if role == "" {
		role = types.APIKeyRoleOperator
	}
	if !role.IsValid() {
		return nil, fmt.Errorf("invalid API key role %q", role)
	}
	if strings.TrimSpace(label) == "" {
		label = "Agent API Key"
	}

	plaintextToken, err := NewSecretToken("t3f_", 24)
	if err != nil {
		return nil, err
	}
	id := NewPrefixedID("key", 8)
	prefix := plaintextToken
	if len(prefix) > 12 {
		prefix = prefix[:12]
	}
	keyHash := hashToken(plaintextToken)
	now := types.NowISO()

	_, err = d.sql.Exec(`
		INSERT INTO api_keys (id, label, prefix, key_hash, role, created_at)
		VALUES (?, ?, ?, ?, ?, ?)
	`, id, label, prefix, keyHash, string(role), now)
	if err != nil {
		return nil, err
	}

	return &CreateAPIKeyResult{
		Key: types.FactoryAPIKeySummary{
			ID:         id,
			Label:      label,
			Prefix:     prefix,
			Role:       role,
			CreatedAt:  now,
			LastUsedAt: nil,
			RevokedAt:  nil,
		},
		PlaintextToken: plaintextToken,
	}, nil
}

// EnsureBootstrapAdminKey creates a first admin API key if and only if no active API keys exist.
// Returns (result, true, nil) if a key was newly generated, or (nil, false, nil) if active keys already exist.
func (d *DB) EnsureBootstrapAdminKey(label string) (*CreateAPIKeyResult, bool, error) {
	d.mu.Lock()
	defer d.mu.Unlock()

	hasActive, err := d.HasActiveAPIKeys()
	if err != nil {
		return nil, false, err
	}
	if hasActive {
		return nil, false, nil
	}
	if strings.TrimSpace(label) == "" {
		label = "bootstrap-admin"
	}
	res, err := d.CreateAPIKey(label, types.APIKeyRoleAdmin)
	if err != nil {
		return nil, false, err
	}
	return res, true, nil
}

// ImportBootstrapAdminKey idempotently ensures a specific operator-provided plaintext token
// exists as an active admin key (useful for T3_FACTORY_BOOTSTRAP_ADMIN_KEY).
func (d *DB) ImportBootstrapAdminKey(label, plaintextToken string) (*types.FactoryAPIKeySummary, bool, error) {
	d.mu.Lock()
	defer d.mu.Unlock()

	token := strings.TrimSpace(plaintextToken)
	if token == "" {
		return nil, false, fmt.Errorf("bootstrap token must not be empty")
	}
	if strings.TrimSpace(label) == "" {
		label = "bootstrap-admin"
	}
	keyHash := hashToken(token)

	var (
		existing types.FactoryAPIKeySummary
		roleStr  string
		lastUsed sql.NullString
		revoked  sql.NullString
	)
	err := d.sql.QueryRow(`
		SELECT id, label, prefix, role, created_at, last_used_at, revoked_at
		FROM api_keys WHERE key_hash = ?
	`, keyHash).Scan(&existing.ID, &existing.Label, &existing.Prefix, &roleStr, &existing.CreatedAt, &lastUsed, &revoked)
	if err == nil {
		existing.Role = types.APIKeyRole(roleStr)
		existing.LastUsedAt = nullStrPtr(lastUsed)
		existing.RevokedAt = nullStrPtr(revoked)
		return &existing, false, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return nil, false, err
	}

	id := NewPrefixedID("key", 8)
	prefix := token
	if len(prefix) > 12 {
		prefix = prefix[:12]
	}
	now := types.NowISO()
	_, err = d.sql.Exec(`
		INSERT INTO api_keys (id, label, prefix, key_hash, role, created_at)
		VALUES (?, ?, ?, ?, ?, ?)
	`, id, label, prefix, keyHash, string(types.APIKeyRoleAdmin), now)
	if err != nil {
		return nil, false, err
	}
	return &types.FactoryAPIKeySummary{
		ID:        id,
		Label:     label,
		Prefix:    prefix,
		Role:      types.APIKeyRoleAdmin,
		CreatedAt: now,
	}, true, nil
}

func (d *DB) ListAPIKeys() ([]types.FactoryAPIKeySummary, error) {
	rows, err := d.sql.Query(`
		SELECT id, label, prefix, role, created_at, last_used_at, revoked_at
		FROM api_keys
		ORDER BY created_at DESC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]types.FactoryAPIKeySummary, 0)
	for rows.Next() {
		var (
			k        types.FactoryAPIKeySummary
			roleStr  string
			lastUsed sql.NullString
			revoked  sql.NullString
		)
		if err := rows.Scan(&k.ID, &k.Label, &k.Prefix, &roleStr, &k.CreatedAt, &lastUsed, &revoked); err != nil {
			return nil, err
		}
		k.Role = types.APIKeyRole(roleStr)
		k.LastUsedAt = nullStrPtr(lastUsed)
		k.RevokedAt = nullStrPtr(revoked)
		out = append(out, k)
	}
	return out, rows.Err()
}

func (d *DB) HasActiveAPIKeys() (bool, error) {
	var cnt int
	if err := d.sql.QueryRow(`SELECT COUNT(*) FROM api_keys WHERE revoked_at IS NULL`).Scan(&cnt); err != nil {
		return false, err
	}
	return cnt > 0, nil
}

func (d *DB) VerifyAPIKey(token string) (*VerifiedAPIKey, error) {
	keyHash := hashToken(token)
	var (
		v       VerifiedAPIKey
		roleStr string
	)
	err := d.sql.QueryRow(`
		SELECT id, label, role
		FROM api_keys
		WHERE key_hash = ? AND revoked_at IS NULL
	`, keyHash).Scan(&v.ID, &v.Label, &roleStr)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	v.Role = types.APIKeyRole(roleStr)
	_, _ = d.sql.Exec(`UPDATE api_keys SET last_used_at = ? WHERE id = ?`, types.NowISO(), v.ID)
	return &v, nil
}

func (d *DB) RevokeAPIKey(id string) (bool, error) {
	res, err := d.sql.Exec(`UPDATE api_keys SET revoked_at = ? WHERE id = ? AND revoked_at IS NULL`, types.NowISO(), id)
	if err != nil {
		return false, err
	}
	affected, _ := res.RowsAffected()
	return affected > 0, nil
}

// ---- OAuth State & Pending Flows ----

func (d *DB) SaveOAuthState(key string, state *types.StoredT3OAuth) error {
	if key == "" {
		key = "default"
	}
	raw, err := json.Marshal(state)
	if err != nil {
		return fmt.Errorf("marshal oauth state: %w", err)
	}
	now := types.NowISO()
	_, err = d.sql.Exec(`
		INSERT INTO oauth_state (key, data_json, updated_at) VALUES (?, ?, ?)
		ON CONFLICT(key) DO UPDATE SET data_json = excluded.data_json, updated_at = excluded.updated_at
	`, key, string(raw), now)
	return err
}

func (d *DB) GetOAuthState(key string) (*types.StoredT3OAuth, error) {
	if key == "" {
		key = "default"
	}
	var raw string
	err := d.sql.QueryRow(`SELECT data_json FROM oauth_state WHERE key = ?`, key).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var state types.StoredT3OAuth
	if err := json.Unmarshal([]byte(raw), &state); err != nil {
		return nil, fmt.Errorf("unmarshal oauth state: %w", err)
	}
	return &state, nil
}

func (d *DB) DeleteOAuthState(key string) error {
	if key == "" {
		key = "default"
	}
	_, err := d.sql.Exec(`DELETE FROM oauth_state WHERE key = ?`, key)
	return err
}

func (d *DB) SavePendingOAuthFlow(flow *PendingOAuthFlow) error {
	if flow == nil || strings.TrimSpace(flow.State) == "" {
		return fmt.Errorf("pending oauth flow state must not be empty")
	}
	now := time.Now().UTC()
	if flow.CreatedAt == "" {
		flow.CreatedAt = types.FormatISO(now)
	}
	if flow.ExpiresAt == "" {
		flow.ExpiresAt = types.FormatISO(now.Add(15 * time.Minute))
	}
	raw, err := json.Marshal(flow)
	if err != nil {
		return fmt.Errorf("marshal pending oauth flow: %w", err)
	}
	// Prune stale flows
	_, _ = d.sql.Exec(`DELETE FROM oauth_pending WHERE expires_at <= ?`, types.FormatISO(now))
	_, err = d.sql.Exec(`
		INSERT INTO oauth_pending (state, data_json, expires_at, created_at)
		VALUES (?, ?, ?, ?)
		ON CONFLICT(state) DO UPDATE SET
			data_json = excluded.data_json,
			expires_at = excluded.expires_at
	`, flow.State, string(raw), flow.ExpiresAt, flow.CreatedAt)
	return err
}

// ConsumePendingOAuthFlow atomically retrieves and deletes a non-expired pending OAuth flow by state.
func (d *DB) ConsumePendingOAuthFlow(state string) (*PendingOAuthFlow, error) {
	d.mu.Lock()
	defer d.mu.Unlock()

	nowISO := types.NowISO()
	_, _ = d.sql.Exec(`DELETE FROM oauth_pending WHERE expires_at <= ?`, nowISO)

	var raw string
	err := d.sql.QueryRow(`SELECT data_json FROM oauth_pending WHERE state = ?`, state).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if _, err := d.sql.Exec(`DELETE FROM oauth_pending WHERE state = ?`, state); err != nil {
		return nil, err
	}
	var flow PendingOAuthFlow
	if err := json.Unmarshal([]byte(raw), &flow); err != nil {
		return nil, fmt.Errorf("unmarshal pending oauth flow: %w", err)
	}
	return &flow, nil
}

// ---- Hosts ----

func (d *DB) ListHosts() ([]HostRecord, error) {
	rows, err := d.sql.Query(`
		SELECT id, name, base_url, mcp_url, auth_mode, notes, is_default, created_at, updated_at
		FROM hosts
		ORDER BY is_default DESC, name COLLATE NOCASE ASC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]HostRecord, 0)
	for rows.Next() {
		rec, err := scanHost(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, rec)
	}
	return out, rows.Err()
}

func (d *DB) GetHost(idOrURL string) (*HostRecord, error) {
	cleaned := strings.TrimRight(strings.TrimSpace(idOrURL), "/")
	row := d.sql.QueryRow(`
		SELECT id, name, base_url, mcp_url, auth_mode, notes, is_default, created_at, updated_at
		FROM hosts
		WHERE id = ? OR base_url = ?
		LIMIT 1
	`, cleaned, cleaned)
	rec, err := scanHost(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &rec, nil
}

func (d *DB) UpsertHost(input UpsertHostInput) (*HostRecord, error) {
	d.mu.Lock()
	defer d.mu.Unlock()

	baseURL := strings.TrimRight(strings.TrimSpace(input.BaseURL), "/")
	if baseURL == "" {
		return nil, fmt.Errorf("host baseUrl is required")
	}

	existing, err := d.GetHost(baseURL)
	if err != nil {
		return nil, err
	}
	now := types.NowISO()
	id := strings.TrimSpace(input.ID)
	createdAt := now
	if existing != nil {
		id = existing.ID
		createdAt = existing.CreatedAt
	} else if id == "" {
		id = NewPrefixedID("host", 8)
	}

	if input.IsDefault {
		if _, err := d.sql.Exec(`UPDATE hosts SET is_default = 0`); err != nil {
			return nil, err
		}
	}

	_, err = d.sql.Exec(`
		INSERT INTO hosts (id, name, base_url, mcp_url, auth_mode, notes, is_default, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(base_url) DO UPDATE SET
			name = excluded.name,
			mcp_url = COALESCE(excluded.mcp_url, hosts.mcp_url),
			auth_mode = COALESCE(excluded.auth_mode, hosts.auth_mode),
			notes = COALESCE(excluded.notes, hosts.notes),
			is_default = excluded.is_default,
			updated_at = excluded.updated_at
	`, id, input.Name, baseURL, nullableStrArg(input.MCPURL), nullableStrArg(input.AuthMode), nullableStrArg(input.Notes), boolToInt(input.IsDefault), createdAt, now)
	if err != nil {
		return nil, err
	}
	return d.GetHost(baseURL)
}

func (d *DB) DeleteHost(id string) (bool, error) {
	res, err := d.sql.Exec(`DELETE FROM hosts WHERE id = ?`, id)
	if err != nil {
		return false, err
	}
	affected, _ := res.RowsAffected()
	return affected > 0, nil
}

// ---- Row Scanners & Helpers ----

type rowScanner interface {
	Scan(dest ...any) error
}

const jobSelectColumns = `
	id, title, repo_id, repo_name, repo_path, blueprint_id, blueprint_name,
	prompt, status, source, source_ref, environment_id, worktree_base, branch,
	provider_instance_id, model, model_options_json, runtime_mode,
	current_stage_index, stages_json, thread_id, thread_link,
	output_summary, structured_output_json, error,
	created_at, started_at, completed_at, updated_at
`

const scheduleSelectColumns = `
	id, title, enabled, repo_id, repo_name, repo_path, blueprint_id,
	prompt, trigger_json, worktree_base, branch_prefix,
	provider_instance_id, model, runtime_mode, environment_id,
	next_run_at, last_run_at, last_run_status, last_job_id,
	webhook_secret, created_at, updated_at
`

func scanLocalRepo(s rowScanner) (LocalRepoRecord, error) {
	var (
		rec       LocalRepoRecord
		dispName  sql.NullString
		remoteURL sql.NullString
	)
	if err := s.Scan(&rec.ID, &rec.Title, &rec.WorkspaceRoot, &dispName, &remoteURL, &rec.CreatedAt); err != nil {
		return rec, err
	}
	rec.RepositoryDisplayName = nullStrPtr(dispName)
	rec.RemoteURL = nullStrPtr(remoteURL)
	return rec, nil
}

func scanBlueprint(s rowScanner) (types.Blueprint, error) {
	var (
		bp         types.Blueprint
		cat        string
		builtIn    int
		defWT      int
		stagesJSON string
	)
	if err := s.Scan(&bp.ID, &bp.Name, &bp.Description, &cat, &builtIn, &defWT, &stagesJSON, &bp.CreatedAt, &bp.UpdatedAt); err != nil {
		return bp, err
	}
	bp.Category = types.BlueprintCategory(cat)
	bp.BuiltIn = builtIn != 0
	bp.DefaultWorktree = defWT != 0
	bp.Stages = []types.BlueprintStage{}
	if err := json.Unmarshal([]byte(stagesJSON), &bp.Stages); err != nil {
		return bp, fmt.Errorf("unmarshal blueprint stages for %q: %w", bp.ID, err)
	}
	if bp.Stages == nil {
		bp.Stages = []types.BlueprintStage{}
	}
	return bp, nil
}

func scanJob(s rowScanner) (types.FactoryJob, error) {
	var (
		j                                                                    types.FactoryJob
		status, source                                                       string
		repoID, repoPath, bpID, bpName, sourceRef, envID, wtBase, branch     sql.NullString
		provID, model, modelOptsJSON, runtimeMode                            sql.NullString
		stagesJSON                                                           string
		threadID, threadLink, outputSummary, structuredJSON, errStr          sql.NullString
		startedAt, completedAt                                               sql.NullString
	)
	err := s.Scan(
		&j.ID, &j.Title, &repoID, &j.RepoName, &repoPath, &bpID, &bpName,
		&j.Prompt, &status, &source, &sourceRef, &envID, &wtBase, &branch,
		&provID, &model, &modelOptsJSON, &runtimeMode,
		&j.CurrentStageIndex, &stagesJSON, &threadID, &threadLink,
		&outputSummary, &structuredJSON, &errStr,
		&j.CreatedAt, &startedAt, &completedAt, &j.UpdatedAt,
	)
	if err != nil {
		return j, err
	}

	j.RepoID = nullStrPtr(repoID)
	j.RepoPath = nullStrPtr(repoPath)
	j.BlueprintID = nullStrPtr(bpID)
	j.BlueprintName = nullStrPtr(bpName)
	j.Status = types.JobStatus(status)
	j.Source = types.JobSource(source)
	j.SourceRef = nullStrPtr(sourceRef)
	j.EnvironmentID = nullStrPtr(envID)
	j.WorktreeBase = nullStrPtr(wtBase)
	j.Branch = nullStrPtr(branch)
	j.ProviderInstanceID = nullStrPtr(provID)
	j.Model = nullStrPtr(model)
	j.RuntimeMode = nullStrPtr(runtimeMode)
	j.ThreadID = nullStrPtr(threadID)
	j.ThreadLink = nullStrPtr(threadLink)
	j.OutputSummary = nullStrPtr(outputSummary)
	j.Error = nullStrPtr(errStr)
	j.StartedAt = nullStrPtr(startedAt)
	j.CompletedAt = nullStrPtr(completedAt)

	if modelOptsJSON.Valid && modelOptsJSON.String != "" {
		var opts map[string]any
		if err := json.Unmarshal([]byte(modelOptsJSON.String), &opts); err != nil {
			return j, fmt.Errorf("unmarshal model_options_json for job %q: %w", j.ID, err)
		}
		j.ModelOptions = opts
	}

	j.Stages = []types.FactoryJobStageRun{}
	if err := json.Unmarshal([]byte(stagesJSON), &j.Stages); err != nil {
		return j, fmt.Errorf("unmarshal stages_json for job %q: %w", j.ID, err)
	}
	if j.Stages == nil {
		j.Stages = []types.FactoryJobStageRun{}
	}

	if structuredJSON.Valid && structuredJSON.String != "" {
		var out any
		if err := json.Unmarshal([]byte(structuredJSON.String), &out); err != nil {
			return j, fmt.Errorf("unmarshal structured_output_json for job %q: %w", j.ID, err)
		}
		j.StructuredOutput = out
	}

	return j, nil
}

func scanSchedule(s rowScanner, factoryBaseURL string) (FactoryScheduleRecord, error) {
	var (
		rec                                                          FactoryScheduleRecord
		enabled                                                      int
		repoID, repoName, repoPath, bpID                             sql.NullString
		triggerJSON                                                  string
		wtBase, branchPrefix, provID, model, runtimeMode, envID      sql.NullString
		nextRunAt, lastRunAt, lastRunStatus, lastJobID, webhookSec   sql.NullString
		createdAt, updatedAt                                         string
	)
	err := s.Scan(
		&rec.ID, &rec.Title, &enabled, &repoID, &repoName, &repoPath, &bpID,
		&rec.Prompt, &triggerJSON, &wtBase, &branchPrefix,
		&provID, &model, &runtimeMode, &envID,
		&nextRunAt, &lastRunAt, &lastRunStatus, &lastJobID,
		&webhookSec, &createdAt, &updatedAt,
	)
	if err != nil {
		return rec, err
	}

	var trigger types.ScheduleTrigger
	if err := json.Unmarshal([]byte(triggerJSON), &trigger); err != nil {
		return rec, fmt.Errorf("unmarshal trigger_json for schedule %q: %w", rec.ID, err)
	}

	webhookSecret := nullStrPtr(webhookSec)
	if trigger.Type == types.TriggerTypeWebhook {
		configured := webhookSecret != nil && *webhookSecret != ""
		trigger.SecretConfigured = types.BoolPtr(configured)
	}

	var webhookURL *string
	if trigger.Type == types.TriggerTypeWebhook && strings.TrimSpace(factoryBaseURL) != "" {
		u := fmt.Sprintf("%s/api/webhooks/%s", strings.TrimRight(factoryBaseURL, "/"), rec.ID)
		webhookURL = &u
	}

	rec.Backend = types.ScheduleBackendFactory
	rec.Enabled = enabled != 0
	rec.RepoID = nullStrPtr(repoID)
	rec.RepoName = nullStrPtr(repoName)
	rec.RepoPath = nullStrPtr(repoPath)
	rec.BlueprintID = nullStrPtr(bpID)
	rec.Trigger = trigger
	rec.WorktreeBase = nullStrPtr(wtBase)
	rec.BranchPrefix = nullStrPtr(branchPrefix)
	rec.ProviderInstanceID = nullStrPtr(provID)
	rec.Model = nullStrPtr(model)
	rec.RuntimeMode = nullStrPtr(runtimeMode)
	rec.EnvironmentID = nullStrPtr(envID)
	rec.NextRunAt = nullStrPtr(nextRunAt)
	rec.LastRunAt = nullStrPtr(lastRunAt)
	rec.LastRunStatus = nullStrPtr(lastRunStatus)
	rec.LastJobID = nullStrPtr(lastJobID)
	rec.BoundThreadID = nil
	rec.WebhookURL = webhookURL
	rec.WebhookSecret = webhookSecret
	rec.CreatedAt = &createdAt
	rec.UpdatedAt = &updatedAt
	return rec, nil
}

func scanHost(s rowScanner) (HostRecord, error) {
	var (
		rec                     HostRecord
		mcpURL, authMode, notes sql.NullString
		isDef                   int
	)
	if err := s.Scan(&rec.ID, &rec.Name, &rec.BaseURL, &mcpURL, &authMode, &notes, &isDef, &rec.CreatedAt, &rec.UpdatedAt); err != nil {
		return rec, err
	}
	rec.MCPURL = nullStrPtr(mcpURL)
	rec.AuthMode = nullStrPtr(authMode)
	rec.Notes = nullStrPtr(notes)
	rec.IsDefault = isDef != 0
	return rec, nil
}

func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

func nullableStrArg(p *string) any {
	if p == nil {
		return nil
	}
	return *p
}

func nullStrPtr(ns sql.NullString) *string {
	if !ns.Valid {
		return nil
	}
	s := ns.String
	return &s
}
