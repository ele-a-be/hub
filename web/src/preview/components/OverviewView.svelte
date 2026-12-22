<script lang="ts">
  import type { Lang, TranslationKey } from '../lib/i18n';
  import Icon from '../lib/Icon.svelte';
  import {
    formatPercent,
    relativeTime,
    resetClock,
    resetDayClock,
  } from '../lib/format';
  import {
    hostStats,
    services,
    statusTone,
    tasks,
    usageMeters,
    workers,
  } from '../lib/mock';
  import type { PrimaryView } from '../lib/nav';
  import type { PreviewUiState } from '../lib/state';

  let {
    t,
    lang,
    ui,
    navigate,
    openKnowledge,
    openTask,
    openNewTask,
    openSystem,
  }: {
    t: (key: TranslationKey, vars?: Record<string, string | number>) => string;
    lang: Lang;
    ui: PreviewUiState;
    navigate: (view: PrimaryView) => void;
    openKnowledge: () => void;
    openTask: (id: string) => void;
    openNewTask: () => void;
    openSystem: () => void;
  } = $props();

  const activeServices = $derived(services.filter((service) => service.active).length);
  const recentTasks = $derived(tasks.slice(0, 4));

  function resetLabel(kind: 'clock' | 'weekday', minutes: number): string {
    return kind === 'clock' ? resetClock(lang, minutes) : resetDayClock(lang, minutes);
  }
</script>

<div class="pv-view pv-overview">
  <header class="pv-view-head">
    <div class="pv-view-head-main">
      <p class="pv-kicker mono">SYS.01 // {t('overview.generated')}</p>
      <h1>{t('overview.title')}</h1>
      <p class="pv-view-sub">{t('overview.subtitle')}</p>
    </div>
    <div class="pv-view-head-side">
      <span class="pv-chip pv-chip-ok"><span class="pv-dot ok"></span>{t('status.allNominal')}</span>
      <span class="pv-chip mono">{t('status.tailscale')}</span>
    </div>
  </header>

  <div class="pv-quick-actions">
    <button type="button" class="pv-quick-btn pv-quick-primary" onclick={openNewTask}>
      <Icon name="plus" size={18} />
      <span>{t('overview.quick.newTask')}</span>
      <Icon name="arrowRight" size={15} className="pv-quick-arrow" />
    </button>
    <button type="button" class="pv-quick-btn" onclick={() => navigate('apps')}>
      <Icon name="apps" size={18} />
      <span>{t('overview.quick.apps')}</span>
      <Icon name="chevronRight" size={15} className="pv-quick-arrow" />
    </button>
    <button type="button" class="pv-quick-btn" onclick={openKnowledge}>
      <Icon name="knowledge" size={18} />
      <span>{t('overview.quick.knowledge')}</span>
      <Icon name="chevronRight" size={15} className="pv-quick-arrow" />
    </button>
    <button type="button" class="pv-quick-btn" onclick={openSystem}>
      <Icon name="settings" size={18} />
      <span>{t('overview.quick.settings')}</span>
      <Icon name="chevronRight" size={15} className="pv-quick-arrow" />
    </button>
  </div>

  <div class="pv-ov-grid">
    <section class="pv-panel pv-panel-host">
      <header class="pv-panel-head">
        <div class="pv-panel-title">
          <span class="pv-panel-code mono">H-01</span>
          <h2>{t('overview.host')}</h2>
        </div>
        <span class="pv-chip mono">vps1</span>
      </header>
      <div class="pv-host-body">
        <div
          class="pv-ring"
          style={`--val:${hostStats.memoryPercent}`}
          role="img"
          aria-label={`${t('overview.memory')} ${hostStats.memoryPercent}%`}
        >
          <div class="pv-ring-inner">
            <strong>{formatPercent(lang, hostStats.memoryPercent)}</strong>
            <span>{t('overview.memory')}</span>
          </div>
        </div>
        <dl class="pv-kv-list">
          <div>
            <dt>{t('overview.uptime')}</dt>
            <dd class="mono">{hostStats.uptime}</dd>
          </div>
          <div>
            <dt>{t('overview.load')}</dt>
            <dd class="mono">{hostStats.load}</dd>
          </div>
          <div>
            <dt>{t('overview.memory')}</dt>
            <dd class="mono">{hostStats.memUsed} / {hostStats.memTotal} GB</dd>
          </div>
          <div>
            <dt>CPU</dt>
            <dd class="mono">{hostStats.cpu}</dd>
          </div>
        </dl>
      </div>
    </section>

    <section class="pv-panel pv-panel-usage">
      <header class="pv-panel-head">
        <div class="pv-panel-title">
          <span class="pv-panel-code mono">Q-02</span>
          <h2>{t('overview.usage')}</h2>
        </div>
        <span class="pv-chip mono">OpenCode Go</span>
      </header>
      <div class="pv-usage-list">
        {#each usageMeters as meter (meter.key)}
          <div class="pv-meter">
            <div class="pv-meter-head">
              <span>{t(meter.key)}</span>
              <span class="mono pv-meter-value">{formatPercent(lang, meter.percent)}</span>
            </div>
            <div
              class="pv-meter-track"
              role="progressbar"
              aria-valuemin="0"
              aria-valuemax="100"
              aria-valuenow={meter.percent}
              aria-label={t(meter.key)}
            >
              <span class="pv-meter-fill" style={`--val:${meter.percent}`}></span>
            </div>
            <span class="pv-meter-hint mono">
              {t('overview.usage.reset', { time: resetLabel(meter.resetKind, meter.resetMinutes) })}
            </span>
          </div>
        {/each}
      </div>
    </section>

    <section class="pv-panel pv-panel-services">
      <header class="pv-panel-head">
        <div class="pv-panel-title">
          <span class="pv-panel-code mono">S-03</span>
          <h2>{t('overview.services')}</h2>
        </div>
        <span class="pv-chip mono pv-chip-ok">
          {t('overview.servicesCount', { up: activeServices, total: services.length })}
        </span>
      </header>
      <ul class="pv-service-list">
        {#each services as service (service.id)}
          <li>
            <span class="pv-service-name">
              <span class="pv-dot {service.active ? 'ok' : 'danger'}"></span>
              {service.nameKey ? t(service.nameKey) : service.name}
            </span>
            <span class="pv-service-state mono">
              {service.active ? t('status.up') : t('status.down')}
            </span>
          </li>
        {/each}
      </ul>
    </section>

    <section class="pv-panel pv-panel-recent">
      <header class="pv-panel-head">
        <div class="pv-panel-title">
          <span class="pv-panel-code mono">T-04</span>
          <h2>{t('overview.recent')}</h2>
        </div>
        <button type="button" class="pv-text-btn" onclick={() => navigate('tasks')}>
          {t('common.viewAll')}
          <Icon name="chevronRight" size={14} />
        </button>
      </header>
      <div class="pv-recent-list">
        {#each recentTasks as task (task.id)}
          <button type="button" class="pv-recent-row" onclick={() => openTask(task.id)}>
            <span class={`pv-status-mark tone-${statusTone(task.status)}`}>
              <span class="pv-dot"></span>
            </span>
            <span class="pv-recent-main">
              <strong>{t(task.titleKey)}</strong>
              <span class="mono">{task.repo} · {relativeTime(lang, task.minutesAgo)}</span>
            </span>
            <span class={`pv-chip tone-${statusTone(task.status)}`}>{t(task.statusKey)}</span>
            <Icon name="chevronRight" size={15} />
          </button>
        {/each}
      </div>
    </section>

    <section class="pv-panel pv-panel-workers">
      <header class="pv-panel-head">
        <div class="pv-panel-title">
          <span class="pv-panel-code mono">W-05</span>
          <h2>{t('overview.workers')}</h2>
        </div>
        <span class="pv-chip mono">{t('overview.workersHint')}</span>
      </header>
      <div class="pv-worker-list">
        {#each workers as worker (worker.id)}
          <div class="pv-worker-row">
            <span class={`pv-dot ${worker.status === 'online' ? 'ok' : 'standby'}`}></span>
            <span class="mono pv-worker-id">{worker.id}</span>
            <span class="pv-chip mono">{worker.kind}</span>
            <span class="pv-worker-state">
              {worker.status === 'online' ? t('status.online') : t('status.standby')}
            </span>
          </div>
        {/each}
      </div>
    </section>
  </div>
</div>
