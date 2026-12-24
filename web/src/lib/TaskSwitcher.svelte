<script lang="ts">
  import { onMount, tick } from 'svelte';
  import Icon from './Icon.svelte';
  import Sheet from './Sheet.svelte';
  import { formatDateTime } from './format';
  import { t } from './settings.svelte';
  import {
    taskBadgeClass,
    taskDotClass,
    taskSnippet,
    taskStatusLabel,
    type TaskLike,
  } from './task-display';

  let { taskId, title = '' }: { taskId: string; title?: string } = $props();

  let tasks = $state<TaskLike[]>([]);
  let loading = $state(true);
  let error = $state('');
  let query = $state('');
  let pickerOpen = $state(false);
  let drawerOpen = $state(false);
  let switcherEl = $state<HTMLDivElement | null>(null);
  let desktopTrigger = $state<HTMLButtonElement | null>(null);
  let alive = false;

  async function loadTasks() {
    try {
      const response = await fetch('/api/tasks');
      const body = await response.json().catch(() => ({}));
      if (!response.ok) {
        throw new Error((body as { error?: string }).error || `HTTP ${response.status}`);
      }
      if (!alive) return;
      tasks = (body as { tasks?: TaskLike[] }).tasks ?? [];
      error = '';
    } catch (err) {
      if (!alive) return;
      error = err instanceof Error ? err.message : t('tasks.loadFailed');
    } finally {
      if (alive) loading = false;
    }
  }

  let currentTask = $derived(tasks.find((task) => task.id === taskId) ?? null);
  let currentTitle = $derived(currentTask?.title || title || taskId);
  let filteredTasks = $derived.by(() => {
    const term = query.trim().toLowerCase();
    if (!term) return tasks;
    return tasks.filter((task) =>
      `${task.title} ${task.id} ${task.repo ?? ''} ${task.agent} ${task.worker_id ?? ''}`
        .toLowerCase()
        .includes(term)
    );
  });

  function closeOverlays() {
    pickerOpen = false;
    drawerOpen = false;
    query = '';
  }

  async function togglePicker() {
    if (pickerOpen) {
      pickerOpen = false;
      query = '';
      return;
    }
    query = '';
    pickerOpen = true;
    void loadTasks();
    await tick();
    if (pickerOpen) document.getElementById('task-switcher-search-popover')?.focus();
  }

  async function openDrawer() {
    query = '';
    drawerOpen = true;
    void loadTasks();
    await tick();
    if (drawerOpen) document.getElementById('task-switcher-search-drawer')?.focus();
  }

  $effect(() => {
    if (!pickerOpen) return;
    function onPointerDown(event: PointerEvent) {
      const target = event.target as Node | null;
      if (switcherEl && target && switcherEl.contains(target)) return;
      pickerOpen = false;
      query = '';
    }
    function onKeyDown(event: KeyboardEvent) {
      if (event.key !== 'Escape') return;
      pickerOpen = false;
      query = '';
      desktopTrigger?.focus();
    }
    document.addEventListener('pointerdown', onPointerDown, true);
    document.addEventListener('keydown', onKeyDown);
    return () => {
      document.removeEventListener('pointerdown', onPointerDown, true);
      document.removeEventListener('keydown', onKeyDown);
    };
  });

  $effect(() => {
    if (typeof window === 'undefined') return;
    const media = window.matchMedia('(max-width: 980px)');
    function onChange() {
      if (media.matches) pickerOpen = false;
      else drawerOpen = false;
    }
    media.addEventListener('change', onChange);
    return () => media.removeEventListener('change', onChange);
  });

  onMount(() => {
    alive = true;
    void loadTasks();
    const timer = setInterval(() => {
      if (!document.hidden) void loadTasks();
    }, 10000);
    return () => {
      alive = false;
      clearInterval(timer);
    };
  });
</script>

{#snippet searchBox(id: string)}
  <div class="task-switcher-search">
    <Icon name="search" size={14} />
    <input
      id={id}
      class="input task-switcher-input"
      type="search"
      bind:value={query}
      placeholder={t('tasks.searchPlaceholder')}
      aria-label={t('tasks.searchPlaceholder')}
      autocomplete="off"
      spellcheck="false"
    />
  </div>
{/snippet}

{#snippet taskList()}
  {#if loading && tasks.length === 0}
    <div class="task-switcher-loading" aria-hidden="true">
      <div class="skeleton skeleton-row"></div>
      <div class="skeleton skeleton-row"></div>
      <div class="skeleton skeleton-row"></div>
    </div>
  {:else if filteredTasks.length === 0}
    <div class="task-switcher-empty">
      <span class="empty-icon"><Icon name={error ? 'alert' : 'tasks'} size={16} /></span>
      <p>{error || t('tasks.switcherEmpty')}</p>
      {#if error}
        <button type="button" class="btn btn-secondary btn-sm" onclick={() => void loadTasks()}>
          <Icon name="refresh" size={14} />
          {t('common.retry')}
        </button>
      {/if}
    </div>
  {:else}
    {#if error}
      <div class="task-switcher-error" role="alert">
        <span>{error}</span>
        <button type="button" class="btn btn-secondary btn-sm" onclick={() => void loadTasks()}>
          <Icon name="refresh" size={14} />
          {t('common.retry')}
        </button>
      </div>
    {/if}
    <ul class="task-switcher-list">
      {#each filteredTasks as task (task.id)}
        <li>
          <a
            href={`/tasks/${task.id}`}
            class={`task-switcher-item ${task.id === taskId ? 'active' : ''}`}
            aria-current={task.id === taskId ? 'page' : undefined}
            onclick={closeOverlays}
          >
            <span class={`dot task-switcher-dot ${taskDotClass(task)}`}></span>
            <span class="task-switcher-item-main">
              <span class="task-switcher-item-title">{task.title || task.id}</span>
              <span class="task-switcher-item-snippet">{taskSnippet(task)}</span>
              <span class="task-switcher-item-meta">
                <span class={`badge ${taskBadgeClass(task)}`}>{taskStatusLabel(task)}</span>
                {#if task.agent === 'plan'}
                  <span class="badge badge-accent">{t('status.plan')}</span>
                {/if}
                {#if task.id === taskId}
                  <span class="badge badge-accent">{t('tasks.current')}</span>
                {/if}
                <span class="mono task-switcher-item-repo">{task.repo || 'generic'}</span>
                <span class="task-switcher-item-time">{formatDateTime(task.created_at)}</span>
              </span>
            </span>
            <Icon name="chevronRight" size={15} className="task-switcher-item-chevron" />
          </a>
        </li>
      {/each}
    </ul>
  {/if}
{/snippet}

<div class="task-switcher" bind:this={switcherEl} role="region" aria-label={t('tasks.switcherLabel')}>
  <div class="task-switcher-bar">
    <a class="task-switcher-back" href="/tasks" aria-label={t('tasks.backToList')} title={t('tasks.backToList')}>
      <Icon name="arrowLeft" size={15} />
      <span class="task-switcher-back-text">{t('tasks.backToList')}</span>
    </a>
    <span class="task-switcher-sep" aria-hidden="true"></span>
    <div class="task-switcher-current">
      {#if currentTask}
        <span class={`dot ${taskDotClass(currentTask)}`}></span>
      {/if}
      <span class="task-switcher-current-title">{currentTitle}</span>
    </div>
    <div class="task-switcher-actions">
      <button
        type="button"
        class="btn btn-secondary btn-sm task-switcher-trigger-desktop"
        aria-haspopup="dialog"
        aria-expanded={pickerOpen}
        aria-controls="task-switcher-popover"
        bind:this={desktopTrigger}
        onclick={() => void togglePicker()}
      >
        <Icon name="tasks" size={14} />
        <span>{t('tasks.switchTask')}</span>
        <Icon name="chevronDown" size={13} />
      </button>
      <button
        type="button"
        class="btn btn-secondary btn-sm task-switcher-trigger-mobile"
        aria-haspopup="dialog"
        aria-label={t('tasks.openList')}
        onclick={() => void openDrawer()}
      >
        <Icon name="tasks" size={15} />
        <span>{t('tasks.title')}</span>
      </button>
    </div>
  </div>

  {#if pickerOpen}
    <div
      id="task-switcher-popover"
      class="task-switcher-popover"
      role="dialog"
      aria-label={t('tasks.selectTask')}
    >
      {@render searchBox('task-switcher-search-popover')}
      <div class="task-switcher-results">
        {@render taskList()}
      </div>
    </div>
  {/if}
</div>

<Sheet
  open={drawerOpen}
  onclose={() => {
    drawerOpen = false;
    query = '';
  }}
  title={t('tasks.selectTask')}
  description={t('tasks.selectTaskDesc')}
  size="sm"
  placement="side"
>
  <div class="task-switcher-drawer">
    {@render searchBox('task-switcher-search-drawer')}
    <div class="task-switcher-results">
      {@render taskList()}
    </div>
  </div>
</Sheet>
