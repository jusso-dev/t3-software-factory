import React from 'react';

interface BrandMarkProps {
  size?: number;
  className?: string;
}

/**
 * T3 Software Factory emblem — modular architectural "T" paired with three
 * enterprise Cobalt pipeline bars. Matches docs/assets/logo.svg and README banner.
 */
export const BrandMark: React.FC<BrandMarkProps> = ({ size = 30, className }) => (
  <svg
    width={size}
    height={size}
    viewBox="0 0 64 64"
    fill="none"
    aria-hidden="true"
    className={className}
    style={{ display: 'block', flexShrink: 0 }}
  >
    <rect
      x="2"
      y="2"
      width="60"
      height="60"
      rx="14"
      fill="var(--brand-badge-bg)"
      stroke="var(--brand-badge-border)"
      strokeWidth="2"
    />
    <path
      d="M14 17.5C14 16.6716 14.6716 16 15.5 16H36.5C37.3284 16 38 16.6716 38 17.5V21C38 21.8284 37.3284 22.5 36.5 22.5H29.5V46.5C29.5 47.3284 28.8284 48 28 48H24C23.1716 48 22.5 47.3284 22.5 46.5V22.5H15.5C14.6716 22.5 14 21.8284 14 21V17.5Z"
      fill="var(--brand-mark-ink)"
    />
    <rect x="41.5" y="16" width="8.5" height="6.5" rx="1.6" fill="var(--accent)" />
    <rect x="33.5" y="25.5" width="16.5" height="5.5" rx="1.5" fill="var(--accent)" />
    <rect x="33.5" y="34" width="16.5" height="5.5" rx="1.5" fill="var(--accent)" />
    <rect x="33.5" y="42.5" width="16.5" height="5.5" rx="1.5" fill="var(--accent)" />
  </svg>
);
