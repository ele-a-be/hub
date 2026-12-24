<script lang="ts">
  import type { Snippet } from 'svelte';
  import Icon from './Icon.svelte';
  import { t } from './settings.svelte';

  type Props = {
    open?: boolean;
    onclose: () => void;
    title: string;
    description?: string;
    size?: 'sm' | 'md' | 'lg' | 'xl';
    placement?: 'auto' | 'side';
    children: Snippet;
    footer?: Snippet;
  };

  let {
    open = false,
    onclose,
    title,
    description = '',
    size = 'md',
    placement = 'auto',
    children,
    footer,
  }: Props = $props();

  let dialog = $state<HTMLDialogElement>();
  const titleId = `sheet-title-${Math.random().toString(36).slice(2, 9)}`;

  $effect(() => {
    if (!dialog) return;
    if (open && !dialog.open) {
      dialog.showModal();
    } else if (!open && dialog.open) {
      dialog.close();
    }
  });

  function onBackdrop(event: MouseEvent) {
    if (event.target !== dialog) return;
    const rect = dialog.getBoundingClientRect();
    const inside =
      event.clientX >= rect.left && event.clientX <= rect.right && event.clientY >= rect.top && event.clientY <= rect.bottom;
    if (!inside) onclose();
  }
</script>

<dialog
  bind:this={dialog}
  class={`sheet sheet-${size} ${placement === 'side' ? 'sheet-side' : ''}`}
  aria-labelledby={titleId}
  oncancel={(event) => {
    event.preventDefault();
    onclose();
  }}
  onclose={() => {
    if (open) onclose();
  }}
  onclick={onBackdrop}
>
  <div class="sheet-panel">
    <header class="sheet-head">
      <div class="sheet-heading">
        <h2 id={titleId} class="sheet-title">{title}</h2>
        {#if description}<p class="sheet-desc">{description}</p>{/if}
      </div>
      <button type="button" class="btn-icon" onclick={onclose} aria-label={t('common.close')}>
        <Icon name="x" size={18} />
      </button>
    </header>
    <div class="sheet-body">{@render children()}</div>
    {#if footer}<footer class="sheet-foot">{@render footer()}</footer>{/if}
  </div>
</dialog>
