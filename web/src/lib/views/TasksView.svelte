<script lang="ts">
  import { onMount } from 'svelte';
  import Icon from '../Icon.svelte';
  import TaskRow from '../TaskRow.svelte';
  import { roving } from '../a11y';
  import { settings, t } from '../settings.svelte';
  import type { TaskLike } from '../task-display';

  type Worker = {
    id: string;
    name: string;
    kind: string;
    online: boolean;
    version?: string;
    error?: string;
  };

  type Filter = 'all' | 'active' | 'waiting' | 'completed' | 'failed';

  let { onnewtask }: { onnewtask: () => void } = $props();

  let workers = $state<Worker[]>([]);
  let tasks = $state<TaskLike[]>([]);
  let loading = $state(true);
  let error = $state('');
  let filter = $state<Filter>('all');
  let search = $state('');
  let lastUpdated = $state('');

  async function getJSON<T>(url: string): Promise<T> {
    const response = await fetch(url);
    const body = await response.json().catch(() => ({}));
    if (!response.ok) throw new Error((body as { error?: string }).error || `HTTP ${response.status}`);
    return body as T;
  }

  async function load() {
    try {
      const [workerData, taskData] = await Promise.all([
        getJSON<{ workers: Worker[] }>('/api/workers'),
        getJSON<{ tasks: TaskLike[] }>('/api/tasks'),
      ]);
      workers = workerData.workers ?? [];
      tasks = taskData.tasks ?? [];
      error = '';
      lastUpdated = new Date().toLocaleTimeString(settings.lang, { hour: '2-digit', minute: '2-digit' });
    } catch (err) {
      error = err instanceof Error ? err.message : t('tasks.loadFailed');
    } finally {
      loading = false;
    }
  }

  let filters = $derived.by(() => {
    const count = (key: Filter) => {
      if (key === 'all') return tasks.length;
      if (key === 'active') return tasks.filter((task) => task.status === 'running' || task.status === 'queued').length;
      if (key === 'waiting') return tasks.filter((task) => task.status === 'waiting').length;
      if (key === 'completed') return tasks.filter((task) => task.status === 'completed').length;
      return tasks.filter((task) => task.status === 'failed' || task.status === 'cancelled').length;
    };
    return (['all', 'active', 'waiting', 'completed', 'failed'] as Filter[]).map((key) => ({
      key,
      label:
        key === 'all'
          ? t('tasks.filter.all')
          : key === 'active'
            ? t('tasks.filter.active')
            : key === 'waiting'
              ? t('tasks.filter.waiting')
              : key === 'completed'
                ? t('tasks.filter.completed')
                : t('tasks.filter.failed'),
      count: count(key),
    }));
  });

  let filteredTasks = $derived.by(() => {
    const q = search.trim().toLowerCase();
    return tasks.filter((task) => {
      let matchesFilter = true;
      if (filter === 'active') matchesFilter = task.status === 'running' || task.status === 'queued';
      else if (filter === 'waiting') matchesFilter = task.status === 'waiting';
      else if (filter === 'completed') matchesFilter = task.status === 'completed';
      else if (filter === 'failed') matchesFilter = task.status === 'failed' || task.status === 'cancelled';
      if (!matchesFilter) return false;
      if (!q) return true;
      return `${task.title} ${task.repo ?? ''} ${task.agent} ${task.worker_id ?? ''} ${task.prompt ?? ''}`
        .toLowerCase()
        .includes(q);
    });
  });

  let onlineWorkers = $derived(workers.filter((worker) => worker.online).length);

  onMount(() => {
    void load();
    const timer = setInterval(() => {
      if (!document.hidden) void load();
    }, 5000);
    return () => clearInterval(timer);
  });
</script>

<div class="page-head">
  <div>
    <h1 class="page-title">{t('tasks.title')}</h1>
    <p class="page-sub">{t('tasks.subtitle')}</p>
  </div>
</div>

<div class="worker-strip">
  {#if workers.length === 0 && !loading}
    <span>{t('tasks.noWorkers')}</span>
  {:else}
    <span>{t('tasks.workers')} · {onlineWorkers} {t('tasks.online')}</span>
    {#each workers as worker (worker.id)}
      <span class={`worker-chip ${worker.online ? '' : 'offline'}`}>
        <span class={`dot ${worker.online ? 'ok' : ''}`}></span>
        {worker.name || worker.id}
        <span class="faint">{worker.kind}</span>
      </span>
    {/each}
  {/if}
  {#if lastUpdated}
    <span class="faint topbar-updated">{t('context.updated', { time: lastUpdated })}</span>
  {/if}
</div>

{#if error}
  <div class="view-alerts">
    <div class="inline-alert error" role="alert">
      <Icon name="alert" size={15} />
      <span>{error}</span>
    </div>
  </div>
{/if}

<div class="toolbar">
  <div
    class="segmented"
    role="radiogroup"
    aria-label={t('tasks.filterLabel')}
    {@attach roving({ orientation: 'horizontal', activate: true })}
  >
    {#each filters as item (item.key)}
      <button
        type="button"
        role="radio"
        class={`seg-btn ${filter === item.key ? 'active' : ''}`}
        aria-checked={filter === item.key}
        data-roving-item
        onclick={() => (filter = item.key)}
      >
        {item.label}
        <span class="seg-count">{item.count}</span>
      </button>
    {/each}
  </div>
  <div class="search-input-wrap">
    <Icon name="search" size={14} />
    <input
      class="input"
      type="search"
      bind:value={search}
      placeholder={t('tasks.searchPlaceholder')}
      aria-label={t('tasks.searchPlaceholder')}
    />
  </div>
</div>

<section class="surface" aria-label={t('tasks.title')}>
  {#if loading && tasks.length === 0}
    <div class="surface-body stack-sm" aria-hidden="true">
      <div class="skeleton skeleton-row"></div>
      <div class="skeleton skeleton-row"></div>
      <div class="skeleton skeleton-row"></div>
      <div class="skeleton skeleton-row"></div>
    </div>
  {:else if filteredTasks.length === 0}
    <div class="empty-state">
      <span class="empty-icon"><Icon name="tasks" size={17} /></span>
      <strong>{t('tasks.empty')}</strong>
      <p>{t('overview.noTasksHint')}</p>
      {#if tasks.length === 0}
        <button type="button" class="btn btn-primary btn-sm top-gap" onclick={onnewtask}>
          <Icon name="plus" size={14} />
          {t('tasks.new')}
        </button>
      {/if}
    </div>
  {:else}
    <div class="row-list" {@attach roving({ orientation: 'vertical' })}>
      {#each filteredTasks as task (task.id)}
        <TaskRow {task} />
      {/each}
    </div>
  {/if}
</section>
