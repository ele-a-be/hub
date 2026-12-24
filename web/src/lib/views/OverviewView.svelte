<script lang="ts">
  import { onMount } from 'svelte';
  import Icon from '../Icon.svelte';
  import TaskRow from '../TaskRow.svelte';
  import { roving } from '../a11y';
  import { t } from '../settings.svelte';
  import { formatGB, formatReset, formatUptime } from '../format';
  import type { TaskLike } from '../task-display';

  type Meter = { status?: string; percent?: number; resetsAt?: string };
  type Usage = { rolling?: Meter; weekly?: Meter; monthly?: Meter };
  type Service = { id: string; name: string; active: boolean };
  type Overview = {
    host: {
      hostname: string;
      uptime_seconds: number;
      loadavg: string;
      mem_total_kb: number;
      mem_available_kb: number;
      mem_used_kb: number;
    };
    services: Service[];
    meta: { version: string; alert_email: string; from_email: string; environment: string };
    generated_at: string;
  };

  let {
    overview,
    usage,
    overviewError,
    usageError,
  }: {
    overview: Overview | null;
    usage: Usage | null;
    overviewError: string | null;
    usageError: string | null;
  } = $props();

  let tasks = $state<TaskLike[]>([]);
  let tasksLoading = $state(true);
  let tasksError = $state('');

  let memoryPercent = $derived(
    overview && overview.host.mem_total_kb > 0
      ? Math.round((overview.host.mem_used_kb / overview.host.mem_total_kb) * 100)
      : 0
  );

  let meters = $derived.by(() => {
    if (!usage) return [];
    return [
      { key: 'overview.usage.rolling', meter: usage.rolling },
      { key: 'overview.usage.weekly', meter: usage.weekly },
      { key: 'overview.usage.monthly', meter: usage.monthly },
    ] as const;
  });

  let servicesUp = $derived((overview?.services ?? []).filter((service) => service.active).length);
  let servicesTotal = $derived(overview?.services.length ?? 0);

  async function loadTasks() {
    try {
      const response = await fetch('/api/tasks');
      const body = await response.json().catch(() => ({}));
      if (!response.ok) throw new Error((body as { error?: string }).error || `HTTP ${response.status}`);
      tasks = (body as { tasks?: TaskLike[] }).tasks ?? [];
      tasksError = '';
    } catch (err) {
      tasksError = err instanceof Error ? err.message : t('tasks.loadFailed');
    } finally {
      tasksLoading = false;
    }
  }

  function memoryTone(percent: number) {
    if (percent >= 90) return 'danger';
    if (percent >= 75) return 'warn';
    return '';
  }

  function usageTone(percent: number) {
    if (percent >= 90) return 'danger';
    if (percent >= 70) return 'warn';
    return 'accent';
  }

  onMount(() => {
    void loadTasks();
    const timer = setInterval(() => {
      if (!document.hidden) void loadTasks();
    }, 10000);
    return () => clearInterval(timer);
  });
</script>

<div class="page-head">
  <div>
    <div class="header-meta">
      <span class="badge badge-ok"><span class="dot ok"></span>{t('status.allNominal')}</span>
      <span class="badge">{t('status.tailscale')}</span>
      {#if overview}<span class="badge badge-mono">v{overview.meta.version}</span>{/if}
    </div>
    <h1 class="page-title">{t('overview.title')}</h1>
    <p class="page-sub">{t('overview.subtitle')}</p>
  </div>
</div>

<div class="section-stack">
  {#if overviewError || usageError}
    <div class="view-alerts">
      {#if overviewError}
        <div class="inline-alert error" role="alert">
          <Icon name="alert" size={15} />
          <span>{t('overview.host')}: {overviewError}</span>
        </div>
      {/if}
      {#if usageError}
        <div class="inline-alert warning" role="alert">
          <Icon name="alert" size={15} />
          <span>{t('overview.usage')}: {usageError}</span>
        </div>
      {/if}
    </div>
  {/if}

  <section class="surface" aria-labelledby="overview-system">
    <div class="surface-header">
      <div class="surface-heading">
        <h2 id="overview-system" class="surface-title">{t('overview.systemStatus')}</h2>
        <p class="surface-desc">{t('overview.host')}: {overview?.host.hostname ?? 'vps1'}</p>
      </div>
      <span class="badge badge-mono">{t('overview.vcpu', { n: 2 })} · {t('status.tailscale')}</span>
    </div>

    {#if overview}
      <div class="pulse-grid">
        <div class="pulse-cell">
          <div class="pulse-label"><Icon name="hardDrive" size={14} /> {t('overview.memory')}</div>
          <div class="pulse-value">
            {formatGB(overview.host.mem_used_kb)} <small>/ {formatGB(overview.host.mem_total_kb)} GiB</small>
          </div>
          <div
            class="meter"
            role="progressbar"
            aria-valuemin="0"
            aria-valuemax="100"
            aria-valuenow={memoryPercent}
            aria-label={t('overview.memory')}
          >
            <div class={`meter-fill ${memoryTone(memoryPercent)}`} style={`width:${Math.min(memoryPercent, 100)}%`}></div>
          </div>
          <p class="pulse-sub">
            {formatGB(overview.host.mem_available_kb)} GiB · {t('overview.memoryUsedPct', { percent: memoryPercent })}
          </p>
        </div>

        <div class="pulse-cell">
          <div class="pulse-label"><Icon name="clock" size={14} /> {t('overview.uptime')}</div>
          <div class="pulse-value">{formatUptime(overview.host.uptime_seconds)}</div>
          <p class="pulse-sub">{overview.host.hostname}</p>
        </div>

        <div class="pulse-cell">
          <div class="pulse-label"><Icon name="bolt" size={14} /> {t('overview.load')}</div>
          <div class="pulse-value">{overview.host.loadavg.split(' ').slice(0, 2).join(' / ')}</div>
          <p class="pulse-sub">{t('overview.vcpu', { n: 2 })}</p>
        </div>

        <div class="pulse-cell">
          <div class="pulse-label"><Icon name="layers" size={14} /> {t('overview.services')}</div>
          <div class="pulse-value">{servicesUp} <small>/ {servicesTotal}</small></div>
          <p class="pulse-sub">{t('overview.servicesOnline', { up: servicesUp, total: servicesTotal })}</p>
        </div>
      </div>

      <div class="service-strip" aria-label={t('overview.services')}>
        {#each overview.services as service (service.id)}
          <span class="service-chip">
            <span class={`dot ${service.active ? 'ok' : 'danger'}`}></span>
            <span>{service.name}</span>
            <span class="state">{service.active ? t('status.up') : t('status.down')}</span>
          </span>
        {/each}
      </div>
    {:else}
      <div class="empty-state">
        <span class="empty-icon"><Icon name="server" size={17} /></span>
        <strong>{t('overview.host')}</strong>
        <p>{overviewError || t('status.connecting')}</p>
      </div>
    {/if}
  </section>

  <section class="surface" aria-labelledby="overview-usage">
    <div class="surface-header">
      <div class="surface-heading">
        <h2 id="overview-usage" class="surface-title">{t('overview.usage')}</h2>
        <p class="surface-desc">{t('overview.usageHint')}</p>
      </div>
      {#if usage}
        <span class="badge badge-ok"><span class="dot ok"></span>{t('overview.withinAllowance')}</span>
      {/if}
    </div>

    {#if usageError && !usage}
      <div class="empty-state">
        <span class="empty-icon"><Icon name="alert" size={17} /></span>
        <strong>{t('overview.usage')}</strong>
        <p>{usageError}</p>
      </div>
    {:else if usage}
      <div class="usage-grid">
        {#each meters as item (item.key)}
          <div class="usage-cell">
            <div class="usage-head">
              <span class="usage-name">{t(item.key)}</span>
              <span class="usage-value">{item.meter?.percent ?? 0}%</span>
            </div>
            <div
              class="meter"
              role="progressbar"
              aria-valuemin="0"
              aria-valuemax="100"
              aria-valuenow={item.meter?.percent ?? 0}
              aria-label={t(item.key)}
            >
              <div
                class={`meter-fill ${usageTone(item.meter?.percent ?? 0)}`}
                style={`width:${Math.min(item.meter?.percent ?? 0, 100)}%`}
              ></div>
            </div>
            <p class="usage-hint">
              {item.meter?.resetsAt
                ? t('overview.usageReset', { time: formatReset(item.meter.resetsAt) })
                : t(item.key)}
            </p>
          </div>
        {/each}
      </div>
      <p class="inline-note">{t('overview.usageNote')}</p>
    {:else}
      <div class="surface-body"><div class="inline-alert info">{t('status.connecting')}</div></div>
    {/if}
  </section>

  <section class="surface" aria-labelledby="overview-tasks">
    <div class="surface-header">
      <div class="surface-heading">
        <h2 id="overview-tasks" class="surface-title">{t('overview.recentTasks')}</h2>
      </div>
      <a class="btn-link" href="/tasks">
        {t('common.viewAll')}
        <Icon name="arrowRight" size={14} />
      </a>
    </div>

    {#if tasksError}
      <div class="surface-body">
        <div class="inline-alert error" role="alert">
          <Icon name="alert" size={15} />
          <span>{tasksError}</span>
        </div>
      </div>
    {:else if tasksLoading}
      <div class="surface-body stack-sm" aria-hidden="true">
        <div class="skeleton skeleton-row"></div>
        <div class="skeleton skeleton-row"></div>
        <div class="skeleton skeleton-row"></div>
      </div>
    {:else if tasks.length === 0}
      <div class="empty-state">
        <span class="empty-icon"><Icon name="tasks" size={17} /></span>
        <strong>{t('overview.noTasksTitle')}</strong>
        <p>{t('overview.noTasksHint')}</p>
      </div>
    {:else}
      <div class="row-list" {@attach roving({ orientation: 'vertical' })}>
        {#each tasks.slice(0, 5) as task (task.id)}
          <TaskRow {task} />
        {/each}
      </div>
    {/if}
  </section>

  <section class="surface" aria-labelledby="overview-explore">
    <div class="surface-header">
      <h2 id="overview-explore" class="surface-title">{t('overview.explore')}</h2>
    </div>
    <div class="explore-grid">
      <a class="explore-link" href="/apps">
        <span class="explore-icon"><Icon name="apps" size={15} /></span>
        <span>
          <strong>{t('apps.title')}</strong>
          <span>{t('overview.exploreApps')}</span>
        </span>
      </a>
      <a class="explore-link" href="/apps/gaming">
        <span class="explore-icon"><Icon name="gamepad" size={15} /></span>
        <span>
          <strong>{t('gaming.title')}</strong>
          <span>{t('overview.exploreGaming')}</span>
        </span>
      </a>
      <a class="explore-link" href="/knowledge">
        <span class="explore-icon"><Icon name="knowledge" size={15} /></span>
        <span>
          <strong>{t('nav.knowledge')}</strong>
          <span>{t('overview.exploreKnowledge')}</span>
        </span>
      </a>
    </div>
  </section>
</div>
