package types

import (
	"encoding/json"
	"testing"
)

func TestNullableStringJSON(t *testing.T) {
	type payload struct {
		WorktreeBase NullableString `json:"worktreeBase"`
	}

	// Omitted field
	var omitted payload
	if err := json.Unmarshal([]byte(`{}`), &omitted); err != nil {
		t.Fatalf("unmarshal omitted: %v", err)
	}
	if omitted.WorktreeBase.Set {
		t.Fatalf("expected Set=false for omitted field")
	}

	// Explicit null
	var explicitNull payload
	if err := json.Unmarshal([]byte(`{"worktreeBase": null}`), &explicitNull); err != nil {
		t.Fatalf("unmarshal null: %v", err)
	}
	if !explicitNull.WorktreeBase.Set || explicitNull.WorktreeBase.Value != nil {
		t.Fatalf("expected Set=true, Value=nil, got %+v", explicitNull.WorktreeBase)
	}

	// Explicit string
	var explicitStr payload
	if err := json.Unmarshal([]byte(`{"worktreeBase": "main"}`), &explicitStr); err != nil {
		t.Fatalf("unmarshal string: %v", err)
	}
	if !explicitStr.WorktreeBase.Set || explicitStr.WorktreeBase.Value == nil || *explicitStr.WorktreeBase.Value != "main" {
		t.Fatalf("expected Set=true, Value='main', got %+v", explicitStr.WorktreeBase)
	}

	// Round-trip marshal
	raw, err := json.Marshal(explicitStr)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if string(raw) != `{"worktreeBase":"main"}` {
		t.Fatalf("unexpected marshal: %s", raw)
	}
	rawNull, err := json.Marshal(explicitNull)
	if err != nil {
		t.Fatalf("marshal null: %v", err)
	}
	if string(rawNull) != `{"worktreeBase":null}` {
		t.Fatalf("unexpected marshal null: %s", rawNull)
	}
}

func TestNullableStringOmitZeroMarshal(t *testing.T) {
	// Unset NullableString fields must be omitted when marshaling DTOs with omitzero.
	reqOmitted := DispatchJobRequest{
		Prompt: "Fix tests",
	}
	rawOmitted, err := json.Marshal(reqOmitted)
	if err != nil {
		t.Fatalf("marshal omitted DispatchJobRequest: %v", err)
	}
	if string(rawOmitted) != `{"prompt":"Fix tests"}` {
		t.Fatalf("expected unset worktreeBase omitted, got %s", rawOmitted)
	}

	// Explicit null must serialize as `"worktreeBase":null`.
	reqNull := DispatchJobRequest{
		Prompt:       "Fix tests",
		WorktreeBase: SetNullString(),
	}
	rawNull, err := json.Marshal(reqNull)
	if err != nil {
		t.Fatalf("marshal null DispatchJobRequest: %v", err)
	}
	if string(rawNull) != `{"prompt":"Fix tests","worktreeBase":null}` {
		t.Fatalf("expected explicit null worktreeBase, got %s", rawNull)
	}

	// Explicit string must serialize as `"worktreeBase":"main"`.
	reqStr := DispatchJobRequest{
		Prompt:       "Fix tests",
		WorktreeBase: SetString("main"),
	}
	rawStr, err := json.Marshal(reqStr)
	if err != nil {
		t.Fatalf("marshal string DispatchJobRequest: %v", err)
	}
	if string(rawStr) != `{"prompt":"Fix tests","worktreeBase":"main"}` {
		t.Fatalf("expected string worktreeBase, got %s", rawStr)
	}

	// UpdateScheduleRequest with mixed omitted, explicit null, and string fields.
	patch := UpdateScheduleRequest{
		BlueprintID:  SetNullString(),
		WorktreeBase: SetString("origin/main"),
	}
	rawPatch, err := json.Marshal(patch)
	if err != nil {
		t.Fatalf("marshal UpdateScheduleRequest: %v", err)
	}
	if string(rawPatch) != `{"blueprintId":null,"worktreeBase":"origin/main"}` {
		t.Fatalf("unexpected UpdateScheduleRequest marshal: %s", rawPatch)
	}
}

func TestOverviewJSONFieldParity(t *testing.T) {
	ov := FactoryOverview{
		Connection: T3ConnectionStatus{
			Mode:          T3ModeDisconnected,
			T3BaseURL:     "http://127.0.0.1:3773",
			MCPURL:        "http://127.0.0.1:3773/mcp",
			LastCheckedAt: "2026-12-27T00:00:00.000Z",
		},
		Config: FactoryConfigSummary{
			T3BaseURL:                   "http://127.0.0.1:3773",
			FactoryBaseURL:              "http://127.0.0.1:4377",
			MaxConcurrency:              4,
			SerializePerRepo:            true,
			PollIntervalMs:              5000,
			RequireAuth:                 false,
			AllowLocalhostUIWithoutAuth: true,
			HasAPIKeys:                  false,
		},
		Counts:    FactoryOverviewCounts{},
		Jobs:      []FactoryJob{},
		Threads:   []T3ThreadSummary{},
		Schedules: []UnifiedSchedule{},
		Events:    []FactoryEvent{},
		Repos:     []RepoSummary{},
	}

	raw, err := json.Marshal(ov)
	if err != nil {
		t.Fatalf("marshal overview: %v", err)
	}

	var decoded map[string]any
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatalf("unmarshal map: %v", err)
	}

	// Verify exact camelCase keys expected by React UI (web/src/lib/api.ts & shared/types.ts)
	conn := decoded["connection"].(map[string]any)
	for _, key := range []string{
		"mode", "t3BaseUrl", "mcpUrl", "mcpConnected", "mcpServerName", "mcpExpiresAt",
		"mcpToolCount", "cliAvailable", "cliVersion", "serviceInstalled", "connectEnabled",
		"lanEnabled", "workflowsEnabled", "lastCheckedAt", "lastError",
	} {
		if _, ok := conn[key]; !ok {
			t.Errorf("connection missing key %q", key)
		}
	}

	cfg := decoded["config"].(map[string]any)
	for _, key := range []string{
		"t3BaseUrl", "factoryBaseUrl", "maxConcurrency", "serializePerRepo",
		"pollIntervalMs", "requireAuth", "allowLocalhostUiWithoutAuth", "hasApiKeys",
	} {
		if _, ok := cfg[key]; !ok {
			t.Errorf("config missing key %q", key)
		}
	}

	counts := decoded["counts"].(map[string]any)
	for _, key := range []string{
		"activeJobs", "queuedJobs", "waitingJobs", "failedJobs24h", "succeededJobs24h",
		"activeT3Threads", "waitingT3Threads", "totalT3Threads", "reposCount",
		"enabledSchedulesCount", "linkedEnvironmentsCount",
	} {
		if _, ok := counts[key]; !ok {
			t.Errorf("counts missing key %q", key)
		}
	}

	// Ensure arrays serialize as [] not null
	for _, arrKey := range []string{"jobs", "threads", "schedules", "events", "repos"} {
		if _, ok := decoded[arrKey].([]any); !ok {
			t.Errorf("expected %q to be JSON array, got %T (%v)", arrKey, decoded[arrKey], decoded[arrKey])
		}
	}
}

func TestScheduleTriggerVariantsJSON(t *testing.T) {
	cases := []struct {
		name    string
		trigger ScheduleTrigger
		want    string
	}{
		{
			name:    "cron with timezone",
			trigger: ScheduleTrigger{Type: TriggerTypeCron, Expression: "0 7 * * 1-5", Timezone: "Australia/Sydney"},
			want:    `{"type":"cron","expression":"0 7 * * 1-5","timezone":"Australia/Sydney"}`,
		},
		{
			name:    "interval",
			trigger: ScheduleTrigger{Type: TriggerTypeInterval, EveryMs: 120000},
			want:    `{"type":"interval","everyMs":120000}`,
		},
		{
			name:    "fixed_time with weekdays including Sunday 0",
			trigger: ScheduleTrigger{Type: TriggerTypeFixedTime, TimeOfDay: "07:15", Weekdays: []int{0, 1, 5}},
			want:    `{"type":"fixed_time","timeOfDay":"07:15","weekdays":[0,1,5]}`,
		},
		{
			name:    "once",
			trigger: ScheduleTrigger{Type: TriggerTypeOnce, RunAt: "2027-01-01T00:00:00.000Z"},
			want:    `{"type":"once","runAt":"2027-01-01T00:00:00.000Z"}`,
		},
		{
			name:    "webhook secretConfigured false",
			trigger: ScheduleTrigger{Type: TriggerTypeWebhook, SecretConfigured: BoolPtr(false)},
			want:    `{"type":"webhook","secretConfigured":false}`,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			raw, err := json.Marshal(tc.trigger)
			if err != nil {
				t.Fatalf("marshal: %v", err)
			}
			if string(raw) != tc.want {
				t.Fatalf("got %s, want %s", raw, tc.want)
			}
			var back ScheduleTrigger
			if err := json.Unmarshal(raw, &back); err != nil {
				t.Fatalf("unmarshal: %v", err)
			}
			if back.Type != tc.trigger.Type {
				t.Fatalf("type mismatch: %q != %q", back.Type, tc.trigger.Type)
			}
		})
	}
}
