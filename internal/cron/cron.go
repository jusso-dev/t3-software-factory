package cron

import (
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/jusso-dev/t3-software-factory/internal/types"
)

// ParsedCron represents a parsed 5-field cron expression (minute hour dom month dow).
type ParsedCron struct {
	Minutes     map[int]bool
	Hours       map[int]bool
	DaysOfMonth map[int]bool
	Months      map[int]bool
	DaysOfWeek  map[int]bool
	DOMWildcard bool
	DOWWildcard bool
}

var (
	cronPresets = map[string]string{
		"@hourly":  "0 * * * *",
		"@daily":   "0 0 * * *",
		"@weekly":  "0 0 * * 0",
		"@monthly": "0 0 1 * *",
	}
	fixedTimeRE = regexp.MustCompile(`^(\d{1,2}):(\d{2})$`)
	dayNames    = []string{"Sun", "Mon", "Tue", "Wed", "Thu", "Fri", "Sat"}
)

func parseField(field string, minVal, maxVal int, normalizeSevenToZero bool) (map[int]bool, error) {
	result := make(map[int]bool)
	rawParts := strings.Split(field, ",")
	parts := make([]string, 0, len(rawParts))
	for _, p := range rawParts {
		trimmed := strings.TrimSpace(p)
		if trimmed != "" {
			parts = append(parts, trimmed)
		}
	}
	if len(parts) == 0 {
		return nil, fmt.Errorf("Empty cron field: %q", field)
	}

	upperBound := maxVal
	if normalizeSevenToZero {
		upperBound = 7
	}

	for _, part := range parts {
		slashParts := strings.Split(part, "/")
		if len(slashParts) > 2 {
			return nil, fmt.Errorf("Invalid cron step in %q", part)
		}
		rangePart := slashParts[0]
		hasStep := len(slashParts) == 2
		step := 1
		if hasStep {
			parsedStep, err := strconv.Atoi(slashParts[1])
			if err != nil || parsedStep <= 0 {
				return nil, fmt.Errorf("Invalid cron step in %q", part)
			}
			step = parsedStep
		}

		var start, end int
		switch {
		case rangePart == "*":
			start = minVal
			end = maxVal
		case strings.Contains(rangePart, "-"):
			bounds := strings.Split(rangePart, "-")
			if len(bounds) != 2 {
				return nil, fmt.Errorf("Invalid cron range %q", part)
			}
			s, err1 := strconv.Atoi(bounds[0])
			e, err2 := strconv.Atoi(bounds[1])
			if err1 != nil || err2 != nil || s > e {
				return nil, fmt.Errorf("Invalid cron range %q", part)
			}
			start = s
			end = e
		default:
			n, err := strconv.Atoi(rangePart)
			if err != nil {
				return nil, fmt.Errorf("Invalid cron value %q", part)
			}
			start = n
			if hasStep {
				end = maxVal
			} else {
				end = n
			}
		}

		if start < minVal || end > upperBound {
			return nil, fmt.Errorf("Cron value out of range [%d-%d] in %q", minVal, maxVal, part)
		}

		for v := start; v <= end; v += step {
			if normalizeSevenToZero && v == 7 {
				result[0] = true
			} else {
				result[v] = true
			}
		}
	}

	return result, nil
}

// ParseCronExpression parses a 5-field cron expression or preset (@hourly, @daily, @weekly, @monthly).
func ParseCronExpression(expr string) (*ParsedCron, error) {
	trimmed := strings.TrimSpace(expr)
	resolved := trimmed
	if preset, ok := cronPresets[strings.ToLower(trimmed)]; ok {
		resolved = preset
	}
	parts := strings.Fields(resolved)
	if len(parts) != 5 {
		return nil, fmt.Errorf("Cron expression must have 5 fields (minute hour dom month dow), got %q", expr)
	}

	minutes, err := parseField(parts[0], 0, 59, false)
	if err != nil {
		return nil, err
	}
	hours, err := parseField(parts[1], 0, 23, false)
	if err != nil {
		return nil, err
	}
	daysOfMonth, err := parseField(parts[2], 1, 31, false)
	if err != nil {
		return nil, err
	}
	months, err := parseField(parts[3], 1, 12, false)
	if err != nil {
		return nil, err
	}
	daysOfWeek, err := parseField(parts[4], 0, 6, true)
	if err != nil {
		return nil, err
	}

	return &ParsedCron{
		Minutes:     minutes,
		Hours:       hours,
		DaysOfMonth: daysOfMonth,
		Months:      months,
		DaysOfWeek:  daysOfWeek,
		DOMWildcard: parts[2] == "*",
		DOWWildcard: parts[4] == "*",
	}, nil
}

// ValidateCronExpression validates a 5-field cron expression or preset.
func ValidateCronExpression(expr string) error {
	_, err := ParseCronExpression(expr)
	return err
}

// ValidateTrigger validates a ScheduleTrigger definition.
func ValidateTrigger(trigger types.ScheduleTrigger) error {
	switch trigger.Type {
	case types.TriggerTypeCron:
		if err := ValidateCronExpression(trigger.Expression); err != nil {
			return err
		}
		if strings.TrimSpace(trigger.Timezone) != "" {
			if _, err := time.LoadLocation(strings.TrimSpace(trigger.Timezone)); err != nil {
				return fmt.Errorf("invalid cron timezone %q: %w", trigger.Timezone, err)
			}
		}
		return nil
	case types.TriggerTypeInterval:
		if trigger.EveryMs <= 0 {
			return fmt.Errorf("interval everyMs must be positive")
		}
		return nil
	case types.TriggerTypeFixedTime:
		m := fixedTimeRE.FindStringSubmatch(strings.TrimSpace(trigger.TimeOfDay))
		if m == nil {
			return fmt.Errorf("invalid fixed_time timeOfDay %q (expected HH:MM)", trigger.TimeOfDay)
		}
		hour, _ := strconv.Atoi(m[1])
		minute, _ := strconv.Atoi(m[2])
		if hour < 0 || hour > 23 || minute < 0 || minute > 59 {
			return fmt.Errorf("fixed_time out of range: %q", trigger.TimeOfDay)
		}
		for _, wd := range trigger.Weekdays {
			if wd < 0 || wd > 6 {
				return fmt.Errorf("fixed_time weekday out of range [0-6]: %d", wd)
			}
		}
		return nil
	case types.TriggerTypeOnce:
		if _, err := types.ParseISO(strings.TrimSpace(trigger.RunAt)); err != nil {
			return fmt.Errorf("invalid once runAt timestamp %q: %w", trigger.RunAt, err)
		}
		return nil
	case types.TriggerTypeWebhook:
		return nil
	default:
		return fmt.Errorf("unsupported trigger type %q", trigger.Type)
	}
}

// ComputeNextCronDate computes the next occurrence matching expr strictly after fromDate,
// evaluated in fromDate's location. Scans up to 366 days ahead (matching shared/cron.ts).
func ComputeNextCronDate(expr string, fromDate time.Time) (*time.Time, error) {
	if fromDate.IsZero() {
		fromDate = time.Now()
	}
	parsed, err := ParseCronExpression(expr)
	if err != nil {
		return nil, err
	}

	loc := fromDate.Location()
	cursor := time.Date(
		fromDate.Year(), fromDate.Month(), fromDate.Day(),
		fromDate.Hour(), fromDate.Minute(), 0, 0, loc,
	).Add(time.Minute)

	limit := fromDate.Add(366 * 24 * time.Hour)
	for !cursor.After(limit) {
		month := int(cursor.Month())
		if !parsed.Months[month] {
			cursor = time.Date(cursor.Year(), cursor.Month()+1, 1, 0, 0, 0, 0, loc)
			continue
		}

		domMatch := parsed.DaysOfMonth[cursor.Day()]
		dowMatch := parsed.DaysOfWeek[int(cursor.Weekday())]
		var dayMatches bool
		switch {
		case parsed.DOMWildcard && parsed.DOWWildcard:
			dayMatches = true
		case parsed.DOMWildcard:
			dayMatches = dowMatch
		case parsed.DOWWildcard:
			dayMatches = domMatch
		default:
			dayMatches = domMatch || dowMatch
		}

		if !dayMatches {
			cursor = time.Date(cursor.Year(), cursor.Month(), cursor.Day()+1, 0, 0, 0, 0, loc)
			continue
		}

		if !parsed.Hours[cursor.Hour()] {
			// Advance to the start of the next hour monotonically (safe across DST fall-back).
			if cursor.Minute() == 0 {
				cursor = cursor.Add(time.Hour)
			} else {
				cursor = cursor.Add(time.Duration(60-cursor.Minute()) * time.Minute)
			}
			continue
		}

		if !parsed.Minutes[cursor.Minute()] {
			cursor = cursor.Add(time.Minute)
			continue
		}

		res := cursor
		return &res, nil
	}

	return nil, nil
}

// ComputeNextCronDateInTimezone evaluates expr in the specified IANA timezone (or fromDate's
// location if timezone is empty).
func ComputeNextCronDateInTimezone(expr string, fromDate time.Time, timezone string) (*time.Time, error) {
	if fromDate.IsZero() {
		fromDate = time.Now()
	}
	tz := strings.TrimSpace(timezone)
	if tz != "" {
		loc, err := time.LoadLocation(tz)
		if err != nil {
			return nil, fmt.Errorf("invalid timezone %q: %w", tz, err)
		}
		fromDate = fromDate.In(loc)
	}
	return ComputeNextCronDate(expr, fromDate)
}

// ComputeNextRunAt computes the next scheduled run timestamp as an ISO-8601 UTC string,
// matching shared/cron.ts computeNextRunAt. Returns (nil, nil) for webhooks, invalid fixed_time,
// or past one-shot triggers; returns an error for invalid cron expressions or invalid timezones.
func ComputeNextRunAt(trigger types.ScheduleTrigger, fromDate time.Time) (*string, error) {
	if fromDate.IsZero() {
		fromDate = time.Now()
	}

	switch trigger.Type {
	case types.TriggerTypeCron:
		next, err := ComputeNextCronDateInTimezone(trigger.Expression, fromDate, trigger.Timezone)
		if err != nil {
			return nil, err
		}
		if next == nil {
			return nil, nil
		}
		iso := types.FormatISO(*next)
		return &iso, nil

	case types.TriggerTypeInterval:
		ms := trigger.EveryMs
		if ms < 60_000 {
			ms = 60_000
		}
		iso := types.FormatISO(fromDate.Add(time.Duration(ms) * time.Millisecond))
		return &iso, nil

	case types.TriggerTypeFixedTime:
		m := fixedTimeRE.FindStringSubmatch(strings.TrimSpace(trigger.TimeOfDay))
		if m == nil {
			return nil, nil
		}
		hour, _ := strconv.Atoi(m[1])
		minute, _ := strconv.Atoi(m[2])
		if hour < 0 || hour > 23 || minute < 0 || minute > 59 {
			return nil, nil
		}
		var allowedWeekdays map[int]bool
		if len(trigger.Weekdays) > 0 {
			allowedWeekdays = make(map[int]bool, len(trigger.Weekdays))
			for _, wd := range trigger.Weekdays {
				allowedWeekdays[wd] = true
			}
		}

		loc := fromDate.Location()
		candidate := time.Date(fromDate.Year(), fromDate.Month(), fromDate.Day(), hour, minute, 0, 0, loc)
		if !candidate.After(fromDate) {
			candidate = time.Date(candidate.Year(), candidate.Month(), candidate.Day()+1, hour, minute, 0, 0, loc)
		}
		for i := 0; i < 8; i++ {
			if allowedWeekdays == nil || allowedWeekdays[int(candidate.Weekday())] {
				iso := types.FormatISO(candidate)
				return &iso, nil
			}
			candidate = time.Date(candidate.Year(), candidate.Month(), candidate.Day()+1, hour, minute, 0, 0, loc)
		}
		return nil, nil

	case types.TriggerTypeOnce:
		target, err := types.ParseTimestampInLocation(strings.TrimSpace(trigger.RunAt), fromDate.Location())
		if err != nil {
			return nil, nil
		}
		if target.After(fromDate) {
			iso := types.FormatISO(target)
			return &iso, nil
		}
		return nil, nil

	case types.TriggerTypeWebhook:
		return nil, nil

	default:
		return nil, nil
	}
}

// DescribeTrigger returns a concise human-readable description matching shared/cron.ts describeTrigger.
func DescribeTrigger(trigger types.ScheduleTrigger) string {
	switch trigger.Type {
	case types.TriggerTypeCron:
		return fmt.Sprintf("Cron %s", trigger.Expression)
	case types.TriggerTypeInterval:
		mins := math.Round(float64(trigger.EveryMs) / 60_000.0)
		if mins < 60 {
			return fmt.Sprintf("Every %dm", int64(mins))
		}
		hrs := math.Round((mins/60.0)*10.0) / 10.0
		return fmt.Sprintf("Every %sh", strconv.FormatFloat(hrs, 'f', -1, 64))
	case types.TriggerTypeFixedTime:
		days := "Daily"
		if len(trigger.Weekdays) > 0 && len(trigger.Weekdays) < 7 {
			parts := make([]string, 0, len(trigger.Weekdays))
			for _, d := range trigger.Weekdays {
				if d >= 0 && d < len(dayNames) {
					parts = append(parts, dayNames[d])
				} else {
					parts = append(parts, strconv.Itoa(d))
				}
			}
			days = strings.Join(parts, ", ")
		}
		return fmt.Sprintf("%s at %s", days, trigger.TimeOfDay)
	case types.TriggerTypeOnce:
		return fmt.Sprintf("Once at %s", trigger.RunAt)
	case types.TriggerTypeWebhook:
		return "Incoming webhook"
	default:
		return string(trigger.Type)
	}
}
