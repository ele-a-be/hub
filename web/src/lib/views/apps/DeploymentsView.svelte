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

  type Deployment = {
    id: string;
    repo: string;
    ref?: string;
    sha?: string;
    image: string;
    host: string;
    url: string;
    port: number;
    kind: string;
    preview_user?: string;
    preview_password?: string;
    status: string;
    error?: string;
    health?: string;
    health_error?: string;
    revisions?: Revision[];
    created_at: string;
  };

  type SystemRevision = {
    sha: string;
    url?: string;
    sha256?: string;
    deployed_at: string;
  };

  type SystemDeployment = {
    id: string;
    repo: string;
    target?: string;
    sha: string;
    status: string;
    phase?: string;
    error?: string;
    summary?: string;
    rollback_of?: string;
    revisions?: SystemRevision[];
    created_at: string;
    finished_at?: string;
  };

  let deployments = $state<Deployment[]>([]);
  let systemDeployments = $state<SystemDeployment[]>([]);
  let loading = $state(true);
  let refreshing = $state(false);
  let error = $state('');
  let busyDeleteId = $state('');
  let busyRollbackId = $state('');
  let busySystemId = $state('');
  let confirmDeleteId = $state('');
  let confirmRollbackKey = $state('');
  let lastUpdated = $state('');

  async function getJSON<T>(url: string, init?: RequestInit): Promise<T> {
    const response = await fetch(url, init);
    const body = await response.json().catch(() => ({}));
    if (!response.ok) throw new Error((body as { error?: string }).error || `HTTP ${response.status}`);
    return body as T;
  }

  async function load(manual = false) {
    if (manual) refreshing = true;
    try {
      const [data, systemData] = await Promise.all([
        getJSON<{ deployments: Deployment[] }>('/api/deployments'),
        getJSON<{ deployments: SystemDeployment[] }>('/api/system/deployments'),
      ]);
      deployments = data.deployments ?? [];
      systemDeployments = systemData.deployments ?? [];
      error = '';
      lastUpdated = new Date().toLocaleTimeString(settings.lang, { hour: '2-digit', minute: '2-digit' });
    } catch (err) {
      error = err instanceof Error ? err.message : t('deploy.loadFailed');
    } finally {
      loading = false;
      refreshing = false;
    }
  }

  async function remove(id: string) {
    busyDeleteId = id;
    error = '';
    try {
      await getJSON(`/api/deployments/${id}`, { method: 'DELETE' });
      confirmDeleteId = '';
      await load();
    } catch (err) {
      error = err instanceof Error ? err.message : t('deploy.deleteFailed');
    } finally {
      busyDeleteId = '';
    }
  }

  async function rollback(id: string) {
    busyRollbackId = id;
    error = '';
    try {
      await getJSON(`/api/deployments/${id}/rollback`, { method: 'POST' });
      confirmRollbackKey = '';
      await load();
    } catch (err) {
      error = err instanceof Error ? err.message : t('deploy.rollbackFailed');
    } finally {
      busyRollbackId = '';
    }
  }

  async function rollbackSystem(id: string) {
    busySystemId = id;
    error = '';
    try {
      await getJSON(`/api/system/deployments/${id}/rollback`, { method: 'POST' });
      confirmRollbackKey = '';
      await load();
    } catch (err) {
      error = err instanceof Error ? err.message : t('deploy.rollbackSystemFailed');
    } finally {
      busySystemId = '';
    }
  }

  function systemPrevious(deployment: SystemDeployment): SystemRevision | null {
    if (!deployment.revisions || deployment.revisions.length === 0) return null;
    for (let i = deployment.revisions.length - 1; i >= 0; i--) {
      const revision = deployment.revisions[i];
      if (revision.sha && revision.sha !== deployment.sha) return revision;
    }
    return null;
  }

  function previousRevision(deployment: Deployment): Revision | null {
    if (deployment.kind !== 'production' || !deployment.revisions || deployment.revisions.length < 2) return null;
    for (let i = deployment.revisions.length - 2; i >= 0; i--) {
      const revision = deployment.revisions[i];
      if (revision.image && (revision.image !== deployment.image || (revision.sha ?? '') !== (deployment.sha ?? ''))) {
        return revision;
      }
    }
    return null;
  }

  function revisionLabel(revision: Revision) {
    if (revision.sha) return revision.sha.slice(0, 7);
    const tag = revision.image.split(':').pop();
    return tag || revision.image;
  }

  function statusClass(status: string) {
    if (status === 'running') return 'badge-ok';
    if (status === 'failed') return 'badge-danger';
    return 'badge-warn';
  }

  function statusDot(status: string) {
    if (status === 'running') return 'ok';
    if (status === 'failed') return 'danger';
    return 'warn';
  }

  function statusLabel(status: string) {
    if (status === 'running') return t('status.running');
    if (status === 'failed') return t('status.failed');
    return t('deploy.statusPending');
  }

  onMount(() => {
    void load();
    const timer = setInterval(() => {
      if (!document.hidden) void load();
    }, 5000);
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

<div class="section-stack">
  <section class="surface" aria-labelledby="deploy-title">
    <div class="surface-header">
      <div class="surface-heading">
        <h2 id="deploy-title" class="surface-title">{t('deploy.title')}</h2>
        <p class="surface-desc">{t('deploy.hint')}</p>
      </div>
      <div class="surface-meta">
        <span>{t('deploy.records', { n: deployments.length })}</span>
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

    {#if loading && deployments.length === 0 && systemDeployments.length === 0}
      <div class="surface-body stack-sm" aria-hidden="true">
        <div class="skeleton skeleton-row"></div>
        <div class="skeleton skeleton-row"></div>
        <div class="skeleton skeleton-row"></div>
      </div>
    {:else if deployments.length === 0}
      <div class="empty-state">
        <span class="empty-icon"><Icon name="layers" size={17} /></span>
        <strong>{t('deploy.empty')}</strong>
        <p>{t('deploy.emptyHint')}</p>
      </div>
    {:else}
      <div class="row-list">
        {#each deployments as deployment (deployment.id)}
          <article class="deploy-row">
            <div class="deploy-top">
              <div class="deploy-main">
                <div class="deploy-badges">
                  <span class={`badge ${statusClass(deployment.status)}`}>
                    <span class={`dot ${statusDot(deployment.status)}`}></span>
                    {statusLabel(deployment.status)}
                  </span>
                  <span class={`badge ${deployment.kind === 'production' ? 'badge-accent' : ''}`}>
                    {deployment.kind === 'production' ? t('deploy.production') : t('deploy.preview')}
                  </span>
                  {#if deployment.kind === 'production' && deployment.status === 'running'}
                    <span class={`badge ${deployment.health === 'healthy' ? 'badge-ok' : deployment.health === 'unhealthy' ? 'badge-danger' : ''}`}>
                      <span class={`dot ${deployment.health === 'healthy' ? 'ok' : deployment.health === 'unhealthy' ? 'danger' : 'warn'}`}></span>
                      {deployment.health === 'healthy'
                        ? t('status.healthy')
                        : deployment.health === 'unhealthy'
                          ? t('apps.healthUnhealthy')
                          : t('apps.healthChecking')}
                    </span>
                  {/if}
                  <span class="deploy-repo">{deployment.repo}{deployment.sha ? `@${deployment.sha.slice(0, 7)}` : ''}</span>
                </div>
                <p class="deploy-host">{deployment.host}</p>

                {#if deployment.error}
                  <div class="inline-alert error deploy-error" role="alert">{deployment.error}</div>
                {/if}
                {#if deployment.kind === 'production' && deployment.health === 'unhealthy' && deployment.health_error}
                  <div class="inline-alert error deploy-error" role="alert">{deployment.health_error}</div>
                {/if}

                {#if deployment.status === 'running'}
                  {#if deployment.kind === 'preview' && deployment.preview_password}
                    <div class="credentials">
                      <span>{t('deploy.basicAuth')}</span>
                      <code>{deployment.preview_user}</code>
                      <span>/</span>
                      <code>{deployment.preview_password}</code>
                    </div>
                  {/if}
                {/if}
              </div>

              <div class="deploy-actions">
                {#if deployment.status === 'running'}
                  <a class="btn btn-secondary btn-sm" href={deployment.url} target="_blank" rel="noreferrer">
                    {deployment.kind === 'production' ? t('apps.open') : t('deploy.openPreview')}
                    <Icon name="external" size={13} />
                  </a>
                {/if}
                {#if confirmDeleteId === deployment.id}
                  <button
                    type="button"
                    class="btn btn-danger btn-sm"
                    disabled={busyDeleteId === deployment.id}
                    onclick={() => remove(deployment.id)}
                  >
                    {busyDeleteId === deployment.id
                      ? t('deploy.removing')
                      : t('module.actionConfirm', { label: t('deploy.delete') })}
                  </button>
                  <button type="button" class="btn btn-ghost btn-sm" onclick={() => (confirmDeleteId = '')}>
                    {t('common.cancel')}
                  </button>
                {:else}
                  <button
                    type="button"
                    class="btn btn-ghost btn-sm"
                    onclick={() => (confirmDeleteId = deployment.id)}
                  >
                    {t('deploy.delete')}
                  </button>
                {/if}
              </div>
            </div>

            {#if confirmDeleteId === deployment.id}
              <p class="deploy-note">{t('deploy.confirmDeleteNote')}</p>
            {/if}

            <div class="deploy-meta">
              {#if deployment.status === 'running'}
                <span>{t('deploy.portTime', { port: deployment.port, time: formatDateTime(deployment.created_at) })}</span>
              {:else}
                <span>{formatDateTime(deployment.created_at)}</span>
              {/if}
              {#if deployment.kind === 'production' && previousRevision(deployment)}
                <span>{t('deploy.revisions', { n: deployment.revisions?.length ?? 0 })}</span>
              {/if}
            </div>

            {#if deployment.status === 'running' && deployment.kind === 'production' && previousRevision(deployment)}
              <div class="deploy-actions" style="margin-top:8px;">
                {#if confirmRollbackKey === `prod:${deployment.id}`}
                  <button
                    type="button"
                    class="btn btn-warning btn-sm"
                    disabled={busyRollbackId === deployment.id}
                    onclick={() => rollback(deployment.id)}
                  >
                    {busyRollbackId === deployment.id
                      ? t('deploy.rollingBack')
                      : t('deploy.confirmRollback', { rev: revisionLabel(previousRevision(deployment)!) })}
                  </button>
                  <button type="button" class="btn btn-ghost btn-sm" onclick={() => (confirmRollbackKey = '')}>
                    {t('common.cancel')}
                  </button>
                {:else}
                  <button
                    type="button"
                    class="btn btn-warning btn-sm"
                    onclick={() => (confirmRollbackKey = `prod:${deployment.id}`)}
                  >
                    {t('deploy.rollbackTo', { rev: revisionLabel(previousRevision(deployment)!) })}
                  </button>
                {/if}
              </div>
            {/if}

            <p class="mono-path" style="margin-top:8px;">{deployment.image}</p>
          </article>
        {/each}
      </div>
    {/if}
  </section>

  <section class="surface" aria-labelledby="system-deploy-title">
    <div class="surface-header">
      <div class="surface-heading">
        <h2 id="system-deploy-title" class="surface-title">{t('deploy.system')}</h2>
        <p class="surface-desc">{t('deploy.systemHint')}</p>
      </div>
      <span class="surface-meta">{t('deploy.recent', { n: systemDeployments.length })}</span>
    </div>

    {#if systemDeployments.length === 0}
      <div class="empty-state">
        <span class="empty-icon"><Icon name="server" size={17} /></span>
        <p>{t('deploy.systemEmpty')}</p>
      </div>
    {:else}
      <div class="row-list">
        {#each systemDeployments as deployment (deployment.id)}
          <article class="deploy-row">
            <div class="deploy-top">
              <div class="deploy-main">
                <div class="deploy-badges">
                  <span class={`badge ${statusClass(deployment.status)}`}>
                    <span class={`dot ${statusDot(deployment.status)}`}></span>
                    {statusLabel(deployment.status)}
                  </span>
                  <span class="badge badge-info">{t('system.title')}</span>
                  {#if deployment.rollback_of}<span class="badge badge-warn">{t('deploy.rollback')}</span>{/if}
                  <span class="deploy-repo">
                    {deployment.repo}@{deployment.sha.slice(0, 7)}{deployment.target ? ` · ${deployment.target}` : ''}
                  </span>
                </div>
                {#if deployment.summary}<p class="deploy-note">{deployment.summary}</p>{/if}
                {#if deployment.phase && deployment.status !== 'running'}
                  <p class="deploy-note faint">{deployment.phase}</p>
                {/if}
                {#if deployment.error}
                  <div class="inline-alert error deploy-error" role="alert">{deployment.error}</div>
                {/if}
              </div>
              <div class="deploy-actions">
                <span class="faint" style="font-size:11px;">{formatDateTime(deployment.created_at)}</span>
              </div>
            </div>

            {#if (deployment.status === 'running' || deployment.status === 'failed') && systemPrevious(deployment)}
              <div class="deploy-actions" style="margin-top:8px;">
                {#if confirmRollbackKey === `prod:${deployment.id}`}
                  <button
                    type="button"
                    class="btn btn-warning btn-sm"
                    disabled={busySystemId === deployment.id}
                    onclick={() => rollbackSystem(deployment.id)}
                  >
                    {busySystemId === deployment.id
                      ? t('deploy.rollingBack')
                      : t('deploy.confirmRollback', { rev: systemPrevious(deployment)!.sha.slice(0, 7) })}
                  </button>
                  <button type="button" class="btn btn-ghost btn-sm" onclick={() => (confirmRollbackKey = '')}>
                    {t('common.cancel')}
                  </button>
                {:else}
                  <button
                    type="button"
                    class="btn btn-warning btn-sm"
                    onclick={() => (confirmRollbackKey = `prod:${deployment.id}`)}
                  >
                    {t('deploy.rollbackTo', { rev: systemPrevious(deployment)!.sha.slice(0, 7) })}
                  </button>
                  <span class="faint" style="font-size:10.5px;">{t('deploy.revisions', { n: deployment.revisions?.length ?? 0 })}</span>
                {/if}
              </div>
            {/if}
          </article>
        {/each}
      </div>
    {/if}
  </section>
</div>
