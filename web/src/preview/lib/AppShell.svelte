<script lang="ts">
  import type { Snippet } from 'svelte';
  import type { Lang, TranslationKey } from './i18n';
  import Icon from './Icon.svelte';
  import { clockNow } from './format';
  import { NAV_ITEMS, type PrimaryView } from './nav';
  import type { Variant } from './theme';

  let {
    variant,
    t,
    lang,
    view,
    onNavigate,
    onOpenSettings,
    onOpenNewTask,
    children,
  }: {
    variant: Variant;
    t: (key: TranslationKey, vars?: Record<string, string | number>) => string;
    lang: Lang;
    view: PrimaryView;
    onNavigate: (view: PrimaryView) => void;
    onOpenSettings: () => void;
    onOpenNewTask: () => void;
    children?: Snippet;
  } = $props();

  const viewKey = $derived(NAV_ITEMS.find((item) => item.id === view)?.key ?? 'nav.overview');
  const updatedLabel = $derived(t('context.updated', { time: clockNow(lang) }));
</script>

<a class="pv-skip" href="#pv-main">{t('a11y.skip')}</a>

<div class={`pv-shell variant-${variant}`}>
  {#if variant !== 'hud'}
    <aside class="pv-rail" aria-label={t('a11y.primaryNav')}>
      <button type="button" class="pv-rail-brand" onclick={() => onNavigate('overview')}>
        <span class="pv-brand-mark" aria-hidden="true">EA</span>
        <span class="pv-rail-wordmark">
          <strong>ele-a-be</strong>
          <span>{t('brand.hub')} <em>v0.19</em></span>
        </span>
      </button>

      <nav class="pv-nav" aria-label={t('a11y.primaryNav')}>
        {#each NAV_ITEMS as item (item.id)}
          <button
            type="button"
            class={`pv-nav-btn ${view === item.id ? 'active' : ''}`}
            aria-current={view === item.id ? 'page' : undefined}
            onclick={() => onNavigate(item.id)}
          >
            <Icon name={item.icon} size={18} />
            <span class="pv-nav-label">{t(item.key)}</span>
            {#if item.id === 'tasks'}<span class="pv-nav-count">2</span>{/if}
          </button>
        {/each}
      </nav>

      <div class="pv-rail-foot">
        <div class="pv-rail-status">
          <span class="pv-dot ok"></span>
          <span>{t('status.allNominal')}</span>
        </div>
        <button type="button" class="pv-nav-btn pv-system-btn" onclick={onOpenSettings}>
          <Icon name="settings" size={18} />
          <span class="pv-nav-label">{t('nav.system')}</span>
        </button>
        <div class="pv-rail-user">
          <span class="pv-avatar" aria-hidden="true">L</span>
          <div class="pv-rail-user-text">
            <strong>Lucas</strong>
            <span>{t('user.session')}</span>
          </div>
        </div>
      </div>
    </aside>
  {/if}

  <div class="pv-workspace">
    {#if variant === 'hud'}
      <header class="pv-hudbar">
        <button
          type="button"
          class="pv-hud-brand"
          aria-label={`ele-a-be ${t('brand.hub')}`}
          onclick={() => onNavigate('overview')}
        >
          <span class="pv-brand-mark" aria-hidden="true">EA</span>
          <span class="pv-hud-wordmark">ele-a-be <em>HUB</em></span>
        </button>

        <nav class="pv-hudnav" aria-label={t('a11y.primaryNav')}>
          {#each NAV_ITEMS as item (item.id)}
            <button
              type="button"
              class={`pv-hudnav-btn ${view === item.id ? 'active' : ''}`}
              aria-current={view === item.id ? 'page' : undefined}
              onclick={() => onNavigate(item.id)}
            >
              <Icon name={item.icon} size={17} />
              <span>{t(item.key)}</span>
            </button>
          {/each}
        </nav>

        <div class="pv-hudbar-status">
          <span class="pv-chip pv-chip-ok"><span class="pv-dot ok"></span>{t('status.allNominal')}</span>
          <span class="pv-chip mono pv-hide-md">{t('status.tailscale')}</span>
        </div>

        <div class="pv-hudbar-actions">
          <button
            type="button"
            class="pv-icon-btn"
            aria-label={t('overview.quick.knowledge')}
            onclick={() => onNavigate('knowledge')}
          >
            <Icon name="search" size={18} />
          </button>
          <button
            type="button"
            class="pv-icon-btn"
            aria-label={t('a11y.openSettings')}
            onclick={onOpenSettings}
          >
            <Icon name="settings" size={18} />
          </button>
          <button type="button" class="pv-btn pv-btn-primary pv-hud-new" onclick={onOpenNewTask}>
            <Icon name="plus" size={16} />
            <span>{t('tasks.new')}</span>
          </button>
        </div>
      </header>
    {/if}

    <header class="pv-mobile-header">
      <button
        type="button"
        class="pv-mobile-brand"
        aria-label={`ele-a-be ${t('brand.hub')}`}
        onclick={() => onNavigate('overview')}
      >
        <span class="pv-brand-mark" aria-hidden="true">EA</span>
        <span class="pv-mobile-title">{t(viewKey)}</span>
      </button>
      <div class="pv-mobile-actions">
        <span class="pv-mobile-status" title={t('status.allNominal')}>
          <span class="pv-dot ok"></span>
        </span>
        <button
          type="button"
          class="pv-icon-btn"
          aria-label={t('tasks.new')}
          onclick={onOpenNewTask}
        >
          <Icon name="plus" size={18} />
        </button>
        <button
          type="button"
          class="pv-icon-btn"
          aria-label={t('a11y.openSettings')}
          onclick={onOpenSettings}
        >
          <Icon name="settings" size={18} />
        </button>
      </div>
    </header>

    <div class="pv-contextbar">
      <div class="pv-context-left">
        <span class="pv-context-path mono">HUB // <strong>{t(viewKey)}</strong></span>
        <span class="pv-context-sep"></span>
        <span class="pv-chip mono pv-context-version">{t('overview.generated')}</span>
        {#if variant === 'hud'}
          <span class="pv-chip mono pv-context-tailscale">{t('status.tailscale')}</span>
        {/if}
      </div>
      <div class="pv-context-right">
        {#if variant !== 'hud'}
          <span class="pv-context-status"><span class="pv-dot ok"></span>{t('status.allNominal')}</span>
        {/if}
        <span class="pv-context-updated mono">{updatedLabel}</span>
        <button
          type="button"
          class="pv-context-action pv-context-icon"
          aria-label={t('overview.quick.knowledge')}
          onclick={() => onNavigate('knowledge')}
        >
          <Icon name="search" size={16} />
        </button>
        <button type="button" class="pv-context-action" onclick={onOpenNewTask}>
          <Icon name="plus" size={16} />
          <span>{t('overview.quick.newTask')}</span>
        </button>
      </div>
    </div>

    <main id="pv-main" class="pv-main" tabindex="-1">
      {@render children?.()}
    </main>
  </div>

  <nav class="pv-bottomnav" aria-label={t('a11y.primaryNav')}>
    {#each NAV_ITEMS as item (item.id)}
      <button
        type="button"
        class={`pv-bottomnav-btn ${view === item.id ? 'active' : ''}`}
        aria-current={view === item.id ? 'page' : undefined}
        onclick={() => onNavigate(item.id)}
      >
        <Icon name={item.icon} size={20} />
        <span>{t(item.key)}</span>
      </button>
    {/each}
  </nav>
</div>
