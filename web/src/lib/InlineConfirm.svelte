<script lang="ts">
  import { tick } from 'svelte';
  import { focusViewHeading, hasOpenModal } from './a11y';
  import { t } from './settings.svelte';

  type Props = {
    active: boolean;
    triggerLabel: string;
    confirmLabel: string;
    cancelLabel?: string;
    triggerClass?: string;
    confirmClass?: string;
    cancelClass?: string;
    busy?: boolean;
    busyLabel?: string;
    disabled?: boolean;
    note?: string;
    noteClass?: string;
    describedBy?: string;
    ontrigger: () => void;
    oncancel: () => void;
    onconfirm: () => void | Promise<void>;
  };

  let {
    active,
    triggerLabel,
    confirmLabel,
    cancelLabel = '',
    triggerClass = 'btn btn-secondary',
    confirmClass = 'btn btn-danger',
    cancelClass = 'btn btn-ghost',
    busy = false,
    busyLabel = '',
    disabled = false,
    note = '',
    noteClass = '',
    describedBy = '',
    ontrigger,
    oncancel,
    onconfirm,
  }: Props = $props();

  const uid = $props.id();
  const noteId = `${uid}-note`;
  let triggerButton = $state<HTMLButtonElement | null>(null);
  let cancelButton = $state<HTMLButtonElement | null>(null);
  let wasActive = false;

  function restoreAfterClose() {
    if (active) return;
    const focused = document.activeElement;
    if (focused && focused !== document.body && focused instanceof HTMLElement && focused.isConnected) {
      return;
    }
    if (triggerButton?.isConnected) {
      triggerButton.focus();
    } else {
      focusViewHeading();
    }
  }

  $effect(() => {
    if (active && !wasActive) {
      wasActive = true;
      void tick().then(() => cancelButton?.focus());
    } else if (!active && wasActive) {
      wasActive = false;
      void tick().then(restoreAfterClose);
    }
  });

  $effect(() => {
    if (!active) return;
    function onKeyDown(event: KeyboardEvent) {
      if (
        event.key !== 'Escape' ||
        event.defaultPrevented ||
        event.altKey ||
        event.ctrlKey ||
        event.metaKey
      ) {
        return;
      }
      if (hasOpenModal()) return;
      const target = event.target instanceof HTMLElement ? event.target : null;
      if (
        target &&
        (target.tagName === 'INPUT' ||
          target.tagName === 'TEXTAREA' ||
          target.tagName === 'SELECT' ||
          target.isContentEditable)
      ) {
        return;
      }
      event.preventDefault();
      oncancel();
    }
    document.addEventListener('keydown', onKeyDown);
    return () => document.removeEventListener('keydown', onKeyDown);
  });
</script>

{#if active}
  {#if note}
    <span id={noteId} class={noteClass} role="status">{note}</span>
  {/if}
  <button
    type="button"
    class={confirmClass}
    aria-disabled={busy || disabled ? 'true' : undefined}
    aria-busy={busy ? 'true' : undefined}
    aria-describedby={note ? noteId : describedBy || undefined}
    onclick={() => {
      if (busy || disabled) return;
      void onconfirm();
    }}
  >
    {busy && busyLabel ? busyLabel : confirmLabel}
  </button>
  <button
    bind:this={cancelButton}
    type="button"
    class={cancelClass}
    aria-disabled={busy || disabled ? 'true' : undefined}
    onclick={() => {
      if (busy || disabled) return;
      oncancel();
    }}
  >
    {cancelLabel || t('common.cancel')}
  </button>
{:else}
  <button
    bind:this={triggerButton}
    type="button"
    class={triggerClass}
    aria-disabled={disabled ? 'true' : undefined}
    onclick={() => {
      if (disabled) return;
      ontrigger();
    }}
  >
    {triggerLabel}
  </button>
{/if}
