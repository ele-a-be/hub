<script lang="ts">
  import { marked } from 'marked';
  import DOMPurify from 'dompurify';

  type ModuleItem = { label: string; path: string; format?: string };
  type ModuleColumn = { label: string; path: string; format?: string };
  type ModuleOption = { value: string; label?: string };
  type ModuleParam = {
    name: string;
    label?: string;
    type: string;
    default?: any;
    options?: ModuleOption[];
    min?: number;
    max?: number;
    flag?: string;
    placeholder?: string;
  };
  type ModuleAction = {
    id: string;
    label: string;
    description?: string;
    dangerous?: boolean;
    params?: ModuleParam[];
  };
  type ModuleWidget = {
    type: string;
    title?: string;
    items?: ModuleItem[];
    path?: string;
    data_path?: string;
    columns?: ModuleColumn[];
    limit?: number;
    collapsible?: boolean;
    text?: string;
  };
  type ModuleLink = { label: string; url: string };
  type ModuleManifest = {
    version: number;
    title: string;
    description?: string;
    widgets?: ModuleWidget[];
    actions?: ModuleAction[];
    links?: ModuleLink[];
  };
  type ModuleJob = {
    id: string;
    action_id: string;
    label: string;
    status: string;
    error?: string;
    output?: string;
    created_at: string;
    started_at: string;
    finished_at?: string;
  };
  type ModuleData = {
    ok: boolean;
    task_id: string;
    worker_id?: string;
    module: ModuleManifest | null;
    manifest_dir?: string;
    manifest_error?: string;
    status?: any;
    status_error?: string;
    status_generated_at?: string;
    jobs?: ModuleJob[];
  };

  type Props = {
    taskId: string;
    moduleData: ModuleData | null;
    moduleLoading?: boolean;
    onRefresh: (force?: boolean) => void | Promise<void>;
  };

  let { taskId, moduleData, moduleLoading = false, onRefresh }: Props = $props();

  let actionParams = $state<Record<string, Record<string, any>>>({});
  let actionBusy = $state('');
  let actionError = $state('');
  let actionNotice = $state('');
  let confirming = $state('');

  let manifest = $derived(moduleData?.module ?? null);
  let statusData = $derived(moduleData?.status ?? null);

  function getPath(obj: any, path: string): any {
    if (!path) return obj;
    const parts = path.split('.');
    let current = obj;
    for (const part of parts) {
      if (current === null || current === undefined) return undefined;
      if (Array.isArray(current) && /^\d+$/.test(part)) {
        current = current[Number(part)];
      } else if (typeof current === 'object') {
        current = current[part];
      } else {
        return undefined;
      }
    }
    return current;
  }

  function formatValue(value: any, format = 'text'): string {
    if (value === null || value === undefined) return '—';
    switch (format) {
      case 'bool':
        return value ? 'yes' : 'no';
      case 'join':
        if (Array.isArray(value)) return value.length ? value.join(', ') : '—';
        return String(value);
      case 'map':
        if (value && typeof value === 'object' && !Array.isArray(value)) {
          const entries = Object.entries(value);
          return entries.length ? entries.map(([k, v]) => `${k}: ${v}`).join(' · ') : '—';
        }
        return String(value);
      case 'pids':
        if (Array.isArray(value)) return value.length ? `PID ${value.join(', ')}` : 'not running';
        return String(value);
      case 'empty_ok':
        if (Array.isArray(value)) return value.length ? `ALERT: ${value.join(', ')}` : 'clean';
        return value ? `ALERT: ${value}` : 'clean';
      case 'clients':
        if (Array.isArray(value)) {
          return value.map((item) => `${item.label ?? item.name ?? item.key}${item.version ? ' ' + item.version : ''}${item.installed === false ? ' (missing)' : ''}`).join(' · ');
        }
        return String(value);
      case 'percent':
        return typeof value === 'number' ? `${Math.round(value)}%` : String(value);
      case 'temp':
        return typeof value === 'number' ? `${value.toFixed(1)} °C` : String(value);
      case 'watt':
        return typeof value === 'number' ? `${value.toFixed(1)} W` : String(value);
      case 'ms':
        return typeof value === 'number' ? `${value.toFixed(1)} ms` : String(value);
      case 'number':
        return typeof value === 'number' ? value.toFixed(2) : String(value);
      default:
        if (typeof value === 'object') return JSON.stringify(value);
        return String(value);
    }
  }

  function valueTone(value: any, format = 'text') {
    if (format === 'bool') return value ? 'text-emerald-300' : 'text-zinc-400';
    if (format === 'empty_ok') return Array.isArray(value) ? (value.length ? 'text-rose-300' : 'text-emerald-300') : value ? 'text-rose-300' : 'text-emerald-300';
    return 'text-zinc-100';
  }

  function rowsFor(widget: ModuleWidget): any[] {
    const value = getPath(statusData, widget.data_path || '');
    if (!Array.isArray(value)) return [];
    const limit = widget.limit && widget.limit > 0 ? widget.limit : 20;
    return value.slice(0, limit);
  }

  function markdownHtml(widget: ModuleWidget) {
    const raw = widget.path ? getPath(statusData, widget.path) : widget.text;
    if (typeof raw !== 'string' || !raw.trim()) return '';
    return DOMPurify.sanitize(String(marked.parse(raw)));
  }

  function paramValue(action: ModuleAction, param: ModuleParam) {
    const state = actionParams[action.id];
    if (state && Object.prototype.hasOwnProperty.call(state, param.name)) return state[param.name];
    return param.default ?? (param.type === 'boolean' ? false : param.type === 'number' ? 0 : '');
  }

  function setParam(actionId: string, name: string, value: any) {
    actionParams[actionId] = { ...(actionParams[actionId] || {}), [name]: value };
  }

  function collectParams(action: ModuleAction) {
    const out: Record<string, any> = {};
    for (const param of action.params || []) {
      const value = paramValue(action, param);
      if (param.type === 'number') out[param.name] = Number(value);
      else if (param.type === 'boolean') out[param.name] = Boolean(value);
      else out[param.name] = String(value ?? '');
    }
    return out;
  }

  async function executeAction(action: ModuleAction) {
    actionError = '';
    actionNotice = '';
    actionBusy = action.id;
    confirming = '';
    try {
      const response = await fetch(`/api/tasks/${taskId}/module/actions/${encodeURIComponent(action.id)}`, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ params: collectParams(action) }),
      });
      const body = await response.json().catch(() => ({}));
      if (!response.ok) throw new Error((body as { error?: string }).error || `HTTP ${response.status}`);
      actionNotice = `Started: ${action.label}`;
      await onRefresh(false);
    } catch (err) {
      actionError = err instanceof Error ? err.message : 'Action failed';
    } finally {
      actionBusy = '';
    }
  }

  function requestAction(action: ModuleAction) {
    if (action.dangerous) {
      confirming = action.id;
      return;
    }
    void executeAction(action);
  }

  function formatTime(iso?: string) {
    if (!iso) return '—';
    const date = new Date(iso);
    if (Number.isNaN(date.getTime())) return iso;
    return date.toLocaleString([], { day: '2-digit', month: 'short', hour: '2-digit', minute: '2-digit' });
  }

  function elapsed(job: ModuleJob) {
    const start = new Date(job.started_at).getTime();
    const end = job.finished_at ? new Date(job.finished_at).getTime() : Date.now();
    if (Number.isNaN(start) || Number.isNaN(end)) return '';
    const seconds = Math.max(0, Math.round((end - start) / 1000));
    const minutes = Math.floor(seconds / 60);
    return minutes > 0 ? `${minutes}m ${seconds % 60}s` : `${seconds}s`;
  }

  function jobTone(status: string) {
    if (status === 'succeeded') return 'border-emerald-400/20 bg-emerald-400/10 text-emerald-300';
    if (status === 'failed') return 'border-rose-400/25 bg-rose-400/10 text-rose-300';
    if (status === 'running') return 'border-sky-400/25 bg-sky-400/10 text-sky-300';
    return 'border-amber-300/20 bg-amber-300/10 text-amber-200';
  }
</script>

<section class="rounded-2xl border border-white/8 bg-white/[0.03] p-5">
  <div class="flex flex-wrap items-start justify-between gap-3">
    <div>
      <div class="flex flex-wrap items-center gap-2">
        <h2 class="text-sm font-medium text-white">{manifest?.title || 'Project module'}</h2>
        {#if moduleData?.worker_id}
          <span class="rounded-full border border-white/10 bg-white/5 px-2.5 py-0.5 text-[10px] text-zinc-400">worker: {moduleData.worker_id}</span>
        {/if}
        {#if moduleData?.status_generated_at}
          <span class="text-[10px] text-zinc-600">status {formatTime(moduleData.status_generated_at)}</span>
        {/if}
      </div>
      {#if manifest?.description}
        <p class="mt-1 max-w-2xl text-xs leading-5 text-zinc-500">{manifest.description}</p>
      {/if}
    </div>
    <button
      onclick={() => onRefresh(true)}
      disabled={moduleLoading}
      class="rounded-full border border-white/10 bg-white/5 px-3 py-1.5 text-xs font-medium text-zinc-200 transition hover:bg-white/10 disabled:opacity-50"
    >
      {moduleLoading ? 'Refreshing…' : 'Refresh module'}
    </button>
  </div>

  {#if moduleData?.manifest_error}
    <div class="mt-4 rounded-xl border border-amber-300/20 bg-amber-300/10 px-3 py-2 text-xs text-amber-100">Manifest: {moduleData.manifest_error}</div>
  {/if}
  {#if moduleData?.status_error}
    <div class="mt-3 rounded-xl border border-rose-400/20 bg-rose-400/10 px-3 py-2 text-xs text-rose-200">Status command: {moduleData.status_error}</div>
  {/if}

  {#if moduleLoading && !moduleData}
    <div class="mt-5 h-32 animate-pulse rounded-xl bg-white/5"></div>
  {:else if !manifest}
    <div class="mt-4 rounded-xl border border-dashed border-white/10 bg-black/10 px-4 py-6 text-center">
      <p class="text-xs font-medium text-zinc-300">No project module declared.</p>
      <p class="mt-1 text-[11px] leading-5 text-zinc-500">Add <code class="text-zinc-400">.ele-a-be/panel.json</code> to the repository to expose status widgets and actions here. The generic task cockpit above remains fully available.</p>
    </div>
  {:else}
    <div class="mt-5 space-y-4">
      {#each manifest.widgets ?? [] as widget}
        {#if widget.type === 'cards'}
          <article class="rounded-xl border border-white/6 bg-black/20 p-4">
            {#if widget.title}<h3 class="text-xs font-semibold uppercase tracking-[0.14em] text-zinc-500">{widget.title}</h3>{/if}
            <dl class="mt-3 grid gap-2 sm:grid-cols-2 lg:grid-cols-3">
              {#each widget.items ?? [] as item}
                {@const value = getPath(statusData, item.path)}
                <div class="rounded-lg bg-white/[0.03] px-3 py-2">
                  <dt class="text-[10px] uppercase tracking-[0.12em] text-zinc-500">{item.label}</dt>
                  <dd class={`mt-1 break-words text-xs font-medium ${valueTone(value, item.format)}`}>{formatValue(value, item.format)}</dd>
                </div>
              {/each}
            </dl>
          </article>
        {:else if widget.type === 'metrics'}
          <article class="rounded-xl border border-white/6 bg-black/20 p-4">
            {#if widget.title}<h3 class="text-xs font-semibold uppercase tracking-[0.14em] text-zinc-500">{widget.title}</h3>{/if}
            <div class="mt-3 grid grid-cols-2 gap-2 sm:grid-cols-4 lg:grid-cols-7">
              {#each widget.items ?? [] as item}
                {@const value = getPath(statusData, item.path)}
                <div class="rounded-lg bg-white/[0.03] px-3 py-2">
                  <p class="text-[10px] text-zinc-500">{item.label}</p>
                  <p class={`mt-1 text-sm font-semibold ${valueTone(value, item.format)}`}>{formatValue(value, item.format)}</p>
                </div>
              {/each}
            </div>
          </article>
        {:else if widget.type === 'table'}
          <article class="rounded-xl border border-white/6 bg-black/20 p-4">
            {#if widget.title}<h3 class="text-xs font-semibold uppercase tracking-[0.14em] text-zinc-500">{widget.title}</h3>{/if}
            <div class="mt-3 overflow-x-auto">
              <table class="w-full min-w-[520px] text-left text-[11px]">
                <thead class="text-zinc-500">
                  <tr>
                    {#each widget.columns ?? [] as column}
                      <th class="pb-2 pr-3 font-medium">{column.label}</th>
                    {/each}
                  </tr>
                </thead>
                <tbody class="divide-y divide-white/5">
                  {#each rowsFor(widget) as row}
                    <tr>
                      {#each widget.columns ?? [] as column}
                        {@const cell = getPath(row, column.path)}
                        <td class="py-1.5 pr-3 text-zinc-300">{formatValue(cell, column.format)}</td>
                      {/each}
                    </tr>
                  {/each}
                  {#if rowsFor(widget).length === 0}
                    <tr><td colspan={widget.columns?.length ?? 1} class="py-3 text-zinc-500">No data yet.</td></tr>
                  {/if}
                </tbody>
              </table>
            </div>
          </article>
        {:else if widget.type === 'markdown'}
          {@const html = markdownHtml(widget)}
          {#if html}
            <article class="rounded-xl border border-white/6 bg-black/20 p-4">
              {#if widget.collapsible}
                <details>
                  <summary class="cursor-pointer text-xs font-semibold uppercase tracking-[0.14em] text-zinc-400">{widget.title || 'Report'}</summary>
                  <div class="markdown mt-3 max-h-96 overflow-y-auto text-xs">{@html html}</div>
                </details>
              {:else}
                {#if widget.title}<h3 class="text-xs font-semibold uppercase tracking-[0.14em] text-zinc-500">{widget.title}</h3>{/if}
                <div class="markdown mt-3 text-xs">{@html html}</div>
              {/if}
            </article>
          {/if}
        {/if}
      {/each}

      {#if (manifest.links ?? []).length > 0}
        <div class="flex flex-wrap gap-2">
          {#each manifest.links ?? [] as link}
            <a href={link.url} target="_blank" rel="noreferrer" class="rounded-full border border-white/10 bg-white/5 px-3 py-1.5 text-[11px] font-medium text-zinc-200 transition hover:bg-white/10">{link.label} ↗</a>
          {/each}
        </div>
      {/if}

      {#if (manifest.actions ?? []).length > 0}
        <article class="rounded-xl border border-white/6 bg-black/20 p-4">
          <h3 class="text-xs font-semibold uppercase tracking-[0.14em] text-zinc-500">Actions</h3>
          {#if actionError}
            <div class="mt-3 rounded-lg border border-rose-400/20 bg-rose-400/10 px-3 py-2 text-xs text-rose-200">{actionError}</div>
          {/if}
          {#if actionNotice}
            <div class="mt-3 rounded-lg border border-sky-400/20 bg-sky-400/10 px-3 py-2 text-xs text-sky-200">{actionNotice}</div>
          {/if}
          <div class="mt-3 grid gap-3 md:grid-cols-2">
            {#each manifest.actions ?? [] as action}
              <div class="rounded-xl border border-white/8 bg-white/[0.025] p-3">
                <div class="flex items-start justify-between gap-2">
                  <div>
                    <p class="text-xs font-medium text-zinc-100">{action.label}</p>
                    {#if action.description}<p class="mt-1 text-[11px] leading-4 text-zinc-500">{action.description}</p>{/if}
                  </div>
                  {#if action.dangerous}
                    <span class="shrink-0 rounded-full border border-amber-300/20 bg-amber-300/10 px-2 py-0.5 text-[10px] text-amber-200">confirm</span>
                  {/if}
                </div>
                {#if (action.params ?? []).length > 0}
                  <div class="mt-3 grid grid-cols-2 gap-2">
                    {#each action.params ?? [] as param}
                      {#if param.type === 'boolean'}
                        <label class="col-span-2 flex items-center gap-2 text-[11px] text-zinc-400">
                          <input type="checkbox" checked={Boolean(paramValue(action, param))} onchange={(event) => setParam(action.id, param.name, (event.currentTarget as HTMLInputElement).checked)} class="h-4 w-4 rounded border-white/20 bg-zinc-950" />
                          {param.label || param.name}
                        </label>
                      {:else if param.type === 'select'}
                        <label class="text-[11px] text-zinc-400">
                          {param.label || param.name}
                          <select value={String(paramValue(action, param))} onchange={(event) => setParam(action.id, param.name, (event.currentTarget as HTMLSelectElement).value)} class="mt-1 w-full rounded-lg border border-white/10 bg-zinc-950 px-2 py-1.5 text-xs text-zinc-100">
                            {#each param.options ?? [] as option}
                              <option value={option.value}>{option.label || option.value}</option>
                            {/each}
                          </select>
                        </label>
                      {:else if param.type === 'number'}
                        <label class="text-[11px] text-zinc-400">
                          {param.label || param.name}
                          <input type="number" min={param.min} max={param.max} value={paramValue(action, param)} oninput={(event) => setParam(action.id, param.name, (event.currentTarget as HTMLInputElement).value)} class="mt-1 w-full rounded-lg border border-white/10 bg-zinc-950 px-2 py-1.5 text-xs text-zinc-100" />
                        </label>
                      {:else}
                        <label class="col-span-2 text-[11px] text-zinc-400">
                          {param.label || param.name}
                          <input type="text" value={String(paramValue(action, param))} placeholder={param.placeholder || ''} oninput={(event) => setParam(action.id, param.name, (event.currentTarget as HTMLInputElement).value)} class="mt-1 w-full rounded-lg border border-white/10 bg-zinc-950 px-2 py-1.5 text-xs text-zinc-100" />
                        </label>
                      {/if}
                    {/each}
                  </div>
                {/if}
                <div class="mt-3 flex flex-wrap gap-2">
                  {#if confirming === action.id}
                    <button onclick={() => executeAction(action)} disabled={actionBusy === action.id} class="rounded-full bg-rose-400 px-3 py-1.5 text-[11px] font-semibold text-zinc-950 transition hover:bg-rose-300 disabled:opacity-50">
                      {actionBusy === action.id ? 'Starting…' : `Confirm: ${action.label}`}
                    </button>
                    <button onclick={() => (confirming = '')} class="rounded-full border border-white/10 bg-white/5 px-3 py-1.5 text-[11px] font-medium text-zinc-300">Cancel</button>
                  {:else}
                    <button onclick={() => requestAction(action)} disabled={actionBusy === action.id} class={`rounded-full px-3 py-1.5 text-[11px] font-semibold transition disabled:opacity-50 ${action.dangerous ? 'border border-amber-300/25 bg-amber-300/10 text-amber-200 hover:bg-amber-300/15' : 'bg-white text-zinc-950 hover:bg-zinc-200'}`}>
                      {actionBusy === action.id ? 'Starting…' : action.label}
                    </button>
                  {/if}
                </div>
              </div>
            {/each}
          </div>
        </article>
      {/if}

      <article class="rounded-xl border border-white/6 bg-black/20 p-4">
        <div class="flex items-center justify-between gap-2">
          <h3 class="text-xs font-semibold uppercase tracking-[0.14em] text-zinc-500">Module jobs</h3>
          <span class="text-[10px] text-zinc-600">{(moduleData?.jobs ?? []).length} recent</span>
        </div>
        {#if (moduleData?.jobs ?? []).length === 0}
          <p class="mt-2 text-[11px] text-zinc-500">No module actions run for this task yet.</p>
        {:else}
          <div class="mt-3 space-y-2">
            {#each moduleData?.jobs ?? [] as job (job.id)}
              <div class="rounded-lg border border-white/6 bg-black/20">
                <div class="flex flex-wrap items-center justify-between gap-2 px-3 py-2.5">
                  <div class="min-w-0">
                    <p class="truncate text-xs font-medium text-zinc-200">{job.label}</p>
                    <p class="mt-0.5 text-[10px] text-zinc-500">{formatTime(job.created_at)} · {elapsed(job)}</p>
                  </div>
                  <span class={`rounded-full border px-2 py-0.5 text-[10px] font-medium ${jobTone(job.status)}`}>{job.status}</span>
                </div>
                {#if job.error || job.output}
                  <details class="border-t border-white/8 px-3 py-2.5">
                    <summary class="cursor-pointer text-[11px] text-zinc-400">Output</summary>
                    {#if job.error}<p class="mt-2 text-[11px] text-rose-300">{job.error}</p>{/if}
                    {#if job.output}<pre class="mt-2 max-h-64 overflow-auto whitespace-pre-wrap break-words rounded-lg bg-black/40 p-2.5 text-[10px] leading-4 text-zinc-300">{job.output}</pre>{/if}
                  </details>
                {/if}
              </div>
            {/each}
          </div>
        {/if}
      </article>
    </div>
  {/if}
</section>
