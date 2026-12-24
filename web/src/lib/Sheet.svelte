<script lang="ts">
  import { tick, type Snippet } from 'svelte';
  import Icon from './Icon.svelte';
  import { getFocusable, trapTab } from './a11y';
  import { t } from './settings.svelte';

  type Props = {
    open?: boolean;
    onclose: () => void;
    title: string;
    description?: string;
    size?: 'sm' | 'md' | 'lg' | 'xl';
    placement?: 'auto' | 'side';
    initialFocus?: string;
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
    initialFocus = '',
    children,
    footer,
  }: Props = $props();

  let dialog = $state<HTMLDialogElement>();
  let opener: HTMLElement | null = null;
  let lastOpen = false;
  const uid = $props.id();
  const titleId = `${uid}-title`;
  const descId = `${uid}-desc`;

  async function focusInitial() {
    if (!dialog) return;
    await tick();
    if (!open || !dialog.open) return;
    const body = dialog.querySelector<HTMLElement>('.sheet-body');
    const target =
      (initialFocus ? dialog.querySelector<HTMLElement>(initialFocus) : null) ??
      body?.querySelector<HTMLElement>('[data-autofocus]') ??
      (body ? getFocusable(body)[0] : null) ??
      getFocusable(dialog)[0] ??
      dialog;
    target.focus({ preventScroll: false });
  }

  function restoreOpener() {
    const target = opener;
    opener = null;
    if (!target?.isConnected) return;
    queueMicrotask(() => {
      const focused = document.activeElement;
      if (!focused || focused === document.body || dialog?.contains(focused)) {
        target.focus({ preventScroll: false });
      }
    });
  }

  $effect(() => {
    if (!dialog) return;
    if (open && !lastOpen) {
      lastOpen = true;
      opener = document.activeElement instanceof HTMLElement ? document.activeElement : null;
      if (!dialog.open) dialog.showModal();
      void focusInitial();
    } else if (!open && lastOpen) {
      lastOpen = false;
      if (dialog.open) dialog.close();
      restoreOpener();
    }
  });
</script>

<dialog
  bind:this={dialog}
  class={`sheet sheet-${size} ${placement === 'side' ? 'sheet-side' : ''}`}
  aria-labelledby={titleId}
  aria-describedby={description ? descId : undefined}
  onkeydown={(event) => {
    if (dialog && event.key === 'Tab' && !event.defaultPrevented) trapTab(event, dialog);
  }}
  oncancel={(event) => {
    event.preventDefault();
    onclose();
  }}
  onclose={() => {
    lastOpen = false;
    if (open) onclose();
  }}
  onclick={(event) => {
    if (event.target !== dialog) return;
    const rect = dialog.getBoundingClientRect();
    const inside =
      event.clientX >= rect.left &&
      event.clientX <= rect.right &&
      event.clientY >= rect.top &&
      event.clientY <= rect.bottom;
    if (!inside) onclose();
  }}
>
  <div class="sheet-panel">
    <header class="sheet-head">
      <div class="sheet-heading">
        <h2 id={titleId} class="sheet-title">{title}</h2>
        {#if description}<p id={descId} class="sheet-desc">{description}</p>{/if}
      </div>
      <button type="button" class="btn-icon" onclick={onclose} aria-label={t('common.close')}>
        <Icon name="x" size={18} />
      </button>
    </header>
    <div class="sheet-body">{@render children()}</div>
    {#if footer}<footer class="sheet-foot">{@render footer()}</footer>{/if}
  </div>
</dialog>
