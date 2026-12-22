<script lang="ts">
  let {
    name,
    size = 18,
    label = '',
    className = '',
  }: { name: string; size?: number; label?: string; className?: string } = $props();
</script>

<svg
  class={`pv-icon ${className}`}
  width={size}
  height={size}
  viewBox="0 0 24 24"
  fill="none"
  stroke="currentColor"
  stroke-width="1.75"
  stroke-linecap="round"
  stroke-linejoin="round"
  role={label ? 'img' : undefined}
  aria-label={label || undefined}
  aria-hidden={label ? undefined : 'true'}
  focusable="false"
>
  {#if name === 'overview'}
    <rect x="3" y="3" width="7.5" height="7.5" />
    <rect x="13.5" y="3" width="7.5" height="7.5" />
    <rect x="3" y="13.5" width="7.5" height="7.5" />
    <rect x="13.5" y="13.5" width="7.5" height="7.5" />
  {:else if name === 'tasks'}
    <path d="M9 6h11M9 12h11M9 18h11" />
    <path d="M4 6l1.2 1.2L7 5.2M4 12l1.2 1.2L7 11.2M4 18l1.2 1.2L7 17.2" />
  {:else if name === 'apps'}
    <path d="M12 2.8l8 4.4v9.6l-8 4.4-8-4.4V7.2z" />
    <path d="M4 7.2l8 4.4 8-4.4M12 11.6v9.6" />
  {:else if name === 'knowledge'}
    <path d="M4 5.5A2.5 2.5 0 016.5 3H20v15H6.5A2.5 2.5 0 004 20.5z" />
    <path d="M4 20.5A2.5 2.5 0 016.5 18H20v3H6.5" />
    <path d="M9 8h6M9 11.5h4" />
  {:else if name === 'settings'}
    <path d="M12.22 2h-.44a2 2 0 00-2 2v.18a2 2 0 01-1 1.73l-.43.25a2 2 0 01-2 0l-.15-.08a2 2 0 00-2.73.73l-.22.38a2 2 0 00.73 2.73l.15.1a2 2 0 011 1.72v.51a2 2 0 01-1 1.74l-.15.09a2 2 0 00-.73 2.73l.22.38a2 2 0 002.73.73l.15-.08a2 2 0 012 0l.43.25a2 2 0 011 1.73V20a2 2 0 002 2h.44a2 2 0 002-2v-.18a2 2 0 011-1.73l.43-.25a2 2 0 012 0l.15.08a2 2 0 002.73-.73l.22-.39a2 2 0 00-.73-2.73l-.15-.08a2 2 0 01-1-1.74v-.5a2 2 0 011-1.74l.15-.09a2 2 0 00.73-2.73l-.22-.38a2 2 0 00-2.73-.73l-.15.08a2 2 0 01-2 0l-.43-.25a2 2 0 01-1-1.73V4a2 2 0 00-2-2z" />
    <circle cx="12" cy="12" r="3" />
  {:else if name === 'plus'}
    <path d="M12 5v14M5 12h14" />
  {:else if name === 'search'}
    <circle cx="11" cy="11" r="7" />
    <path d="M16.5 16.5L21 21" />
  {:else if name === 'refresh'}
    <path d="M20 11a8 8 0 10-2.3 5.7" />
    <path d="M20 4v7h-7" />
  {:else if name === 'arrowLeft'}
    <path d="M19 12H5M11 18l-6-6 6-6" />
  {:else if name === 'arrowRight'}
    <path d="M5 12h14M13 6l6 6-6 6" />
  {:else if name === 'chevronRight'}
    <path d="M9 6l6 6-6 6" />
  {:else if name === 'chevronDown'}
    <path d="M6 9l6 6 6-6" />
  {:else if name === 'x'}
    <path d="M6 6l12 12M18 6L6 18" />
  {:else if name === 'copy'}
    <rect x="9" y="9" width="11" height="11" rx="1" />
    <path d="M5 15H4a1 1 0 01-1-1V4a1 1 0 011-1h10a1 1 0 011 1v1" />
  {:else if name === 'check'}
    <path d="M4 12.5l5 5L20 6.5" />
  {:else if name === 'alert'}
    <path d="M12 3l9.5 16.5h-19z" />
    <path d="M12 9v5M12 17.5v.1" />
  {:else if name === 'shield'}
    <path d="M12 3l7 3v5c0 4.5-2.8 7.7-7 10-4.2-2.3-7-5.5-7-10V6z" />
    <path d="M9 12l2 2 4-4" />
  {:else if name === 'bell'}
    <path d="M18 8a6 6 0 10-12 0c0 7-3 7-3 9h18c0-2-3-2-3-9" />
    <path d="M10 21h4" />
  {:else if name === 'key'}
    <circle cx="8" cy="15" r="4" />
    <path d="M11 12l9-9M17 6l3 3M14 9l2 2" />
  {:else if name === 'external'}
    <path d="M14 4h6v6M20 4l-9 9" />
    <path d="M18 14v5a1 1 0 01-1 1H5a1 1 0 01-1-1V7a1 1 0 011-1h5" />
  {:else if name === 'play'}
    <path d="M7 5l12 7-12 7z" />
  {:else if name === 'terminal'}
    <rect x="3" y="4" width="18" height="16" rx="1" />
    <path d="M7 9l3 3-3 3M13 15h4" />
  {:else if name === 'cpu'}
    <rect x="6" y="6" width="12" height="12" rx="1" />
    <path d="M9 2v4M15 2v4M9 18v4M15 18v4M2 9h4M2 15h4M18 9h4M18 15h4" />
  {:else if name === 'monitor'}
    <rect x="3" y="4" width="18" height="13" rx="1" />
    <path d="M8 21h8M12 17v4" />
  {:else if name === 'wifi'}
    <path d="M2.5 9a14 14 0 0119 0M6 12.5a9 9 0 0112 0M9.5 16a4 4 0 015 0" />
    <circle cx="12" cy="19.5" r="0.8" fill="currentColor" stroke="none" />
  {:else if name === 'hardDrive'}
    <rect x="3" y="5" width="18" height="14" rx="1" />
    <path d="M3 15h18M7 18h.1M11 18h.1" />
  {:else if name === 'clock'}
    <circle cx="12" cy="12" r="9" />
    <path d="M12 7v5l3 2" />
  {:else if name === 'gamepad'}
    <path d="M7 8h10a4 4 0 014 4l.7 3.5a2 2 0 01-3.4 1.8L16 15H8l-2.3 2.3a2 2 0 01-3.4-1.8L3 12a4 4 0 014-4z" />
    <path d="M8 12h4M10 10v4" />
    <circle cx="16" cy="11" r="0.7" fill="currentColor" stroke="none" />
    <circle cx="18" cy="13" r="0.7" fill="currentColor" stroke="none" />
  {:else if name === 'layers'}
    <path d="M12 3l9 5-9 5-9-5z" />
    <path d="M3 13l9 5 9-5M3 17l9 5 9-5" />
  {:else if name === 'server'}
    <rect x="3" y="4" width="18" height="7" rx="1" />
    <rect x="3" y="13" width="18" height="7" rx="1" />
    <path d="M7 7.5h.1M7 16.5h.1" />
  {:else if name === 'send'}
    <path d="M21 3L10 14M21 3l-7 18-4-7-7-4z" />
  {:else if name === 'paperclip'}
    <path d="M20 11.5l-8.6 8.6a5 5 0 01-7-7L14 3.5a3.5 3.5 0 015 5l-9.5 9.5a2 2 0 01-2.8-2.8l8.4-8.4" />
  {:else if name === 'more'}
    <circle cx="5" cy="12" r="1" fill="currentColor" stroke="none" />
    <circle cx="12" cy="12" r="1" fill="currentColor" stroke="none" />
    <circle cx="19" cy="12" r="1" fill="currentColor" stroke="none" />
  {:else if name === 'lock'}
    <rect x="4" y="10" width="16" height="11" rx="1" />
    <path d="M8 10V7a4 4 0 018 0v3" />
  {:else if name === 'bolt'}
    <path d="M13 2L4 14h7l-1 8 9-12h-7z" />
  {:else if name === 'logout'}
    <path d="M10 4H5a1 1 0 00-1 1v14a1 1 0 001 1h5" />
    <path d="M14 8l4 4-4 4M18 12H9" />
  {:else}
    <circle cx="12" cy="12" r="8" />
  {/if}
</svg>
