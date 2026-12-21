<script lang="ts">
  import { onMount } from 'svelte';
  import type { TranslationKey } from './i18n';
  import Icon from './Icon.svelte';
  import Sheet from './Sheet.svelte';
  import ControlsPanel from './ControlsPanel.svelte';
  import { VARIANTS, type PreviewSettings, type Variant } from './theme';

  let {
    settings,
    t,
    update,
    onCopy,
    copied,
    isMobile,
    controlsOpen,
    onToggleControls,
    onCloseControls,
  }: {
    settings: PreviewSettings;
    t: (key: TranslationKey, vars?: Record<string, string | number>) => string;
    update: (patch: Partial<PreviewSettings>) => void;
    onCopy: () => void;
    copied: boolean;
    isMobile: boolean;
    controlsOpen: boolean;
    onToggleControls: () => void;
    onCloseControls: () => void;
  } = $props();

  const variantKey: Record<Variant, TranslationKey> = {
    rail: 'lab.variant.rail',
    hud: 'lab.variant.hud',
    console: 'lab.variant.console',
  };

  let labEl: HTMLElement | undefined = $state();

  onMount(() => {
    if (!labEl) return;
    const apply = () => {
      document.documentElement.style.setProperty('--lab-h', `${labEl?.offsetHeight ?? 0}px`);
    };
    apply();
    const observer = new ResizeObserver(apply);
    observer.observe(labEl);
    return () => {
      observer.disconnect();
      document.documentElement.style.removeProperty('--lab-h');
    };
  });
</script>

<header class="pv-lab" bind:this={labEl}>
  <div class="pv-lab-row">
    <div class="pv-lab-brand">
      <span class="pv-lab-mark" aria-hidden="true">EA</span>
      <span class="pv-lab-name">
        HUB <span class="pv-lab-slash">//</span> {t('lab.badge')}
      </span>
    </div>

    <div class="pv-lab-tabs" role="group" aria-label={t('lab.variant')}>
      {#each VARIANTS as item (item)}
        <button
          type="button"
          class={`pv-lab-tab ${settings.variant === item ? 'active' : ''}`}
          aria-pressed={settings.variant === item}
          onclick={() => update({ variant: item })}
        >
          <span class="pv-lab-tab-index">0{VARIANTS.indexOf(item) + 1}</span>
          <span>{t(variantKey[item])}</span>
        </button>
      {/each}
    </div>

    <label class="pv-lab-variant-select">
      <span class="pv-sr-only">{t('lab.variant')}</span>
      <select
        class="pv-select"
        value={settings.variant}
        onchange={(e) => update({ variant: (e.currentTarget as HTMLSelectElement).value as Variant })}
      >
        {#each VARIANTS as item (item)}
          <option value={item}>{t(variantKey[item])}</option>
        {/each}
      </select>
    </label>

    <div class="pv-lab-actions">
      <button
        type="button"
        class={`pv-lab-btn ${controlsOpen ? 'active' : ''}`}
        aria-label={t('a11y.controlsToggle')}
        title={t('lab.controls')}
        aria-expanded={controlsOpen}
        onclick={onToggleControls}
      >
        <Icon name="settings" size={16} />
        <span class="pv-btn-label">{t('lab.controls')}</span>
      </button>
      <button
        type="button"
        class="pv-lab-btn pv-lab-copy"
        aria-label={t('a11y.copySummary')}
        title={t('lab.copySummary')}
        onclick={onCopy}
      >
        <Icon name={copied ? 'check' : 'copy'} size={16} />
        <span class="pv-btn-label">{copied ? t('lab.copied') : t('lab.copySummary')}</span>
      </button>
    </div>
  </div>

  {#if controlsOpen && !isMobile}
    <div class="pv-lab-panel">
      <ControlsPanel {settings} {t} {update} />
    </div>
  {/if}
</header>

{#if isMobile}
  <Sheet
    open={controlsOpen}
    onclose={onCloseControls}
    title={t('lab.sheetTitle')}
    subtitle={t('lab.copyHint')}
    closeLabel={t('a11y.close')}
  >
    <ControlsPanel {settings} {t} {update} includeVariant />
    <button type="button" class="pv-btn pv-btn-primary pv-btn-block" onclick={onCopy}>
      <Icon name={copied ? 'check' : 'copy'} size={16} />
      {copied ? t('lab.copied') : t('lab.copySummary')}
    </button>
  </Sheet>
{/if}
