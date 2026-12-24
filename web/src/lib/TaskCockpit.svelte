<script lang="ts">
  import { onMount } from 'svelte';
  import ModulePanel from './ModulePanel.svelte';
  import AttachmentDrafts from './AttachmentDrafts.svelte';
  import MessageAttachments from './MessageAttachments.svelte';
  import { ta } from './attachment-i18n';
  import { addPendingFiles, clipboardFiles, uploadAttachments, type TaskAttachment } from './attachments';

  type TaskMessage = { role: string; text: string; time: string; attachments?: TaskAttachment[] };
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
  type Task = {
    id: string;
    title: string;
    prompt: string;
    directory: string;
    repo?: string;
    branch?: string;
    model: string;
    agent: string;
    worker_class?: string;
    worker_id?: string;
    status: string;
    stage?: string;
    session_id?: string;
    pr_number?: number;
    pr_url?: string;
    preview_url?: string;
    production_url?: string;
    review_verdict?: string;
    review_summary?: string;
    automation_attempts?: number;
    kb_status?: string;
    proposed_app?: { slug: string; private: boolean; description?: string };
    plan_ambiguous?: boolean;
    error?: string;
    summary?: string;
    messages?: TaskMessage[];
    permissions?: PendingPermission[];
    pending_form?: PendingForm;
    form_history?: FormHistoryRecord[];
    follow_up?: boolean;
    created_at: string;
    updated_at: string;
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

  type Props = { taskId: string };
  let { taskId }: Props = $props();

  let task = $state<Task | null>(null);
  let moduleData = $state<ModuleData | null>(null);
  let moduleLoading = $state(false);
  let moduleError = $state('');
  let loading = $state(true);
  let error = $state('');
  let actionNotice = $state('');
  let messageText = $state('');
  let sending = $state(false);
  let pendingFiles = $state<File[]>([]);
  let attachmentError = $state('');
  let dragging = $state(false);
  let fileInput: HTMLInputElement | undefined = $state();
  let answering = $state(false);
  let busyAction = $state('');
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
      error = err instanceof Error ? err.message : 'Unable to load task';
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
      moduleError = err instanceof Error ? err.message : 'Unable to load project module';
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

  function addFiles(incoming: File[]) {
    if (incoming.length === 0) return;
    attachmentError = '';
    const result = addPendingFiles(pendingFiles, incoming);
    if (result.error) {
      attachmentError = result.error;
      return;
    }
    pendingFiles = result.files;
  }

  function handleFileInput(event: Event) {
    const input = event.currentTarget as HTMLInputElement;
    if (input.files) addFiles(Array.from(input.files));
    input.value = '';
  }

  function removePendingFile(index: number) {
    pendingFiles = pendingFiles.filter((_, current) => current !== index);
    attachmentError = '';
  }

  function handleDragOver(event: DragEvent) {
    if (!canMessage || sending) return;
    if (event.dataTransfer?.types?.includes('Files')) {
      event.preventDefault();
      dragging = true;
    }
  }

  function handleDragLeave(event: DragEvent) {
    const related = event.relatedTarget as Node | null;
    if (!related || !(event.currentTarget as HTMLElement).contains(related)) {
      dragging = false;
    }
  }

  function handleDrop(event: DragEvent) {
    event.preventDefault();
    dragging = false;
    if (!canMessage || sending) return;
    const files = event.dataTransfer?.files;
    if (files?.length) addFiles(Array.from(files));
  }

  function handlePaste(event: ClipboardEvent) {
    if (!canMessage || sending) return;
    const files = clipboardFiles(event.clipboardData);
    if (files.length > 0) {
      event.preventDefault();
      addFiles(files);
    }
  }

  async function sendMessage() {
    error = '';
    actionNotice = '';
    attachmentError = '';
    const text = messageText.trim();
    if (!text) return;
    sending = true;
    try {
      const uploaded = pendingFiles.length > 0 ? await uploadAttachments(pendingFiles) : [];
      const payload: { text: string; attachments?: string[] } = { text };
      if (uploaded.length > 0) payload.attachments = uploaded.map((attachment) => attachment.id);
      const data = await getJSON<{ task: Task }>(`/api/tasks/${taskId}/messages`, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify(payload),
      });
      task = data.task;
      syncAnswers(data.task);
      messageText = '';
      pendingFiles = [];
      actionNotice = task.status === 'running' ? 'Message sent to the task session.' : 'Task reopened with your message.';
      scheduleModuleRefresh();
    } catch (err) {
      error = err instanceof Error ? err.message : 'Unable to send message';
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
    } catch (err) {
      error = err instanceof Error ? err.message : 'Unable to cancel task';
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
      actionNotice = 'Task queued again for a fresh session.';
    } catch (err) {
      error = err instanceof Error ? err.message : 'Unable to retry task';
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
      error = err instanceof Error ? err.message : 'Unable to reply to permission';
    }
  }

  function setAnswer(key: string, value: any) {
    answers = { ...answers, [key]: value };
  }

  function setOther(field: FormField, text: string) {
    const next = { ...answers, [field.key + '__other']: text };
    if (text.trim() !== '') next[field.key] = '__other__';
    answers = next;
  }

  function toggleMulti(key: string, value: string, checked: boolean) {
    const list = Array.isArray(answers[key]) ? [...answers[key]] : [];
    answers = { ...answers, [key]: checked ? (list.includes(value) ? list : [...list, value]) : list.filter((item) => item !== value) };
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
        if (field.required && list.length === 0) return { error: `Answer required: ${label}` };
        if (field.minItems !== undefined && list.length < field.minItems) return { error: `Select at least ${field.minItems} option(s): ${label}` };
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
          if (field.required) return { error: `Answer required: ${label}` };
          continue;
        }
        const value = Number(raw);
        if (Number.isNaN(value)) return { error: `Enter a number: ${label}` };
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
        if (field.required) return { error: `Answer required: ${label}` };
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
      error = built.error || 'Answer the form before sending.';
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
      error = err instanceof Error ? err.message : 'Unable to send answers';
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
      error = err instanceof Error ? err.message : 'Unable to skip the form';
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
      window.location.href = `/tasks/${created.task.id}`;
    } catch (err) {
      error = err instanceof Error ? err.message : 'Unable to create build task';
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
      actionNotice = `App ${task.proposed_app.slug} requested with its build task.`;
    } catch (err) {
      error = err instanceof Error ? err.message : 'Unable to create repository';
    } finally {
      busyAction = '';
    }
  }

  async function copyPanelUrl() {
    try {
      await navigator.clipboard.writeText(window.location.href);
      actionNotice = 'Task URL copied.';
    } catch {
      actionNotice = window.location.href;
    }
  }

  function statusLabel(current: Task) {
    if (current.status === 'waiting') return current.pending_form ? 'Waiting for answers' : 'Waiting for permission';
    switch (current.status) {
      case 'queued': return 'Queued';
      case 'running': return stageLabel(current) || 'Running';
      case 'completed': return current.agent === 'plan' ? 'Plan ready' : 'Completed';
      case 'failed': return 'Failed';
      case 'cancelled': return 'Cancelled';
      default: return current.status;
    }
  }

  function stageLabel(current: Task) {
    switch (current.stage) {
      case 'review': return 'Reviewing';
      case 'fixing': return `Applying fixes (${current.automation_attempts || 1})`;
      case 'merge': return 'Merging';
      case 'kb': return 'Capturing knowledge';
      case 'deploy': return 'Deploying';
      default: return current.status === 'running' ? 'Agent is working' : '';
    }
  }

  function statusTone(current: Task) {
    if (current.status === 'failed') return 'border-rose-400/25 bg-rose-400/10 text-rose-300';
    if (current.status === 'waiting') return 'border-amber-300/25 bg-amber-300/10 text-amber-200';
    if (current.status === 'completed') return 'border-emerald-400/20 bg-emerald-400/10 text-emerald-300';
    if (current.status === 'running') return 'border-sky-400/25 bg-sky-400/10 text-sky-300';
    if (current.status === 'cancelled') return 'border-white/10 bg-white/5 text-zinc-400';
    return 'border-white/10 bg-white/5 text-zinc-300';
  }

  function formatTime(iso?: string) {
    if (!iso) return '—';
    const date = new Date(iso);
    if (Number.isNaN(date.getTime())) return iso;
    return date.toLocaleString([], { day: '2-digit', month: 'short', hour: '2-digit', minute: '2-digit' });
  }

  let canMessage = $derived(task ? task.status !== 'queued' && !(task.status === 'waiting' && (task.pending_form || (task.permissions && task.permissions.length > 0))) : false);
  let composerHint = $derived(
    task?.status === 'queued'
      ? 'The task has not started yet; wait until a worker picks it up.'
      : task?.status === 'waiting' && (task.pending_form || (task.permissions && task.permissions.length > 0))
        ? 'Answer the pending form or permission before sending another message.'
        : task?.status === 'running'
          ? 'Send a steering message to the running session.'
          : 'Send a follow-up: this reopens the same session and workspace.'
  );

  onMount(() => {
    void loadTask();
    void loadModule(false);
    connectWS();
    const poll = setInterval(() => {
      if (!wsConnected) {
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

<div class="space-y-5">
  <div class="flex flex-wrap items-center justify-between gap-3">
    <a href="/" class="inline-flex items-center gap-2 rounded-full border border-white/10 bg-white/5 px-3 py-1.5 text-xs font-medium text-zinc-300 transition hover:bg-white/10">← All tasks</a>
    <div class="flex flex-wrap items-center gap-2">
      <span class={`inline-flex items-center gap-1.5 rounded-full border px-2.5 py-0.5 text-[11px] font-medium ${wsConnected ? 'border-emerald-400/20 bg-emerald-400/10 text-emerald-300' : 'border-amber-300/20 bg-amber-300/10 text-amber-200'}`}>
        <span class={`h-1.5 w-1.5 rounded-full ${wsConnected ? 'bg-emerald-400' : 'bg-amber-300'}`}></span>
        {wsConnected ? 'live WebSocket' : 'polling fallback'}
      </span>
      <button onclick={copyPanelUrl} class="rounded-full border border-white/10 bg-white/5 px-3 py-1.5 text-xs font-medium text-zinc-300 transition hover:bg-white/10">Copy task URL</button>
    </div>
  </div>

  {#if error}
    <div class="rounded-2xl border border-rose-400/20 bg-rose-400/10 px-4 py-3 text-xs text-rose-200">{error}</div>
  {/if}
  {#if actionNotice}
    <div class="rounded-2xl border border-sky-400/20 bg-sky-400/10 px-4 py-3 text-xs text-sky-200">{actionNotice}</div>
  {/if}

  {#if loading && !task}
    <div class="h-64 animate-pulse rounded-2xl bg-white/5"></div>
  {:else if task}
    <section class="rounded-2xl border border-white/8 bg-white/[0.03] p-5">
      <div class="flex flex-wrap items-start justify-between gap-4">
        <div class="min-w-0">
          <div class="flex flex-wrap items-center gap-2">
            <span class={`inline-flex items-center gap-1.5 rounded-full border px-2.5 py-0.5 text-[11px] font-medium ${statusTone(task)}`}>
              <span class={`h-1.5 w-1.5 rounded-full ${task.status === 'running' ? 'animate-pulse bg-sky-400' : task.status === 'completed' ? 'bg-emerald-400' : task.status === 'failed' ? 'bg-rose-400' : 'bg-amber-300'}`}></span>
              {statusLabel(task)}
            </span>
            <span class="rounded-full border border-white/10 bg-white/5 px-2.5 py-0.5 text-[10px] text-zinc-400">{task.agent}</span>
            {#if task.repo}<span class="rounded-full border border-white/10 bg-white/5 px-2.5 py-0.5 font-mono text-[10px] text-zinc-400">{task.repo}{task.branch ? ` @ ${task.branch}` : ''}</span>{/if}
            {#if task.worker_id}<span class="rounded-full border border-white/10 bg-white/5 px-2.5 py-0.5 text-[10px] text-zinc-400">worker: {task.worker_id}</span>{/if}
            {#if task.follow_up}<span class="rounded-full border border-sky-400/20 bg-sky-400/10 px-2.5 py-0.5 text-[10px] text-sky-300">follow-up</span>{/if}
          </div>
          <h1 class="mt-3 text-2xl font-semibold tracking-tight text-white">{task.title}</h1>
          <p class="mt-1 break-all font-mono text-[10px] text-zinc-600">{task.id} · {task.directory} · {task.model} · max</p>
          <p class="mt-2 text-[11px] text-zinc-500">Created {formatTime(task.created_at)}{task.started_at ? ` · started ${formatTime(task.started_at)}` : ''}{task.finished_at ? ` · finished ${formatTime(task.finished_at)}` : ''}</p>
        </div>
        <div class="flex flex-wrap gap-2">
          {#if task.status === 'queued' || task.status === 'running' || task.status === 'waiting'}
            <button onclick={cancelTask} disabled={busyAction === 'cancel'} class="rounded-full border border-white/10 bg-white/5 px-3.5 py-2 text-xs font-medium text-zinc-300 transition hover:bg-white/10 hover:text-rose-300 disabled:opacity-50">{busyAction === 'cancel' ? 'Cancelling…' : 'Cancel task'}</button>
          {/if}
          {#if task.status === 'failed' || task.status === 'cancelled'}
            <button onclick={retryTask} disabled={busyAction === 'retry'} class="rounded-full bg-white px-3.5 py-2 text-xs font-semibold text-zinc-950 transition hover:bg-zinc-200 disabled:opacity-50">{busyAction === 'retry' ? 'Queueing…' : 'Retry task'}</button>
          {/if}
        </div>
      </div>

      {#if task.pr_url || task.preview_url || task.production_url}
        <div class="mt-4 flex flex-wrap gap-2 border-t border-white/8 pt-4">
          {#if task.pr_url}<a href={task.pr_url} target="_blank" rel="noreferrer" class="rounded-full border border-white/10 bg-white/5 px-3 py-1.5 text-[11px] font-medium text-zinc-300 transition hover:bg-white/10">PR #{task.pr_number} ↗</a>{/if}
          {#if task.preview_url}<a href={task.preview_url} target="_blank" rel="noreferrer" class="rounded-full border border-violet-400/20 bg-violet-400/10 px-3 py-1.5 text-[11px] font-medium text-violet-200 transition hover:bg-violet-400/20">Preview ↗</a>{/if}
          {#if task.production_url}<a href={task.production_url} target="_blank" rel="noreferrer" class="rounded-full border border-emerald-400/20 bg-emerald-400/10 px-3 py-1.5 text-[11px] font-medium text-emerald-200 transition hover:bg-emerald-400/20">Production ↗</a>{/if}
        </div>
      {/if}

      {#if task.error}
        <p class="mt-4 rounded-xl border border-rose-400/20 bg-rose-400/10 px-3 py-2 text-xs leading-5 text-rose-200">{task.error}</p>
      {/if}
      {#if task.summary}
        <div class="mt-4 rounded-xl border border-white/6 bg-white/[0.02] px-3 py-2.5">
          <p class="text-[10px] font-medium uppercase tracking-[0.14em] text-zinc-600">{task.agent === 'plan' ? 'Plan' : 'Latest answer'}</p>
          <p class="mt-1 whitespace-pre-wrap text-xs leading-5 text-zinc-300">{task.summary}</p>
        </div>
      {/if}
      {#if task.review_summary}
        <div class="mt-3 rounded-xl border border-white/6 bg-white/[0.02] px-3 py-2.5">
          <p class="text-[10px] font-medium uppercase tracking-[0.14em] text-zinc-600">Automated review</p>
          <p class="mt-1 whitespace-pre-wrap text-xs leading-5 text-zinc-400">{task.review_summary}</p>
        </div>
      {/if}

      {#if task.agent === 'plan' && task.status === 'completed' && task.summary}
        <div class="mt-4 flex flex-wrap items-center gap-2 border-t border-white/8 pt-4">
          {#if task.proposed_app}
            <button onclick={createAppFromPlan} disabled={busyAction === 'app'} class="inline-flex items-center rounded-full bg-emerald-400 px-3.5 py-1.5 text-[11px] font-semibold text-zinc-950 transition hover:bg-emerald-300 disabled:opacity-60">{busyAction === 'app' ? 'Creating app…' : `Create app ${task.proposed_app.slug} & build task`}</button>
            <span class="text-[10px] text-zinc-500">{task.proposed_app.private ? 'private' : 'public'} · from app-template</span>
          {:else}
            <button onclick={buildFromPlan} disabled={busyAction === 'plan'} class="inline-flex items-center rounded-full bg-emerald-400 px-3.5 py-1.5 text-[11px] font-semibold text-zinc-950 transition hover:bg-emerald-300 disabled:opacity-60">{busyAction === 'plan' ? 'Creating build task…' : 'Create build task from this plan'}</button>
          {/if}
        </div>
      {/if}
    </section>

    {#if task.pending_form}
      <section class="rounded-2xl border border-sky-400/20 bg-sky-400/[0.06] p-5">
        <p class="text-xs font-semibold text-sky-200">{task.pending_form.title || 'The agent needs your answers'}</p>
        <p class="mt-1 text-[11px] leading-5 text-zinc-400">Answer the questions below to steer the plan, or skip and let the agent proceed with documented assumptions.</p>
        <div class="mt-4 space-y-4">
          {#each task.pending_form.fields || [] as field (field.key)}
            {#if !field.hidden && field.type !== 'external'}
              <div class="space-y-2 border-t border-white/8 pt-3 first:border-0 first:pt-0">
                <div>
                  <p class="text-xs font-medium text-zinc-100">{field.title || field.key}{#if field.required}<span class="ml-0.5 text-rose-300">*</span>{/if}</p>
                  {#if field.description}<p class="mt-1 text-[11px] leading-5 text-zinc-500">{field.description}</p>{/if}
                </div>
                {#if field.type === 'multiselect'}
                  <div class="space-y-1.5">
                    {#each field.options || [] as option (option.value)}
                      <label class="flex cursor-pointer items-start gap-2.5 rounded-lg border border-white/8 bg-black/20 px-3 py-2.5 transition hover:bg-white/5">
                        <input type="checkbox" class="mt-0.5 accent-emerald-400" checked={(answers[field.key] || []).includes(option.value)} onchange={(event) => toggleMulti(field.key, option.value, (event.currentTarget as HTMLInputElement).checked)} />
                        <span class="min-w-0"><span class="block text-[11px] font-medium text-zinc-200">{option.label}</span>{#if option.description}<span class="mt-0.5 block text-[11px] leading-4 text-zinc-500">{option.description}</span>{/if}</span>
                      </label>
                    {/each}
                    {#if field.custom}<input type="text" value={answers[field.key + '__other'] || ''} oninput={(event) => setOther(field, (event.currentTarget as HTMLInputElement).value)} placeholder="Other (optional free-form answer)…" class="w-full rounded-lg border border-white/10 bg-black/30 px-3 py-2 text-xs text-white outline-none placeholder:text-zinc-600 focus:border-emerald-400/50" />{/if}
                  </div>
                {:else if field.type === 'boolean'}
                  <label class="flex cursor-pointer items-center gap-2.5 rounded-lg border border-white/8 bg-black/20 px-3 py-2.5">
                    <input type="checkbox" class="accent-emerald-400" checked={answers[field.key] === true} onchange={(event) => setAnswer(field.key, (event.currentTarget as HTMLInputElement).checked)} />
                    <span class="text-[11px] text-zinc-300">Yes</span>
                  </label>
                {:else if field.type === 'number' || field.type === 'integer'}
                  <input type="number" value={answers[field.key] ?? ''} oninput={(event) => setAnswer(field.key, (event.currentTarget as HTMLInputElement).value)} class="w-full rounded-lg border border-white/10 bg-black/30 px-3 py-2 text-xs text-white outline-none focus:border-emerald-400/50" />
                {:else if field.options && field.options.length > 0}
                  <div class="space-y-1.5">
                    {#each field.options as option (option.value)}
                      <label class="flex cursor-pointer items-start gap-2.5 rounded-lg border border-white/8 bg-black/20 px-3 py-2.5 transition hover:bg-white/5">
                        <input type="radio" name={`${task.id}-${field.key}`} class="mt-0.5 accent-emerald-400" checked={answers[field.key] === option.value} onchange={() => setAnswer(field.key, option.value)} />
                        <span class="min-w-0"><span class="block text-[11px] font-medium text-zinc-200">{option.label}</span>{#if option.description}<span class="mt-0.5 block text-[11px] leading-4 text-zinc-500">{option.description}</span>{/if}</span>
                      </label>
                    {/each}
                    {#if field.custom}
                      <label class="flex items-start gap-2.5 rounded-lg border border-white/8 bg-black/20 px-3 py-2.5">
                        <input type="radio" name={`${task.id}-${field.key}`} class="mt-0.5 accent-emerald-400" checked={answers[field.key] === '__other__'} onchange={() => setAnswer(field.key, '__other__')} />
                        <input type="text" value={answers[field.key + '__other'] || ''} oninput={(event) => setOther(field, (event.currentTarget as HTMLInputElement).value)} placeholder="Other…" class="min-w-0 flex-1 rounded-md border border-white/10 bg-black/30 px-2.5 py-1.5 text-xs text-white outline-none placeholder:text-zinc-600 focus:border-emerald-400/50" />
                      </label>
                    {/if}
                  </div>
                {:else}
                  <input type="text" value={answers[field.key] ?? ''} oninput={(event) => setAnswer(field.key, (event.currentTarget as HTMLInputElement).value)} placeholder={field.placeholder || 'Type your answer…'} class="w-full rounded-lg border border-white/10 bg-black/30 px-3 py-2 text-xs text-white outline-none placeholder:text-zinc-600 focus:border-emerald-400/50" />
                {/if}
              </div>
            {/if}
          {/each}
        </div>
        <div class="mt-4 flex flex-wrap gap-2 border-t border-white/8 pt-4">
          <button onclick={submitForm} disabled={answering} class="inline-flex items-center rounded-full bg-white px-3.5 py-1.5 text-[11px] font-semibold text-zinc-950 transition hover:bg-zinc-200 disabled:cursor-wait disabled:opacity-60">{answering ? 'Sending…' : 'Send answers'}</button>
          <button onclick={skipForm} disabled={answering} class="inline-flex items-center rounded-full border border-white/10 bg-white/5 px-3.5 py-1.5 text-[11px] font-medium text-zinc-300 transition hover:bg-white/10 disabled:opacity-60">Skip · let the agent decide</button>
        </div>
      </section>
    {/if}

    {#if task.status === 'waiting' && task.permissions && task.permissions.length > 0 && !task.pending_form}
      <section class="rounded-2xl border border-amber-300/20 bg-amber-300/8 p-5">
        <p class="text-xs font-medium text-amber-200">The agent is asking for permission</p>
        <div class="mt-3 space-y-2">
          {#each task.permissions as permission (permission.id)}
            <div class="flex flex-wrap items-center justify-between gap-2 border-t border-amber-300/10 pt-2 first:border-0 first:pt-0">
              <p class="min-w-0 flex-1 truncate font-mono text-[11px] text-amber-100">{permission.action}: {(permission.resources || []).join(', ')}</p>
              <div class="flex gap-1.5">
                <button onclick={() => replyPermission(permission.id, 'once')} class="rounded-full bg-white px-2.5 py-1 text-[10px] font-semibold text-zinc-950">Allow once</button>
                <button onclick={() => replyPermission(permission.id, 'always')} class="rounded-full border border-white/10 bg-white/5 px-2.5 py-1 text-[10px] font-medium text-zinc-200">Always</button>
                <button onclick={() => replyPermission(permission.id, 'reject')} class="rounded-full border border-white/10 bg-white/5 px-2.5 py-1 text-[10px] font-medium text-rose-300">Reject</button>
              </div>
            </div>
          {/each}
        </div>
      </section>
    {/if}

    <section class="rounded-2xl border border-white/8 bg-white/[0.03] p-5">
      <div class="flex flex-wrap items-center justify-between gap-2">
        <h2 class="text-sm font-medium text-white">Conversation</h2>
        <span class="text-[11px] text-zinc-500">{task.messages?.length ?? 0} message{task.messages?.length === 1 ? '' : 's'}</span>
      </div>
      {#if !task.messages || task.messages.length === 0}
        <div class="mt-4 rounded-xl border border-dashed border-white/10 bg-black/10 px-4 py-5 text-center text-[11px] text-zinc-500">No messages yet. The task prompt will appear here once the session starts.</div>
      {:else}
        <div class="mt-4 max-h-[28rem] space-y-2.5 overflow-y-auto pr-1">
          {#each task.messages as message}
            <div class={`max-w-[92%] rounded-2xl px-3.5 py-2.5 text-xs leading-5 ${message.role === 'user' ? 'ml-auto border border-sky-400/20 bg-sky-400/10 text-sky-50' : 'border border-white/8 bg-black/25 text-zinc-300'}`}>
              <div class="mb-1 flex items-center gap-2 text-[10px] text-zinc-500">
                <span class="font-medium uppercase tracking-[0.12em]">{message.role === 'user' ? 'you' : 'agent'}</span>
                <span>{formatTime(message.time)}</span>
              </div>
              <p class="whitespace-pre-wrap break-words">{message.text}</p>
              {#if message.attachments && message.attachments.length > 0}
                <MessageAttachments {taskId} attachments={message.attachments} />
              {/if}
            </div>
          {/each}
        </div>
      {/if}
      <form
        onsubmit={(event) => { event.preventDefault(); void sendMessage(); }}
        ondragover={handleDragOver}
        ondragleave={handleDragLeave}
        ondrop={handleDrop}
        class={`mt-4 border-t border-white/8 pt-4 transition ${dragging ? 'rounded-xl bg-sky-400/[0.06] ring-2 ring-sky-400/40' : ''}`}
      >
        <textarea
          bind:value={messageText}
          onpaste={handlePaste}
          rows="3"
          disabled={!canMessage || sending}
          placeholder={composerHint}
          class="w-full rounded-xl border border-white/10 bg-black/30 px-3.5 py-2.5 text-xs leading-5 text-white outline-none placeholder:text-zinc-600 focus:border-emerald-400/50 disabled:cursor-not-allowed disabled:opacity-50"
        ></textarea>
        <AttachmentDrafts files={pendingFiles} disabled={!canMessage || sending} onremove={removePendingFile} />
        {#if attachmentError}
          <p class="mt-2 text-[11px] text-rose-300" role="alert">{attachmentError}</p>
        {/if}
        <div class="mt-2 flex flex-wrap items-center justify-between gap-2">
          <div class="flex min-w-0 flex-1 flex-wrap items-center gap-2">
            <input bind:this={fileInput} type="file" multiple class="sr-only" tabindex="-1" aria-hidden="true" onchange={handleFileInput} />
            <button
              type="button"
              onclick={() => fileInput?.click()}
              disabled={!canMessage || sending}
              aria-label={ta('attach')}
              title={ta('attach')}
              class="inline-flex h-11 w-11 shrink-0 items-center justify-center rounded-full border border-white/10 bg-white/5 text-zinc-300 transition hover:bg-white/10 hover:text-white focus:outline-none focus-visible:ring-2 focus-visible:ring-sky-400/60 disabled:cursor-not-allowed disabled:opacity-40"
            >
              <svg viewBox="0 0 24 24" class="h-4 w-4" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
                <path d="M20 11.5l-8.6 8.6a5 5 0 01-7-7L14 3.5a3.5 3.5 0 015 5l-9.5 9.5a2 2 0 01-2.8-2.8l8.4-8.4" />
              </svg>
            </button>
            <p class="min-w-0 flex-1 text-[11px] leading-4 text-zinc-500">
              {dragging ? ta('drop') : `${composerHint} ${ta('attachHint')}.`}
            </p>
          </div>
          <button type="submit" disabled={!canMessage || sending || !messageText.trim()} class="rounded-full bg-white px-4 py-2 text-xs font-semibold text-zinc-950 transition hover:bg-zinc-200 disabled:cursor-not-allowed disabled:opacity-40">{sending ? (pendingFiles.length > 0 ? ta('uploading') : 'Sending…') : task.status === 'running' ? 'Send message' : 'Reopen & send'}</button>
        </div>
      </form>
    </section>

    {#if moduleError}
      <div class="rounded-2xl border border-amber-300/20 bg-amber-300/10 px-4 py-3 text-xs text-amber-100">{moduleError}</div>
    {/if}
    <ModulePanel {taskId} {moduleData} {moduleLoading} onRefresh={loadModule} />
  {/if}
</div>
