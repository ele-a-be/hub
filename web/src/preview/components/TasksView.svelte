<script lang="ts">
  import type { Lang, TranslationKey } from '../lib/i18n';
  import Icon from '../lib/Icon.svelte';
  import Sheet from '../lib/Sheet.svelte';
  import { relativeTime } from '../lib/format';
  import {
    statusTone,
    taskFilters,
    tasks,
    type TaskFilter,
    type TaskStatus,
  } from '../lib/mock';
  import type { PreviewUiState } from '../lib/state';

  let {
    t,
    lang,
    ui,
    openNewTask,
    openTask,
    showToast,
  }: {
    t: (key: TranslationKey, vars?: Record<string, string | number>) => string;
    lang: Lang;
    ui: PreviewUiState;
    openNewTask: () => void;
    openTask: (id: string) => void;
    showToast: (message: string) => void;
  } = $props();

  let actionSheetOpen = $state(false);
  let confirmCancel = $state(false);
  let draft = $state('');
  let q1 = $state<'a' | 'b'>('a');
  let q2 = $state<'a' | 'b' | 'c'>('a');
  let q3 = $state<'a' | 'b' | 'c'>('a');

  const selectedTask = $derived(
    tasks.find((task) => task.id === ui.selectedTaskId) ?? tasks[0]
  );
  const filteredTasks = $derived(
    ui.taskFilter === 'all'
      ? tasks
      : tasks.filter((task) => task.status === ui.taskFilter)
  );

  function countFor(filter: TaskFilter): number {
    if (filter === 'all') return tasks.length;
    return tasks.filter((task) => task.status === filter).length;
  }

  function selectFilter(filter: TaskFilter) {
    ui.taskFilter = filter;
  }

  function closeActions() {
    actionSheetOpen = false;
    confirmCancel = false;
  }

  function submitPlan(event: SubmitEvent) {
    event.preventDefault();
    showToast(t('toast.answersSent'));
  }

  function sendMessage(event: SubmitEvent) {
    event.preventDefault();
    if (!draft.trim()) return;
    draft = '';
    showToast(t('toast.messageSent'));
  }

  function cancelTask() {
    closeActions();
    showToast(t('toast.taskCancelled'));
  }

  function retryTask() {
    closeActions();
    showToast(t('toast.demo', { action: t('cockpit.retry') }));
  }

  function statusClass(status: TaskStatus): string {
    return `tone-${statusTone(status)}`;
  }
</script>

<div class={`pv-view pv-tasks ${ui.taskMobileCockpit ? 'cockpit-open' : ''}`}>
  <header class="pv-view-head">
    <div class="pv-view-head-main">
      <p class="pv-kicker mono">TSK.02 // Plan · Build · Review · KB</p>
      <h1>{t('tasks.title')}</h1>
      <p class="pv-view-sub">{t('tasks.subtitle')}</p>
    </div>
    <div class="pv-view-head-side">
      <button type="button" class="pv-btn pv-btn-primary" onclick={openNewTask}>
        <Icon name="plus" size={16} />
        {t('tasks.new')}
      </button>
    </div>
  </header>

  <div class="pv-tasks-layout">
    <section class={`pv-task-list-pane ${ui.taskMobileCockpit ? 'mobile-hidden' : ''}`}>
      <div class="pv-filter-row" role="group" aria-label={t('tasks.filterLabel')}>
        {#each taskFilters as filter (filter.id)}
          <button
            type="button"
            class={`pv-filter-chip ${ui.taskFilter === filter.id ? 'active' : ''}`}
            aria-pressed={ui.taskFilter === filter.id}
            onclick={() => selectFilter(filter.id)}
          >
            <span>{t(filter.key)}</span>
            <span class="pv-filter-count mono">{countFor(filter.id)}</span>
          </button>
        {/each}
      </div>

      <div class="pv-task-list">
        {#each filteredTasks as task (task.id)}
          <button
            type="button"
            class={`pv-task-row ${selectedTask.id === task.id ? 'active' : ''}`}
            aria-pressed={selectedTask.id === task.id}
            onclick={() => openTask(task.id)}
          >
            <span class="pv-task-side-mark {statusClass(task.status)}">
              <span class="pv-dot"></span>
            </span>
            <span class="pv-task-main">
              <span class="pv-task-top">
                <span class="pv-task-title">{t(task.titleKey)}</span>
                <time class="pv-task-time mono">{relativeTime(lang, task.minutesAgo)}</time>
              </span>
              <span class="pv-task-snippet">{t(task.snippetKey)}</span>
              <span class="pv-task-tags">
                <span class={`pv-chip ${statusClass(task.status)}`}>{t(task.statusKey)}</span>
                {#each task.badges as badge (badge.key)}
                  <span class={`pv-chip tone-${badge.tone}`}>{t(badge.key)}</span>
                {/each}
              </span>
              <span class="pv-task-meta mono">
                {task.repo} · {task.agent} · {task.worker}
              </span>
            </span>
            <span class="pv-task-chevron">
              <Icon name="chevronRight" size={16} />
            </span>
          </button>
        {:else}
          <div class="pv-empty">
            <Icon name="tasks" size={22} />
            <p>{t('tasks.empty')}</p>
          </div>
        {/each}
      </div>
    </section>

    <section
      class={`pv-cockpit-pane ${ui.taskMobileCockpit ? 'mobile-open' : ''}`}
      aria-label={t('cockpit.session')}
    >
      <div class="pv-cockpit-head">
        <div class="pv-cockpit-head-main">
          <button
            type="button"
            class="pv-back-btn"
            onclick={() => (ui.taskMobileCockpit = false)}
          >
            <Icon name="arrowLeft" size={16} />
            {t('tasks.backToList')}
          </button>
          <p class="pv-cockpit-kicker mono">
            <span class="pv-live-dot"></span>
            {t('cockpit.live')} · {selectedTask.id}
          </p>
          <h2>{t(selectedTask.titleKey)}</h2>
          <div class="pv-cockpit-badges">
            <span class={`pv-chip ${statusClass(selectedTask.status)}`}>
              {t(selectedTask.statusKey)}
            </span>
            {#each selectedTask.badges as badge (badge.key)}
              <span class={`pv-chip tone-${badge.tone}`}>{t(badge.key)}</span>
            {/each}
          </div>
        </div>
        <div class="pv-cockpit-head-actions">
          <button
            type="button"
            class="pv-icon-btn"
            aria-label={t('cockpit.actions')}
            title={t('cockpit.actions')}
            onclick={() => (actionSheetOpen = true)}
          >
            <Icon name="more" size={18} />
          </button>
        </div>
      </div>

      <div class="pv-cockpit-meta mono">
        <span><em>{t('tasks.repo')}</em> {selectedTask.repo}</span>
        <span><em>{t('cockpit.worker')}</em> {selectedTask.worker}</span>
        <span><em>{t('cockpit.model')}</em> {selectedTask.model}</span>
        <span><em>{t('cockpit.branch')}</em> {selectedTask.branch}</span>
      </div>

      <div class="pv-cockpit-stream">
        {#if selectedTask.planForm}
          <section class="pv-plan-card">
            <header class="pv-plan-head">
              <div class="pv-plan-title">
                <Icon name="alert" size={17} />
                <h3>{t('cockpit.planTitle')}</h3>
                <span class="pv-chip tone-warn mono">3</span>
              </div>
              <p>{t('cockpit.planHint', { n: 3 })}</p>
            </header>
            <form class="pv-plan-form" onsubmit={submitPlan}>
              <fieldset class="pv-question">
                <legend><span class="pv-q-index mono">01</span>{t('cockpit.q1')}</legend>
                <div class="pv-options">
                  <label class="pv-option">
                    <input type="radio" name="pv-q1" value="a" bind:group={q1} />
                    <span>{t('cockpit.q1.a')}</span>
                  </label>
                  <label class="pv-option">
                    <input type="radio" name="pv-q1" value="b" bind:group={q1} />
                    <span>{t('cockpit.q1.b')}</span>
                  </label>
                </div>
              </fieldset>

              <fieldset class="pv-question">
                <legend><span class="pv-q-index mono">02</span>{t('cockpit.q2')}</legend>
                <div class="pv-options">
                  <label class="pv-option">
                    <input type="radio" name="pv-q2" value="a" bind:group={q2} />
                    <span>{t('cockpit.q2.a')}</span>
                  </label>
                  <label class="pv-option">
                    <input type="radio" name="pv-q2" value="b" bind:group={q2} />
                    <span>{t('cockpit.q2.b')}</span>
                  </label>
                  <label class="pv-option">
                    <input type="radio" name="pv-q2" value="c" bind:group={q2} />
                    <span>{t('cockpit.q2.c')}</span>
                  </label>
                </div>
              </fieldset>

              <fieldset class="pv-question">
                <legend><span class="pv-q-index mono">03</span>{t('cockpit.q3')}</legend>
                <div class="pv-options">
                  <label class="pv-option">
                    <input type="radio" name="pv-q3" value="a" bind:group={q3} />
                    <span>{t('cockpit.q3.a')}</span>
                  </label>
                  <label class="pv-option">
                    <input type="radio" name="pv-q3" value="b" bind:group={q3} />
                    <span>{t('cockpit.q3.b')}</span>
                  </label>
                  <label class="pv-option">
                    <input type="radio" name="pv-q3" value="c" bind:group={q3} />
                    <span>{t('cockpit.q3.c')}</span>
                  </label>
                </div>
              </fieldset>

              <div class="pv-plan-actions">
                <button type="submit" class="pv-btn pv-btn-primary">
                  <Icon name="check" size={16} />
                  {t('cockpit.submitAnswers')}
                </button>
              </div>
            </form>
          </section>
        {/if}

        {#if selectedTask.permission}
          <section class="pv-permission-card">
            <header class="pv-permission-head">
              <Icon name="shield" size={17} />
              <h3>{t('cockpit.permissionTitle')}</h3>
            </header>
            <p>{t('cockpit.permissionHint', { worker: selectedTask.worker })}</p>
            <pre class="pv-command"><code>{selectedTask.permission.command}</code></pre>
            <div class="pv-permission-actions">
              <button
                type="button"
                class="pv-btn pv-btn-primary"
                onclick={() => showToast(t('toast.permissionGranted'))}
              >
                <Icon name="check" size={16} />
                {t('cockpit.allowOnce')}
              </button>
              <button
                type="button"
                class="pv-btn pv-btn-danger"
                onclick={() => showToast(t('toast.permissionDenied'))}
              >
                <Icon name="x" size={16} />
                {t('cockpit.deny')}
              </button>
            </div>
          </section>
        {/if}

        <div class="pv-conversation">
          <article class="pv-msg pv-msg-user">
            <header>
              <span>{t('cockpit.you')}</span>
              <time class="mono">{relativeTime(lang, selectedTask.minutesAgo + 1)}</time>
            </header>
            <p>{t(selectedTask.userMsgKey)}</p>
          </article>
          <article
            class={`pv-msg pv-msg-agent ${selectedTask.status === 'failed' ? 'tone-danger' : ''}`}
          >
            <header>
              <span>{t('cockpit.agent')}</span>
              <time class="mono">{relativeTime(lang, selectedTask.minutesAgo)}</time>
            </header>
            <p>{t(selectedTask.agentMsgKey)}</p>
          </article>
          {#if selectedTask.status === 'running'}
            <div class="pv-live-log mono">
              <span class="pv-live-dot"></span>
              <span>{t('status.agentWorking')} · 3 variants · preview/lab</span>
            </div>
          {/if}
        </div>
      </div>

      <form class="pv-composer" onsubmit={sendMessage}>
        <button
          type="button"
          class="pv-icon-btn"
          aria-label={t('cockpit.attach')}
          onclick={() => showToast(t('toast.demo', { action: t('cockpit.attach') }))}
        >
          <Icon name="paperclip" size={18} />
        </button>
        <input
          class="pv-composer-input"
          bind:value={draft}
          placeholder={t('cockpit.composerPlaceholder')}
          aria-label={t('cockpit.composerPlaceholder')}
        />
        <button
          type="submit"
          class="pv-icon-btn pv-send-btn"
          aria-label={t('common.send')}
          disabled={!draft.trim()}
        >
          <Icon name="send" size={18} />
        </button>
      </form>
    </section>
  </div>
</div>

<Sheet
  open={actionSheetOpen}
  onclose={closeActions}
  title={t('cockpit.actions')}
  subtitle={t(selectedTask.titleKey)}
  closeLabel={t('a11y.close')}
>
  {#if confirmCancel}
    <div class="pv-confirm-box">
      <div class="pv-confirm-head">
        <Icon name="alert" size={18} />
        <p>{t('cockpit.cancelConfirm')}</p>
      </div>
      <div class="pv-sheet-actions">
        <button type="button" class="pv-btn pv-btn-danger" onclick={cancelTask}>
          <Icon name="x" size={16} />
          {t('cockpit.cancel')}
        </button>
        <button type="button" class="pv-btn" onclick={() => (confirmCancel = false)}>
          {t('cockpit.keep')}
        </button>
      </div>
    </div>
  {:else}
    <div class="pv-sheet-actions-column">
      <button type="button" class="pv-btn pv-btn-danger pv-btn-block" onclick={() => (confirmCancel = true)}>
        <Icon name="x" size={16} />
        {t('cockpit.cancel')}
      </button>
      <button type="button" class="pv-btn pv-btn-block" onclick={retryTask}>
        <Icon name="refresh" size={16} />
        {t('cockpit.retry')}
      </button>
    </div>
  {/if}
</Sheet>
