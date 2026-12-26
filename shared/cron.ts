import type { ScheduleTrigger } from './types.js';

interface ParsedCron {
  minutes: Set<number>;
  hours: Set<number>;
  daysOfMonth: Set<number>;
  months: Set<number>;
  daysOfWeek: Set<number>;
  domWildcard: boolean;
  dowWildcard: boolean;
}

function parseField(field: string, min: number, max: number, normalizeSevenToZero = false): Set<number> {
  const result = new Set<number>();
  const parts = field.split(',').map((p) => p.trim()).filter(Boolean);
  if (parts.length === 0) {
    throw new Error(`Empty cron field: "${field}"`);
  }

  for (const part of parts) {
    const [rangePart, stepStr] = part.split('/');
    const step = stepStr !== undefined ? Number.parseInt(stepStr, 10) : 1;
    if (!Number.isInteger(step) || step <= 0) {
      throw new Error(`Invalid cron step in "${part}"`);
    }

    let start: number;
    let end: number;
    if (rangePart === '*') {
      start = min;
      end = max;
    } else if (rangePart.includes('-')) {
      const [s, e] = rangePart.split('-').map((n) => Number.parseInt(n, 10));
      if (!Number.isInteger(s) || !Number.isInteger(e) || s > e) {
        throw new Error(`Invalid cron range "${part}"`);
      }
      start = s;
      end = e;
    } else {
      const n = Number.parseInt(rangePart, 10);
      if (!Number.isInteger(n)) {
        throw new Error(`Invalid cron value "${part}"`);
      }
      start = n;
      end = stepStr !== undefined ? max : n;
    }

    if (start < min || end > (normalizeSevenToZero ? 7 : max)) {
      throw new Error(`Cron value out of range [${min}-${max}] in "${part}"`);
    }

    for (let v = start; v <= end; v += step) {
      result.add(normalizeSevenToZero && v === 7 ? 0 : v);
    }
  }
  return result;
}

export function parseCronExpression(expr: string): ParsedCron {
  const trimmed = expr.trim();
  const presets: Record<string, string> = {
    '@hourly': '0 * * * *',
    '@daily': '0 0 * * *',
    '@weekly': '0 0 * * 0',
    '@monthly': '0 0 1 * *',
  };
  const resolved = presets[trimmed.toLowerCase()] ?? trimmed;
  const parts = resolved.split(/\s+/);
  if (parts.length !== 5) {
    throw new Error(`Cron expression must have 5 fields (minute hour dom month dow), got "${expr}"`);
  }
  return {
    minutes: parseField(parts[0], 0, 59),
    hours: parseField(parts[1], 0, 23),
    daysOfMonth: parseField(parts[2], 1, 31),
    months: parseField(parts[3], 1, 12),
    daysOfWeek: parseField(parts[4], 0, 6, true),
    domWildcard: parts[2] === '*',
    dowWildcard: parts[4] === '*',
  };
}

export function computeNextCronDate(expr: string, fromDate: Date = new Date()): Date | null {
  const parsed = parseCronExpression(expr);
  const cursor = new Date(fromDate.getTime());
  cursor.setSeconds(0, 0);
  cursor.setMinutes(cursor.getMinutes() + 1);

  // Scan up to 366 days ahead
  const limitMs = fromDate.getTime() + 366 * 24 * 60 * 60 * 1000;
  while (cursor.getTime() <= limitMs) {
    const month = cursor.getMonth() + 1;
    if (!parsed.months.has(month)) {
      cursor.setMonth(cursor.getMonth() + 1, 1);
      cursor.setHours(0, 0, 0, 0);
      continue;
    }

    const domMatch = parsed.daysOfMonth.has(cursor.getDate());
    const dowMatch = parsed.daysOfWeek.has(cursor.getDay());
    const dayMatches =
      parsed.domWildcard && parsed.dowWildcard
        ? true
        : parsed.domWildcard
          ? dowMatch
          : parsed.dowWildcard
            ? domMatch
            : domMatch || dowMatch;

    if (!dayMatches) {
      cursor.setDate(cursor.getDate() + 1);
      cursor.setHours(0, 0, 0, 0);
      continue;
    }

    if (!parsed.hours.has(cursor.getHours())) {
      cursor.setHours(cursor.getHours() + 1, 0, 0, 0);
      continue;
    }

    if (!parsed.minutes.has(cursor.getMinutes())) {
      cursor.setMinutes(cursor.getMinutes() + 1, 0, 0);
      continue;
    }

    return cursor;
  }
  return null;
}

export function computeNextRunAt(trigger: ScheduleTrigger, fromDate: Date = new Date()): string | null {
  switch (trigger.type) {
    case 'cron': {
      const next = computeNextCronDate(trigger.expression, fromDate);
      return next ? next.toISOString() : null;
    }
    case 'interval': {
      const ms = Math.max(60_000, trigger.everyMs);
      return new Date(fromDate.getTime() + ms).toISOString();
    }
    case 'fixed_time': {
      const match = /^(\d{1,2}):(\d{2})$/.exec(trigger.timeOfDay.trim());
      if (!match) return null;
      const hour = Number.parseInt(match[1], 10);
      const minute = Number.parseInt(match[2], 10);
      if (hour < 0 || hour > 23 || minute < 0 || minute > 59) return null;
      const allowedWeekdays =
        trigger.weekdays && trigger.weekdays.length > 0 ? new Set(trigger.weekdays) : null;
      const candidate = new Date(fromDate.getTime());
      candidate.setSeconds(0, 0);
      candidate.setHours(hour, minute, 0, 0);
      if (candidate.getTime() <= fromDate.getTime()) {
        candidate.setDate(candidate.getDate() + 1);
      }
      for (let i = 0; i < 8; i++) {
        if (!allowedWeekdays || allowedWeekdays.has(candidate.getDay())) {
          return candidate.toISOString();
        }
        candidate.setDate(candidate.getDate() + 1);
      }
      return null;
    }
    case 'once': {
      const target = new Date(trigger.runAt);
      if (Number.isNaN(target.getTime())) return null;
      return target.getTime() > fromDate.getTime() ? target.toISOString() : null;
    }
    case 'webhook':
      return null;
  }
}

export function describeTrigger(trigger: ScheduleTrigger): string {
  switch (trigger.type) {
    case 'cron':
      return `Cron ${trigger.expression}`;
    case 'interval': {
      const mins = Math.round(trigger.everyMs / 60_000);
      if (mins < 60) return `Every ${mins}m`;
      const hrs = Math.round((mins / 60) * 10) / 10;
      return `Every ${hrs}h`;
    }
    case 'fixed_time': {
      const dayNames = ['Sun', 'Mon', 'Tue', 'Wed', 'Thu', 'Fri', 'Sat'];
      const days =
        trigger.weekdays && trigger.weekdays.length > 0 && trigger.weekdays.length < 7
          ? trigger.weekdays.map((d) => dayNames[d] ?? String(d)).join(', ')
          : 'Daily';
      return `${days} at ${trigger.timeOfDay}`;
    }
    case 'once':
      return `Once at ${trigger.runAt}`;
    case 'webhook':
      return 'Incoming webhook';
  }
}
