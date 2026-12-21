<script module lang="ts">
  let sheetCounter = 0;
</script>

<script lang="ts">
  import { tick } from 'svelte';
  import type { Snippet } from 'svelte';
  import Icon from './Icon.svelte';

  let {
    open = false,
    onclose,
    title = '',
    subtitle = '',
    children,
    wide = false,
    closeLabel = 'Close dialog',
  }: {
    open?: boolean;
    onclose: () => void;
    title?: string;
    subtitle?: string;
    children?: Snippet;
    wide?: boolean;
    closeLabel?: string;
  } = $props();

  const titleId = `pv-sheet-title-${++sheetCounter}`;
  let dialogEl: HTMLElement | undefined = $state();
  let opener: HTMLElement | null = null;
  let previousOverflow = '';

  function focusableNodes(): HTMLElement[] {
    if (!dialogEl) return [];
    const selector =
      'a[href], button:not([disabled]), input:not([disabled]), select:not([disabled]), textarea:not([disabled]), [tabindex]:not([tabindex="-1"])';
    return Array.from(dialogEl.querySelectorAll<HTMLElement>(selector)).filter(
      (node) => node.getClientRects().length > 0
    );
  }

  $effect(() => {
    if (!open) return;
    opener = document.activeElement instanceof HTMLElement ? document.activeElement : null;
    previousOverflow = document.body.style.overflow;
    document.body.style.overflow = 'hidden';

    const focusTimer = window.setTimeout(async () => {
      await tick();
      const nodes = focusableNodes();
      (nodes[0] ?? dialogEl)?.focus();
    }, 20);

    function onKeydown(event: KeyboardEvent) {
      if (event.key === 'Escape') {
        event.preventDefault();
        onclose();
        return;
      }
      if (event.key !== 'Tab') return;
      const nodes = focusableNodes();
      if (nodes.length === 0) {
        event.preventDefault();
        dialogEl?.focus();
        return;
      }
      const first = nodes[0];
      const last = nodes[nodes.length - 1];
      const active = document.activeElement as HTMLElement | null;
      if (event.shiftKey && (active === first || !dialogEl?.contains(active))) {
        event.preventDefault();
        last.focus();
      } else if (!event.shiftKey && active === last) {
        event.preventDefault();
        first.focus();
      }
    }

    window.addEventListener('keydown', onKeydown, true);
    return () => {
      window.clearTimeout(focusTimer);
      window.removeEventListener('keydown', onKeydown, true);
      document.body.style.overflow = previousOverflow;
      opener?.focus?.();
      opener = null;
    };
  });
</script>

{#if open}
  <div class="pv-sheet-layer">
    <div
      class="pv-sheet-backdrop"
      role="presentation"
      aria-hidden="true"
      onclick={() => onclose()}
    ></div>
    <div
      class={`pv-sheet ${wide ? 'wide' : ''}`}
      bind:this={dialogEl}
      role="dialog"
      aria-modal="true"
      aria-labelledby={titleId}
      tabindex="-1"
    >
      <header class="pv-sheet-head">
        <div class="pv-sheet-heading">
          <h2 id={titleId}>{title}</h2>
          {#if subtitle}<p>{subtitle}</p>{/if}
        </div>
        <button type="button" class="pv-icon-btn" aria-label={closeLabel} onclick={() => onclose()}>
          <Icon name="x" size={18} />
        </button>
      </header>
      <div class="pv-sheet-body">
        {@render children?.()}
      </div>
    </div>
  </div>
{/if}
