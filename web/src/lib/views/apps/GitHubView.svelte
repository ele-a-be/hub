<script lang="ts">
  import { onMount } from 'svelte';
  import Icon from '../../Icon.svelte';
  import { t } from '../../settings.svelte';
  import { formatDateTime } from '../../format';
  import { replaceUrl } from '../../router.svelte';

  type GitHubEvent = {
    id: string;
    event: string;
    repo?: string;
    action?: string;
    ref?: string;
    actor?: string;
    summary: string;
    received_at: string;
  };

  type GitHubStatus = {
    configured: boolean;
    name?: string;
    slug?: string;
    app_id?: number;
    html_url?: string;
    install_url?: string;
    webhook_url: string;
    manifest_url?: string;
  };

  let status = $state<GitHubStatus | null>(null);
  let events = $state<GitHubEvent[]>([]);
  let loading = $state(true);
  let error = $state('');
  let busy = $state(false);
  let notice = $state('');

  async function getJSON<T>(url: string, init?: RequestInit): Promise<T> {
    const response = await fetch(url, init);
    const body = await response.json().catch(() => ({}));
    if (!response.ok) throw new Error((body as { error?: string }).error || `HTTP ${response.status}`);
    return body as T;
  }

  async function load() {
    try {
      const data = await getJSON<{ status: GitHubStatus; events: GitHubEvent[] }>('/api/github/status');
      status = data.status;
      events = data.events ?? [];
      error = '';
    } catch (err) {
      error = err instanceof Error ? err.message : t('github.loadFailed');
    } finally {
      loading = false;
    }
  }

  async function createApp() {
    busy = true;
    error = '';
    try {
      const data = await getJSON<{ action_url: string; manifest: Record<string, unknown> }>('/api/github/app/manifest', {
        method: 'POST',
      });
      const form = document.createElement('form');
      form.method = 'POST';
      form.action = data.action_url;
      const input = document.createElement('input');
      input.type = 'hidden';
      input.name = 'manifest';
      input.value = JSON.stringify(data.manifest);
      form.appendChild(input);
      document.body.appendChild(form);
      form.submit();
    } catch (err) {
      error = err instanceof Error ? err.message : t('github.createFailed');
      busy = false;
    }
  }

  function eventClass(event: string) {
    if (event === 'pull_request') return 'badge-accent';
    if (event === 'workflow_run') return 'badge-info';
    if (event === 'push') return 'badge-ok';
    if (event.startsWith('installation')) return 'badge-warn';
    return '';
  }

  onMount(() => {
    const params = new URLSearchParams(window.location.search);
    const param = params.get('github_app');
    if (param === 'configured') {
      notice = t('github.noticeConfigured');
    } else if (param === 'error') {
      error = t('github.noticeError');
    } else if (param === 'cancelled') {
      notice = t('github.noticeCancelled');
    }
    if (param) {
      params.delete('github_app');
      replaceUrl('/apps/github', params);
    }
    void load();
    const timer = setInterval(() => {
      if (!document.hidden) void load();
    }, 15000);
    return () => clearInterval(timer);
  });
</script>

{#if notice}
  <div class="view-alerts">
    <div class="inline-alert success" role="status">
      <Icon name="check" size={15} />
      <span>{notice}</span>
    </div>
  </div>
{/if}
{#if error}
  <div class="view-alerts">
    <div class="inline-alert error" role="alert">
      <Icon name="alert" size={15} />
      <span>{error}</span>
    </div>
  </div>
{/if}

{#if loading}
  <div class="surface">
    <div class="surface-body stack-sm" aria-hidden="true">
      <div class="skeleton skeleton-row"></div>
      <div class="skeleton skeleton-block"></div>
    </div>
  </div>
{:else if status && !status.configured}
  <section class="surface" aria-labelledby="github-setup-title">
    <div class="surface-header">
      <div class="surface-heading">
        <h2 id="github-setup-title" class="surface-title">{t('github.title')}</h2>
        <p class="surface-desc">{t('github.hint')}</p>
      </div>
      <span class="badge">{t('github.notConfigured')}</span>
    </div>
    <div class="surface-body">
      <p class="summary-text">{t('github.setupDesc')}</p>
      <button type="button" class="btn btn-primary top-gap" onclick={createApp} disabled={busy}>
        <Icon name="terminal" size={15} />
        {busy ? t('github.opening') : t('github.createApp')}
      </button>
      <p class="mono-path" style="margin-top:14px;">{t('github.webhook')}: {status.webhook_url}</p>
    </div>
  </section>
{:else if status}
  <div class="info-grid">
    <section class="surface" aria-labelledby="github-app-title">
      <div class="surface-header">
        <div class="surface-heading">
          <h2 id="github-app-title" class="surface-title">{t('github.title')}</h2>
          <p class="surface-desc">{t('github.hint')}</p>
        </div>
        <span class="badge badge-ok"><span class="dot ok"></span>{status.slug || t('github.configured')}</span>
      </div>
      <div class="surface-body stack">
        <div>
          <p class="section-title">{status.name}</p>
          <p class="mono-path" style="margin-top:4px;">
            {t('github.appId', { id: status.app_id ?? '—' })} · {status.slug}
          </p>
        </div>
        <div class="artifact-links">
          {#if status.install_url}
            <a class="btn btn-primary btn-sm" href={status.install_url} target="_blank" rel="noreferrer">
              {t('github.install')}
              <Icon name="external" size={13} />
            </a>
          {/if}
          {#if status.html_url}
            <a class="btn btn-secondary btn-sm" href={status.html_url} target="_blank" rel="noreferrer">
              {t('github.settings')}
              <Icon name="external" size={13} />
            </a>
          {/if}
        </div>
        <p class="mono-path">{t('github.webhook')}: {status.webhook_url}</p>
      </div>
    </section>

    <section class="surface" aria-labelledby="github-events-title">
      <div class="surface-header">
        <h2 id="github-events-title" class="surface-title">{t('github.events')}</h2>
        <span class="surface-meta">{t('github.eventsCount', { n: events.length })}</span>
      </div>
      {#if events.length === 0}
        <div class="empty-state">
          <span class="empty-icon"><Icon name="terminal" size={17} /></span>
          <p>{t('github.noEvents')}</p>
        </div>
      {:else}
        <div class="row-list">
          {#each events.slice(0, 12) as event (event.id)}
            <div class="event-row">
              <span class={`badge badge-mono ${eventClass(event.event)}`}>{event.event}</span>
              <div class="event-main">
                <p class="event-summary">{event.summary}</p>
                <p class="event-meta">
                  {event.repo || '—'}{event.actor ? ` · ${event.actor}` : ''} · {formatDateTime(event.received_at)}
                </p>
              </div>
            </div>
          {/each}
        </div>
      {/if}
    </section>
  </div>
{/if}
