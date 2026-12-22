<script lang="ts">
  import type { Lang, TranslationKey } from '../lib/i18n';
  import Icon from '../lib/Icon.svelte';
  import { relativeTime } from '../lib/format';
  import {
    apps,
    githubEvents,
    previewDeployments,
    systemDeployments,
  } from '../lib/mock';
  import type { AppsMode, PreviewUiState } from '../lib/state';
  import GamingView from './GamingView.svelte';

  let {
    t,
    lang,
    ui,
    showToast,
  }: {
    t: (key: TranslationKey, vars?: Record<string, string | number>) => string;
    lang: Lang;
    ui: PreviewUiState;
    showToast: (message: string) => void;
  } = $props();

  let pendingDelete = $state<string | null>(null);
  let pendingRollback = $state<string | null>(null);

  const tabs: { id: Exclude<AppsMode, 'gaming'>; key: TranslationKey }[] = [
    { id: 'apps', key: 'apps.tab.apps' },
    { id: 'deployments', key: 'apps.tab.deployments' },
    { id: 'github', key: 'apps.tab.github' },
  ];

  const selectedApp = $derived(apps.find((app) => app.id === ui.selectedAppId) ?? null);

  function selectTab(tab: Exclude<AppsMode, 'gaming'>) {
    ui.appsMode = tab;
    ui.selectedAppId = '';
    pendingDelete = null;
    pendingRollback = null;
  }

  function openGaming() {
    ui.appsMode = 'gaming';
    ui.selectedAppId = '';
  }

  function backToApps() {
    ui.appsMode = 'apps';
  }

  function demoAction(actionKey: TranslationKey) {
    showToast(t('toast.demo', { action: t(actionKey) }));
  }

  function confirmDelete(id: string) {
    pendingDelete = null;
    showToast(t('toast.demo', { action: t('deploy.delete') }));
  }

  function confirmRollback(key: string, rev: string) {
    pendingRollback = null;
    showToast(t('toast.demo', { action: `${t('apps.rollback')} → ${rev}` }));
  }
</script>

{#if ui.appsMode === 'gaming'}
  <GamingView {t} {lang} {showToast} onBack={backToApps} />
{:else}
  <div class="pv-view pv-apps">
    <header class="pv-view-head">
      <div class="pv-view-head-main">
        <p class="pv-kicker mono">APP.03 // production registry</p>
        <h1>{t('apps.title')}</h1>
        <p class="pv-view-sub">{t('apps.subtitle')}</p>
      </div>
      <div class="pv-view-head-side">
        <span class="pv-chip mono">{apps.length} · {t('apps.tab.apps')}</span>
      </div>
    </header>

    {#if selectedApp}
      <div class="pv-app-detail">
        <button type="button" class="pv-back-btn" onclick={() => (ui.selectedAppId = '')}>
          <Icon name="arrowLeft" size={16} />
          {t('apps.back')}
        </button>

        <div class="pv-app-detail-head">
          <div>
            <h2>{t(selectedApp.nameKey)}</h2>
            <span class="mono pv-app-host">{selectedApp.host}</span>
          </div>
          <div class="pv-app-detail-actions">
            <span class="pv-chip tone-ok">
              <span class="pv-dot ok"></span>
              {t('status.healthy')}
            </span>
            <button type="button" class="pv-btn" onclick={() => demoAction('apps.open')}>
              <Icon name="external" size={16} />
              {t('apps.open')}
            </button>
          </div>
        </div>

        <div class="pv-app-detail-grid">
          <section class="pv-panel">
            <header class="pv-panel-head">
              <div class="pv-panel-title">
                <span class="pv-panel-code mono">A-01</span>
                <h3>{t('apps.currentRevision')}</h3>
              </div>
            </header>
            <dl class="pv-kv-list">
              <div>
                <dt>{t('apps.revision')}</dt>
                <dd class="mono">{selectedApp.revision} · {selectedApp.ref}</dd>
              </div>
              <div>
                <dt>{t('apps.deployedLabel')}</dt>
                <dd>{relativeTime(lang, selectedApp.minutesAgo)}</dd>
              </div>
              <div>
                <dt>{t('apps.port')}</dt>
                <dd class="mono">{selectedApp.port}</dd>
              </div>
              <div>
                <dt>{t('apps.previews')}</dt>
                <dd class="mono">{selectedApp.previewCount}</dd>
              </div>
            </dl>
          </section>

          <section class="pv-panel">
            <header class="pv-panel-head">
              <div class="pv-panel-title">
                <span class="pv-panel-code mono">A-02</span>
                <h3>{t('apps.rollbackTarget')}</h3>
              </div>
            </header>
            {#if selectedApp.previous}
              <p class="pv-rollback-sha mono">{selectedApp.previous}</p>
              {#if pendingRollback === `app:${selectedApp.id}`}
                <div class="pv-inline-confirm">
                  <p>{t('apps.confirmRollback', { rev: selectedApp.previous })}</p>
                  <div class="pv-sheet-actions">
                    <button
                      type="button"
                      class="pv-btn pv-btn-danger pv-btn-sm"
                      onclick={() => confirmRollback(`app:${selectedApp.id}`, selectedApp.previous ?? '')}
                    >
                      {t('apps.rollback')}
                    </button>
                    <button type="button" class="pv-btn pv-btn-sm" onclick={() => (pendingRollback = null)}>
                      {t('common.cancel')}
                    </button>
                  </div>
                </div>
              {:else}
                <button
                  type="button"
                  class="pv-btn"
                  onclick={() => (pendingRollback = `app:${selectedApp.id}`)}
                >
                  <Icon name="refresh" size={16} />
                  {t('apps.rollback')}
                </button>
              {/if}
            {:else}
              <p class="pv-muted">—</p>
            {/if}
          </section>

          <section class="pv-panel pv-app-history">
            <header class="pv-panel-head">
              <div class="pv-panel-title">
                <span class="pv-panel-code mono">A-03</span>
                <h3>{t('apps.revisionHistory')}</h3>
              </div>
            </header>
            <ul class="pv-history-list">
              {#each selectedApp.revisions as revision (revision.sha)}
                <li>
                  <span class="mono pv-history-sha">{revision.sha}</span>
                  <span class="mono">{revision.ref}</span>
                  <span class="mono">{relativeTime(lang, revision.minutesAgo)}</span>
                </li>
              {/each}
            </ul>
          </section>
        </div>
      </div>
    {:else}
      <div class="pv-tabs" role="group" aria-label={t('apps.title')}>
        {#each tabs as tab (tab.id)}
          <button
            type="button"
            class={`pv-tab ${ui.appsMode === tab.id ? 'active' : ''}`}
            aria-pressed={ui.appsMode === tab.id}
            onclick={() => selectTab(tab.id)}
          >
            {t(tab.key)}
          </button>
        {/each}
      </div>

      {#if ui.appsMode === 'apps'}
        <section class="pv-gaming-card">
          <div class="pv-gaming-card-main">
            <span class="pv-gaming-icon"><Icon name="gamepad" size={24} /></span>
            <div>
              <h2>{t('apps.gaming.title')}</h2>
              <p>{t('apps.gaming.desc')}</p>
            </div>
          </div>
          <div class="pv-gaming-card-stats">
            <div>
              <span class="mono">{t('apps.gaming.tower')}</span>
              <strong>{t('status.online')}</strong>
            </div>
            <div>
              <span class="mono">{t('apps.gaming.tv')}</span>
              <strong>{t('gaming.device')}</strong>
            </div>
            <div>
              <span class="mono">{t('apps.gaming.bench')}</span>
              <strong class="mono">142 fps · 96 1% low</strong>
            </div>
          </div>
          <button type="button" class="pv-btn pv-btn-primary pv-gaming-open" onclick={openGaming}>
            <Icon name="play" size={16} />
            {t('apps.gaming.open')}
            <Icon name="arrowRight" size={16} />
          </button>
        </section>

        <div class="pv-app-grid">
          {#each apps as app (app.id)}
            <article class="pv-panel pv-app-card">
              <header class="pv-app-head">
                <div class="pv-app-title">
                  <h3>{t(app.nameKey)}</h3>
                  <span class="mono pv-app-host">{app.host}</span>
                </div>
                <span class="pv-chip tone-ok">
                  <span class="pv-dot ok"></span>
                  {t('status.healthy')}
                </span>
              </header>
              <dl class="pv-kv-grid">
                <div>
                  <dt>{t('apps.revision')}</dt>
                  <dd class="mono">{app.revision} · {app.ref}</dd>
                </div>
                <div>
                  <dt>{t('apps.history')}</dt>
                  <dd class="mono">{app.revisionCount}</dd>
                </div>
                <div>
                  <dt>{t('apps.previews')}</dt>
                  <dd class="mono">{app.previewCount}</dd>
                </div>
                <div>
                  <dt>{t('apps.port')}</dt>
                  <dd class="mono">{app.port}</dd>
                </div>
              </dl>
              {#if app.previous}
                <p class="pv-rollback-hint mono">
                  {t('apps.rollbackTarget')}: <strong>{app.previous}</strong>
                </p>
              {/if}
              <footer class="pv-app-foot">
                <span class="mono">{t('apps.deployed', { time: relativeTime(lang, app.minutesAgo) })}</span>
                <button
                  type="button"
                  class="pv-btn pv-btn-sm"
                  onclick={() => (ui.selectedAppId = app.id)}
                >
                  {t('apps.open')}
                  <Icon name="arrowRight" size={15} />
                </button>
              </footer>
            </article>
          {/each}
        </div>
      {:else if ui.appsMode === 'deployments'}
        <div class="pv-deploy-grid">
          <section class="pv-panel">
            <header class="pv-panel-head">
              <div class="pv-panel-title">
                <span class="pv-panel-code mono">D-01</span>
                <h2>{t('deploy.previews')}</h2>
              </div>
              <span class="pv-chip mono">{previewDeployments.length}</span>
            </header>
            <div class="pv-deploy-list">
              {#each previewDeployments as dep (dep.id)}
                <div class="pv-deploy-row">
                  <div class="pv-deploy-main">
                    <strong class="mono">{dep.host}</strong>
                    <span class="mono">
                      {dep.repo} · {relativeTime(lang, dep.minutesAgo)} · {t('deploy.expires', { n: dep.expiresDays })}
                    </span>
                  </div>
                  <span class={`pv-chip tone-${dep.health === 'healthy' ? 'ok' : 'danger'}`}>
                    <span class="pv-dot"></span>
                    {dep.health === 'healthy' ? t('status.healthy') : t('status.failed')}
                  </span>
                  {#if pendingDelete === dep.id}
                    <div class="pv-inline-confirm">
                      <p>{t('deploy.confirmDelete', { id: dep.id })}</p>
                      <div class="pv-sheet-actions">
                        <button
                          type="button"
                          class="pv-btn pv-btn-danger pv-btn-sm"
                          onclick={() => confirmDelete(dep.id)}
                        >
                          {t('deploy.delete')}
                        </button>
                        <button
                          type="button"
                          class="pv-btn pv-btn-sm"
                          onclick={() => (pendingDelete = null)}
                        >
                          {t('common.cancel')}
                        </button>
                      </div>
                    </div>
                  {:else}
                    <button
                      type="button"
                      class="pv-btn pv-btn-sm pv-btn-ghost-danger"
                      onclick={() => (pendingDelete = dep.id)}
                    >
                      <Icon name="x" size={14} />
                      {t('deploy.delete')}
                    </button>
                  {/if}
                </div>
              {/each}
            </div>
          </section>

          <section class="pv-panel">
            <header class="pv-panel-head">
              <div class="pv-panel-title">
                <span class="pv-panel-code mono">D-02</span>
                <h2>{t('deploy.production')}</h2>
              </div>
              <span class="pv-chip mono">{apps.length}</span>
            </header>
            <div class="pv-deploy-list">
              {#each apps as app (app.id)}
                <div class="pv-deploy-row">
                  <div class="pv-deploy-main">
                    <strong>{t(app.nameKey)}</strong>
                    <span class="mono">{app.host} · {app.revision}</span>
                  </div>
                  <span class="pv-chip tone-ok">
                    <span class="pv-dot ok"></span>
                    {t('status.healthy')}
                  </span>
                </div>
              {/each}
            </div>
          </section>

          <section class="pv-panel pv-deploy-system">
            <header class="pv-panel-head">
              <div class="pv-panel-title">
                <span class="pv-panel-code mono">D-03</span>
                <h2>{t('deploy.system')}</h2>
              </div>
              <span class="pv-chip mono">{systemDeployments.length}</span>
            </header>
            <div class="pv-deploy-list">
              {#each systemDeployments as dep (dep.id)}
                <div class="pv-deploy-row">
                  <div class="pv-deploy-main">
                    <strong>{dep.repo} <span class="mono">→ {dep.target}</span></strong>
                    <span class="mono">
                      {dep.sha} · {dep.phase ?? t('deploy.production')} · {relativeTime(lang, dep.minutesAgo)}
                    </span>
                    {#if dep.rollbackTarget}
                      <span class="mono pv-rollback-hint">
                        {t('apps.rollbackTarget')}: {dep.rollbackTarget}
                      </span>
                    {/if}
                  </div>
                  <span class={`pv-chip tone-${dep.status === 'healthy' ? 'ok' : 'info'}`}>
                    <span class="pv-dot"></span>
                    {dep.status === 'healthy' ? t('status.healthy') : t('status.running')}
                  </span>
                  {#if dep.rollbackTarget}
                    {#if pendingRollback === `sys:${dep.id}`}
                      <div class="pv-inline-confirm">
                        <p>{t('apps.confirmRollback', { rev: dep.rollbackTarget })}</p>
                        <div class="pv-sheet-actions">
                          <button
                            type="button"
                            class="pv-btn pv-btn-danger pv-btn-sm"
                            onclick={() => confirmRollback(`sys:${dep.id}`, dep.rollbackTarget ?? '')}
                          >
                            {t('apps.rollback')}
                          </button>
                          <button
                            type="button"
                            class="pv-btn pv-btn-sm"
                            onclick={() => (pendingRollback = null)}
                          >
                            {t('common.cancel')}
                          </button>
                        </div>
                      </div>
                    {:else}
                      <button
                        type="button"
                        class="pv-btn pv-btn-sm"
                        onclick={() => (pendingRollback = `sys:${dep.id}`)}
                      >
                        {t('apps.rollback')}
                      </button>
                    {/if}
                  {/if}
                </div>
              {/each}
            </div>
          </section>
        </div>
      {:else}
        <div class="pv-github-grid">
          <section class="pv-panel pv-github-status">
            <header class="pv-panel-head">
              <div class="pv-panel-title">
                <span class="pv-panel-code mono">GH-01</span>
                <h2>{t('github.title')}</h2>
              </div>
              <span class="pv-chip tone-ok">
                <span class="pv-dot ok"></span>
                {t('github.webhook')}
              </span>
            </header>
            <dl class="pv-kv-list">
              <div>
                <dt>{t('github.installed')}</dt>
                <dd>{t('status.online')}</dd>
              </div>
              <div>
                <dt>{t('github.webhook')}</dt>
                <dd class="mono">POST /api/github/webhook</dd>
              </div>
              <div>
                <dt>Repos</dt>
                <dd>{t('github.repos')}</dd>
              </div>
            </dl>
            <button type="button" class="pv-btn" onclick={() => demoAction('github.create')}>
              <Icon name="external" size={16} />
              {t('github.create')}
            </button>
          </section>

          <section class="pv-panel">
            <header class="pv-panel-head">
              <div class="pv-panel-title">
                <span class="pv-panel-code mono">GH-02</span>
                <h2>{t('github.events')}</h2>
              </div>
              <span class="pv-chip mono">{githubEvents.length}</span>
            </header>
            <ul class="pv-event-list">
              {#each githubEvents as event (event.id)}
                <li>
                  <span class={`pv-dot tone-${event.tone}`}></span>
                  <div class="pv-event-main">
                    <strong class="mono">{event.text}</strong>
                    <span class="mono">{event.detail} · {relativeTime(lang, event.minutesAgo)}</span>
                  </div>
                  <span class={`pv-chip tone-${event.tone}`}>
                    {event.tone === 'danger' ? t('status.failed') : t('status.ok')}
                  </span>
                </li>
              {/each}
            </ul>
          </section>
        </div>
      {/if}
    {/if}
  </div>
{/if}
