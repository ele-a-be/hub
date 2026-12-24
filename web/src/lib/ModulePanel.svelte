<script lang="ts">
  import { marked } from 'marked';
  import DOMPurify from 'dompurify';
  import Icon from './Icon.svelte';
  import { t } from './settings.svelte';
  import { formatDateTime } from './format';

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
        return value ? t('module.yes') : t('module.no');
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
        if (Array.isArray(value)) return value.length ? `PID ${value.join(', ')}` : t('module.notRunning');
        return String(value);
      case 'empty_ok':
        if (Array.isArray(value)) {
          return value.length ? t('module.alert', { value: value.join(', ') }) : t('module.clean');
        }
        return value ? t('module.alert', { value: String(value) }) : t('module.clean');
      case 'clients':
        if (Array.isArray(value)) {
          return value
            .map(
              (item) =>
                `${item.label ?? item.name ?? item.key}${item.version ? ' ' + item.version : ''}${item.installed === false ? ` ${t('module.missing')}` : ''}`
            )
            .join(' · ');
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
    if (format === 'bool') return value ? 'text-ok' : '';
    if (format === 'empty_ok') {
      return Array.isArray(value) ? (value.length ? 'text-danger' : 'text-ok') : value ? 'text-danger' : 'text-ok';
    }
    return '';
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
      actionNotice = t('module.started', { label: action.label });
      await onRefresh(false);
    } catch (err) {
      actionError = err instanceof Error ? err.message : t('module.failed');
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

  function elapsed(job: ModuleJob) {
    const start = new Date(job.started_at).getTime();
    const end = job.finished_at ? new Date(job.finished_at).getTime() : Date.now();
    if (Number.isNaN(start) || Number.isNaN(end)) return '';
    const seconds = Math.max(0, Math.round((end - start) / 1000));
    const minutes = Math.floor(seconds / 60);
    return minutes > 0 ? `${minutes}m ${seconds % 60}s` : `${seconds}s`;
  }

  function jobTone(status: string) {
    if (status === 'succeeded') return 'badge-ok';
    if (status === 'failed') return 'badge-danger';
    if (status === 'running') return 'badge-info';
    return 'badge-warn';
  }
</script>

<section class="surface" aria-labelledby="module-title">
  <div class="surface-header">
    <div class="surface-heading">
      <h2 id="module-title" class="surface-title">{manifest?.title || t('module.title')}</h2>
      {#if manifest?.description}
        <p class="surface-desc">{manifest.description}</p>
      {/if}
    </div>
    <div class="surface-meta">
      {#if moduleData?.worker_id}<span class="badge badge-mono">{t('module.worker', { id: moduleData.worker_id })}</span>{/if}
      {#if moduleData?.status_generated_at}
        <span class="faint">{t('module.statusAt', { time: formatDateTime(moduleData.status_generated_at) })}</span>
      {/if}
      <button
        type="button"
        class="btn btn-secondary btn-sm"
        onclick={() => onRefresh(true)}
        disabled={moduleLoading}
      >
        <Icon name="refresh" size={13} />
        {moduleLoading ? t('module.refreshing') : t('module.refresh')}
      </button>
    </div>
  </div>

  {#if moduleData?.manifest_error}
    <div class="surface-body">
      <div class="inline-alert warning">{t('module.manifestError', { error: moduleData.manifest_error })}</div>
    </div>
  {/if}
  {#if moduleData?.status_error}
    <div class="surface-body">
      <div class="inline-alert error">{t('module.statusError', { error: moduleData.status_error })}</div>
    </div>
  {/if}

  {#if moduleLoading && !moduleData}
    <div class="surface-body stack-sm" aria-hidden="true">
      <div class="skeleton skeleton-row"></div>
      <div class="skeleton skeleton-row"></div>
    </div>
  {:else if !manifest}
    <div class="empty-state">
      <span class="empty-icon"><Icon name="layers" size={17} /></span>
      <strong>{t('module.emptyTitle')}</strong>
      <p>{t('module.emptyHint')}</p>
    </div>
  {:else}
    {#each manifest.widgets ?? [] as widget}
      {#if widget.type === 'cards'}
        <div class="widget">
          {#if widget.title}<h3 class="widget-head">{widget.title}</h3>{/if}
          <div class="widget-body">
            <dl class="kv-grid">
              {#each widget.items ?? [] as item}
                <div class="kv-cell">
                  <dt>{item.label}</dt>
                  <dd class={valueTone(getPath(statusData, item.path), item.format)}>
                    {formatValue(getPath(statusData, item.path), item.format)}
                  </dd>
                </div>
              {/each}
            </dl>
          </div>
        </div>
      {:else if widget.type === 'metrics'}
        <div class="widget">
          {#if widget.title}<h3 class="widget-head">{widget.title}</h3>{/if}
          <div class="widget-body">
            <dl class="metric-grid">
              {#each widget.items ?? [] as item}
                <div class="metric">
                  <dt>{item.label}</dt>
                  <dd class={valueTone(getPath(statusData, item.path), item.format)}>
                    {formatValue(getPath(statusData, item.path), item.format)}
                  </dd>
                </div>
              {/each}
            </dl>
          </div>
        </div>
      {:else if widget.type === 'table'}
        <div class="widget">
          {#if widget.title}<h3 class="widget-head">{widget.title}</h3>{/if}
          <div class="widget-body">
            <div class="data-table-wrap">
              <table class="data-table">
                <thead>
                  <tr>
                    {#each widget.columns ?? [] as column}
                      <th>{column.label}</th>
                    {/each}
                  </tr>
                </thead>
                <tbody>
                  {#each rowsFor(widget) as row}
                    <tr>
                      {#each widget.columns ?? [] as column}
                        <td>{formatValue(getPath(row, column.path), column.format)}</td>
                      {/each}
                    </tr>
                  {/each}
                  {#if rowsFor(widget).length === 0}
                    <tr><td colspan={widget.columns?.length ?? 1} class="muted">{t('module.noData')}</td></tr>
                  {/if}
                </tbody>
              </table>
            </div>
          </div>
        </div>
      {:else if widget.type === 'markdown'}
        {#if markdownHtml(widget)}
          <div class="widget">
            {#if widget.title && !widget.collapsible}<h3 class="widget-head">{widget.title}</h3>{/if}
            <div class="widget-body">
              {#if widget.collapsible}
                <details>
                  <summary class="btn-link">{widget.title || t('module.report')}</summary>
                  <div class="markdown top-gap">{@html markdownHtml(widget)}</div>
                </details>
              {:else}
                <div class="markdown">{@html markdownHtml(widget)}</div>
              {/if}
            </div>
          </div>
        {/if}
      {/if}
    {/each}

    {#if (manifest.links ?? []).length > 0}
      <div class="widget">
        <div class="widget-body artifact-links">
          {#each manifest.links ?? [] as link}
            <a href={link.url} target="_blank" rel="noreferrer" class="btn btn-secondary btn-sm">
              {link.label}
              <Icon name="external" size={13} />
            </a>
          {/each}
        </div>
      </div>
    {/if}

    {#if (manifest.actions ?? []).length > 0}
      <div class="widget">
        <h3 class="widget-head">{t('module.actions')}</h3>
        <div class="widget-body stack">
          {#if actionError}
            <div class="inline-alert error" role="alert">
              <Icon name="alert" size={14} />
              <span>{actionError}</span>
            </div>
          {/if}
          {#if actionNotice}
            <div class="inline-alert info" role="status">
              <Icon name="check" size={14} />
              <span>{actionNotice}</span>
            </div>
          {/if}
          <div class="action-grid">
            {#each manifest.actions ?? [] as action}
              <div class="action-card">
                <div class="action-card-head">
                  <div>
                    <strong>{action.label}</strong>
                    {#if action.description}<p>{action.description}</p>{/if}
                  </div>
                  {#if action.dangerous}<span class="badge badge-warn">{t('module.confirm')}</span>{/if}
                </div>
                {#if (action.params ?? []).length > 0}
                  <div class="action-params">
                    {#each action.params ?? [] as param}
                      {#if param.type === 'boolean'}
                        <label class="checkbox-row span-2">
                          <input
                            type="checkbox"
                            checked={Boolean(paramValue(action, param))}
                            onchange={(event) => setParam(action.id, param.name, (event.currentTarget as HTMLInputElement).checked)}
                          />
                          {param.label || param.name}
                        </label>
                      {:else if param.type === 'select'}
                        <label class="field">
                          <span class="label">{param.label || param.name}</span>
                          <select
                            class="select"
                            value={String(paramValue(action, param))}
                            onchange={(event) => setParam(action.id, param.name, (event.currentTarget as HTMLSelectElement).value)}
                          >
                            {#each param.options ?? [] as option}
                              <option value={option.value}>{option.label || option.value}</option>
                            {/each}
                          </select>
                        </label>
                      {:else if param.type === 'number'}
                        <label class="field">
                          <span class="label">{param.label || param.name}</span>
                          <input
                            type="number"
                            class="input"
                            min={param.min}
                            max={param.max}
                            value={paramValue(action, param)}
                            oninput={(event) => setParam(action.id, param.name, (event.currentTarget as HTMLInputElement).value)}
                          />
                        </label>
                      {:else}
                        <label class="field span-2">
                          <span class="label">{param.label || param.name}</span>
                          <input
                            type="text"
                            class="input"
                            value={String(paramValue(action, param))}
                            placeholder={param.placeholder || ''}
                            oninput={(event) => setParam(action.id, param.name, (event.currentTarget as HTMLInputElement).value)}
                          />
                        </label>
                      {/if}
                    {/each}
                  </div>
                {/if}
                <div class="action-foot">
                  {#if confirming === action.id}
                    <button
                      type="button"
                      class="btn btn-danger btn-sm"
                      disabled={actionBusy === action.id}
                      onclick={() => executeAction(action)}
                    >
                      {actionBusy === action.id ? t('module.starting') : t('module.actionConfirm', { label: action.label })}
                    </button>
                    <button type="button" class="btn btn-ghost btn-sm" onclick={() => (confirming = '')}>
                      {t('common.cancel')}
                    </button>
                  {:else}
                    <button
                      type="button"
                      class={`btn btn-sm ${action.dangerous ? 'btn-warning' : 'btn-primary'}`}
                      disabled={actionBusy === action.id}
                      onclick={() => requestAction(action)}
                    >
                      {actionBusy === action.id ? t('module.starting') : action.label}
                    </button>
                  {/if}
                </div>
              </div>
            {/each}
          </div>
        </div>
      </div>
    {/if}

    <div class="widget">
      <div class="widget-head" style="display:flex; align-items:center; justify-content:space-between; gap:8px;">
        <span>{t('module.jobs')}</span>
        <span class="faint" style="font-weight:400;">{t('module.recent', { n: (moduleData?.jobs ?? []).length })}</span>
      </div>
      <div class="widget-body">
        {#if (moduleData?.jobs ?? []).length === 0}
          <p class="field-help">{t('module.noJobs')}</p>
        {:else}
          <div class="job-list">
            {#each moduleData?.jobs ?? [] as job (job.id)}
              <details class="job-item">
                <summary class="job-summary">
                  <span>
                    <strong>{job.label}</strong>
                    <small>{formatDateTime(job.created_at)} · {elapsed(job)}</small>
                  </span>
                  <span class={`badge ${jobTone(job.status)}`}>{job.status}</span>
                </summary>
                <div style="padding-bottom: 12px;">
                  {#if job.error}<p class="inline-alert error deploy-error">{job.error}</p>{/if}
                  {#if job.output}
                    <p class="side-kicker" style="margin: 8px 0 5px;">{t('module.output')}</p>
                    <pre class="job-output">{job.output}</pre>
                  {:else if !job.error}
                    <p class="field-help">{t('module.noOutput')}</p>
                  {/if}
                </div>
              </details>
            {/each}
          </div>
        {/if}
      </div>
    </div>
  {/if}
</section>
