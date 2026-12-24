<script lang="ts">
  import { onMount } from 'svelte';
  import ModulePanel from './ModulePanel.svelte';
  import Icon from './Icon.svelte';
  import TaskSwitcher from './TaskSwitcher.svelte';
  import { navigate } from './router.svelte';
  import { t } from './settings.svelte';
  import { formatDateTime } from './format';
  import {
    taskBadgeClass,
    taskDotClass,
    taskStatusLabel,
    type TaskLike,
  } from './task-display';

  type TaskMessage = { role: string; text: string; time: string };
  type PendingPermission = { id: string; action: string; resources: string[] };
  type FormOption = { value: string; label: string; description?: string };
  type FormField = {
    key: string;
    type: string;
    title?: string;
    description?: string;
    required?: boolean;
    hidden?: boolean;
    options?: FormOption[];
    custom?: boolean;
    minItems?: number;
    maxItems?: number;
    default?: any;
    placeholder?: string;
  };
  type PendingForm = {
    id: string;
    title?: string;
    fields: FormField[];
    asked_at: string;
    notified_at?: string;
  };
  type FormHistoryRecord = {
    id: string;
    title?: string;
    status: string;
    message?: string;
    asked_at: string;
    answered_at: string;
  };
  type Task = TaskLike & {
    directory: string;
    model: string;
    worker_class?: string;
    stage?: string;
    session_id?: string;
    review_summary?: string;
    kb_status?: string;
    proposed_app?: { slug: string; private: boolean; description?: string };
    plan_ambiguous?: boolean;
    permissions?: PendingPermission[];
    pending_form?: PendingForm;
    form_history?: FormHistoryRecord[];
    follow_up?: boolean;
    started_at?: string;
    finished_at?: string;
    panel_url?: string;
  };
  type ModuleData = {
    ok: boolean;
    task_id: string;
    worker_id?: string;
    module: any;
    manifest_dir?: string;
    manifest_error?: string;
    status?: any;
    status_error?: string;
    status_generated_at?: string;
    jobs?: any[];
  };

  let { taskId }: { taskId: string } = $props();

  let task = $state<Task | null>(null);
  let moduleData = $state<ModuleData | null>(null);
  let moduleLoading = $state(false);
  let moduleError = $state('');
  let loading = $state(true);
  let error = $state('');
  let actionNotice = $state('');
  let messageText = $state('');
  let sending = $state(false);
  let answering = $state(false);
  let busyAction = $state('');
  let confirmCancel = $state(false);
  let answers = $state<Record<string, any>>({});
  let formId = $state('');
  let wsConnected = $state(false);
  let wsRetry: ReturnType<typeof setTimeout> | null = null;
  let moduleTimer: ReturnType<typeof setTimeout> | null = null;
  let ws: WebSocket | null = null;
  let unmounted = false;

  async function getJSON<T>(url: string, init?: RequestInit): Promise<T> {
    const response = await fetch(url, init);
    const body = await response.json().catch(() => ({}));
    if (!response.ok) throw new Error((body as { error?: string }).error || `HTTP ${response.status}`);
    return body as T;
  }

  function syncAnswers(nextTask: Task) {
    const pending = nextTask.pending_form;
    if (!pending) {
      formId = '';
      return;
    }
    if (formId === pending.id) return;
    formId = pending.id;
    const next: Record<string, any> = {};
    for (const field of pending.fields || []) {
      if (field.type === 'multiselect') next[field.key] = Array.isArray(field.default) ? [...field.default] : [];
      else if (field.type === 'boolean') next[field.key] = field.default === true;
      else next[field.key] = field.default ?? '';
      if (field.custom) next[field.key + '__other'] = '';
    }
    answers = next;
  }

  async function loadTask() {
    try {
      const data = await getJSON<{ task: Task }>(`/api/tasks/${taskId}`);
      task = data.task;
      syncAnswers(data.task);
      error = '';
    } catch (err) {
      error = err instanceof Error ? err.message : t('task.loadFailed');
    } finally {
      loading = false;
    }
  }

  async function loadModule(force = false) {
    moduleLoading = true;
    try {
      const data = await getJSON<ModuleData>(`/api/tasks/${taskId}/module${force ? '?refresh=1' : ''}`);
      moduleData = data;
      moduleError = '';
    } catch (err) {
      moduleError = err instanceof Error ? err.message : t('module.loadFailed');
    } finally {
      moduleLoading = false;
    }
  }

  function scheduleModuleRefresh() {
    if (moduleTimer !== null) return;
    moduleTimer = setTimeout(() => {
      moduleTimer = null;
      if (!unmounted) void loadModule(false);
    }, 600);
  }

  function connectWS() {
    if (unmounted) return;
    try {
      const proto = window.location.protocol === 'https:' ? 'wss:' : 'ws:';
      ws = new WebSocket(`${proto}//${window.location.host}/api/ws`);
      ws.onopen = () => {
        wsConnected = true;
      };
      ws.onmessage = (event) => {
        try {
          const message = JSON.parse(event.data);
          if (message.type === 'task.updated' && message.task_id === taskId) {
            if (message.payload) {
              task = message.payload;
              syncAnswers(message.payload);
              error = '';
            } else {
              void loadTask();
            }
            scheduleModuleRefresh();
          } else if (message.type === 'module.job' && message.task_id === taskId) {
            scheduleModuleRefresh();
          }
        } catch {
          // Ignore malformed events.
        }
      };
      ws.onclose = () => {
        wsConnected = false;
        if (!unmounted) {
          wsRetry = setTimeout(() => {
            wsRetry = null;
            connectWS();
          }, 2500);
        }
      };
      ws.onerror = () => {
        try {
          ws?.close();
        } catch {
          // ignore
        }
      };
    } catch {
      wsConnected = false;
    }
  }

  async function sendMessage() {
    error = '';
    actionNotice = '';
    const text = messageText.trim();
    if (!text) return;
    sending = true;
    try {
      const data = await getJSON<{ task: Task }>(`/api/tasks/${taskId}/messages`, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ text }),
      });
      task = data.task;
      syncAnswers(data.task);
      messageText = '';
      actionNotice =
        task.status === 'running' ? t('task.messageSentRunning') : t('task.messageSentReopened');
      scheduleModuleRefresh();
    } catch (err) {
      error = err instanceof Error ? err.message : t('task.sendFailed');
    } finally {
      sending = false;
    }
  }

  async function cancelTask() {
    busyAction = 'cancel';
    error = '';
    try {
      const data = await getJSON<{ task: Task }>(`/api/tasks/${taskId}/cancel`, { method: 'POST' });
      task = data.task;
      confirmCancel = false;
    } catch (err) {
      error = err instanceof Error ? err.message : t('task.cancelFailed');
    } finally {
      busyAction = '';
    }
  }

  async function retryTask() {
    busyAction = 'retry';
    error = '';
    try {
      const data = await getJSON<{ task: Task }>(`/api/tasks/${taskId}/retry`, { method: 'POST' });
      task = data.task;
      answers = {};
      formId = '';
      actionNotice = t('task.retried');
    } catch (err) {
      error = err instanceof Error ? err.message : t('task.retryFailed');
    } finally {
      busyAction = '';
    }
  }

  async function replyPermission(requestId: string, decision: string) {
    error = '';
    try {
      await getJSON(`/api/tasks/${taskId}/permissions/${requestId}`, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ decision }),
      });
      await loadTask();
    } catch (err) {
      error = err instanceof Error ? err.message : t('task.permissionFailed');
    }
  }

  function setAnswer(key: string, value: any) {
    answers = { ...answers, [key]: value };
  }

  function setOther(field: FormField, text: string) {
    const next = { ...answers, [field.key + '__other']: text };
    if (field.type !== 'multiselect' && text.trim() !== '') next[field.key] = '__other__';
    answers = next;
  }

  function toggleMulti(key: string, value: string, checked: boolean) {
    const list = Array.isArray(answers[key]) ? [...answers[key]] : [];
    answers = {
      ...answers,
      [key]: checked ? (list.includes(value) ? list : [...list, value]) : list.filter((item) => item !== value),
    };
  }

  function buildAnswer(): { answer?: Record<string, any>; error?: string } {
    if (!task?.pending_form) return { answer: {} };
    const answer: Record<string, any> = {};
    for (const field of task.pending_form.fields || []) {
      if (field.hidden || field.type === 'external') continue;
      const label = field.title || field.key;
      if (field.type === 'multiselect') {
        const list = Array.isArray(answers[field.key]) ? [...answers[field.key]] : [];
        const other = String(answers[field.key + '__other'] || '').trim();
        if (other) list.push(other);
        if (field.required && list.length === 0) return { error: t('task.answerRequired', { label }) };
        if (field.minItems !== undefined && list.length < field.minItems) {
          return { error: t('task.selectAtLeast', { n: field.minItems, label }) };
        }
        if (list.length > 0 || field.required) answer[field.key] = list;
        continue;
      }
      if (field.type === 'boolean') {
        answer[field.key] = answers[field.key] === true;
        continue;
      }
      if (field.type === 'number' || field.type === 'integer') {
        const raw = answers[field.key];
        if (raw === '' || raw === null || raw === undefined) {
          if (field.required) return { error: t('task.answerRequired', { label }) };
          continue;
        }
        const value = Number(raw);
        if (Number.isNaN(value)) return { error: t('task.enterNumber', { label }) };
        answer[field.key] = field.type === 'integer' ? Math.trunc(value) : value;
        continue;
      }
      const hasOptions = Array.isArray(field.options) && field.options.length > 0;
      let value = '';
      if (hasOptions) {
        const selected = String(answers[field.key] || '');
        value = selected === '__other__' ? String(answers[field.key + '__other'] || '').trim() : selected;
      } else {
        value = String(answers[field.key] || '').trim();
      }
      if (!value) {
        if (field.required) return { error: t('task.answerRequired', { label }) };
        continue;
      }
      answer[field.key] = value;
    }
    return { answer };
  }

  async function submitForm() {
    error = '';
    const built = buildAnswer();
    if (built.error || !built.answer) {
      error = built.error || t('task.formIncomplete');
      return;
    }
    answering = true;
    try {
      await getJSON(`/api/tasks/${taskId}/form/reply`, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ answer: built.answer }),
      });
      answers = {};
      formId = '';
      await loadTask();
    } catch (err) {
      error = err instanceof Error ? err.message : t('task.answersFailed');
    } finally {
      answering = false;
    }
  }

  async function skipForm() {
    error = '';
    answering = true;
    try {
      await getJSON(`/api/tasks/${taskId}/form/cancel`, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({}),
      });
      answers = {};
      formId = '';
      await loadTask();
    } catch (err) {
      error = err instanceof Error ? err.message : t('task.skipFailed');
    } finally {
      answering = false;
    }
  }

  async function buildFromPlan() {
    if (!task) return;
    busyAction = 'plan';
    error = '';
    try {
      const created = await getJSON<{ task: Task }>('/api/tasks', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ from_plan_id: task.id }),
      });
      navigate(`/tasks/${created.task.id}`);
    } catch (err) {
      error = err instanceof Error ? err.message : t('task.planCreateFailed');
      busyAction = '';
    }
  }

  async function createAppFromPlan() {
    if (!task?.proposed_app) return;
    busyAction = 'app';
    error = '';
    try {
      await getJSON('/api/repos', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({
          slug: task.proposed_app.slug,
          private: task.proposed_app.private,
          description: task.proposed_app.description || '',
          from_plan_id: task.id,
        }),
      });
      actionNotice = t('task.appRequested', { slug: task.proposed_app.slug });
    } catch (err) {
      error = err instanceof Error ? err.message : t('task.createFailed');
    } finally {
      busyAction = '';
    }
  }

  async function copyPanelUrl() {
    try {
      await navigator.clipboard.writeText(window.location.href);
      actionNotice = t('task.urlCopied');
    } catch {
      actionNotice = t('task.copyFailed');
    }
  }

  let canMessage = $derived(
    task
      ? task.status !== 'queued' &&
          !(task.status === 'waiting' && (task.pending_form || (task.permissions && task.permissions.length > 0)))
      : false
  );

  let composerHint = $derived.by(() => {
    if (!task) return '';
    if (task.status === 'queued') return t('task.composerQueued');
    if (task.status === 'waiting' && (task.pending_form || (task.permissions && task.permissions.length > 0))) {
      return t('task.composerWaiting');
    }
    if (task.status === 'running') return t('task.composerRunning');
    return t('task.composerFollowUp');
  });

  onMount(() => {
    void loadTask();
    void loadModule(false);
    connectWS();
    const poll = setInterval(() => {
      if (!wsConnected && !document.hidden) {
        void loadTask();
        void loadModule(false);
      }
    }, 8000);
    return () => {
      unmounted = true;
      clearInterval(poll);
      if (wsRetry !== null) clearTimeout(wsRetry);
      if (moduleTimer !== null) clearTimeout(moduleTimer);
      try {
        ws?.close();
      } catch {
        // ignore
      }
    };
  });
</script>

<div>
  <TaskSwitcher {taskId} title={task?.title} />

  {#if error || actionNotice}
    <div class="view-alerts">
      {#if error}
        <div class="inline-alert error" role="alert">
          <Icon name="alert" size={15} />
          <span>{error}</span>
        </div>
      {/if}
      {#if actionNotice}
        <div class="inline-alert info" role="status">
          <Icon name="check" size={15} />
          <span>{actionNotice}</span>
        </div>
      {/if}
    </div>
  {/if}

  {#if loading && !task}
    <div class="stack">
      <div class="skeleton skeleton-title"></div>
      <div class="skeleton skeleton-block"></div>
      <div class="skeleton skeleton-block"></div>
    </div>
  {:else if task}
    <header class="task-head">
      <div class="task-head-main">
        <div class="header-meta">
          <span class={`badge ${taskBadgeClass(task)}`}>
            <span class={`dot ${taskDotClass(task)}`}></span>
            {taskStatusLabel(task)}
          </span>
          {#if task.follow_up}<span class="badge">{t('task.followUp')}</span>{/if}
          {#if task.repo}
            <span class="badge badge-mono">{task.repo}{task.branch ? ` @ ${task.branch}` : ''}</span>
          {/if}
          <span class={`badge ${wsConnected ? 'badge-ok' : ''}`}>
            <span class={`dot ${wsConnected ? 'ok' : 'warn'}`}></span>
            {wsConnected ? t('task.live') : t('task.polling')}
          </span>
        </div>
        <h1 class="task-title">{task.title || task.id}</h1>
      </div>

      <div class="task-actions">
        <button type="button" class="btn btn-secondary btn-sm" onclick={copyPanelUrl}>
          <Icon name="copy" size={14} />
          {t('task.copyUrl')}
        </button>
        {#if task.status === 'queued' || task.status === 'running' || task.status === 'waiting'}
          {#if confirmCancel}
            <span class="task-confirm-label">{t('task.confirmCancel')}</span>
            <button
              type="button"
              class="btn btn-danger btn-sm"
              disabled={busyAction === 'cancel'}
              onclick={cancelTask}
            >
              {busyAction === 'cancel' ? t('task.cancelling') : t('task.confirmCancelAction')}
            </button>
            <button type="button" class="btn btn-ghost btn-sm" onclick={() => (confirmCancel = false)}>
              {t('task.keep')}
            </button>
          {:else}
            <button
              type="button"
              class="btn btn-danger-ghost btn-sm"
              onclick={() => (confirmCancel = true)}
            >
              {t('task.cancel')}
            </button>
          {/if}
        {/if}
        {#if task.status === 'failed' || task.status === 'cancelled'}
          <button
            type="button"
            class="btn btn-primary btn-sm"
            disabled={busyAction === 'retry'}
            onclick={retryTask}
          >
            {busyAction === 'retry' ? t('task.retrying') : t('task.retry')}
          </button>
        {/if}
      </div>
    </header>

    {#if task.error}
      <div class="view-alerts">
        <div class="inline-alert error" role="alert">
          <Icon name="alert" size={15} />
          <span>{task.error}</span>
        </div>
      </div>
    {/if}

    {#if task.pending_form}
      <section class="surface form-card" aria-labelledby="pending-form-title" style="margin-bottom: 16px;">
        <div class="surface-header">
          <div class="surface-heading">
            <h2 id="pending-form-title" class="surface-title">{task.pending_form.title || t('task.formDefaultTitle')}</h2>
            <p class="surface-desc">{t('task.formHint')}</p>
          </div>
          <span class="badge badge-accent">{t('status.planQuestions')}</span>
        </div>
        <div class="surface-body answer-stack">
          {#each task.pending_form.fields || [] as field (field.key)}
            {#if !field.hidden && field.type !== 'external'}
              <div class="answer-field">
                <div class="answer-field-head">
                  <strong>{field.title || field.key}{#if field.required}<span class="required-mark">*</span>{/if}</strong>
                  {#if field.description}<p>{field.description}</p>{/if}
                </div>
                {#if field.type === 'multiselect'}
                  <div class="choice-list">
                    {#each field.options || [] as option (option.value)}
                      <label class="choice-card">
                        <input
                          type="checkbox"
                          checked={(answers[field.key] || []).includes(option.value)}
                          onchange={(event) => toggleMulti(field.key, option.value, (event.currentTarget as HTMLInputElement).checked)}
                        />
                        <span>
                          <strong>{option.label}</strong>
                          {#if option.description}<span>{option.description}</span>{/if}
                        </span>
                      </label>
                    {/each}
                    {#if field.custom}
                      <input
                        type="text"
                        class="input"
                        value={answers[field.key + '__other'] || ''}
                        oninput={(event) => setOther(field, (event.currentTarget as HTMLInputElement).value)}
                        placeholder={t('task.otherOptional')}
                        aria-label={t('task.otherOptional')}
                      />
                    {/if}
                  </div>
                {:else if field.type === 'boolean'}
                  <label class="choice-card">
                    <input
                      type="checkbox"
                      checked={answers[field.key] === true}
                      onchange={(event) => setAnswer(field.key, (event.currentTarget as HTMLInputElement).checked)}
                    />
                    <span><strong>{t('task.yes')}</strong></span>
                  </label>
                {:else if field.type === 'number' || field.type === 'integer'}
                  <input
                    type="number"
                    class="input"
                    value={answers[field.key] ?? ''}
                    oninput={(event) => setAnswer(field.key, (event.currentTarget as HTMLInputElement).value)}
                    aria-label={field.title || field.key}
                  />
                {:else if field.options && field.options.length > 0}
                  <div class="choice-list">
                    {#each field.options as option (option.value)}
                      <label class="choice-card">
                        <input
                          type="radio"
                          name={`${task.id}-${field.key}`}
                          checked={answers[field.key] === option.value}
                          onchange={() => setAnswer(field.key, option.value)}
                        />
                        <span>
                          <strong>{option.label}</strong>
                          {#if option.description}<span>{option.description}</span>{/if}
                        </span>
                      </label>
                    {/each}
                    {#if field.custom}
                      <div class="choice-card">
                        <input
                          type="radio"
                          id={`${task.id}-${field.key}-other`}
                          name={`${task.id}-${field.key}`}
                          checked={answers[field.key] === '__other__'}
                          onchange={() => setAnswer(field.key, '__other__')}
                        />
                        <label class="custom-radio-label" for={`${task.id}-${field.key}-other`}>{t('task.other')}</label>
                        <input
                          type="text"
                          class="input"
                          value={answers[field.key + '__other'] || ''}
                          oninput={(event) => setOther(field, (event.currentTarget as HTMLInputElement).value)}
                          placeholder={t('task.otherPlaceholder')}
                          aria-label={t('task.other')}
                        />
                      </div>
                    {/if}
                  </div>
                {:else}
                  <input
                    type="text"
                    class="input"
                    value={answers[field.key] ?? ''}
                    oninput={(event) => setAnswer(field.key, (event.currentTarget as HTMLInputElement).value)}
                    placeholder={field.placeholder || t('task.answerPlaceholder')}
                    aria-label={field.title || field.key}
                  />
                {/if}
              </div>
            {/if}
          {/each}
        </div>
        <div class="surface-foot" style="display:flex; flex-wrap:wrap; gap:8px;">
          <button type="button" class="btn btn-primary" disabled={answering} onclick={submitForm}>
            {answering ? t('task.sending') : t('cockpit.submitAnswers')}
          </button>
          <button type="button" class="btn btn-ghost" disabled={answering} onclick={skipForm}>
            {t('task.skipForm')}
          </button>
        </div>
      </section>
    {/if}

    {#if task.status === 'waiting' && task.permissions && task.permissions.length > 0 && !task.pending_form}
      <section class="surface permission-card" aria-labelledby="permission-title" style="margin-bottom: 16px;">
        <div class="surface-header">
          <div class="surface-heading">
            <h2 id="permission-title" class="surface-title">{t('task.permissionTitle')}</h2>
          </div>
          <span class="badge badge-warn">{t('status.permission')}</span>
        </div>
        {#each task.permissions as permission (permission.id)}
          <div class="permission-row">
            <span class="permission-action">{permission.action}: {(permission.resources || []).join(', ')}</span>
            <div class="deploy-actions">
              <button type="button" class="btn btn-primary btn-sm" onclick={() => replyPermission(permission.id, 'once')}>
                {t('cockpit.allowOnce')}
              </button>
              <button type="button" class="btn btn-secondary btn-sm" onclick={() => replyPermission(permission.id, 'always')}>
                {t('task.allowAlways')}
              </button>
              <button type="button" class="btn btn-danger-ghost btn-sm" onclick={() => replyPermission(permission.id, 'reject')}>
                {t('task.reject')}
              </button>
            </div>
          </div>
        {/each}
      </section>
    {/if}

    <div class="task-layout">
      <div class="task-main">
        <section class="surface" aria-labelledby="conversation-title">
          <div class="surface-header">
            <div class="surface-heading">
              <h2 id="conversation-title" class="surface-title">{t('task.conversation')}</h2>
            </div>
            <span class="surface-meta">{t('task.messages', { n: task.messages?.length ?? 0 })}</span>
          </div>

          {#if !task.messages || task.messages.length === 0}
            <div class="empty-state">
              <span class="empty-icon"><Icon name="send" size={16} /></span>
              <p>{t('task.noMessages')}</p>
            </div>
          {:else}
            <div class="message-list">
              {#each task.messages as message, index (`${index}-${message.time}-${message.role}`)}
                <article class={`message ${message.role === 'user' ? 'user' : ''}`}>
                  <div class="message-head">
                    <span class="message-role">
                      {message.role === 'user' ? t('cockpit.you') : t('cockpit.agent')}
                    </span>
                    <span class="message-time">{formatDateTime(message.time)}</span>
                  </div>
                  <p class="message-text">{message.text}</p>
                </article>
              {/each}
            </div>
          {/if}

          <form
            class="composer"
            onsubmit={(event) => {
              event.preventDefault();
              void sendMessage();
            }}
          >
            <label class="sr-only" for="task-message">{composerHint}</label>
            <textarea
              id="task-message"
              class="textarea"
              bind:value={messageText}
              rows="3"
              disabled={!canMessage || sending}
              placeholder={composerHint}
            ></textarea>
            <div class="composer-foot">
              <p class="composer-hint">{composerHint}</p>
              <button
                type="submit"
                class="btn btn-primary"
                disabled={!canMessage || sending || !messageText.trim()}
              >
                <Icon name="send" size={14} />
                {sending ? t('task.sending') : task.status === 'running' ? t('task.send') : t('task.reopenSend')}
              </button>
            </div>
          </form>
        </section>

        {#if moduleError}
          <div class="inline-alert warning" role="alert">
            <Icon name="alert" size={15} />
            <span>{moduleError}</span>
          </div>
        {/if}
        <ModulePanel {taskId} {moduleData} {moduleLoading} onRefresh={loadModule} />
      </div>

      <aside class="task-rail" aria-label={t('cockpit.session')}>
        {#if task.summary || task.review_summary || task.pr_url || task.preview_url || task.production_url}
          <section class="surface" aria-labelledby="task-summary-title">
            <div class="surface-header">
              <h2 id="task-summary-title" class="surface-title">{t('task.summary')}</h2>
            </div>
            <div class="surface-body stack">
              {#if task.summary}
                <p class="summary-text">{task.summary}</p>
              {/if}
              {#if task.review_summary}
                <div class="summary-block">
                  <p class="side-kicker">{t('task.reviewSummary')}</p>
                  <p class="summary-text top-gap">{task.review_summary}</p>
                </div>
              {/if}
              {#if task.pr_url || task.preview_url || task.production_url}
                <div class="summary-block">
                  <p class="side-kicker">{t('task.links')}</p>
                  <div class="artifact-links top-gap">
                    {#if task.pr_url}
                      <a class="btn btn-secondary btn-sm" href={task.pr_url} target="_blank" rel="noreferrer">
                        PR #{task.pr_number ?? ''}
                        <Icon name="external" size={13} />
                      </a>
                    {/if}
                    {#if task.preview_url}
                      <a class="btn btn-secondary btn-sm" href={task.preview_url} target="_blank" rel="noreferrer">
                        {t('deploy.preview')}
                        <Icon name="external" size={13} />
                      </a>
                    {/if}
                    {#if task.production_url}
                      <a class="btn btn-secondary btn-sm" href={task.production_url} target="_blank" rel="noreferrer">
                        {t('deploy.production')}
                        <Icon name="external" size={13} />
                      </a>
                    {/if}
                  </div>
                </div>
              {/if}
            </div>
            {#if task.agent === 'plan' && task.status === 'completed' && task.summary}
              <div class="surface-foot">
                {#if task.proposed_app}
                  <button
                    type="button"
                    class="btn btn-primary btn-block"
                    disabled={busyAction === 'app'}
                    onclick={createAppFromPlan}
                  >
                    {busyAction === 'app'
                      ? t('task.creating')
                      : t('task.createApp', { slug: task.proposed_app.slug })}
                  </button>
                {:else}
                  <button
                    type="button"
                    class="btn btn-primary btn-block"
                    disabled={busyAction === 'plan'}
                    onclick={buildFromPlan}
                  >
                    {busyAction === 'plan' ? t('task.creating') : t('task.createBuild')}
                  </button>
                {/if}
              </div>
            {/if}
          </section>
        {/if}

        <details class="surface surface-fold">
          <summary class="surface-fold-summary">
            <span class="surface-fold-title">
              <Icon name="layers" size={15} />
              <strong>{t('task.details')}</strong>
            </span>
            <span class="surface-meta mono">{task.id}</span>
          </summary>
          <div class="surface-fold-body">
            <dl class="kv-list">
              <div class="kv-row"><dt>{t('cockpit.model')}</dt><dd class="mono">{task.model}</dd></div>
              <div class="kv-row"><dt>{t('task.agent')}</dt><dd>{task.agent}</dd></div>
              <div class="kv-row"><dt>{t('cockpit.worker')}</dt><dd>{task.worker_id || task.worker_class || t('tasks.auto')}</dd></div>
              <div class="kv-row"><dt>{t('tasks.repo')}</dt><dd class="mono">{task.repo || 'generic'}</dd></div>
              {#if task.branch}<div class="kv-row"><dt>{t('cockpit.branch')}</dt><dd class="mono">{task.branch}</dd></div>{/if}
              <div class="kv-row"><dt>{t('task.workspace')}</dt><dd class="mono">{task.directory}</dd></div>
            </dl>
            <p class="task-meta">
              <span>{t('task.created', { time: formatDateTime(task.created_at) })}</span>
              {#if task.started_at}<span>{t('task.started', { time: formatDateTime(task.started_at) })}</span>{/if}
              {#if task.finished_at}<span>{t('task.finished', { time: formatDateTime(task.finished_at) })}</span>{/if}
            </p>
          </div>
        </details>
      </aside>
    </div>
  {/if}
</div>
