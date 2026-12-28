package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"net"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/jusso-dev/t3-software-factory/internal/config"
	"github.com/jusso-dev/t3-software-factory/internal/db"
	"github.com/jusso-dev/t3-software-factory/internal/engine"
	"github.com/jusso-dev/t3-software-factory/internal/eventbus"
	"github.com/jusso-dev/t3-software-factory/internal/mcp"
	"github.com/jusso-dev/t3-software-factory/internal/types"
)

const (
	serviceName = "t3-software-factory"
)

// NewHandler constructs the complete HTTP router for T3 Software Factory, including
// CORS, Auth/RBAC/Loopback middleware, all REST endpoints, SSE event streaming,
// OAuth 2.1 callback HTML, raw-body HMAC webhooks, stateless /mcp, and SPA static fallback.
func NewHandler(
	cfg config.RuntimeConfig,
	store *db.DB,
	bus *eventbus.Bus,
	bridge engine.T3Bridge,
	eng *engine.Engine,
) http.Handler {
	mux := http.NewServeMux()
	mcpHandler := mcp.NewHandler(eng, bridge, store)

	// ---- Health & Status ----

	handleHealth := func(w http.ResponseWriter, r *http.Request) {
		conn, err := bridge.GetConnectionStatus(r.Context(), false)
		if err != nil {
			conn = types.T3ConnectionStatus{Mode: types.T3ModeDisconnected}
		}
		writeJSON(w, http.StatusOK, types.HealthResponse{
			OK:           true,
			Service:      serviceName,
			Version:      config.Version,
			T3Mode:       conn.Mode,
			MCPConnected: conn.MCPConnected,
			CLIAvailable: conn.CLIAvailable,
			TS:           types.NowISO(),
		})
	}
	mux.HandleFunc("GET /health", handleHealth)
	mux.HandleFunc("GET /api/health", handleHealth)

	mux.HandleFunc("GET /api/status", func(w http.ResponseWriter, r *http.Request) {
		refresh := r.URL.Query().Get("refresh") == "1"
		conn, err := bridge.GetConnectionStatus(r.Context(), refresh)
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, types.StatusResponse{
			Connection: conn,
			Config:     eng.GetConfigSummary(),
		})
	})

	mux.HandleFunc("GET /api/overview", func(w http.ResponseWriter, r *http.Request) {
		overview, err := eng.GetOverview(r.Context())
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, overview)
	})

	mux.HandleFunc("PATCH /api/config", func(w http.ResponseWriter, r *http.Request) {
		var body types.ConfigPatchRequest
		if err := decodeJSON(r, &body); err != nil {
			writeDecodeError(w, err)
			return
		}
		updated, err := eng.UpdateConfig(body)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, types.ConfigResponse{Config: updated})
	})

	// ---- Real-Time Server-Sent Events & Event Log ----

	mux.HandleFunc("GET /api/events/stream", func(w http.ResponseWriter, r *http.Request) {
		flusher, ok := w.(http.Flusher)
		if !ok {
			writeError(w, http.StatusInternalServerError, "streaming unsupported")
			return
		}

		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("Connection", "keep-alive")
		w.Header().Set("X-Accel-Buffering", "no")
		w.WriteHeader(http.StatusOK)

		connectedData, _ := json.Marshal(eventbus.HeartbeatData{TS: types.NowISO()})
		_, _ = fmt.Fprintf(w, "event: connected\ndata: %s\n\n", connectedData)
		flusher.Flush()

		if bus == nil {
			<-r.Context().Done()
			return
		}

		ch, unsub := bus.Subscribe()
		defer unsub()

		for {
			select {
			case <-r.Context().Done():
				return
			case pkt, open := <-ch:
				if !open {
					return
				}
				payload, err := json.Marshal(pkt.Data)
				if err != nil {
					continue
				}
				if _, err := fmt.Fprintf(w, "event: %s\ndata: %s\n\n", pkt.Kind, payload); err != nil {
					return
				}
				flusher.Flush()
			}
		}
	})

	mux.HandleFunc("GET /api/events", func(w http.ResponseWriter, r *http.Request) {
		limit := parseClampedIntQuery(r, "limit", 60, 1, 250)
		events, err := store.ListEvents(limit)
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		if events == nil {
			events = []types.FactoryEvent{}
		}
		writeJSON(w, http.StatusOK, types.EventsResponse{Events: events})
	})

	// ---- T3 Code OAuth 2.1 MCP Connection ----

	mux.HandleFunc("POST /api/t3/oauth/start", func(w http.ResponseWriter, r *http.Request) {
		var body types.OAuthStartRequest
		_ = decodeOptionalJSON(r, &body)

		overrideURL := strings.TrimSpace(body.T3BaseURL)
		t3BaseURL := overrideURL
		if t3BaseURL == "" {
			t3BaseURL = bridge.GetT3BaseURL()
		} else {
			bridge.SetT3BaseURL(t3BaseURL)
		}

		callbackBase := requestOrigin(r, eng.FactoryBaseURL())
		if strings.TrimSpace(r.Header.Get("X-Forwarded-Host")) != "" {
			callbackBase = eng.FactoryBaseURL()
		}
		redirectURI := strings.TrimRight(callbackBase, "/") + "/api/t3/oauth/callback"

		flow, err := bridge.StartOAuth(r.Context(), redirectURI, overrideURL)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		eng.RecordEvent(db.AddEventInput{
			Type:     "t3.oauth.started",
			Severity: types.EventSeverityInfo,
			Title:    "Started T3 Code MCP OAuth flow",
			Detail:   types.StrPtr(t3BaseURL),
		})
		writeJSON(w, http.StatusOK, flow)
	})

	mux.HandleFunc("GET /api/t3/oauth/callback", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		oauthErr := q.Get("error")
		oauthErrDesc := q.Get("error_description")
		code := q.Get("code")
		state := q.Get("state")

		if oauthErr != "" {
			msg := oauthErrDesc
			if msg == "" {
				msg = oauthErr
			}
			writeHTML(w, http.StatusBadRequest, oauthResultHTML(false, "T3 Code declined authorization: "+msg))
			return
		}
		if code == "" || state == "" {
			writeHTML(w, http.StatusBadRequest, oauthResultHTML(false, "Missing code or state parameter."))
			return
		}

		stored, err := bridge.CompleteOAuthCallback(r.Context(), code, state)
		if err != nil {
			writeHTML(w, http.StatusBadRequest, oauthResultHTML(false, err.Error()))
			return
		}

		conn, _ := bridge.GetConnectionStatus(r.Context(), false)
		mcpURL := stored.MCPURL
		if mcpURL == "" {
			mcpURL = conn.MCPURL
		}
		eng.RecordEvent(db.AddEventInput{
			Type:     "t3.oauth.connected",
			Severity: types.EventSeveritySuccess,
			Title:    fmt.Sprintf("Connected to T3 Code MCP (%d tools)", conn.MCPToolCount),
			Detail:   types.StrPtr(mcpURL),
		})
		writeHTML(
			w,
			http.StatusOK,
			oauthResultHTML(true, fmt.Sprintf("Connected to %s with %d T3 Code MCP tools.", mcpURL, conn.MCPToolCount)),
		)
	})

	mux.HandleFunc("POST /api/t3/oauth/disconnect", func(w http.ResponseWriter, r *http.Request) {
		if err := bridge.DisconnectOAuth(r.Context()); err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		eng.RecordEvent(db.AddEventInput{
			Type:     "t3.oauth.disconnected",
			Severity: types.EventSeverityWarn,
			Title:    "Disconnected T3 Code MCP OAuth session",
		})
		writeJSON(w, http.StatusOK, struct {
			OK bool `json:"ok"`
		}{OK: true})
	})

	// ---- Repos, Capabilities, Linked Environments ----

	mux.HandleFunc("GET /api/repos", func(w http.ResponseWriter, r *http.Request) {
		repos, err := bridge.ListRepos(r.Context(), r.URL.Query().Get("environmentId"))
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		if repos == nil {
			repos = []types.RepoSummary{}
		}
		writeJSON(w, http.StatusOK, types.ReposResponse{Repos: repos})
	})

	mux.HandleFunc("POST /api/repos", func(w http.ResponseWriter, r *http.Request) {
		var body types.RegisterRepoRequest
		if err := decodeJSON(r, &body); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		if strings.TrimSpace(body.Title) == "" || strings.TrimSpace(body.WorkspaceRoot) == "" {
			writeError(w, http.StatusBadRequest, "title and workspaceRoot are required.")
			return
		}
		repo, err := bridge.RegisterRepo(r.Context(), body)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		eng.RecordEvent(db.AddEventInput{
			Type:     "repo.registered",
			Severity: types.EventSeveritySuccess,
			Title:    fmt.Sprintf("Registered repo %q", repo.Title),
			Detail:   types.StrPtr(repo.WorkspaceRoot),
			RepoName: types.StrPtr(repo.Title),
		})
		writeJSON(w, http.StatusCreated, types.RepoResponse{Repo: repo})
	})

	mux.HandleFunc("POST /api/repos/clone", func(w http.ResponseWriter, r *http.Request) {
		var body types.CloneRepoRequest
		if err := decodeJSON(r, &body); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		if strings.TrimSpace(body.DestinationPath) == "" {
			writeError(w, http.StatusBadRequest, "destinationPath is required.")
			return
		}
		repo, err := bridge.CloneAndRegisterRepo(r.Context(), body)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		eng.RecordEvent(db.AddEventInput{
			Type:     "repo.cloned",
			Severity: types.EventSeveritySuccess,
			Title:    fmt.Sprintf("Cloned & registered repo %q", repo.Title),
			Detail:   types.StrPtr(repo.WorkspaceRoot),
			RepoName: types.StrPtr(repo.Title),
		})
		writeJSON(w, http.StatusCreated, types.RepoResponse{Repo: repo})
	})

	mux.HandleFunc("GET /api/capabilities", func(w http.ResponseWriter, r *http.Request) {
		refresh := r.URL.Query().Get("refresh") == "1"
		caps, err := bridge.GetCapabilities(r.Context(), refresh)
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		envs, envErr := bridge.ListLinkedEnvironments(r.Context())
		if envErr != nil || envs == nil {
			envs = []types.LinkedEnvironmentSummary{}
		}
		if caps.Providers == nil {
			caps.Providers = []types.ProviderCapabilitySummary{}
		}
		if caps.Features == nil {
			caps.Features = map[string]any{}
		}
		caps.Environments = envs
		writeJSON(w, http.StatusOK, caps)
	})

	mux.HandleFunc("GET /api/environments", func(w http.ResponseWriter, r *http.Request) {
		envs, err := bridge.ListLinkedEnvironments(r.Context())
		if err != nil || envs == nil {
			envs = []types.LinkedEnvironmentSummary{}
		}
		writeJSON(w, http.StatusOK, types.EnvironmentsResponse{Environments: envs})
	})

	// ---- Factory Jobs ----

	mux.HandleFunc("GET /api/jobs", func(w http.ResponseWriter, r *http.Request) {
		repo := r.URL.Query().Get("repo")
		limit := parseIntQuery(r, "limit", 100)
		var statuses []types.JobStatus
		if raw := strings.TrimSpace(r.URL.Query().Get("status")); raw != "" {
			for _, part := range strings.Split(raw, ",") {
				if trimmed := strings.TrimSpace(part); trimmed != "" {
					statuses = append(statuses, types.JobStatus(trimmed))
				}
			}
		}
		jobs, err := store.ListJobs(db.ListJobsOptions{
			Status: statuses,
			RepoID: repo,
			Limit:  limit,
		})
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		if jobs == nil {
			jobs = []types.FactoryJob{}
		}
		writeJSON(w, http.StatusOK, types.JobsResponse{Jobs: jobs})
	})

	mux.HandleFunc("POST /api/jobs", func(w http.ResponseWriter, r *http.Request) {
		var body types.DispatchJobRequest
		if err := decodeJSON(r, &body); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		if strings.TrimSpace(body.Prompt) == "" {
			writeError(w, http.StatusBadRequest, "prompt is required.")
			return
		}
		job, err := eng.DispatchJob(r.Context(), body)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, http.StatusCreated, types.JobResponse{Job: job})
	})

	mux.HandleFunc("POST /api/jobs/sweep", func(w http.ResponseWriter, r *http.Request) {
		var body types.SweepReposRequest
		if err := decodeJSON(r, &body); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		if len(body.RepoIDs) == 0 || strings.TrimSpace(body.Prompt) == "" {
			writeError(w, http.StatusBadRequest, "repoIds (non-empty array) and prompt are required.")
			return
		}
		jobs, err := eng.SweepRepos(r.Context(), body)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		if jobs == nil {
			jobs = []types.FactoryJob{}
		}
		writeJSON(w, http.StatusCreated, types.SweepReposResponse{Count: len(jobs), Jobs: jobs})
	})

	mux.HandleFunc("GET /api/jobs/{id}", func(w http.ResponseWriter, r *http.Request) {
		job, err := store.GetJob(r.PathValue("id"))
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		if job == nil {
			writeError(w, http.StatusNotFound, "Job not found.")
			return
		}
		writeJSON(w, http.StatusOK, types.JobResponse{Job: *job})
	})

	mux.HandleFunc("GET /api/jobs/{id}/logs", func(w http.ResponseWriter, r *http.Request) {
		job, err := store.GetJob(r.PathValue("id"))
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		if job == nil {
			writeError(w, http.StatusNotFound, "Job not found.")
			return
		}
		if job.ThreadID == nil || strings.TrimSpace(*job.ThreadID) == "" {
			writeJSON(w, http.StatusOK, struct {
				Job      types.FactoryJob        `json:"job"`
				Thread   *types.T3ThreadSummary  `json:"thread"`
				Messages []types.T3ThreadMessage `json:"messages"`
			}{
				Job:      *job,
				Thread:   nil,
				Messages: []types.T3ThreadMessage{},
			})
			return
		}
		limit := parseIntQuery(r, "limit", 40)
		view := "messages"
		if r.URL.Query().Get("view") == "activity" {
			view = "activity"
		}
		detail, err := bridge.ReadThread(r.Context(), *job.ThreadID, view, limit, types.DerefStr(job.EnvironmentID))
		if err != nil {
			writeError(w, http.StatusBadGateway, err.Error())
			return
		}
		if detail.Messages == nil {
			detail.Messages = []types.T3ThreadMessage{}
		}
		if detail.RecentRuns == nil {
			detail.RecentRuns = []map[string]any{}
		}
		writeJSON(w, http.StatusOK, struct {
			Job        types.FactoryJob         `json:"job"`
			Thread     types.T3ThreadSummary    `json:"thread"`
			Messages   []types.T3ThreadMessage  `json:"messages"`
			RecentRuns []map[string]any         `json:"recentRuns"`
			Source     types.ThreadDetailSource `json:"source"`
		}{
			Job:        *job,
			Thread:     detail.Thread,
			Messages:   detail.Messages,
			RecentRuns: detail.RecentRuns,
			Source:     detail.Source,
		})
	})

	mux.HandleFunc("POST /api/jobs/{id}/send", func(w http.ResponseWriter, r *http.Request) {
		var body types.SendMessageRequest
		if err := decodeJSON(r, &body); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		if strings.TrimSpace(body.Message) == "" {
			writeError(w, http.StatusBadRequest, "message is required.")
			return
		}
		mode := body.Mode
		if mode == "" {
			mode = types.SendModeAuto
		}
		job, err := eng.SendToJob(r.Context(), r.PathValue("id"), body.Message, mode)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, types.JobResponse{Job: job})
	})

	mux.HandleFunc("POST /api/jobs/{id}/cancel", func(w http.ResponseWriter, r *http.Request) {
		var body types.CancelJobRequest
		_ = decodeOptionalJSON(r, &body)
		job, err := eng.CancelJob(r.Context(), r.PathValue("id"), body.Reason)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, types.JobResponse{Job: job})
	})

	mux.HandleFunc("POST /api/jobs/{id}/retry", func(w http.ResponseWriter, r *http.Request) {
		job, err := eng.RetryJob(r.Context(), r.PathValue("id"))
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, http.StatusCreated, types.JobResponse{Job: job})
	})

	// ---- Direct T3 Threads ----

	mux.HandleFunc("GET /api/threads", func(w http.ResponseWriter, r *http.Request) {
		limit := parseIntQuery(r, "limit", 60)
		projectID := r.URL.Query().Get("projectId")
		envID := r.URL.Query().Get("environmentId")
		var statuses []string
		if raw := strings.TrimSpace(r.URL.Query().Get("statuses")); raw != "" {
			for _, part := range strings.Split(raw, ",") {
				if trimmed := strings.TrimSpace(part); trimmed != "" {
					statuses = append(statuses, trimmed)
				}
			}
		}
		threads, total, err := bridge.ListThreads(r.Context(), projectID, statuses, limit, envID)
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		if threads == nil {
			threads = []types.T3ThreadSummary{}
		}
		writeJSON(w, http.StatusOK, types.ThreadsResponse{Threads: threads, Total: total})
	})

	mux.HandleFunc("GET /api/threads/{id}", func(w http.ResponseWriter, r *http.Request) {
		limit := parseIntQuery(r, "limit", 40)
		view := "messages"
		if r.URL.Query().Get("view") == "activity" {
			view = "activity"
		}
		envID := r.URL.Query().Get("environmentId")
		detail, err := bridge.ReadThread(r.Context(), r.PathValue("id"), view, limit, envID)
		if err != nil {
			writeError(w, http.StatusBadGateway, err.Error())
			return
		}
		if detail.Messages == nil {
			detail.Messages = []types.T3ThreadMessage{}
		}
		if detail.RecentRuns == nil {
			detail.RecentRuns = []map[string]any{}
		}
		writeJSON(w, http.StatusOK, detail)
	})

	mux.HandleFunc("POST /api/threads/{id}/send", func(w http.ResponseWriter, r *http.Request) {
		var body types.SendMessageRequest
		if err := decodeJSON(r, &body); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		if strings.TrimSpace(body.Message) == "" {
			writeError(w, http.StatusBadRequest, "message is required.")
			return
		}
		threadID := r.PathValue("id")
		res, err := bridge.SendThreadMessage(r.Context(), threadID, body.Message, body.Mode, body.FreshContext, "")
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		if res == nil {
			res = map[string]any{}
		}
		shortID := threadID
		if len(shortID) > 12 {
			shortID = shortID[:12]
		}
		detailMsg := body.Message
		if len([]rune(detailMsg)) > 160 {
			detailMsg = string([]rune(detailMsg)[:160])
		}
		eng.RecordEvent(db.AddEventInput{
			Type:     "thread.steered",
			Severity: types.EventSeverityInfo,
			Title:    fmt.Sprintf("Messaged thread %s", shortID),
			Detail:   &detailMsg,
			ThreadID: &threadID,
		})
		writeJSON(w, http.StatusOK, struct {
			OK     bool           `json:"ok"`
			Result map[string]any `json:"result"`
		}{OK: true, Result: res})
	})

	mux.HandleFunc("POST /api/threads/{id}/interrupt", func(w http.ResponseWriter, r *http.Request) {
		var body types.InterruptThreadRequest
		_ = decodeOptionalJSON(r, &body)
		threadID := r.PathValue("id")
		res, err := bridge.InterruptThread(r.Context(), threadID, body.Reason, "")
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		if res == nil {
			res = map[string]any{}
		}
		shortID := threadID
		if len(shortID) > 12 {
			shortID = shortID[:12]
		}
		eng.RecordEvent(db.AddEventInput{
			Type:     "thread.interrupted",
			Severity: types.EventSeverityWarn,
			Title:    fmt.Sprintf("Interrupted thread %s", shortID),
			ThreadID: &threadID,
		})
		writeJSON(w, http.StatusOK, struct {
			OK     bool           `json:"ok"`
			Result map[string]any `json:"result"`
		}{OK: true, Result: res})
	})

	mux.HandleFunc("POST /api/threads/{id}/organize", func(w http.ResponseWriter, r *http.Request) {
		var body types.OrganizeThreadRequest
		if err := decodeJSON(r, &body); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		if !isValidOrganizeAction(body.Action) {
			writeError(w, http.StatusBadRequest, fmt.Sprintf("invalid organize action %q", body.Action))
			return
		}
		res, err := bridge.OrganizeThread(r.Context(), r.PathValue("id"), body.Action, "")
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		if res == nil {
			res = map[string]any{}
		}
		writeJSON(w, http.StatusOK, struct {
			OK     bool           `json:"ok"`
			Result map[string]any `json:"result"`
		}{OK: true, Result: res})
	})

	// ---- Schedules & Webhooks ----

	mux.HandleFunc("GET /api/schedules", func(w http.ResponseWriter, r *http.Request) {
		schedules, err := eng.ListUnifiedSchedules(r.Context(), nil)
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		if schedules == nil {
			schedules = []types.UnifiedSchedule{}
		}
		writeJSON(w, http.StatusOK, types.SchedulesResponse{Schedules: schedules})
	})

	mux.HandleFunc("POST /api/schedules", func(w http.ResponseWriter, r *http.Request) {
		var body types.CreateScheduleRequest
		if err := decodeJSON(r, &body); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		if strings.TrimSpace(body.Title) == "" || strings.TrimSpace(body.Prompt) == "" || body.Trigger.Type == "" {
			writeError(w, http.StatusBadRequest, "title, prompt, and trigger are required.")
			return
		}
		if body.Backend == "" {
			body.Backend = types.ScheduleBackendFactory
		}
		created, err := eng.CreateSchedule(r.Context(), body)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, http.StatusCreated, created)
	})

	mux.HandleFunc("PATCH /api/schedules/{id}", func(w http.ResponseWriter, r *http.Request) {
		var body types.UpdateScheduleRequest
		if err := decodeJSON(r, &body); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		backend := resolveBackend(body.Backend, r.URL.Query().Get("backend"))
		updated, err := eng.UpdateSchedule(r.Context(), r.PathValue("id"), backend, body)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		if updated == nil {
			writeError(w, http.StatusNotFound, "Schedule not found.")
			return
		}
		writeJSON(w, http.StatusOK, types.ScheduleResponse{Schedule: *updated})
	})

	mux.HandleFunc("DELETE /api/schedules/{id}", func(w http.ResponseWriter, r *http.Request) {
		backend := resolveBackend("", r.URL.Query().Get("backend"))
		deleted, err := eng.DeleteSchedule(r.Context(), r.PathValue("id"), backend)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, types.DeletedResponse{Deleted: deleted})
	})

	mux.HandleFunc("POST /api/schedules/{id}/trigger", func(w http.ResponseWriter, r *http.Request) {
		var body types.TriggerScheduleRequest
		_ = decodeOptionalJSON(r, &body)
		backend := resolveBackend(body.Backend, r.URL.Query().Get("backend"))
		res, err := eng.TriggerScheduleNow(r.Context(), r.PathValue("id"), backend, "")
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, res)
	})

	mux.HandleFunc("POST /api/webhooks/{id}", func(w http.ResponseWriter, r *http.Request) {
		defer r.Body.Close()
		rawBody, err := io.ReadAll(io.LimitReader(r.Body, maxJSONBodyBytes+1))
		if err != nil {
			writeError(w, http.StatusUnauthorized, err.Error())
			return
		}
		if len(rawBody) > maxJSONBodyBytes {
			writeError(w, http.StatusRequestEntityTooLarge, "Webhook payload too large.")
			return
		}
		sig := r.Header.Get("X-Factory-Signature-256")
		if sig == "" {
			sig = r.Header.Get("X-Hub-Signature-256")
		}
		job, err := eng.HandleIncomingWebhook(r.Context(), r.PathValue("id"), rawBody, sig)
		if err != nil {
			writeError(w, http.StatusUnauthorized, err.Error())
			return
		}
		writeJSON(w, http.StatusAccepted, types.WebhookTriggerResponse{
			OK:     true,
			JobID:  job.ID,
			Status: job.Status,
		})
	})

	// ---- Blueprints ----

	mux.HandleFunc("GET /api/blueprints", func(w http.ResponseWriter, r *http.Request) {
		bps, err := store.ListBlueprints()
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		if bps == nil {
			bps = []types.Blueprint{}
		}
		writeJSON(w, http.StatusOK, types.BlueprintsResponse{Blueprints: bps})
	})

	mux.HandleFunc("POST /api/blueprints", func(w http.ResponseWriter, r *http.Request) {
		var body types.SaveBlueprintRequest
		if err := decodeJSON(r, &body); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		if strings.TrimSpace(body.Name) == "" || len(body.Stages) == 0 {
			writeError(w, http.StatusBadRequest, "name and at least one stage are required.")
			return
		}
		defaultWT := true
		if body.DefaultWorktree != nil {
			defaultWT = *body.DefaultWorktree
		}
		category := body.Category
		if category == "" {
			category = types.BlueprintCategoryCustom
		}
		bp, err := store.SaveBlueprint(db.SaveBlueprintInput{
			ID:              body.ID,
			Name:            strings.TrimSpace(body.Name),
			Description:     strings.TrimSpace(body.Description),
			Category:        category,
			DefaultWorktree: defaultWT,
			Stages:          body.Stages,
		})
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, http.StatusCreated, types.BlueprintResponse{Blueprint: *bp})
	})

	mux.HandleFunc("DELETE /api/blueprints/{id}", func(w http.ResponseWriter, r *http.Request) {
		deleted, err := store.DeleteBlueprint(r.PathValue("id"))
		if err != nil || !deleted {
			writeError(w, http.StatusBadRequest, "Blueprint not found or is built-in.")
			return
		}
		writeJSON(w, http.StatusOK, types.DeletedResponse{Deleted: true})
	})

	// ---- Durable Workflows (T3 CLI) ----

	mux.HandleFunc("GET /api/workflows", func(w http.ResponseWriter, r *http.Request) {
		res, err := bridge.ListWorkflows(r.Context())
		if err != nil {
			writeJSON(w, http.StatusOK, types.WorkflowsResponse{
				Enabled:   false,
				Runs:      []types.WorkflowRunSummary{},
				Questions: []map[string]any{},
				Message:   err.Error(),
			})
			return
		}
		if res.Runs == nil {
			res.Runs = []types.WorkflowRunSummary{}
		}
		if res.Questions == nil {
			res.Questions = []map[string]any{}
		}
		writeJSON(w, http.StatusOK, res)
	})

	mux.HandleFunc("POST /api/workflows/start", func(w http.ResponseWriter, r *http.Request) {
		var body types.StartWorkflowRequest
		if err := decodeJSON(r, &body); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		if strings.TrimSpace(body.Workflow) == "" || strings.TrimSpace(body.Key) == "" {
			writeError(w, http.StatusBadRequest, "workflow and key are required.")
			return
		}
		if body.Input == nil {
			body.Input = map[string]any{}
		}
		result, err := bridge.StartWorkflow(r.Context(), body)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		if result == nil {
			result = map[string]any{}
		}
		writeJSON(w, http.StatusCreated, types.StartWorkflowResponse{Result: result})
	})

	mux.HandleFunc("POST /api/workflows/signal", func(w http.ResponseWriter, r *http.Request) {
		var body types.SignalWorkflowRequest
		if err := decodeJSON(r, &body); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		if strings.TrimSpace(body.RunID) == "" || strings.TrimSpace(body.Wait) == "" {
			writeError(w, http.StatusBadRequest, "runId and wait are required.")
			return
		}
		res, err := bridge.SignalWorkflow(r.Context(), body)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, res)
	})

	// ---- API Keys ----

	mux.HandleFunc("GET /api/keys", func(w http.ResponseWriter, r *http.Request) {
		keys, err := store.ListAPIKeys()
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		if keys == nil {
			keys = []types.FactoryAPIKeySummary{}
		}
		writeJSON(w, http.StatusOK, types.APIKeysResponse{Keys: keys})
	})

	mux.HandleFunc("POST /api/keys", func(w http.ResponseWriter, r *http.Request) {
		var body types.CreateAPIKeyRequest
		if err := decodeOptionalJSON(r, &body); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		label := strings.TrimSpace(body.Label)
		if label == "" {
			label = "Agent API Key"
		}
		role := body.Role
		if role == "" {
			role = types.APIKeyRoleOperator
		}
		created, err := store.CreateAPIKey(label, role)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		detail := fmt.Sprintf("Prefix %s...", created.Key.Prefix)
		eng.RecordEvent(db.AddEventInput{
			Type:     "apikey.created",
			Severity: types.EventSeverityInfo,
			Title:    fmt.Sprintf("Issued API key %q (%s)", created.Key.Label, created.Key.Role),
			Detail:   &detail,
		})
		writeJSON(w, http.StatusCreated, types.CreateAPIKeyResponse{
			Key:            created.Key,
			PlaintextToken: created.PlaintextToken,
		})
	})

	mux.HandleFunc("DELETE /api/keys/{id}", func(w http.ResponseWriter, r *http.Request) {
		revoked, err := store.RevokeAPIKey(r.PathValue("id"))
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, types.RevokeAPIKeyResponse{Revoked: revoked})
	})

	// ---- Stateless Streamable HTTP MCP Endpoint ----

	mux.Handle("/mcp", mcpHandler)

	// ---- SPA Static Assets + Index Fallback (and API 404 Catch-all) ----

	webDistDir := resolveWebDistDir(cfg.WebDistDir)
	mux.Handle("/", spaAndNotFoundHandler(webDistDir))

	return withRecoveryAndSecurityHeaders(withCORSAndAuth(cfg, store, mux))
}

// ListenAndServe initializes startup settings/bootstrap keys, starts the Factory engine
// loops, binds the HTTP server, and shuts down gracefully when ctx is cancelled.
func ListenAndServe(
	ctx context.Context,
	cfg config.RuntimeConfig,
	store *db.DB,
	bus *eventbus.Bus,
	bridge engine.T3Bridge,
	eng *engine.Engine,
) error {
	if ctx == nil {
		ctx = context.Background()
	}

	if cfg.InitialT3BaseURL != nil && strings.TrimSpace(*cfg.InitialT3BaseURL) != "" {
		existing, err := store.GetSetting("t3BaseUrl")
		if err == nil && (existing == nil || strings.TrimSpace(*existing) == "") {
			_ = store.SetSetting("t3BaseUrl", strings.TrimSpace(*cfg.InitialT3BaseURL))
		}
	}

	if strings.TrimSpace(cfg.BootstrapAdminKey) != "" {
		summary, created, err := store.ImportBootstrapAdminKey("bootstrap-admin", cfg.BootstrapAdminKey)
		if err != nil {
			return fmt.Errorf("import bootstrap admin API key: %w", err)
		}
		if created && summary != nil {
			fmt.Printf("Imported bootstrap admin API key (id=%s, prefix=%s...)\n", summary.ID, summary.Prefix)
		}
	} else if cfg.RequireAuth && !cfg.AllowLocalhostUIWithoutAuth {
		res, created, err := store.EnsureBootstrapAdminKey("bootstrap-admin")
		if err != nil {
			return fmt.Errorf("ensure bootstrap admin API key: %w", err)
		}
		if created && res != nil {
			fmt.Printf("Created bootstrap admin API key (id=%s, prefix=%s...): %s\n", res.Key.ID, res.Key.Prefix, res.PlaintextToken)
		}
	}

	addr := net.JoinHostPort(cfg.Host, strconv.Itoa(cfg.Port))
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return fmt.Errorf("listen %s: %w", addr, err)
	}

	boundPort := cfg.Port
	if tcpAddr, ok := ln.Addr().(*net.TCPAddr); ok {
		boundPort = tcpAddr.Port
	}
	if cfg.Port == 0 && strings.HasSuffix(eng.FactoryBaseURL(), ":0") {
		displayHost := cfg.Host
		if displayHost == "" || displayHost == "0.0.0.0" || displayHost == "::" {
			displayHost = "127.0.0.1"
		}
		updatedBase := fmt.Sprintf("http://%s:%d", displayHost, boundPort)
		cfg.FactoryBaseURL = updatedBase
		eng.SetFactoryBaseURL(updatedBase)
	}

	handler := NewHandler(cfg, store, bus, bridge, eng)
	srv := &http.Server{
		Handler:           handler,
		ReadHeaderTimeout: 15 * time.Second,
	}

	eng.Start(ctx)

	displayHost := cfg.Host
	if displayHost == "" || displayHost == "::" || displayHost == "0.0.0.0" {
		displayHost = "127.0.0.1"
	}
	fmt.Printf("T3 Software Factory listening on http://%s:%d\n", displayHost, boundPort)
	fmt.Printf("  Web UI & API: http://%s:%d/\n", displayHost, boundPort)
	fmt.Printf("  Factory MCP:  http://%s:%d/mcp\n", displayHost, boundPort)
	fmt.Printf("  State dir:    %s\n", cfg.FactoryHome)

	errCh := make(chan error, 1)
	go func() {
		errCh <- srv.Serve(ln)
	}()

	select {
	case err := <-errCh:
		eng.Stop()
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	case <-ctx.Done():
		eng.Stop()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutdownCtx)
		err := <-errCh
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			return err
		}
		return nil
	}
}

// ---- Helpers ----

func parseIntQuery(r *http.Request, key string, fallback int) int {
	raw := strings.TrimSpace(r.URL.Query().Get(key))
	if raw == "" {
		return fallback
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n <= 0 {
		return fallback
	}
	return n
}

func parseClampedIntQuery(r *http.Request, key string, fallback, minVal, maxVal int) int {
	raw := strings.TrimSpace(r.URL.Query().Get(key))
	if raw == "" {
		return fallback
	}
	n, err := strconv.Atoi(raw)
	if err != nil {
		return fallback
	}
	if n < minVal {
		return minVal
	}
	if n > maxVal {
		return maxVal
	}
	return n
}

func resolveBackend(bodyBackend types.ScheduleBackend, queryBackend string) types.ScheduleBackend {
	if bodyBackend != "" {
		return bodyBackend
	}
	if queryBackend == string(types.ScheduleBackendT3) {
		return types.ScheduleBackendT3
	}
	return types.ScheduleBackendFactory
}

func isValidOrganizeAction(action types.OrganizeAction) bool {
	switch action {
	case types.OrganizePin,
		types.OrganizeUnpin,
		types.OrganizeSnooze,
		types.OrganizeUnsnooze,
		types.OrganizeSettle,
		types.OrganizeUnsettle,
		types.OrganizeArchive,
		types.OrganizeUnarchive:
		return true
	default:
		return false
	}
}

func requestOrigin(r *http.Request, fallback string) string {
	host := strings.TrimSpace(r.Host)
	if host == "" {
		return strings.TrimRight(fallback, "/")
	}
	scheme := "http"
	if r.TLS != nil || strings.EqualFold(strings.TrimSpace(r.Header.Get("X-Forwarded-Proto")), "https") {
		scheme = "https"
	}
	return fmt.Sprintf("%s://%s", scheme, host)
}

func resolveWebDistDir(explicit string) string {
	// If caller explicitly specified a directory, respect it strictly (so tests can target
	// either a fixture web dir or force the no-web-dir fallback without CWD interference).
	if strings.TrimSpace(explicit) != "" {
		abs, err := filepath.Abs(strings.TrimSpace(explicit))
		if err == nil && isBuiltWebDir(abs) {
			return abs
		}
		return ""
	}

	candidates := make([]string, 0, 10)
	if envDir := strings.TrimSpace(os.Getenv("T3_FACTORY_WEB_DIR")); envDir != "" {
		candidates = append(candidates, envDir)
	}
	if exe, err := os.Executable(); err == nil {
		exeDir := filepath.Dir(exe)
		candidates = append(candidates,
			filepath.Join(exeDir, "dist", "web"),
			filepath.Join(exeDir, "web", "dist"),
			filepath.Join(exeDir, "..", "dist", "web"),
			filepath.Join(exeDir, "..", "web", "dist"),
		)
	}
	if cwd, err := os.Getwd(); err == nil {
		candidates = append(candidates,
			filepath.Join(cwd, "dist", "web"),
			filepath.Join(cwd, "web", "dist"),
		)
	}
	if exe, err := os.Executable(); err == nil {
		exeDir := filepath.Dir(exe)
		candidates = append(candidates, filepath.Join(exeDir, "web"))
	}

	for _, dir := range candidates {
		abs, err := filepath.Abs(dir)
		if err != nil {
			continue
		}
		if isBuiltWebDir(abs) {
			return abs
		}
	}
	return ""
}

// isBuiltWebDir returns true if dir contains index.html and is NOT an unbuilt Vite source root
// (which has src/main.tsx alongside index.html).
func isBuiltWebDir(dir string) bool {
	if !isRegularFile(filepath.Join(dir, "index.html")) {
		return false
	}
	if isRegularFile(filepath.Join(dir, "src", "main.tsx")) {
		return false
	}
	return true
}

func isRegularFile(p string) bool {
	info, err := os.Stat(p)
	return err == nil && info.Mode().IsRegular()
}

func spaAndNotFoundHandler(webDistDir string) http.Handler {
	var rootReal string
	if webDistDir != "" {
		if resolved, err := filepath.EvalSymlinks(webDistDir); err == nil {
			rootReal = resolved
		} else {
			rootReal = webDistDir
		}
	}

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cleaned := cleanURLPath(r.URL.Path)
		if isAPIPath(r.URL.Path, cleaned) || isMCPPath(r.URL.Path, cleaned) {
			writeError(w, http.StatusNotFound, "Not found")
			return
		}

		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			writeError(w, http.StatusNotFound, "Not found")
			return
		}

		if webDistDir == "" {
			if cleaned == "/" {
				w.Header().Set("Content-Type", "text/plain; charset=utf-8")
				w.WriteHeader(http.StatusOK)
				if r.Method == http.MethodGet {
					_, _ = io.WriteString(w, "T3 Software Factory API is running. Build the web UI with `pnpm build` or run `pnpm dev` for Vite dev mode.")
				}
				return
			}
			writeError(w, http.StatusNotFound, "Not found")
			return
		}

		target := filepath.Join(webDistDir, "index.html")
		// Never allow dot-dot segments to resolve outside webDistDir.
		if !containsDotDot(r.URL.Path) && !containsDotDot(r.URL.RawPath) {
			safeRel := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
			if safeRel == "" || safeRel == "." {
				safeRel = "index.html"
			}
			candidate := filepath.Join(webDistDir, filepath.FromSlash(safeRel))
			if isWithinDir(webDistDir, candidate) && isRegularFile(candidate) {
				if realCandidate, err := filepath.EvalSymlinks(candidate); err == nil && isWithinDir(rootReal, realCandidate) {
					target = realCandidate
				}
			}
		}

		data, err := os.ReadFile(target)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "Failed to read web asset.")
			return
		}
		w.Header().Set("Content-Type", contentTypeFor(target))
		w.Header().Set("Cache-Control", cacheControlFor(rootReal, target))
		w.WriteHeader(http.StatusOK)
		if r.Method == http.MethodGet {
			_, _ = w.Write(data)
		}
	})
}

func containsDotDot(p string) bool {
	for _, seg := range strings.Split(p, "/") {
		if seg == ".." {
			return true
		}
	}
	return false
}

func isWithinDir(baseDir, candidate string) bool {
	rel, err := filepath.Rel(baseDir, candidate)
	if err != nil {
		return false
	}
	if rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) {
		return false
	}
	return true
}

func contentTypeFor(filePath string) string {
	switch strings.ToLower(filepath.Ext(filePath)) {
	case ".html":
		return "text/html; charset=utf-8"
	case ".js", ".mjs":
		return "text/javascript; charset=utf-8"
	case ".css":
		return "text/css; charset=utf-8"
	case ".json":
		return "application/json; charset=utf-8"
	case ".svg":
		return "image/svg+xml"
	case ".png":
		return "image/png"
	case ".ico":
		return "image/x-icon"
	case ".woff2":
		return "font/woff2"
	case ".woff":
		return "font/woff"
	default:
		return "application/octet-stream"
	}
}

func writeHTML(w http.ResponseWriter, status int, body string) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	_, _ = io.WriteString(w, body)
}

func cacheControlFor(webDistDir, target string) string {
	ext := strings.ToLower(filepath.Ext(target))
	if ext == ".html" {
		return "no-cache"
	}
	if rel, err := filepath.Rel(webDistDir, target); err == nil {
		slashRel := filepath.ToSlash(rel)
		if strings.HasPrefix(slashRel, "assets/") {
			return "public, max-age=31536000, immutable"
		}
	}
	return "public, max-age=3600"
}

func oauthResultHTML(ok bool, message string) string {
	title := "Connection Failed"
	heading := "T3 Code OAuth Error"
	badgeLabel := "ERROR"
	badgeClass := "badge-err"
	redirectScript := ""
	if ok {
		title = "T3 Code Connected"
		heading = "T3 Code MCP Connected"
		badgeLabel = "CONNECTED"
		badgeClass = "badge-ok"
		redirectScript = `<script>setTimeout(() => { window.location.href = "/?view=connect"; }, 1200);</script>`
	}
	escaped := html.EscapeString(message)
	return fmt.Sprintf(`<!doctype html>
<html lang="en">
<head>
  <meta charset="utf-8" />
  <meta name="viewport" content="width=device-width, initial-scale=1.0" />
  <title>%s · T3 Software Factory</title>
  <style>
    :root {
      --bg: oklch(0.978 0.003 255);
      --card: oklch(0.998 0.001 255);
      --rule: oklch(0.885 0.008 255);
      --ink: oklch(0.185 0.015 255);
      --ink2: oklch(0.44 0.013 255);
      --accent: oklch(0.51 0.175 258);
      --accent-hover: oklch(0.45 0.178 258);
      --ok: oklch(0.44 0.135 154);
      --ok-bg: oklch(0.952 0.026 154);
      --err: oklch(0.49 0.19 25);
      --err-bg: oklch(0.958 0.028 24);
    }
    @media (prefers-color-scheme: dark) {
      :root {
        --bg: oklch(0.135 0.01 255);
        --card: oklch(0.172 0.011 255);
        --rule: oklch(0.275 0.014 255);
        --ink: oklch(0.945 0.004 255);
        --ink2: oklch(0.72 0.01 255);
        --accent: oklch(0.68 0.155 252);
        --accent-hover: oklch(0.74 0.145 252);
        --ok: oklch(0.73 0.145 154);
        --ok-bg: oklch(0.24 0.042 154);
        --err: oklch(0.72 0.175 25);
        --err-bg: oklch(0.25 0.05 24);
      }
    }
    body { font-family: "IBM Plex Sans", ui-sans-serif, system-ui, sans-serif; background: var(--bg); color: var(--ink); display: grid; place-items: center; min-height: 100vh; margin: 0; padding: 16px; }
    .card { width: 100%%; max-width: 460px; background: var(--card); border: 1px solid var(--rule); border-radius: 10px; padding: 28px; box-sizing: border-box; }
    .head { display: flex; align-items: center; justify-content: space-between; margin-bottom: 16px; }
    .badge { font-family: ui-monospace, SFMono-Regular, Menlo, monospace; font-size: 11px; font-weight: 600; letter-spacing: 0.06em; padding: 3px 8px; border-radius: 999px; }
    .badge-ok { color: var(--ok); background: var(--ok-bg); }
    .badge-err { color: var(--err); background: var(--err-bg); }
    h1 { font-size: 18px; font-weight: 600; margin: 0 0 8px; letter-spacing: -0.02em; }
    p { font-size: 14px; color: var(--ink2); line-height: 1.55; margin: 0 0 22px; overflow-wrap: anywhere; }
    a { display: inline-flex; align-items: center; background: var(--accent); color: #fff; text-decoration: none; padding: 9px 16px; border-radius: 6px; font-size: 13px; font-weight: 600; }
    a:hover { background: var(--accent-hover); }
  </style>
</head>
<body>
  <div class="card">
    <div class="head">
      <svg width="28" height="28" viewBox="0 0 64 64" fill="none" aria-hidden="true">
        <rect x="2" y="2" width="60" height="60" rx="14" fill="#101622" stroke="#2A364B" stroke-width="2" />
        <path d="M14 17.5C14 16.67 14.67 16 15.5 16H36.5C37.33 16 38 16.67 38 17.5V21C38 21.83 37.33 22.5 36.5 22.5H29.5V46.5C29.5 47.33 28.83 48 28 48H24C23.17 48 22.5 47.33 22.5 46.5V22.5H15.5C14.67 22.5 14 21.83 14 21V17.5Z" fill="#F8FAFC" />
        <rect x="41.5" y="16" width="8.5" height="6.5" rx="1.6" fill="#3B82F6" />
        <rect x="33.5" y="25.5" width="16.5" height="5.5" rx="1.5" fill="#3B82F6" />
        <rect x="33.5" y="34" width="16.5" height="5.5" rx="1.5" fill="#3B82F6" />
        <rect x="33.5" y="42.5" width="16.5" height="5.5" rx="1.5" fill="#3B82F6" />
      </svg>
      <span class="badge %s">%s</span>
    </div>
    <h1>%s</h1>
    <p>%s</p>
    <a href="/?view=connect">Return to Software Factory</a>
  </div>
  %s
</body>
</html>`, title, badgeClass, badgeLabel, heading, escaped, redirectScript)
}
