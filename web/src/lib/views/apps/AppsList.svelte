<script lang="ts">
  import { onMount } from 'svelte';
  import Icon from '../../Icon.svelte';
  import { t, settings } from '../../settings.svelte';
  import { formatDateTime } from '../../format';

  type Revision = {
    image: string;
    ref?: string;
    sha?: string;
    deployed_at: string;
  };

  type App = {
    repo: string;
    name: string;
    host: string;
    url: string;
    status: string;
    health?: string;
    health_error?: string;
    sha?: string;
    ref?: string;
    image: string;
    port: number;
    revision_count: number;
    revisions?: Revision[];
    previous?: Revision;
    preview_count: number;
    deployed_at: string;
    updated_at: string;
  };

  let apps = $state<App[]>([]);
  let loading = $state(true);
  let refreshing = $state(false);
  let error = $state('');
  let lastUpdated = $state('');

  async function load(manual = false) {
    if (manual) refreshing = true;
    try {
      const response = await fetch('/api/apps');
      const body = await response.json().catch(() => ({}));
      if (!response.ok) throw new Error((body as { error?: string }).error || `HTTP ${response.status}`);
      apps = (body as { apps?: App[] }).apps ?? [];
      error = '';
      lastUpdated = new Date().toLocaleTimeString(settings.lang, { hour: '2-digit', minute: '2-digit' });
    } catch (err) {
      error = err instanceof Error ? err.message : t('apps.loadFailed');
    } finally {
      loading = false;
      refreshing = false;
    }
  }

  function revisionLabel(revision?: Revision) {
    if (!revision) return '';
    if (revision.sha) return revision.sha.slice(0, 7);
    return revision.image.split(':').pop() || revision.image;
  }

  function currentRevision(app: App) {
    if (app.sha) return app.sha.slice(0, 7);
    return app.image.split(':').pop() || app.image;
  }

  function healthClass(app: App) {
    if (app.health === 'healthy' && app.status === 'running') return 'badge-ok';
    if (app.health === 'unhealthy' || app.status === 'failed') return 'badge-danger';
    return 'badge-warn';
  }

  function healthDot(app: App) {
    if (app.health === 'healthy' && app.status === 'running') return 'ok';
    if (app.health === 'unhealthy' || app.status === 'failed') return 'danger';
    return 'warn';
  }

  function healthLabel(app: App) {
    if (app.status === 'failed') return t('apps.deployFailed');
    if (app.health === 'healthy') return t('status.healthy');
    if (app.health === 'unhealthy') return t('apps.healthUnhealthy');
    return t('apps.healthChecking');
  }

  onMount(() => {
    void load();
    const timer = setInterval(() => {
      if (!document.hidden) void load();
    }, 10000);
    return () => clearInterval(timer);
  });
</script>

{#if error}
  <div class="view-alerts">
    <div class="inline-alert error" role="alert">
      <Icon name="alert" size={15} />
      <span>{error}</span>
    </div>
  </div>
{/if}

<section class="surface" aria-labelledby="apps-list-title">
  <div class="surface-header">
    <div class="surface-heading">
      <h2 id="apps-list-title" class="surface-title">{t('apps.title')}</h2>
      <p class="surface-desc">{t('apps.registryHint')}</p>
    </div>
    <div class="surface-meta">
      <span>{t('apps.count', { n: apps.length })}</span>
      {#if lastUpdated}<span class="faint">{t('context.updated', { time: lastUpdated })}</span>{/if}
      <button
        type="button"
        class="btn btn-ghost btn-sm"
        disabled={refreshing}
        aria-label={t('common.refresh')}
        onclick={() => load(true)}
      >
        <Icon name="refresh" size={14} />
      </button>
    </div>
  </div>

  {#if loading && apps.length === 0}
    <div class="surface-body stack-sm" aria-hidden="true">
      <div class="skeleton skeleton-row"></div>
      <div class="skeleton skeleton-row"></div>
      <div class="skeleton skeleton-row"></div>
    </div>
  {:else if apps.length === 0}
    <div class="empty-state">
      <span class="empty-icon"><Icon name="apps" size={17} /></span>
      <strong>{t('apps.empty')}</strong>
      <p>{t('apps.emptyHint')}</p>
    </div>
  {:else}
    <div class="row-list">
      {#each apps as app (app.repo)}
        <article class="app-row">
          <div class="app-name">
            <span class={`dot ${healthDot(app)}`} style="margin-top:5px;"></span>
            <div style="min-width:0;">
              <strong>{app.name}</strong>
              <span>{app.repo}</span>
            </div>
          </div>

          <div class="app-stats">
            <span class={`badge ${healthClass(app)}`}>{healthLabel(app)}</span>
            <span>{t('apps.revision')} <b>{currentRevision(app)}{app.ref ? ` · ${app.ref}` : ''}</b></span>
            <span>{t('apps.history')} <b>{app.revision_count}</b></span>
            <span>{t('apps.previews')} <b>{app.preview_count}</b></span>
            <span>{t('apps.port')} <b>{app.port}</b></span>
          </div>

          <div class="app-actions">
            {#if app.status === 'running'}
              <a class="btn btn-secondary btn-sm" href={app.url} target="_blank" rel="noreferrer">
                {t('apps.open')}
                <Icon name="external" size={13} />
              </a>
            {:else}
              <span class="badge badge-danger">{app.status}</span>
            {/if}
          </div>

          <div class="row-detail app-detail">
            <span>{t('apps.deployed', { time: formatDateTime(app.deployed_at) })}</span>
            {#if app.previous}
              <span> · {t('apps.rollbackTargetLabel', { rev: revisionLabel(app.previous) })}</span>
            {/if}
          </div>
          {#if app.health_error}
            <div class="inline-alert error app-detail" role="alert">{app.health_error}</div>
          {/if}
        </article>
      {/each}
    </div>
  {/if}
</section>
