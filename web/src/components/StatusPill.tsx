import React from 'react';

interface StatusPillProps {
  status: string;
  compact?: boolean;
}

export const StatusPill: React.FC<StatusPillProps> = ({ status, compact }) => {
  const s = status.toLowerCase();
  let bg = 'var(--bg-subtle)';
  let fg = 'var(--ink-secondary)';
  let dot = 'var(--ink-muted)';
  let pulse = false;
  let label = status.replace(/_/g, ' ');

  if (['running', 'dispatching', 'starting', 'preparing'].includes(s)) {
    bg = 'var(--accent-tint)';
    fg = 'var(--accent)';
    dot = 'var(--accent)';
    pulse = true;
  } else if (['waiting', 'waiting_input'].includes(s)) {
    bg = 'var(--signal-warn-bg)';
    fg = 'var(--signal-warn)';
    dot = 'var(--signal-warn)';
    pulse = true;
    label = 'needs input';
  } else if (['succeeded', 'completed', 'reachable', 'connected', 'healthy'].includes(s)) {
    bg = 'var(--signal-ok-bg)';
    fg = 'var(--signal-ok)';
    dot = 'var(--signal-ok)';
  } else if (['failed', 'error', 'expired', 'disconnected'].includes(s)) {
    bg = 'var(--signal-err-bg)';
    fg = 'var(--signal-err)';
    dot = 'var(--signal-err)';
  } else if (['queued', 'idle', 'paused'].includes(s)) {
    bg = 'var(--signal-info-bg)';
    fg = 'var(--signal-info)';
    dot = 'var(--signal-info)';
  } else if (['cancelled', 'interrupted'].includes(s)) {
    bg = 'var(--bg-subtle)';
    fg = 'var(--ink-muted)';
    dot = 'var(--ink-muted)';
  }

  return (
    <span
      className="inline-flex items-center gap-1.5 rounded-full font-medium whitespace-nowrap"
      style={{
        backgroundColor: bg,
        color: fg,
        padding: compact ? '2px 7px' : '3px 9px',
        fontSize: compact ? '11px' : '11.5px',
        letterSpacing: '0.01em',
      }}
    >
      <span
        className={pulse ? 'animate-pulse-dot' : ''}
        style={{
          width: 6,
          height: 6,
          borderRadius: '50%',
          backgroundColor: dot,
          flexShrink: 0,
        }}
      />
      {label}
    </span>
  );
};
