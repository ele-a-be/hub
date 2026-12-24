<script lang="ts">
  import { onMount } from 'svelte';
  import AttachmentDrafts from './AttachmentDrafts.svelte';
  import { ta } from './attachment-i18n';
  import { addPendingFiles, clipboardFiles, uploadAttachments, type TaskAttachment } from './attachments';

  type Worker = {
    id: string;
    name: string;
    kind: string;
    online: boolean;
    version?: string;
    hostname?: string;
    error?: string;
    last_checked: string;
    active_task_id?: string;
    resource_ready?: boolean;
  };
  type TaskMessage = { role: string; text: string; time: string; attachments?: TaskAttachment[] };
  type Repo = { full_name: string; slug: string; kind: string; default_branch?: string; private?: boolean };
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
    error?: string;
    summary?: string;
    messages?: TaskMessage[];
    pending_form?: { id: string; title?: string };
    permissions?: { id: string; action: string; resources: string[] }[];
    review_verdict?: string;
    kb_status?: string;
    pr_url?: string;
    preview_url?: string;
    production_url?: string;
    created_at: string;
    updated_at: string;
    panel_url?: string;
  };

  let workers = $state<Worker[]>([]);
  let tasks = $state<Task[]>([]);
  let repos = $state<Repo[]>([]);
  let loading = $state(true);
  let error = $state('');
  let submitting = $state(false);
  let lastUpdated = $state('');
  let pendingFiles = $state<File[]>([]);
  let attachmentError = $state('');
  let dragging = $state(false);
  let fileInput: HTMLInputElement | undefined = $state();
  let form = $state({
    title: '',
    prompt: '',
    repo: 'auto',
    agent: 'build',
    worker_class: 'auto',
  });

  let anyWorkerOnline = $derived(workers.some((worker) => worker.online));

  async function getJSON<T>(url: string, init?: RequestInit): Promise<T> {
    const response = await fetch(url, init);
    const body = await response.json().catch(() => ({}));
    if (!response.ok) throw new Error((body as { error?: string }).error || `HTTP ${response.status}`);
    return body as T;
  }

  async function load() {
    try {
      const [workerData, taskData, repoData] = await Promise.all([
        getJSON<{ workers: Worker[] }>('/api/workers'),
        getJSON<{ tasks: Task[] }>('/api/tasks'),
        getJSON<{ repos: Repo[] }>('/api/repos'),
      ]);
      workers = workerData.workers;
      tasks = taskData.tasks;
      repos = repoData.repos ?? [];
      error = '';
      lastUpdated = new Date().toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' });
    } catch (err) {
      error = err instanceof Error ? err.message : 'Unable to load tasks';
    } finally {
      loading = false;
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
    if (submitting) return;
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
    if (submitting) return;
    const files = event.dataTransfer?.files;
    if (files?.length) addFiles(Array.from(files));
  }

  function handlePaste(event: ClipboardEvent) {
    if (submitting) return;
    const files = clipboardFiles(event.clipboardData);
    if (files.length > 0) {
      event.preventDefault();
      addFiles(files);
    }
  }

  async function createTask() {
    error = '';
    attachmentError = '';
    if (!form.prompt.trim()) {
      error = 'Write a prompt for the agent.';
      return;
    }
    submitting = true;
    try {
      const uploaded = pendingFiles.length > 0 ? await uploadAttachments(pendingFiles) : [];
      const payload: {
        title: string;
        prompt: string;
        repo: string;
        agent: string;
        worker_class: string;
        attachments?: string[];
      } = {
        title: form.title,
        prompt: form.prompt,
        repo: form.repo,
        agent: form.agent,
        worker_class: form.worker_class,
      };
      if (uploaded.length > 0) payload.attachments = uploaded.map((attachment) => attachment.id);
      const created = await getJSON<{ task: Task }>('/api/tasks', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify(payload),
      });
      form.title = '';
      form.prompt = '';
      pendingFiles = [];
      window.location.href = `/tasks/${created.task.id}`;
    } catch (err) {
      error = err instanceof Error ? err.message : 'Unable to queue task';
    } finally {
      submitting = false;
    }
  }

  function statusLabel(task: Task) {
    if (task.status === 'waiting') {
      return task.pending_form ? 'Waiting for answers' : 'Waiting for permission';
    }
    switch (task.status) {
      case 'queued':
        return 'Queued';
      case 'running':
        return stageLabel(task) || 'Running';
      case 'completed':
        return task.agent === 'plan' ? 'Plan ready' : 'Completed';
      case 'failed':
        return 'Failed';
      case 'cancelled':
        return 'Cancelled';
      default:
        return task.status;
    }
  }

  function stageLabel(task: Task) {
    switch (task.stage) {
      case 'review':
        return 'Reviewing';
      case 'fixing':
        return `Applying fixes (${task.automation_attempts || 1})`;
      case 'merge':
        return 'Merging';
      case 'kb':
        return 'Capturing knowledge';
      case 'deploy':
        return 'Deploying';
      default:
        return task.status === 'running' ? 'Agent is working' : '';
    }
  }

  function statusTone(task: Task) {
    if (task.status === 'failed') return 'border-rose-400/25 bg-rose-400/10 text-rose-300';
    if (task.status === 'waiting') return 'border-amber-300/25 bg-amber-300/10 text-amber-200';
    if (task.status === 'completed') return 'border-emerald-400/20 bg-emerald-400/10 text-emerald-300';
    if (task.status === 'running') return 'border-sky-400/25 bg-sky-400/10 text-sky-300';
    if (task.status === 'cancelled') return 'border-white/10 bg-white/5 text-zinc-400';
    return 'border-white/10 bg-white/5 text-zinc-300';
  }

  function statusDot(task: Task) {
    if (task.status === 'failed') return 'bg-rose-400';
    if (task.status === 'waiting') return 'bg-amber-300';
    if (task.status === 'completed') return 'bg-emerald-400';
    if (task.status === 'running') return 'bg-sky-400 animate-pulse';
    if (task.status === 'cancelled') return 'bg-zinc-600';
    return 'bg-zinc-500';
  }

  function formatTime(iso: string) {
    const date = new Date(iso);
    if (Number.isNaN(date.getTime())) return '';
    return date.toLocaleString([], { day: '2-digit', month: 'short', hour: '2-digit', minute: '2-digit' });
  }

  function lastSnippet(task: Task) {
    if (task.pending_form) return task.pending_form.title || 'The agent needs your answers';
    if (task.permissions && task.permissions.length > 0) return `Permission request: ${task.permissions[0].action}`;
    if (task.error) return task.error;
    if (task.summary) return task.summary;
    const messages = task.messages || [];
    if (messages.length > 0) {
      const last = messages[messages.length - 1];
      return `${last.role === 'user' ? 'You' : 'Agent'}: ${last.text}`;
    }
    return task.prompt;
  }

  onMount(() => {
    load();
    const timer = setInterval(load, 5000);
    return () => clearInterval(timer);
  });
</script>

<section id="tasks" class="rounded-2xl border border-white/8 bg-white/[0.03] p-5">
  <div class="flex flex-wrap items-start justify-between gap-3">
    <div>
      <div class="flex flex-wrap items-center gap-2">
        <h2 class="text-sm font-medium text-white">Tasks</h2>
        <span class="rounded-full border border-emerald-400/20 bg-emerald-400/10 px-2.5 py-0.5 text-[11px] font-medium text-emerald-300">Plan · Build · Review · KB</span>
        <span class="text-[11px] text-zinc-500">{tasks.length} task{tasks.length === 1 ? '' : 's'}</span>
        {#if lastUpdated}<span class="text-[11px] text-zinc-600">updated {lastUpdated}</span>{/if}
      </div>
      <p class="mt-1 text-xs leading-5 text-zinc-500">
        Queue a task or tap a task bubble to open its cockpit: live status, conversation, permissions, forms, artifacts and project module.
      </p>
    </div>
  </div>

  {#if error}
    <div class="mt-4 rounded-xl border border-rose-400/20 bg-rose-400/10 px-3 py-2 text-xs text-rose-200">{error}</div>
  {/if}

  <div class="mt-5 grid gap-5 lg:grid-cols-4">
    <div class="lg:col-span-1">
      <div class="rounded-xl border border-white/6 bg-black/20 p-4">
        <h3 class="text-xs font-semibold uppercase tracking-[0.14em] text-zinc-500">New task</h3>
        <div class="mt-3 space-y-3">
          <div>
            <label for="task-title" class="text-[11px] text-zinc-400">Title <span class="text-zinc-600">(optional)</span></label>
            <input id="task-title" bind:value={form.title} maxlength="120" class="mt-1 w-full rounded-lg border border-white/10 bg-black/30 px-3 py-2 text-xs text-white outline-none placeholder:text-zinc-600 focus:border-emerald-400/50" placeholder="Short summary" />
          </div>
          <div
            class={`rounded-xl transition ${dragging ? 'bg-sky-400/[0.06] ring-2 ring-sky-400/40' : ''}`}
            ondragover={handleDragOver}
            ondragleave={handleDragLeave}
            ondrop={handleDrop}
          >
            <label for="task-prompt" class="text-[11px] text-zinc-400">Prompt</label>
            <textarea
              id="task-prompt"
              bind:value={form.prompt}
              onpaste={handlePaste}
              rows="5"
              class="mt-1 w-full rounded-lg border border-white/10 bg-black/30 px-3 py-2 text-xs leading-5 text-white outline-none placeholder:text-zinc-600 focus:border-emerald-400/50"
              placeholder="Describe what the agent should do…"
            ></textarea>
            <AttachmentDrafts files={pendingFiles} disabled={submitting} onremove={removePendingFile} />
            {#if attachmentError}
              <p class="mt-2 text-[11px] leading-4 text-rose-300" role="alert">{attachmentError}</p>
            {/if}
            <div class="mt-2 flex items-center gap-2">
              <input bind:this={fileInput} type="file" multiple class="sr-only" tabindex="-1" aria-hidden="true" onchange={handleFileInput} />
              <button
                type="button"
                onclick={() => fileInput?.click()}
                disabled={submitting}
                aria-label={ta('attach')}
                title={ta('attach')}
                class="inline-flex h-11 w-11 shrink-0 items-center justify-center rounded-full border border-white/10 bg-white/5 text-zinc-300 transition hover:bg-white/10 hover:text-white focus:outline-none focus-visible:ring-2 focus-visible:ring-sky-400/60 disabled:cursor-not-allowed disabled:opacity-40"
              >
                <svg viewBox="0 0 24 24" class="h-4 w-4" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
                  <path d="M20 11.5l-8.6 8.6a5 5 0 01-7-7L14 3.5a3.5 3.5 0 015 5l-9.5 9.5a2 2 0 01-2.8-2.8l8.4-8.4" />
                </svg>
              </button>
              <p class="min-w-0 flex-1 text-[11px] leading-4 text-zinc-500">
                {dragging ? ta('drop') : ta('attachHint')}
              </p>
            </div>
          </div>
          <div class="grid grid-cols-2 gap-2">
            <div>
              <label for="task-repo" class="text-[11px] text-zinc-400">Repo</label>
              <select id="task-repo" bind:value={form.repo} class="mt-1 w-full rounded-lg border border-white/10 bg-black/30 px-2.5 py-2 text-xs text-white outline-none focus:border-emerald-400/50">
                <option value="auto">Auto</option>
                <option value="generic">Generic workspace</option>
                {#each repos as repo (repo.full_name)}
                  <option value={repo.slug}>{repo.slug} · {repo.kind}</option>
                {/each}
              </select>
            </div>
            <div>
              <label for="task-agent" class="text-[11px] text-zinc-400">Agent</label>
              <select id="task-agent" bind:value={form.agent} class="mt-1 w-full rounded-lg border border-white/10 bg-black/30 px-2.5 py-2 text-xs text-white outline-none focus:border-emerald-400/50">
                <option value="build">Build</option>
                <option value="plan">Plan</option>
              </select>
            </div>
          </div>
          <div>
            <label for="task-worker-class" class="text-[11px] text-zinc-400">Worker</label>
            <select id="task-worker-class" bind:value={form.worker_class} class="mt-1 w-full rounded-lg border border-white/10 bg-black/30 px-2.5 py-2 text-xs text-white outline-none focus:border-emerald-400/50">
              <option value="auto">Auto</option>
              <option value="light">Light · VPS</option>
              <option value="heavy">Heavy · tower/laptop</option>
            </select>
          </div>
        </div>
        <button onclick={createTask} disabled={submitting} class="mt-4 flex w-full items-center justify-center rounded-full bg-white px-4 py-2.5 text-xs font-semibold text-zinc-950 transition hover:bg-zinc-200 disabled:cursor-wait disabled:opacity-60">
          {submitting ? 'Queueing…' : 'Queue task'}
        </button>
        {#if workers.length > 0 && !anyWorkerOnline}
          <p class="mt-3 text-[11px] leading-5 text-amber-200/80">No worker is online right now. The task will stay queued and you will get a notification when it starts.</p>
        {/if}
      </div>
    </div>

    <div class="lg:col-span-3">
      {#if loading}
        <div class="h-28 animate-pulse rounded-xl bg-white/5"></div>
      {:else if tasks.length === 0}
        <div class="rounded-xl border border-dashed border-white/10 bg-black/10 px-4 py-10 text-center">
          <p class="text-xs font-medium text-zinc-300">No tasks yet.</p>
          <p class="mt-1 text-[11px] text-zinc-500">Queue one to get its own cockpit URL.</p>
        </div>
      {:else}
        <div class="space-y-2.5">
          {#each tasks as task (task.id)}
            <a href={`/tasks/${task.id}`} class="group block rounded-2xl border border-white/8 bg-black/25 px-4 py-3.5 transition hover:border-white/15 hover:bg-white/[0.04] active:scale-[0.995]">
              <div class="flex items-start gap-3">
                <span class={`mt-1.5 h-2 w-2 shrink-0 rounded-full ${statusDot(task)}`}></span>
                <div class="min-w-0 flex-1">
                  <div class="flex flex-wrap items-center gap-1.5">
                    <span class={`inline-flex items-center gap-1 rounded-full border px-2 py-0.5 text-[10px] font-medium ${statusTone(task)}`}>{statusLabel(task)}</span>
                    {#if task.agent === 'plan'}
                      <span class="rounded-full border border-sky-400/20 bg-sky-400/10 px-2 py-0.5 text-[10px] font-medium text-sky-300">plan</span>
                    {/if}
                    {#if task.review_verdict}
                      <span class={`rounded-full border px-2 py-0.5 text-[10px] font-medium ${task.review_verdict === 'approved' ? 'border-emerald-400/20 bg-emerald-400/10 text-emerald-300' : 'border-amber-300/20 bg-amber-300/10 text-amber-200'}`}>review: {task.review_verdict === 'approved' ? 'approved' : 'changes requested'}</span>
                    {/if}
                    {#if task.kb_status && task.kb_status !== 'running'}
                      <span class="rounded-full border border-white/10 bg-white/5 px-2 py-0.5 text-[10px] text-zinc-400">kb: {task.kb_status}</span>
                    {/if}
                    <span class="ml-auto text-[10px] text-zinc-600">{formatTime(task.created_at)}</span>
                  </div>
                  <h3 class="mt-2 truncate text-sm font-medium text-zinc-100 group-hover:text-white">{task.title}</h3>
                  <p class="mt-1 line-clamp-2 text-[11px] leading-4 text-zinc-400">{lastSnippet(task)}</p>
                  <div class="mt-2 flex flex-wrap items-center gap-x-2 gap-y-1 text-[10px] text-zinc-600">
                    <span class="font-mono">{task.repo || 'generic'}</span>
                    <span>· {task.agent} · {task.worker_id || task.worker_class || 'auto'}</span>
                    {#if task.pr_url}<span class="text-zinc-500">· PR #{task.pr_number}</span>{/if}
                    {#if task.preview_url}<span class="text-violet-300">· preview</span>{/if}
                    {#if task.production_url}<span class="text-emerald-300">· production</span>{/if}
                  </div>
                </div>
                <span class="mt-1 shrink-0 text-xs text-zinc-600 transition group-hover:text-zinc-300">open →</span>
              </div>
            </a>
          {/each}
        </div>
      {/if}
    </div>
  </div>
</section>
