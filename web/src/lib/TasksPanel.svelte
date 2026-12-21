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
    title: string;
    fields: FormField[];
    asked_at: string;
    notified_at?: string;
  };
  type FormHistoryRecord = {
    id: string;
    title: string;
    status: string;
    message?: string;
    asked_at: string;
    answered_at: string;
  };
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
    created_at: string;
    updated_at: string;
    finished_at?: string;
  };

  let workers = $state<Worker[]>([]);
  let tasks = $state<Task[]>([]);
  let repos = $state<Repo[]>([]);
  let loading = $state(true);
  let error = $state('');
  let submitting = $state(false);
  let lastUpdated = $state('');
  let buildingPlan = $state('');
  let answering = $state('');
  let answerState = $state<Record<string, Record<string, any>>>({});
  let form = $state({
    title: '',
    prompt: '',
    repo: 'auto',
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

  function syncAnswerState(list: Task[]) {
    for (const task of list) {
      const pending = task.pending_form;
      if (!pending) continue;
      const existing = answerState[task.id];
      if (existing && existing.__form === pending.id) continue;
      const next: Record<string, any> = { __form: pending.id };
      for (const field of pending.fields || []) {
        if (field.type === 'multiselect') {
          next[field.key] = Array.isArray(field.default) ? [...field.default] : [];
        } else if (field.type === 'boolean') {
          next[field.key] = field.default === true;
        } else {
          next[field.key] = field.default ?? '';
        }
        if (field.custom) next[field.key + '__other'] = '';
      }
      answerState[task.id] = next;
    }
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
      syncAnswerState(tasks);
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
        body: JSON.stringify({
          title: form.title,
          prompt: form.prompt,
          repo: form.repo,
          agent: form.agent,
          worker_class: form.worker_class,
        }),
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

  async function buildFromPlan(task: Task) {
    error = '';
    buildingPlan = task.id;
    try {
      await getJSON('/api/tasks', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ from_plan_id: task.id }),
      });
      await load();
    } catch (err) {
      error = err instanceof Error ? err.message : 'Unable to create build task';
    } finally {
      buildingPlan = '';
    }
  }

  async function createAppFromPlan(task: Task) {
    const spec = task.proposed_app;
    if (!spec) return;
    error = '';
    buildingPlan = task.id;
    try {
      await getJSON('/api/repos', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({
          slug: spec.slug,
          private: spec.private,
          description: spec.description || '',
          from_plan_id: task.id,
        }),
      });
      await load();
    } catch (err) {
      error = err instanceof Error ? err.message : 'Unable to create repository';
    } finally {
      buildingPlan = '';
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

  function setAnswer(taskId: string, key: string, value: any) {
    answerState[taskId] = { ...(answerState[taskId] || {}), [key]: value };
  }

  function chooseOption(taskId: string, key: string, value: string) {
    answerState[taskId] = { ...(answerState[taskId] || {}), [key]: value };
  }

  function setOther(taskId: string, field: FormField, text: string) {
    const current = answerState[taskId] || {};
    const next = { ...current, [field.key + '__other']: text };
    if (text.trim() !== '') next[field.key] = '__other__';
    answerState[taskId] = next;
  }

  function toggleMulti(taskId: string, key: string, value: string, checked: boolean) {
    const current = answerState[taskId] || {};
    const list = Array.isArray(current[key]) ? [...current[key]] : [];
    const next = checked ? (list.includes(value) ? list : [...list, value]) : list.filter((item) => item !== value);
    answerState[taskId] = { ...current, [key]: next };
  }

  function buildAnswer(task: Task): { answer?: Record<string, any>; error?: string } {
    const state = answerState[task.id] || {};
    const fields = task.pending_form?.fields || [];
    const answer: Record<string, any> = {};
    for (const field of fields) {
      if (field.hidden || field.type === 'external') continue;
      const label = field.title || field.key;
      if (field.type === 'multiselect') {
        const list = Array.isArray(state[field.key]) ? [...state[field.key]] : [];
        const other = String(state[field.key + '__other'] || '').trim();
        if (other) list.push(other);
        if ((field.required || list.length > 0) && list.length === 0 && field.required) {
          return { error: `Answer required: ${label}` };
        }
        if (field.minItems !== undefined && list.length < field.minItems) {
          return { error: `Select at least ${field.minItems} option(s): ${label}` };
        }
        if (list.length > 0 || field.required) answer[field.key] = list;
        continue;
      }
      if (field.type === 'boolean') {
        answer[field.key] = state[field.key] === true;
        continue;
      }
      if (field.type === 'number' || field.type === 'integer') {
        const raw = state[field.key];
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
        const selected = String(state[field.key] || '');
        value = selected === '__other__' ? String(state[field.key + '__other'] || '').trim() : selected;
      } else {
        value = String(state[field.key] || '').trim();
      }
      if (!value) {
        if (field.required) return { error: `Answer required: ${label}` };
        continue;
      }
      answer[field.key] = value;
    }
    return { answer };
  }

  async function submitForm(task: Task) {
    error = '';
    const built = buildAnswer(task);
    if (built.error || !built.answer) {
      error = built.error || 'Answer the form before sending.';
      return;
    }
    answering = task.id;
    try {
      await getJSON(`/api/tasks/${task.id}/form/reply`, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ answer: built.answer }),
      });
      delete answerState[task.id];
      await load();
    } catch (err) {
      error = err instanceof Error ? err.message : 'Unable to send answers';
    } finally {
      answering = '';
    }
  }

  async function skipForm(task: Task) {
    error = '';
    answering = task.id;
    try {
      await getJSON(`/api/tasks/${task.id}/form/cancel`, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({}),
      });
      delete answerState[task.id];
      await load();
    } catch (err) {
      error = err instanceof Error ? err.message : 'Unable to skip the form';
    } finally {
      answering = '';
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
      case 'fixing':
        return `Applying fixes (${task.automation_attempts || 1})`;
      case 'ci':
        return 'Waiting for CI & preview';
      case 'review':
        return 'Automated code review';
      case 'merge':
        return 'Merging pull request';
      case 'deploy':
        return 'Deploying to production';
      case 'kb':
        return 'Capturing knowledge';
      case 'done':
        return '';
      default:
        return task.status === 'running' ? 'Agent is working' : '';
    }
  }

  function statusTone(task: Task) {
    switch (task.status) {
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

  function statusDot(task: Task) {
    switch (task.status) {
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

  function repoKindLabel(kind: string) {
    switch (kind) {
      case 'app':
        return 'app';
      case 'template':
        return 'template';
      case 'knowledge':
        return 'knowledge';
      case 'infrastructure':
        return 'infra';
      case 'tool':
        return 'tool';
      case 'gaming':
        return 'gaming';
      default:
        return kind;
    }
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
          <span class="text-[11px] text-sky-300">pipeline active…</span>
        {/if}
      </div>
      <p class="mt-1 text-xs leading-5 text-zinc-500">
        Generic tasks run in <span class="font-mono text-zinc-400">/home/lucas/ele-a-be</span> and prefer the VPS light worker; repository tasks are cloned automatically under the same root and run on tower/laptop. Model: DeepSeek V4.1 Flash · max. Build tasks go through PR → CI → preview → automated review → merge → production with rollback. Plan tasks ask you questions before writing a plan. One task per worker.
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
          <label for="task-repo" class="block text-[11px] font-medium text-zinc-500">Repository</label>
          <select
            id="task-repo"
            bind:value={form.repo}
            class="mt-1.5 w-full rounded-lg border border-white/10 bg-black/30 px-3 py-2 text-xs text-white outline-none focus:border-emerald-400/50"
          >
            <option value="auto">Auto · detect from prompt</option>
            <option value="generic">Generic · no repository</option>
            {#each repos as repo (repo.full_name)}
              <option value={repo.slug}>{repo.slug} · {repoKindLabel(repo.kind)}{repo.private ? ' · private' : ''}</option>
            {/each}
          </select>
          <p class="mt-1.5 text-[10px] leading-4 text-zinc-600">
            Workspace: <span class="font-mono">/home/lucas/ele-a-be/&lt;repo&gt;</span>. Auto resolves clear repository names or asks in Plan mode.
          </p>
        </div>
        <div class="grid grid-cols-2 gap-3">
          <div>
            <label for="task-agent" class="block text-[11px] font-medium text-zinc-500">Agent</label>
            <select
              id="task-agent"
              bind:value={form.agent}
              class="mt-1.5 w-full rounded-lg border border-white/10 bg-black/30 px-3 py-2 text-xs text-white outline-none focus:border-emerald-400/50"
            >
              <option value="build">Build · autonomous</option>
              <option value="plan">Plan · asks first</option>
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
          <p class="mt-1 text-[11px] text-zinc-500">Queue one to use the automated pipeline end to end.</p>
        </div>
      {:else}
        {#each tasks as task (task.id)}
          <article class="rounded-xl border border-white/6 bg-black/20 p-4">
            <div class="flex items-start justify-between gap-3">
              <div class="min-w-0">
                <div class="flex flex-wrap items-center gap-2">
                  <span class={`inline-flex items-center gap-1.5 rounded-full border px-2 py-0.5 text-[10px] font-medium ${statusTone(task)}`}>
                    <span class={`h-1.5 w-1.5 rounded-full ${statusDot(task)}`}></span>
                    {statusLabel(task)}
                  </span>
                  {#if task.review_verdict}
                    <span class={`rounded-full border px-2 py-0.5 text-[10px] font-medium ${task.review_verdict === 'approved' ? 'border-emerald-400/20 bg-emerald-400/10 text-emerald-300' : 'border-amber-300/20 bg-amber-300/10 text-amber-200'}`}>
                      review: {task.review_verdict === 'approved' ? 'approved' : 'changes requested'}
                    </span>
                  {/if}
                  {#if task.kb_status && task.kb_status !== 'running'}
                    <span class="rounded-full border border-white/10 bg-white/5 px-2 py-0.5 text-[10px] text-zinc-400">kb: {task.kb_status}</span>
                  {/if}
                  <span class="text-[10px] text-zinc-600">{formatTime(task.created_at)}</span>
                </div>
                <h3 class="mt-2 truncate text-sm font-medium text-zinc-100">{task.title}</h3>
                <p class="mt-1 truncate font-mono text-[10px] text-zinc-600">
                  DeepSeek V4.1 Flash · max · {task.agent} · {task.repo || 'generic'} · {task.directory}{task.worker_class ? ` · ${task.worker_class}` : ''}{task.worker_id ? ` · on ${task.worker_id}` : ''}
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

            {#if task.pending_form}
              <div class="mt-3 space-y-4 rounded-xl border border-sky-400/20 bg-sky-400/[0.06] p-4">
                <div>
                  <p class="text-[11px] font-semibold text-sky-200">{task.pending_form.title || 'The agent needs your answers'}</p>
                  <p class="mt-1 text-[11px] leading-5 text-zinc-400">Answer the questions below to steer the plan. You can also skip and let the agent proceed with documented assumptions.</p>
                </div>
                {#each task.pending_form.fields as field (field.key)}
                  {#if !field.hidden && field.type !== 'external'}
                    <div class="space-y-2 border-t border-white/8 pt-3 first:border-0 first:pt-0">
                      <div>
                        <p class="text-xs font-medium text-zinc-100">
                          {field.title || field.key}
                          {#if field.required}<span class="ml-0.5 text-rose-300">*</span>{/if}
                        </p>
                        {#if field.description}
                          <p class="mt-1 text-[11px] leading-5 text-zinc-500">{field.description}</p>
                        {/if}
                      </div>

                      {#if field.type === 'multiselect'}
                        <div class="space-y-1.5">
                          {#each field.options || [] as option (option.value)}
                            <label class="flex cursor-pointer items-start gap-2.5 rounded-lg border border-white/8 bg-black/20 px-3 py-2.5 transition hover:bg-white/5">
                              <input
                                type="checkbox"
                                class="mt-0.5 accent-emerald-400"
                                checked={(answerState[task.id]?.[field.key] || []).includes(option.value)}
                                onchange={(event) => toggleMulti(task.id, field.key, option.value, (event.currentTarget as HTMLInputElement).checked)}
                              />
                              <span class="min-w-0">
                                <span class="block text-[11px] font-medium text-zinc-200">{option.label}</span>
                                {#if option.description}<span class="mt-0.5 block text-[11px] leading-4 text-zinc-500">{option.description}</span>{/if}
                              </span>
                            </label>
                          {/each}
                          {#if field.custom}
                            <input
                              type="text"
                              value={answerState[task.id]?.[field.key + '__other'] || ''}
                              oninput={(event) => setOther(task.id, field, (event.currentTarget as HTMLInputElement).value)}
                              placeholder="Other (optional free-form answer)…"
                              class="w-full rounded-lg border border-white/10 bg-black/30 px-3 py-2 text-xs text-white outline-none placeholder:text-zinc-600 focus:border-emerald-400/50"
                            />
                          {/if}
                        </div>
                      {:else if field.type === 'boolean'}
                        <label class="flex cursor-pointer items-center gap-2.5 rounded-lg border border-white/8 bg-black/20 px-3 py-2.5">
                          <input
                            type="checkbox"
                            class="accent-emerald-400"
                            checked={answerState[task.id]?.[field.key] === true}
                            onchange={(event) => setAnswer(task.id, field.key, (event.currentTarget as HTMLInputElement).checked)}
                          />
                          <span class="text-[11px] text-zinc-300">Yes</span>
                        </label>
                      {:else if field.type === 'number' || field.type === 'integer'}
                        <input
                          type="number"
                          value={answerState[task.id]?.[field.key] ?? ''}
                          oninput={(event) => setAnswer(task.id, field.key, (event.currentTarget as HTMLInputElement).value)}
                          class="w-full rounded-lg border border-white/10 bg-black/30 px-3 py-2 text-xs text-white outline-none placeholder:text-zinc-600 focus:border-emerald-400/50"
                        />
                      {:else if field.options && field.options.length > 0}
                        <div class="space-y-1.5">
                          {#each field.options as option (option.value)}
                            <label class="flex cursor-pointer items-start gap-2.5 rounded-lg border border-white/8 bg-black/20 px-3 py-2.5 transition hover:bg-white/5">
                              <input
                                type="radio"
                                name={`${task.id}-${field.key}`}
                                class="mt-0.5 accent-emerald-400"
                                checked={answerState[task.id]?.[field.key] === option.value}
                                onchange={() => chooseOption(task.id, field.key, option.value)}
                              />
                              <span class="min-w-0">
                                <span class="block text-[11px] font-medium text-zinc-200">{option.label}</span>
                                {#if option.description}<span class="mt-0.5 block text-[11px] leading-4 text-zinc-500">{option.description}</span>{/if}
                              </span>
                            </label>
                          {/each}
                          {#if field.custom}
                            <label class="flex items-start gap-2.5 rounded-lg border border-white/8 bg-black/20 px-3 py-2.5">
                              <input
                                type="radio"
                                name={`${task.id}-${field.key}`}
                                class="mt-0.5 accent-emerald-400"
                                checked={answerState[task.id]?.[field.key] === '__other__'}
                                onchange={() => chooseOption(task.id, field.key, '__other__')}
                              />
                              <input
                                type="text"
                                value={answerState[task.id]?.[field.key + '__other'] || ''}
                                oninput={(event) => setOther(task.id, field, (event.currentTarget as HTMLInputElement).value)}
                                placeholder="Other…"
                                class="min-w-0 flex-1 rounded-md border border-white/10 bg-black/30 px-2.5 py-1.5 text-xs text-white outline-none placeholder:text-zinc-600 focus:border-emerald-400/50"
                              />
                            </label>
                          {/if}
                        </div>
                      {:else if field.type === 'string'}
                        <input
                          type="text"
                          value={answerState[task.id]?.[field.key] ?? ''}
                          oninput={(event) => setAnswer(task.id, field.key, (event.currentTarget as HTMLInputElement).value)}
                          placeholder={field.placeholder || 'Type your answer…'}
                          class="w-full rounded-lg border border-white/10 bg-black/30 px-3 py-2 text-xs text-white outline-none placeholder:text-zinc-600 focus:border-emerald-400/50"
                        />
                      {:else}
                        <input
                          type="text"
                          value={answerState[task.id]?.[field.key] ?? ''}
                          oninput={(event) => setAnswer(task.id, field.key, (event.currentTarget as HTMLInputElement).value)}
                          class="w-full rounded-lg border border-white/10 bg-black/30 px-3 py-2 text-xs text-white outline-none placeholder:text-zinc-600 focus:border-emerald-400/50"
                        />
                      {/if}
                    </div>
                  {/if}
                {/each}
                <div class="flex flex-wrap gap-2 border-t border-white/8 pt-3">
                  <button
                    onclick={() => submitForm(task)}
                    disabled={answering === task.id}
                    class="inline-flex items-center rounded-full bg-white px-3.5 py-1.5 text-[11px] font-semibold text-zinc-950 transition hover:bg-zinc-200 disabled:cursor-wait disabled:opacity-60"
                  >
                    {answering === task.id ? 'Sending…' : 'Send answers'}
                  </button>
                  <button
                    onclick={() => skipForm(task)}
                    disabled={answering === task.id}
                    class="inline-flex items-center rounded-full border border-white/10 bg-white/5 px-3.5 py-1.5 text-[11px] font-medium text-zinc-300 transition hover:bg-white/10 disabled:opacity-60"
                  >
                    Skip · let the agent decide
                  </button>
                </div>
              </div>
            {/if}

            {#if task.status === 'waiting' && task.permissions && task.permissions.length > 0 && !task.pending_form}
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

            {#if task.pr_url || task.preview_url || task.production_url}
              <div class="mt-3 flex flex-wrap gap-2">
                {#if task.pr_url}
                  <a href={task.pr_url} target="_blank" rel="noreferrer" class="rounded-full border border-white/10 bg-white/5 px-2.5 py-1 text-[10px] font-medium text-zinc-300 transition hover:bg-white/10">PR #{task.pr_number} ↗</a>
                {/if}
                {#if task.preview_url}
                  <a href={task.preview_url} target="_blank" rel="noreferrer" class="rounded-full border border-violet-400/20 bg-violet-400/10 px-2.5 py-1 text-[10px] font-medium text-violet-200 transition hover:bg-violet-400/20">Preview ↗</a>
                {/if}
                {#if task.production_url}
                  <a href={task.production_url} target="_blank" rel="noreferrer" class="rounded-full border border-emerald-400/20 bg-emerald-400/10 px-2.5 py-1 text-[10px] font-medium text-emerald-200 transition hover:bg-emerald-400/20">Production ↗</a>
                {/if}
              </div>
            {/if}

            {#if task.review_summary}
              <div class="mt-3 rounded-lg border border-white/6 bg-white/[0.02] px-3 py-2">
                <p class="text-[10px] font-medium uppercase tracking-[0.14em] text-zinc-600">Automated review</p>
                <p class="mt-1 line-clamp-4 whitespace-pre-wrap text-[11px] leading-5 text-zinc-400">{task.review_summary}</p>
              </div>
            {/if}

            {#if task.summary}
              <div class="mt-3 rounded-lg border border-white/6 bg-white/[0.02] px-3 py-2">
                <p class="text-[10px] font-medium uppercase tracking-[0.14em] text-zinc-600">{task.agent === 'plan' ? 'Plan' : 'Latest answer'}</p>
                <p class={`mt-1 whitespace-pre-wrap text-[11px] leading-5 text-zinc-300 ${task.status === 'completed' && task.agent === 'plan' ? 'max-h-64 overflow-y-auto pr-1' : 'line-clamp-4'}`}>{task.summary}</p>
              </div>
            {/if}

            {#if task.agent === 'plan' && task.status === 'completed' && task.summary}
              <div class="mt-3 flex flex-wrap items-center gap-2">
                {#if task.proposed_app}
                  <button
                    onclick={() => createAppFromPlan(task)}
                    disabled={buildingPlan !== ''}
                    class="inline-flex items-center rounded-full bg-emerald-400 px-3.5 py-1.5 text-[11px] font-semibold text-zinc-950 transition hover:bg-emerald-300 disabled:cursor-wait disabled:opacity-60"
                  >
                    {buildingPlan === task.id ? 'Creating app & build task…' : `Create app ${task.proposed_app.slug} & build task`}
                  </button>
                  <span class="text-[10px] text-zinc-500">{task.proposed_app.private ? 'private' : 'public'} · from app-template</span>
                {:else}
                  <button
                    onclick={() => buildFromPlan(task)}
                    disabled={buildingPlan !== ''}
                    class="inline-flex items-center rounded-full bg-emerald-400 px-3.5 py-1.5 text-[11px] font-semibold text-zinc-950 transition hover:bg-emerald-300 disabled:cursor-wait disabled:opacity-60"
                  >
                    {buildingPlan === task.id ? 'Creating build task…' : 'Create build task from this plan'}
                  </button>
                {/if}
              </div>
            {/if}

            {#if task.status === 'running' && (!task.summary || task.stage)}
              <p class="mt-3 flex items-center gap-2 text-[11px] text-zinc-500">
                <span class="h-1.5 w-1.5 animate-pulse rounded-full bg-sky-400"></span>
                {stageLabel(task) || 'Agent is working…'}
              </p>
            {:else if task.status === 'queued'}
              <p class="mt-3 flex items-center gap-2 text-[11px] text-zinc-500">
                <span class="h-1.5 w-1.5 animate-pulse rounded-full bg-amber-300"></span>
                Waiting for a free worker…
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

            {#if task.form_history && task.form_history.length > 0}
              <p class="mt-3 text-[10px] text-zinc-600">{task.form_history.length} question form{task.form_history.length === 1 ? '' : 's'} answered or skipped</p>
            {/if}
          </article>
        {/each}
      {/if}
    </div>
  </div>
</section>
