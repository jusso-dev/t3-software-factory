import React from 'react';

interface StatusPillProps {
  status: string;
  compact?: boolean;
}

type PillTone = 'running' | 'warn' | 'ok' | 'err' | 'info' | 'neutral';

export const StatusPill: React.FC<StatusPillProps> = ({ status, compact }) => {
  const normalized = status.toLowerCase();
  let tone: PillTone = 'neutral';
  let pulse = false;
  let label = status.replace(/_/g, ' ');

  if (['running', 'dispatching', 'starting', 'preparing'].includes(normalized)) {
    tone = 'running';
    pulse = true;
  } else if (['waiting', 'waiting_input'].includes(normalized)) {
    tone = 'warn';
    pulse = true;
    label = 'needs input';
  } else if (['succeeded', 'completed', 'reachable', 'connected', 'healthy'].includes(normalized)) {
    tone = 'ok';
  } else if (['failed', 'error', 'expired', 'disconnected'].includes(normalized)) {
    tone = 'err';
  } else if (['queued', 'idle', 'paused'].includes(normalized)) {
    tone = 'info';
  } else if (['cancelled', 'interrupted'].includes(normalized)) {
    tone = 'neutral';
  }

  return (
    <span
      className={`status-pill status-pill--${tone}${compact ? ' status-pill--compact' : ''}`}
      data-status={normalized}
    >
      <span
        className={`status-pill__dot${pulse ? ' animate-pulse-dot' : ''}`}
        aria-hidden="true"
      />
      <span>{label}</span>
    </span>
  );
};
