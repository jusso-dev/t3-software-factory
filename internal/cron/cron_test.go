package cron

import (
	"strings"
	"testing"
	"time"

	"github.com/jusso-dev/t3-software-factory/internal/types"
)

func TestParseCronExpressionAndPresets(t *testing.T) {
	p, err := ParseCronExpression("*/15 0-6,12 1,15 * 1-5")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	for _, m := range []int{0, 15, 30, 45} {
		if !p.Minutes[m] {
			t.Errorf("expected minute %d", m)
		}
	}
	if len(p.Minutes) != 4 {
		t.Errorf("expected 4 minutes, got %d", len(p.Minutes))
	}
	if !p.Hours[0] || !p.Hours[6] || !p.Hours[12] || p.Hours[7] {
		t.Errorf("unexpected hours set: %v", p.Hours)
	}
	if !p.DaysOfMonth[1] || !p.DaysOfMonth[15] || p.DOMWildcard {
		t.Errorf("unexpected dom set: %v", p.DaysOfMonth)
	}
	if p.DOWWildcard || !p.DaysOfWeek[1] || !p.DaysOfWeek[5] || p.DaysOfWeek[0] {
		t.Errorf("unexpected dow set: %v", p.DaysOfWeek)
	}

	// Sunday = 7 normalizes to 0
	sun7, err := ParseCronExpression("0 0 * * 7")
	if err != nil {
		t.Fatalf("sunday=7 error: %v", err)
	}
	if !sun7.DaysOfWeek[0] || len(sun7.DaysOfWeek) != 1 {
		t.Fatalf("expected Sunday 7 normalized to 0, got %v", sun7.DaysOfWeek)
	}

	// Single number with step (e.g. "5/20" => 5, 25, 45)
	stepFrom, err := ParseCronExpression("5/20 * * * *")
	if err != nil {
		t.Fatalf("step from error: %v", err)
	}
	for _, m := range []int{5, 25, 45} {
		if !stepFrom.Minutes[m] {
			t.Errorf("expected minute %d in 5/20", m)
		}
	}
	if len(stepFrom.Minutes) != 3 {
		t.Errorf("expected 3 minutes in 5/20, got %d", len(stepFrom.Minutes))
	}

	// Presets (case-insensitive)
	for _, preset := range []string{"@hourly", "@DAILY", "@weekly", "@monthly"} {
		if err := ValidateCronExpression(preset); err != nil {
			t.Errorf("preset %s failed: %v", preset, err)
		}
	}

	// Invalid expressions
	for _, bad := range []string{
		"",
		"* * *",
		"* * * * * *",
		"60 * * * *",
		"* 24 * * *",
		"* * 0 * *",
		"* * 32 * *",
		"* * * 13 *",
		"* * * * 8",
		"*/0 * * * *",
		"*/-1 * * * *",
		"10-5 * * * *",
		"abc * * * *",
		"1/2/3 * * * *",
	} {
		if err := ValidateCronExpression(bad); err == nil {
			t.Errorf("expected error for invalid cron %q", bad)
		}
	}
}

func TestComputeNextCronDate(t *testing.T) {
	base := time.Date(2026, 12, 27, 6, 30, 0, 0, time.UTC)

	next, err := ComputeNextCronDate("0 7 * * *", base)
	if err != nil || next == nil {
		t.Fatalf("ComputeNextCronDate failed: next=%v err=%v", next, err)
	}
	if next.Hour() != 7 || next.Minute() != 0 || next.Day() != 27 {
		t.Fatalf("unexpected next date: %v", next)
	}

	base2 := time.Date(2026, 12, 27, 6, 2, 0, 0, time.UTC)
	every15, err := ComputeNextCronDate("*/15 * * * *", base2)
	if err != nil || every15 == nil {
		t.Fatalf("every15 failed: %v %v", every15, err)
	}
	if every15.Minute() != 15 || every15.Hour() != 6 {
		t.Fatalf("expected 06:15, got %v", every15)
	}

	// Strictly after base even when base matches exactly
	exactBase := time.Date(2026, 12, 27, 7, 0, 0, 0, time.UTC)
	nextAfterExact, err := ComputeNextCronDate("0 7 * * *", exactBase)
	if err != nil || nextAfterExact == nil {
		t.Fatalf("exactBase failed: %v %v", nextAfterExact, err)
	}
	if nextAfterExact.Day() != 28 || nextAfterExact.Hour() != 7 {
		t.Fatalf("expected next day 07:00, got %v", nextAfterExact)
	}

	// Both DOM and DOW non-wildcard uses OR semantics (standard Vixie cron)
	// 2026-12-27 is Sunday (dow=0); 2026-12-28 is Monday (dow=1)
	orNext, err := ComputeNextCronDate("0 8 15 * 1", base)
	if err != nil || orNext == nil {
		t.Fatalf("DOM||DOW failed: %v %v", orNext, err)
	}
	if orNext.Day() != 28 || orNext.Weekday() != time.Monday {
		t.Fatalf("expected Monday Dec 28, got %v", orNext)
	}
}

func TestComputeNextCronDateTimezone(t *testing.T) {
	// 2026-12-27T06:30:00Z is 2026-12-27T17:30:00+11:00 in Australia/Sydney (AEDT)
	base := time.Date(2026, 12, 27, 6, 30, 0, 0, time.UTC)
	iso, err := ComputeNextRunAt(types.ScheduleTrigger{
		Type:       types.TriggerTypeCron,
		Expression: "0 18 * * *",
		Timezone:   "Australia/Sydney",
	}, base)
	if err != nil || iso == nil {
		t.Fatalf("timezone cron failed: iso=%v err=%v", iso, err)
	}
	// 18:00 AEDT (+11) == 07:00 UTC
	if *iso != "2026-12-27T07:00:00.000Z" {
		t.Fatalf("expected 2026-12-27T07:00:00.000Z, got %s", *iso)
	}

	if _, err := ComputeNextRunAt(types.ScheduleTrigger{
		Type:       types.TriggerTypeCron,
		Expression: "0 7 * * *",
		Timezone:   "Invalid/Zone_Name",
	}, base); err == nil {
		t.Fatalf("expected error for invalid timezone")
	}
}

func TestComputeNextRunAtAllTriggers(t *testing.T) {
	base := time.Date(2026, 12, 27, 6, 30, 0, 0, time.UTC) // Sunday

	// Interval
	intervalISO, err := ComputeNextRunAt(types.ScheduleTrigger{
		Type:    types.TriggerTypeInterval,
		EveryMs: 120_000,
	}, base)
	if err != nil || intervalISO == nil {
		t.Fatalf("interval failed: %v %v", intervalISO, err)
	}
	parsedInterval, _ := types.ParseISO(*intervalISO)
	if parsedInterval.Sub(base) != 120*time.Second {
		t.Fatalf("expected +120s, got %v", parsedInterval.Sub(base))
	}

	// Interval clamped to min 60s
	clampedISO, err := ComputeNextRunAt(types.ScheduleTrigger{
		Type:    types.TriggerTypeInterval,
		EveryMs: 5_000,
	}, base)
	if err != nil || clampedISO == nil {
		t.Fatalf("clamped interval failed: %v %v", clampedISO, err)
	}
	parsedClamped, _ := types.ParseISO(*clampedISO)
	if parsedClamped.Sub(base) != 60*time.Second {
		t.Fatalf("expected +60s clamp, got %v", parsedClamped.Sub(base))
	}

	// Fixed time with weekdays (Mon=1)
	fixedISO, err := ComputeNextRunAt(types.ScheduleTrigger{
		Type:      types.TriggerTypeFixedTime,
		TimeOfDay: "07:15",
		Weekdays:  []int{1, 3, 5},
	}, base)
	if err != nil || fixedISO == nil {
		t.Fatalf("fixed_time failed: %v %v", fixedISO, err)
	}
	if *fixedISO != "2026-12-28T07:15:00.000Z" {
		t.Fatalf("expected Monday 07:15Z, got %s", *fixedISO)
	}

	// Once future (RFC3339 & browser datetime-local YYYY-MM-DDTHH:MM) vs past
	onceFuture, err := ComputeNextRunAt(types.ScheduleTrigger{
		Type:  types.TriggerTypeOnce,
		RunAt: "2026-12-28T00:00:00.000Z",
	}, base)
	if err != nil || onceFuture == nil || *onceFuture != "2026-12-28T00:00:00.000Z" {
		t.Fatalf("expected future once timestamp, got %v %v", onceFuture, err)
	}
	onceDateTimeLocal, err := ComputeNextRunAt(types.ScheduleTrigger{
		Type:  types.TriggerTypeOnce,
		RunAt: "2026-12-28T08:45",
	}, base)
	if err != nil || onceDateTimeLocal == nil || *onceDateTimeLocal != "2026-12-28T08:45:00.000Z" {
		t.Fatalf("expected datetime-local once timestamp, got %v %v", onceDateTimeLocal, err)
	}
	if err := ValidateTrigger(types.ScheduleTrigger{
		Type:  types.TriggerTypeOnce,
		RunAt: "2026-12-28T08:45",
	}); err != nil {
		t.Fatalf("expected datetime-local once trigger to validate: %v", err)
	}
	oncePast, err := ComputeNextRunAt(types.ScheduleTrigger{
		Type:  types.TriggerTypeOnce,
		RunAt: "2026-12-26T00:00:00.000Z",
	}, base)
	if err != nil || oncePast != nil {
		t.Fatalf("expected nil for past once trigger, got %v %v", oncePast, err)
	}

	// Webhook always returns nil
	wh, err := ComputeNextRunAt(types.ScheduleTrigger{Type: types.TriggerTypeWebhook}, base)
	if err != nil || wh != nil {
		t.Fatalf("expected nil for webhook, got %v %v", wh, err)
	}
}

func TestDescribeTrigger(t *testing.T) {
	if got := DescribeTrigger(types.ScheduleTrigger{Type: types.TriggerTypeCron, Expression: "0 7 * * 1-5"}); !strings.Contains(got, "0 7 * * 1-5") {
		t.Fatalf("unexpected cron desc: %q", got)
	}
	if got := DescribeTrigger(types.ScheduleTrigger{Type: types.TriggerTypeInterval, EveryMs: 30 * 60_000}); got != "Every 30m" {
		t.Fatalf("expected 'Every 30m', got %q", got)
	}
	if got := DescribeTrigger(types.ScheduleTrigger{Type: types.TriggerTypeInterval, EveryMs: 90 * 60_000}); got != "Every 1.5h" {
		t.Fatalf("expected 'Every 1.5h', got %q", got)
	}
	if got := DescribeTrigger(types.ScheduleTrigger{Type: types.TriggerTypeFixedTime, TimeOfDay: "08:00"}); got != "Daily at 08:00" {
		t.Fatalf("expected 'Daily at 08:00', got %q", got)
	}
	if got := DescribeTrigger(types.ScheduleTrigger{Type: types.TriggerTypeFixedTime, TimeOfDay: "08:00", Weekdays: []int{1, 5}}); got != "Mon, Fri at 08:00" {
		t.Fatalf("expected 'Mon, Fri at 08:00', got %q", got)
	}
	if got := DescribeTrigger(types.ScheduleTrigger{Type: types.TriggerTypeOnce, RunAt: "2027-01-01T00:00:00Z"}); got != "Once at 2027-01-01T00:00:00Z" {
		t.Fatalf("unexpected once desc: %q", got)
	}
	if got := DescribeTrigger(types.ScheduleTrigger{Type: types.TriggerTypeWebhook}); got != "Incoming webhook" {
		t.Fatalf("unexpected webhook desc: %q", got)
	}
}
