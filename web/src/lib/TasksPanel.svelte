<script lang="ts">
  import { onMount } from 'svelte';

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
  type TaskMessage = { role: string; text: string; time: string };
  type PendingPermission = { id: string; action: string; resources: string[] };
  type Task = {
    id: string;
    title: string;
    prompt: string;
    directory: string;
    model: string;
    agent: string;
    worker_class?: string;
    worker_id?: string;
    status: string;
    session_id?: string;
    error?: string;
    summary?: string;
    messages?: TaskMessage[];
    permissions?: PendingPermission[];
    created_at: string;
    updated_at: string;
    finished_at?: string;
  };

  let workers = $state<Worker[]>([]);
  let tasks = $state<Task[]>([]);
  let loading = $state(true);
  let error = $state('');
  let submitting = $state(false);
  let lastUpdated = $state('');
  let form = $state({
    title: '',
    prompt: '',
    directory: '/home/lucas',
    model: 'flash',
    agent: 'build',
    worker_class: 'auto',
  });

  async function getJSON<T>(url: string, init?: RequestInit): Promise<T> {
    const response = await fetch(url, init);
    const body = await response.json().catch(() => ({}));
    if (!response.ok) {
      throw new Error((body as { error?: string }).error || `HTTP ${response.status}`);
    }
    return body as T;
  }

  async function load() {
    try {
      const [workerData, taskData] = await Promise.all([
        getJSON<{ workers: Worker[] }>('/api/workers'),
        getJSON<{ tasks: Task[] }>('/api/tasks'),
      ]);
      workers = workerData.workers;
      tasks = taskData.tasks;
      error = '';
      lastUpdated = new Date().toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' });
    } catch (err) {
      error = err instanceof Error ? err.message : 'Unable to load tasks';
    } finally {
      loading = false;
    }
  }

  async function createTask() {
    error = '';
    if (!form.prompt.trim()) {
      error = 'Write a prompt for the agent.';
      return;
    }
    submitting = true;
    try {
      await getJSON('/api/tasks', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify(form),
      });
      form.title = '';
      form.prompt = '';
      await load();
    } catch (err) {
      error = err instanceof Error ? err.message : 'Unable to queue task';
    } finally {
      submitting = false;
    }
  }

  async function cancelTask(id: string) {
    try {
      await getJSON(`/api/tasks/${id}/cancel`, { method: 'POST' });
      await load();
    } catch (err) {
      error = err instanceof Error ? err.message : 'Unable to cancel task';
    }
  }

  async function replyPermission(taskId: string, requestId: string, decision: string) {
    try {
      await getJSON(`/api/tasks/${taskId}/permissions/${requestId}`, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ decision }),
      });
      await load();
    } catch (err) {
      error = err instanceof Error ? err.message : 'Unable to reply to permission';
    }
  }

  function statusLabel(status: string) {
    switch (status) {
      case 'queued':
        return 'Queued';
      case 'running':
        return 'Running';
      case 'waiting':
        return 'Waiting for you';
      case 'completed':
        return 'Completed';
      case 'failed':
        return 'Failed';
      case 'cancelled':
        return 'Cancelled';
      default:
        return status;
    }
  }

  function statusTone(status: string) {
    switch (status) {
      case 'completed':
        return 'border-emerald-400/20 bg-emerald-400/10 text-emerald-300';
      case 'failed':
        return 'border-rose-400/20 bg-rose-400/10 text-rose-300';
      case 'running':
        return 'border-sky-400/20 bg-sky-400/10 text-sky-300';
      case 'waiting':
      case 'queued':
        return 'border-amber-300/20 bg-amber-300/10 text-amber-200';
      default:
        return 'border-white/10 bg-white/5 text-zinc-400';
    }
  }

  function statusDot(status: string) {
    switch (status) {
      case 'completed':
        return 'bg-emerald-400';
      case 'failed':
        return 'bg-rose-400';
      case 'running':
        return 'bg-sky-400';
      case 'waiting':
      case 'queued':
        return 'bg-amber-300';
      default:
        return 'bg-zinc-500';
    }
  }

  function formatTime(iso?: string) {
    if (!iso) return '';
    const date = new Date(iso);
    if (Number.isNaN(date.getTime())) return '';
    const now = new Date();
    const sameDay = date.toDateString() === now.toDateString();
    return sameDay
      ? date.toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' })
      : date.toLocaleDateString([], { day: '2-digit', month: 'short' });
  }

  function modelName(model: string) {
    return model === 'pro' ? 'DeepSeek V4 Pro' : 'DeepSeek V4.1 Flash';
  }

  let anyWorkerOnline = $derived(workers.some((worker) => worker.online));
  let busy = $derived(tasks.some((task) => task.status === 'running' || task.status === 'waiting'));

  onMount(() => {
    load();
    const timer = setInterval(load, 4000);
    return () => clearInterval(timer);
  });
</script>

<section id="tasks" class="rounded-2xl border border-white/8 bg-white/[0.03] p-5">
  <div class="flex flex-wrap items-start justify-between gap-3">
    <div>
      <div class="flex flex-wrap items-center gap-2">
        <h2 class="text-sm font-medium text-white">Agent tasks</h2>
        {#each workers as worker (worker.id)}
          <span class={`inline-flex items-center gap-1.5 rounded-full border px-2.5 py-0.5 text-[11px] font-medium ${worker.online && (worker.resource_ready ?? true) ? 'border-emerald-400/20 bg-emerald-400/10 text-emerald-300' : 'border-amber-300/20 bg-amber-300/10 text-amber-200'}`}>
            <span class={`h-1.5 w-1.5 rounded-full ${worker.online && (worker.resource_ready ?? true) ? 'bg-emerald-400' : 'bg-amber-300'}`}></span>
            {worker.name}
            <span class="font-normal text-zinc-500">
              {#if !worker.online}offline{:else if worker.resource_ready === false}low resources{:else}online{worker.version ? ` · v${worker.version}` : ''}{/if}
            </span>
          </span>
        {/each}
        {#if workers.length === 0}
          <span class="rounded-full border border-white/10 bg-white/5 px-2.5 py-0.5 text-[11px] text-zinc-400">No workers configured</span>
        {/if}
        {#if busy}
          <span class="text-[11px] text-sky-300">working…</span>
        {/if}
      </div>
      <p class="mt-1 text-xs leading-5 text-zinc-500">
        Light tasks try the VPS worker when memory and load allow, then the tower worker when not gaming, then the laptop worker; heavy repo tasks skip the VPS. One task per worker; when no eligible worker is online the task stays queued and notifies you.
      </p>
    </div>
    <span class="text-[11px] text-zinc-600">{lastUpdated ? `Synced ${lastUpdated}` : ''}</span>
  </div>

  {#if error}
    <div class="mt-4 rounded-xl border border-rose-400/20 bg-rose-400/10 px-3 py-2 text-xs text-rose-200">{error}</div>
  {/if}

  <div class="mt-5 grid gap-4 lg:grid-cols-5">
    <div class="rounded-xl border border-white/6 bg-black/20 p-4 lg:col-span-2">
      <h3 class="text-xs font-medium text-zinc-200">New task</h3>
      <div class="mt-3 space-y-3">
        <div>
          <label for="task-title" class="block text-[11px] font-medium text-zinc-500">Title <span class="font-normal text-zinc-600">(optional)</span></label>
          <input
            id="task-title"
            bind:value={form.title}
            maxlength="120"
            placeholder="e.g. Add health endpoint"
            class="mt-1.5 w-full rounded-lg border border-white/10 bg-black/30 px-3 py-2 text-xs text-white outline-none placeholder:text-zinc-600 focus:border-emerald-400/50 focus:ring-2 focus:ring-emerald-400/15"
          />
        </div>
        <div>
          <label for="task-prompt" class="block text-[11px] font-medium text-zinc-500">Prompt</label>
          <textarea
            id="task-prompt"
            bind:value={form.prompt}
            rows="5"
            maxlength="20000"
            placeholder="Describe the outcome, constraints and how to verify it…"
            class="mt-1.5 w-full resize-y rounded-lg border border-white/10 bg-black/30 px-3 py-2 text-xs leading-5 text-white outline-none placeholder:text-zinc-600 focus:border-emerald-400/50 focus:ring-2 focus:ring-emerald-400/15"
          ></textarea>
        </div>
        <div>
          <label for="task-dir" class="block text-[11px] font-medium text-zinc-500">Working directory on the worker</label>
          <input
            id="task-dir"
            bind:value={form.directory}
            placeholder="/home/lucas"
            class="mt-1.5 w-full rounded-lg border border-white/10 bg-black/30 px-3 py-2 font-mono text-xs text-white outline-none placeholder:text-zinc-600 focus:border-emerald-400/50 focus:ring-2 focus:ring-emerald-400/15"
          />
        </div>
        <div class="grid grid-cols-2 gap-3 sm:grid-cols-3">
          <div>
            <label for="task-model" class="block text-[11px] font-medium text-zinc-500">Model</label>
            <select
              id="task-model"
              bind:value={form.model}
              class="mt-1.5 w-full rounded-lg border border-white/10 bg-black/30 px-3 py-2 text-xs text-white outline-none focus:border-emerald-400/50"
            >
              <option value="flash">Flash · fast</option>
              <option value="pro">Pro · deep</option>
            </select>
          </div>
          <div>
            <label for="task-agent" class="block text-[11px] font-medium text-zinc-500">Agent</label>
            <select
              id="task-agent"
              bind:value={form.agent}
              class="mt-1.5 w-full rounded-lg border border-white/10 bg-black/30 px-3 py-2 text-xs text-white outline-none focus:border-emerald-400/50"
            >
              <option value="build">Build</option>
              <option value="plan">Plan</option>
            </select>
          </div>
          <div>
            <label for="task-worker-class" class="block text-[11px] font-medium text-zinc-500">Worker</label>
            <select
              id="task-worker-class"
              bind:value={form.worker_class}
              class="mt-1.5 w-full rounded-lg border border-white/10 bg-black/30 px-3 py-2 text-xs text-white outline-none focus:border-emerald-400/50"
            >
              <option value="auto">Auto</option>
              <option value="light">Light · VPS</option>
              <option value="heavy">Heavy · tower/laptop</option>
            </select>
          </div>
        </div>
        <button
          onclick={createTask}
          disabled={submitting}
          class="flex w-full items-center justify-center rounded-full bg-white px-4 py-2.5 text-xs font-semibold text-zinc-950 transition hover:bg-zinc-200 disabled:cursor-wait disabled:opacity-60"
        >
          {submitting ? 'Queueing…' : 'Queue task'}
        </button>
        {#if workers.length > 0 && !anyWorkerOnline}
          <p class="text-[11px] leading-5 text-amber-200/80">
            No worker is online right now. The task will stay queued and you will get a notification when it starts.
          </p>
        {/if}
      </div>
    </div>

    <div class="space-y-3 lg:col-span-3">
      {#if loading}
        <div class="h-28 animate-pulse rounded-xl bg-white/5"></div>
      {:else if tasks.length === 0}
        <div class="rounded-xl border border-dashed border-white/10 bg-black/10 px-4 py-10 text-center">
          <p class="text-xs font-medium text-zinc-300">No tasks yet.</p>
          <p class="mt-1 text-[11px] text-zinc-500">Queue one to test the tower worker end to end.</p>
        </div>
      {:else}
        {#each tasks as task (task.id)}
          <article class="rounded-xl border border-white/6 bg-black/20 p-4">
            <div class="flex items-start justify-between gap-3">
              <div class="min-w-0">
                <div class="flex flex-wrap items-center gap-2">
                  <span class={`inline-flex items-center gap-1.5 rounded-full border px-2 py-0.5 text-[10px] font-medium ${statusTone(task.status)}`}>
                    <span class={`h-1.5 w-1.5 rounded-full ${statusDot(task.status)}`}></span>
                    {statusLabel(task.status)}
                  </span>
                  <span class="text-[10px] text-zinc-600">{formatTime(task.created_at)}</span>
                </div>
                <h3 class="mt-2 truncate text-sm font-medium text-zinc-100">{task.title}</h3>
                <p class="mt-1 truncate font-mono text-[10px] text-zinc-600">
                  {modelName(task.model)} · {task.agent} · {task.directory} · {task.worker_class || 'auto'}{task.worker_id ? ` · on ${task.worker_id}` : ''}
                </p>
              </div>
              {#if task.status === 'queued' || task.status === 'running' || task.status === 'waiting'}
                <button
                  onclick={() => cancelTask(task.id)}
                  class="shrink-0 rounded-full border border-white/10 bg-white/5 px-2.5 py-1 text-[10px] font-medium text-zinc-400 transition hover:bg-white/10 hover:text-zinc-200"
                >
                  Cancel
                </button>
              {/if}
            </div>

            {#if task.status === 'waiting' && task.permissions && task.permissions.length > 0}
              <div class="mt-3 space-y-2 rounded-lg border border-amber-300/20 bg-amber-300/8 p-3">
                <p class="text-[11px] font-medium text-amber-200">The agent is asking for permission</p>
                {#each task.permissions as permission (permission.id)}
                  <div class="flex flex-wrap items-center justify-between gap-2 border-t border-amber-300/10 pt-2 first:border-0 first:pt-0">
                    <p class="min-w-0 flex-1 truncate font-mono text-[11px] text-amber-100">{permission.action}: {(permission.resources || []).join(', ')}</p>
                    <div class="flex gap-1.5">
                      <button onclick={() => replyPermission(task.id, permission.id, 'once')} class="rounded-full bg-white px-2.5 py-1 text-[10px] font-semibold text-zinc-950">Allow once</button>
                      <button onclick={() => replyPermission(task.id, permission.id, 'always')} class="rounded-full border border-white/10 bg-white/5 px-2.5 py-1 text-[10px] font-medium text-zinc-200">Always</button>
                      <button onclick={() => replyPermission(task.id, permission.id, 'reject')} class="rounded-full border border-white/10 bg-white/5 px-2.5 py-1 text-[10px] font-medium text-rose-300">Reject</button>
                    </div>
                  </div>
                {/each}
              </div>
            {/if}

            {#if task.error}
              <p class="mt-3 rounded-lg border border-rose-400/20 bg-rose-400/10 px-3 py-2 text-[11px] leading-5 text-rose-200">{task.error}</p>
            {/if}

            {#if task.summary}
              <div class="mt-3 rounded-lg border border-white/6 bg-white/[0.02] px-3 py-2">
                <p class="text-[10px] font-medium uppercase tracking-[0.14em] text-zinc-600">Latest answer</p>
                <p class="mt-1 line-clamp-4 whitespace-pre-wrap text-[11px] leading-5 text-zinc-300">{task.summary}</p>
              </div>
            {:else if task.status === 'running' || task.status === 'queued'}
              <p class="mt-3 flex items-center gap-2 text-[11px] text-zinc-500">
                <span class="h-1.5 w-1.5 animate-pulse rounded-full bg-sky-400"></span>
                {task.status === 'queued' ? 'Waiting for a free worker…' : 'Agent is working…'}
              </p>
            {/if}

            {#if task.messages && task.messages.length > 0 && task.status !== 'completed'}
              <div class="mt-3 space-y-1 border-t border-white/6 pt-2">
                {#each task.messages.slice(-2) as message}
                  <p class="text-[11px] leading-4 text-zinc-500">
                    <span class="mr-1 font-medium text-zinc-600">{message.role === 'user' ? 'you' : 'agent'}:</span>
                    <span class="text-zinc-400">{message.text.slice(0, 220)}{message.text.length > 220 ? '…' : ''}</span>
                  </p>
                {/each}
              </div>
            {/if}
          </article>
        {/each}
      {/if}
    </div>
  </div>
</section>
