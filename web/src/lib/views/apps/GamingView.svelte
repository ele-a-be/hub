<script lang="ts">
  import { onMount } from 'svelte';
  import { marked } from 'marked';
  import DOMPurify from 'dompurify';
  import Icon from '../../Icon.svelte';
  import { t } from '../../settings.svelte';
  import { elapsedSeconds, formatDateTime } from '../../format';

  type Gpu = {
    name?: string;
    util_gpu?: number;
    temp_c?: number;
    power_w?: number;
    mem_used_mb?: number;
    mem_total_mb?: number;
    clock_sm_mhz?: number;
  };
  type Process = { name: string; pid?: number; path?: string };
  type ClientInfo = { name: string; uuid?: string; connected?: boolean; enabled?: boolean; can_launch?: boolean; perm?: string };
  type SessionInfo = { activeSessions?: number; appName?: string; appRunning?: boolean; running?: boolean; paused?: boolean };
  type RunInfo = {
    run_id: string;
    host?: string;
    client?: string;
    rep?: number;
    ok: boolean;
    started_at?: string;
    finished_at?: string;
    fps_avg?: number;
    fps_1pct_low?: number;
    p95_ms?: number;
    ping_avg_ms?: number;
    ping_mdev_ms?: number;
    session?: { width?: number; height?: number; fps?: number; codec?: string; bitrate_kbps?: number; hdr?: boolean; audio_channels?: number };
    error?: string;
    file?: string;
  };
  type LabStatus = {
    ok?: boolean;
    timestamp?: string;
    towerd?: {
      ok?: boolean;
      error?: string;
      version?: string;
      busy?: boolean;
      reason?: string;
      vm_state?: string;
      force_mode?: string;
      gpus?: Gpu[];
      processes?: Process[];
      apollo_stream?: boolean;
      apollo_service?: string;
      apollo_reason?: string;
    };
    host?: {
      ok?: boolean;
      error?: string;
      active?: string[];
      services?: Record<string, string>;
      game_pids?: number[];
      steam2_pids?: number[];
      main_steam_processes?: string[];
      listening?: string[];
    };
    host_api?: {
      ok?: boolean;
      host?: string;
      error?: string;
      session?: SessionInfo;
      clients?: ClientInfo[];
      apps?: string[];
    };
    tv?: {
      ok?: boolean;
      error?: string;
      adb_state?: string;
      adb_target?: string;
      wireguard?: { ok?: boolean; tun_ip?: string; route?: boolean; error?: string };
      ping?: { avg_ms?: number; mdev_ms?: number; loss_pct?: number; ok?: boolean };
      focus?: { package?: string; activity?: string };
      clients?: { key: string; label: string; package: string; installed: boolean; version?: string }[];
    };
    results?: {
      dir?: string;
      runs?: RunInfo[];
      summary?: { path?: string; markdown?: string; data?: Record<string, any>; error?: string } | null;
      error?: string;
    };
  };
  type Job = {
    id: string;
    action: string;
    label: string;
    params?: Record<string, any>;
    status: string;
    output?: string;
    error?: string;
    result?: any;
    created_at: string;
    started_at: string;
    finished_at?: string;
  };
  type StatusResponse = {
    ok: boolean;
    status: LabStatus;
    cached: boolean;
    generated_at: string;
    active_job?: Job | null;
    jobs: Job[];
  };

  let data = $state<StatusResponse | null>(null);
  let st = $derived(data?.status);
  let loading = $state(true);
  let refreshing = $state(false);
  let error = $state('');
  let actionError = $state('');
  let actionNotice = $state('');
  let expandedJob = $state('');
  let detailJob = $state<Job | null>(null);

  let pairHost = $state('rubylight');
  let pairClient = $state('nightjar');
  let streamHost = $state('vibepollo');
  let streamClient = $state('moonlight');
  let streamRep = $state(1);
  let streamDuration = $state(30);
  let streamWarmup = $state(15);
  let streamPresentmon = $state(20);
  let streamKeepBusy = $state(false);

  let matrixReps = $state(2);
  let matrixDuration = $state(30);
  let matrixWarmup = $state(15);
  let matrixPresentmon = $state(20);
  let matrixHosts = $state<string[]>(['vibepollo', 'rubylight']);
  let matrixClients = $state<string[]>(['moonlight', 'artemis', 'nightjar']);
  let matrixStopOnError = $state(false);

  let pollTimer: ReturnType<typeof setInterval> | null = null;
  let fetching = false;

  async function getJSON<T>(url: string, init?: RequestInit): Promise<T> {
    const response = await fetch(url, init);
    const body = await response.json().catch(() => ({}));
    if (!response.ok) throw new Error((body as { error?: string }).error || `HTTP ${response.status}`);
    return body as T;
  }

  async function load(force = false) {
    if (fetching) return;
    fetching = true;
    if (!data) loading = true;
    if (force) refreshing = true;
    try {
      data = await getJSON<StatusResponse>(`/api/gaming/status${force ? '?refresh=1' : ''}`);
      error = '';
    } catch (err) {
      error = err instanceof Error ? err.message : t('gaming.loadFailed');
    } finally {
      loading = false;
      refreshing = false;
      fetching = false;
    }
  }

  async function startJob(action: string, params: Record<string, any> = {}) {
    actionError = '';
    actionNotice = '';
    try {
      const response = await getJSON<{ job: Job }>('/api/gaming/jobs', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ action, ...params }),
      });
      actionNotice = t('gaming.startedJob', { label: response.job.label });
      expandedJob = response.job.id;
      await load(true);
    } catch (err) {
      actionError = err instanceof Error ? err.message : t('gaming.actionFailed');
    }
  }

  async function openJob(id: string) {
    if (expandedJob === id) {
      expandedJob = '';
      return;
    }
    expandedJob = id;
    detailJob = null;
    try {
      const result = await getJSON<{ job: Job }>(`/api/gaming/jobs/${id}`);
      detailJob = result.job;
    } catch {
      detailJob = data?.jobs.find((job) => job.id === id) ?? null;
    }
  }

  function toggleList(list: string[], value: string): string[] {
    return list.includes(value) ? list.filter((item) => item !== value) : [...list, value];
  }

  function runStream() {
    return startJob('stream_run', {
      host: streamHost,
      client: streamClient,
      rep: Number(streamRep),
      duration: Number(streamDuration),
      warmup: Number(streamWarmup),
      presentmon_seconds: Number(streamPresentmon),
      keep_busy: streamKeepBusy,
    });
  }

  function runMatrix() {
    if (matrixHosts.length === 0 || matrixClients.length === 0) {
      actionError = t('gaming.matrixEmpty');
      return;
    }
    return startJob('matrix_run', {
      hosts: matrixHosts,
      clients: matrixClients,
      reps: Number(matrixReps),
      duration: Number(matrixDuration),
      warmup: Number(matrixWarmup),
      presentmon_seconds: Number(matrixPresentmon),
      stop_on_error: matrixStopOnError,
    });
  }

  function statusTone(status: string) {
    if (status === 'succeeded') return 'badge-ok';
    if (status === 'failed') return 'badge-danger';
    if (status === 'running') return 'badge-info';
    return 'badge-warn';
  }

  function statusLabel(status: string) {
    if (status === 'succeeded') return t('gaming.succeeded');
    if (status === 'running') return t('status.running');
    if (status === 'failed') return t('status.failed');
    return t('task.status.queued');
  }

  function selectedJob(job: Job) {
    return detailJob && detailJob.id === job.id ? detailJob : job;
  }

  function jobOutput(job: Job) {
    if (job.result && typeof job.result === 'object') return JSON.stringify(job.result, null, 2);
    return job.output || job.error || t('gaming.noOutput');
  }

  function summaryMarkdown() {
    const md = data?.status.results?.summary?.markdown;
    return md ? DOMPurify.sanitize(String(marked.parse(md))) : '';
  }

  function activeProcess(processes: Process[] | undefined, needle: string) {
    return (processes ?? []).some((proc) => proc.name.toLowerCase().includes(needle.toLowerCase()));
  }

  function resultLabel(run: RunInfo) {
    return `${run.host ?? '?'} × ${run.client ?? '?'} r${run.rep ?? '?'}`;
  }

  function sessionLabel(run: RunInfo) {
    const s = run.session ?? {};
    const parts: string[] = [];
    if (s.width && s.height) parts.push(`${s.width}×${s.height}`);
    if (s.fps) parts.push(`${s.fps} fps`);
    if (s.codec) parts.push(String(s.codec).toUpperCase());
    if (s.bitrate_kbps) parts.push(`${Math.round(Number(s.bitrate_kbps) / 1000)} Mbps`);
    return parts.join(' · ') || '—';
  }

  onMount(() => {
    void load();
    pollTimer = setInterval(() => {
      if (!document.hidden) void load();
    }, 8000);
    return () => {
      if (pollTimer !== null) clearInterval(pollTimer);
    };
  });
</script>

<div class="section-stack">
  <section class="surface" aria-labelledby="gaming-status">
    <div class="surface-header">
      <div class="surface-heading">
        <div class="header-meta">
          <h2 id="gaming-status" class="surface-title">{t('gaming.statusResults')}</h2>
          {#if st?.host?.active?.length}
            <span class="badge badge-ok"><span class="dot ok"></span>{t('gaming.activeHosts', { hosts: st.host?.active.join(', ') })}</span>
          {/if}
          {#if data?.active_job}
            <span class="badge badge-info"><span class="dot info pulse"></span>{t('gaming.running', { label: data.active_job.label })}</span>
          {/if}
        </div>
        <p class="surface-desc">{t('gaming.subtitle')}</p>
      </div>
      <div class="surface-meta">
        {#if data?.generated_at}<span class="faint">{t('context.updated', { time: formatDateTime(data.generated_at) })}</span>{/if}
        <button
          type="button"
          class="btn btn-secondary btn-sm"
          onclick={() => load(true)}
          disabled={refreshing}
        >
          <Icon name="refresh" size={14} />
          {refreshing ? t('gaming.refreshing') : t('gaming.refresh')}
        </button>
      </div>
    </div>

    {#if error || actionError || actionNotice}
      <div class="surface-body stack-sm">
        {#if error}
          <div class="inline-alert error" role="alert">
            <Icon name="alert" size={15} />
            <span>{error}</span>
          </div>
        {/if}
        {#if actionError}
          <div class="inline-alert error" role="alert">
            <Icon name="alert" size={15} />
            <span>{actionError}</span>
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

    {#if data?.active_job}
      <div class="surface-body" style="border-top:1px solid var(--border);">
        <div class="inline-row">
          <span class="stack-sm">
            <strong>{data.active_job.label}</strong>
            <span class="faint" style="font-size:11px;">
              {t('gaming.startedAt', { time: formatDateTime(data.active_job.started_at), elapsed: elapsedSeconds(data.active_job.started_at) })}
            </span>
          </span>
          <span class="badge badge-info"><span class="dot info pulse"></span>{t('gaming.working')}</span>
        </div>
      </div>
    {/if}

    {#if loading && !data}
      <div class="surface-body stack-sm" aria-hidden="true">
        <div class="skeleton skeleton-row"></div>
        <div class="skeleton skeleton-row"></div>
        <div class="skeleton skeleton-row"></div>
        <div class="skeleton skeleton-row"></div>
      </div>
    {:else if st}
      <section class="gaming-block" aria-labelledby="gaming-host-pc">
        <div class="surface-subhead">
          <div class="surface-heading">
            <h3 id="gaming-host-pc" class="section-title">{t('gaming.hostPc')}</h3>
            <p class="surface-desc">{st.host?.active?.length ? st.host?.active.join(' + ') : t('gaming.noHostActive')}</p>
          </div>
          <span class={`badge ${st.host?.ok ? 'badge-ok' : 'badge-danger'}`}>
            {st.host?.ok ? t('gaming.hostStatusOk') : t('gaming.hostStatusFailed')}
          </span>
        </div>
        <div class="surface-body stack">
          {#if st.host?.error}
            <div class="inline-alert error">{st.host?.error}</div>
          {:else}
            <div class="chip-list">
              {#each Object.entries(st.host?.services ?? {}) as [name, state]}
                <span class={`chip ${state === 'Running' ? 'on' : ''}`}>
                  <span class={`dot ${state === 'Running' ? 'ok' : ''}`}></span>
                  {name}: {state}
                </span>
              {/each}
            </div>
            <dl class="stat-grid">
              <div class="stat">
                <dt>{t('gaming.gameProcess')}</dt>
                <dd>
                  {(st.host?.game_pids ?? []).length
                    ? t('gaming.pid', { pids: (st.host?.game_pids ?? []).join(', ') })
                    : t('gaming.notRunning')}
                </dd>
              </div>
              <div class="stat">
                <dt>{t('gaming.steam')}</dt>
                <dd>
                  {(st.host?.steam2_pids ?? []).length ? t('gaming.steamRunning') : t('gaming.steamIdle')} · {(st.host?.main_steam_processes ?? []).length ? t('gaming.mainSteam') : t('gaming.mainSteamClean')}
                </dd>
              </div>
              <div class="stat">
                <dt>{t('gaming.activeSession')}</dt>
                <dd>{st.host_api?.session?.appName || (st.host_api?.session?.running ? t('gaming.activeNoApp') : t('gaming.idleSession'))}</dd>
              </div>
              <div class="stat">
                <dt>{t('gaming.listeningPorts')}</dt>
                <dd class="mono" style="font-size:10.5px;">{(st.host?.listening ?? []).join(', ') || '—'}</dd>
              </div>
            </dl>
            {#if st.host_api?.error}
              <p class="inline-alert warning">{t('gaming.hostApiError', { error: st.host_api.error })}</p>
            {:else if st.host_api?.host}
              <div>
                <p class="field-help">{t('gaming.appsExposed', { host: st.host_api.host, apps: (st.host_api.apps ?? []).join(', ') || '—' })}</p>
                <div class="stack-sm top-gap">
                  {#each st.host_api.clients ?? [] as client}
                    <div class="inline-row">
                      <strong>{client.name}</strong>
                      <span class="chip-list">
                        <span class={`chip ${client.can_launch ? 'on' : ''}`}>{client.can_launch ? t('gaming.canLaunch') : t('gaming.viewOnly')}</span>
                        {#if client.connected}<span class="chip info">{t('gaming.connected')}</span>{/if}
                      </span>
                    </div>
                  {/each}
                </div>
              </div>
            {/if}
          {/if}
        </div>
      </section>

      <section class="gaming-block" aria-labelledby="gaming-towerd">
        <div class="surface-subhead">
          <div class="surface-heading">
            <h3 id="gaming-towerd" class="section-title">{t('gaming.towerd')}</h3>
            <p class="surface-desc">{st.towerd?.busy ? t('gaming.busy') : t('gaming.idle')} · {t('gaming.vmState', { state: st.towerd?.vm_state ?? '—' })}</p>
          </div>
          <span class={`badge ${st.towerd?.ok ? 'badge-ok' : 'badge-danger'}`}>
            {st.towerd?.ok ? t('gaming.towerdVersion', { version: String(st.towerd?.version ?? '').slice(0, 7) }) : t('gaming.towerdUnreachable')}
          </span>
        </div>
        <div class="surface-body stack">
          {#if st.towerd?.error}
            <div class="inline-alert error">{st.towerd.error}</div>
          {:else}
            <p class="field-help">{t('gaming.reasonForce', { reason: st.towerd?.reason || '—', force: st.towerd?.force_mode || '—' })}</p>
            {#each st.towerd?.gpus ?? [] as gpu}
              <div>
                <dl class="stat-grid cols-4">
                  <div class="stat"><dt>{t('gaming.gpu')}</dt><dd><strong>{gpu.util_gpu ?? 0}%</strong></dd></div>
                  <div class="stat"><dt>{t('gaming.temp')}</dt><dd><strong>{gpu.temp_c ?? '—'}°C</strong></dd></div>
                  <div class="stat"><dt>{t('gaming.power')}</dt><dd><strong>{gpu.power_w ?? '—'} W</strong></dd></div>
                  <div class="stat"><dt>{t('gaming.vram')}</dt><dd><strong>{gpu.mem_used_mb ?? 0}/{gpu.mem_total_mb ?? 0} MB</strong></dd></div>
                </dl>
                <p class="field-help" style="margin-top:5px;">{gpu.name ?? 'GPU'}</p>
              </div>
            {/each}
            <div class="chip-list">
              <span class={`chip ${activeProcess(st.towerd?.processes, 'g1r') ? 'on' : ''}`}>{t('gaming.g1rProcess')}</span>
              <span class={`chip ${activeProcess(st.towerd?.processes, 'steam.exe') ? 'on' : ''}`}>steam.exe</span>
              <span class={`chip ${st.towerd?.apollo_stream ? 'info' : ''}`}>{t('gaming.apolloStream')}</span>
            </div>
          {/if}
        </div>
      </section>

      <section class="gaming-block" aria-labelledby="gaming-tv">
        <div class="surface-subhead">
          <div class="surface-heading">
            <h3 id="gaming-tv" class="section-title">{t('gaming.androidTv')}</h3>
            <p class="surface-desc">{st.tv?.ok ? t('gaming.adbConnected') : t('gaming.adbOffline')}</p>
          </div>
          <span class={`badge badge-mono ${st.tv?.ok ? 'badge-ok' : 'badge-danger'}`}>{st.tv?.adb_target ?? '192.168.1.134:5555'}</span>
        </div>
        <div class="surface-body">
          {#if st.tv?.error}
            <div class="inline-alert error">{st.tv.error}</div>
          {:else}
            <dl class="stat-grid">
              <div class="stat">
                <dt>{t('gaming.wireguard')}</dt>
                <dd>
                  {st.tv?.wireguard?.tun_ip || t('gaming.noTun')} · {st.tv?.wireguard?.route ? t('gaming.routeOk') : t('gaming.routeMissing')}
                </dd>
              </div>
              <div class="stat">
                <dt>{t('gaming.pingToHost')}</dt>
                <dd>
                  {st.tv?.ping?.avg_ms != null
                    ? t('gaming.pingValue', { avg: st.tv.ping.avg_ms, mdev: st.tv.ping.mdev_ms ?? 0, loss: st.tv.ping.loss_pct ?? 0 })
                    : '—'}
                </dd>
              </div>
              <div class="stat">
                <dt>{t('gaming.currentApp')}</dt>
                <dd>{st.tv?.focus?.package || '—'}</dd>
              </div>
              <div class="stat">
                <dt>{t('gaming.clients')}</dt>
                <dd>
                  <span class="chip-list">
                    {#each st.tv?.clients ?? [] as client}
                      <span class={`chip ${client.installed ? 'on' : 'off'}`}>{client.label} {client.version ?? ''}</span>
                    {/each}
                  </span>
                </dd>
              </div>
            </dl>
          {/if}
        </div>
      </section>

      <section class="gaming-block" aria-labelledby="gaming-results">
        <div class="surface-subhead">
          <div class="surface-heading">
            <h3 id="gaming-results" class="section-title">{t('gaming.latestResults')}</h3>
          </div>
        </div>
        <div class="surface-body">
          {#if st.results?.error}
            <div class="inline-alert error">{st.results.error}</div>
          {:else}
            <div class="data-table-wrap">
              <table class="data-table">
                <thead>
                  <tr>
                    <th>{t('gaming.col.cell')}</th>
                    <th>{t('gaming.col.status')}</th>
                    <th class="num">{t('gaming.col.fps')}</th>
                    <th class="num">{t('gaming.col.low')}</th>
                    <th class="num">{t('gaming.col.p95')}</th>
                    <th class="num">{t('gaming.col.ping')}</th>
                    <th>{t('gaming.col.session')}</th>
                  </tr>
                </thead>
                <tbody>
                  {#each (st.results?.runs ?? []).slice(0, 12) as run}
                    <tr>
                      <td>{resultLabel(run)}</td>
                      <td>
                        <span class={`badge ${run.ok ? 'badge-ok' : 'badge-danger'}`}>{run.ok ? t('status.ok') : t('status.failed')}</span>
                      </td>
                      <td class="num">{run.fps_avg != null ? Number(run.fps_avg).toFixed(2) : '—'}</td>
                      <td class="num">{run.fps_1pct_low != null ? Number(run.fps_1pct_low).toFixed(2) : '—'}</td>
                      <td class="num">{run.p95_ms != null ? `${Number(run.p95_ms).toFixed(1)} ms` : '—'}</td>
                      <td class="num">{run.ping_avg_ms != null ? `${Number(run.ping_avg_ms).toFixed(1)} ms` : '—'}</td>
                      <td>{sessionLabel(run)}</td>
                    </tr>
                    {#if !run.ok && run.error}
                      <tr><td colspan="7" class="text-danger" style="font-size:10.5px;">{run.error}</td></tr>
                    {/if}
                  {/each}
                  {#if (st.results?.runs ?? []).length === 0}
                    <tr><td colspan="7" class="muted">{t('gaming.noRuns')}</td></tr>
                  {/if}
                </tbody>
              </table>
            </div>
            {#if st.results?.summary?.markdown}
              <details class="top-gap">
                <summary class="btn-link">{t('gaming.latestReport', { path: st.results.summary.path ?? '' })}</summary>
                <div class="markdown top-gap">{@html summaryMarkdown()}</div>
              </details>
            {/if}
          {/if}
        </div>
      </section>
    {/if}
  </section>

  {#if st}
    <section class="surface" aria-labelledby="gaming-controls">
      <div class="surface-header">
        <div class="surface-heading">
          <h2 id="gaming-controls" class="surface-title">{t('gaming.controls')}</h2>
        </div>
      </div>
      <div class="surface-body stack">
        <div class="stack-sm">
          <p class="side-kicker">{t('gaming.quickActions')}</p>
          <div class="chip-list">
            <button type="button" class="btn btn-secondary btn-sm" onclick={() => startJob('preflight')} disabled={!!data?.active_job}>
              {t('gaming.preflight')}
            </button>
            <button type="button" class="btn btn-secondary btn-sm" onclick={() => startJob('tv_ensure')} disabled={!!data?.active_job}>
              {t('gaming.ensureTv')}
            </button>
            <button type="button" class="btn btn-secondary btn-sm" onclick={() => startJob('tv_network')} disabled={!!data?.active_job}>
              {t('gaming.tvNetwork')}
            </button>
            <button type="button" class="btn btn-danger-ghost btn-sm" onclick={() => startJob('cleanup')} disabled={!!data?.active_job}>
              {t('gaming.cleanup')}
            </button>
          </div>
        </div>

        <div class="stack-sm">
          <p class="side-kicker">{t('gaming.hosts')}</p>
          <div class="stack-sm">
            {#each ['vibepollo', 'rubylight'] as host}
              <div class="inline-row">
                <strong>{host === 'vibepollo' ? 'Vibepollo (Apollo)' : 'Rubylight'}</strong>
                <span class="chip-list">
                  <button
                    type="button"
                    class="btn btn-secondary btn-sm"
                    onclick={() => startJob('host_activate', { host })}
                    disabled={!!data?.active_job}
                  >
                    {t('gaming.activate')}
                  </button>
                  <button
                    type="button"
                    class="btn btn-secondary btn-sm"
                    onclick={() => startJob('host_configure', { host })}
                    disabled={!!data?.active_job}
                  >
                    {t('gaming.configure')}
                  </button>
                </span>
              </div>
            {/each}
          </div>
        </div>
        <div class="chip-list">
          <button
            type="button"
            class="btn btn-secondary btn-sm"
            onclick={() => startJob('host_backup', { label: 'mobile' })}
            disabled={!!data?.active_job}
          >
            {t('gaming.backupBoth')}
          </button>
          <button
            type="button"
            class="btn btn-warning btn-sm"
            onclick={() => startJob('restore_hosts')}
            disabled={!!data?.active_job}
          >
            {t('gaming.restoreHosts')}
          </button>
        </div>

        <div class="control-folds">
          <details class="control-fold">
            <summary class="control-fold-summary">{t('gaming.pairingTitle')}</summary>
            <div class="control-fold-body stack">
              <div class="form-grid">
                <div class="field">
                  <label class="label" for="pair-host">{t('gaming.host')}</label>
                  <select id="pair-host" class="select" bind:value={pairHost}>
                    <option value="vibepollo">Vibepollo</option>
                    <option value="rubylight">Rubylight</option>
                  </select>
                </div>
                <div class="field">
                  <label class="label" for="pair-client">{t('gaming.client')}</label>
                  <select id="pair-client" class="select" bind:value={pairClient}>
                    <option value="moonlight">Moonlight</option>
                    <option value="artemis">Artemis</option>
                    <option value="nightjar">Nightjar</option>
                  </select>
                </div>
              </div>
              <button
                type="button"
                class="btn btn-primary btn-block"
                onclick={() => startJob('pair', { host: pairHost, client: pairClient })}
                disabled={!!data?.active_job}
              >
                {t('gaming.pair')}
              </button>
              <p class="field-help">{t('gaming.pairingHint')}</p>
            </div>
          </details>

          <details class="control-fold">
            <summary class="control-fold-summary">{t('gaming.singleStream')}</summary>
            <div class="control-fold-body stack">
              <div class="form-grid">
                <div class="field">
                  <label class="label" for="stream-host">{t('gaming.host')}</label>
                  <select id="stream-host" class="select" bind:value={streamHost}>
                    <option value="vibepollo">Vibepollo</option>
                    <option value="rubylight">Rubylight</option>
                  </select>
                </div>
                <div class="field">
                  <label class="label" for="stream-client">{t('gaming.client')}</label>
                  <select id="stream-client" class="select" bind:value={streamClient}>
                    <option value="moonlight">Moonlight</option>
                    <option value="artemis">Artemis</option>
                    <option value="nightjar">Nightjar</option>
                  </select>
                </div>
                <div class="field">
                  <label class="label" for="stream-rep">{t('gaming.reps')}</label>
                  <input id="stream-rep" type="number" min="0" max="20" class="input" bind:value={streamRep} />
                </div>
                <div class="field">
                  <label class="label" for="stream-duration">{t('gaming.duration')}</label>
                  <input id="stream-duration" type="number" min="5" max="600" class="input" bind:value={streamDuration} />
                </div>
                <div class="field">
                  <label class="label" for="stream-warmup">{t('gaming.warmup')}</label>
                  <input id="stream-warmup" type="number" min="0" max="120" class="input" bind:value={streamWarmup} />
                </div>
                <div class="field">
                  <label class="label" for="stream-presentmon">{t('gaming.presentmon')}</label>
                  <input id="stream-presentmon" type="number" min="3" max="600" class="input" bind:value={streamPresentmon} />
                </div>
              </div>
              <label class="checkbox-row">
                <input type="checkbox" bind:checked={streamKeepBusy} />
                {t('gaming.keepBusy')}
              </label>
              <button type="button" class="btn btn-secondary btn-block" onclick={runStream} disabled={!!data?.active_job}>
                {t('gaming.runStream')}
              </button>
            </div>
          </details>

          <details class="control-fold">
            <summary class="control-fold-summary">{t('gaming.matrix')}</summary>
            <div class="control-fold-body stack">
              <p class="field-help">{t('gaming.matrixHint')}</p>
              <div class="matrix-form-grid">
                <div class="field">
                  <span class="label">{t('gaming.hostsLabel')}</span>
                  <div class="chip-list">
                    {#each ['vibepollo', 'rubylight'] as host}
                      <label class="chip" style="cursor:pointer;">
                        <input type="checkbox" checked={matrixHosts.includes(host)} onchange={() => (matrixHosts = toggleList(matrixHosts, host))} />
                        {host}
                      </label>
                    {/each}
                  </div>
                </div>
                <div class="field">
                  <span class="label">{t('gaming.clientsLabel')}</span>
                  <div class="chip-list">
                    {#each ['moonlight', 'artemis', 'nightjar'] as client}
                      <label class="chip" style="cursor:pointer;">
                        <input type="checkbox" checked={matrixClients.includes(client)} onchange={() => (matrixClients = toggleList(matrixClients, client))} />
                        {client}
                      </label>
                    {/each}
                  </div>
                </div>
                <div class="form-grid">
                  <div class="field">
                    <label class="label" for="matrix-reps">{t('gaming.matrixReps')}</label>
                    <input id="matrix-reps" type="number" min="1" max="5" class="input" bind:value={matrixReps} />
                  </div>
                  <div class="field">
                    <label class="label" for="matrix-duration">{t('gaming.duration')}</label>
                    <input id="matrix-duration" type="number" min="5" max="600" class="input" bind:value={matrixDuration} />
                  </div>
                  <div class="field">
                    <label class="label" for="matrix-warmup">{t('gaming.warmup')}</label>
                    <input id="matrix-warmup" type="number" min="0" max="120" class="input" bind:value={matrixWarmup} />
                  </div>
                  <div class="field">
                    <label class="label" for="matrix-presentmon">{t('gaming.presentmon')}</label>
                    <input id="matrix-presentmon" type="number" min="3" max="600" class="input" bind:value={matrixPresentmon} />
                  </div>
                </div>
                <div class="stack">
                  <label class="checkbox-row">
                    <input type="checkbox" bind:checked={matrixStopOnError} />
                    {t('gaming.stopOnError')}
                  </label>
                  <button type="button" class="btn btn-primary btn-block" onclick={runMatrix} disabled={!!data?.active_job}>
                    {t('gaming.startMatrix')}
                  </button>
                </div>
              </div>
              <p class="matrix-note">
                {t('gaming.matrixSummary', {
                  hosts: matrixHosts.length,
                  clients: matrixClients.length,
                  reps: matrixReps,
                  cells: matrixHosts.length * matrixClients.length * Number(matrixReps),
                })}
              </p>
            </div>
          </details>
        </div>
      </div>
    </section>

    <section class="surface" aria-labelledby="gaming-jobs">
      <div class="surface-header">
        <div class="surface-heading">
          <h2 id="gaming-jobs" class="surface-title">{t('gaming.jobHistory')}</h2>
        </div>
        <span class="surface-meta">{t('gaming.lastJobs', { n: (data?.jobs ?? []).length })}</span>
      </div>
      <div class="surface-body">
        {#if (data?.jobs ?? []).length === 0}
          <p class="field-help">{t('gaming.noJobs')}</p>
        {:else}
          <div class="job-list">
            {#each (data?.jobs ?? []).slice(0, 10) as job (job.id)}
              <div class="job-item">
                <button type="button" class="job-summary" onclick={() => openJob(job.id)} aria-expanded={expandedJob === job.id}>
                  <span>
                    <strong>{job.label}</strong>
                    <small>{formatDateTime(job.created_at)} · {elapsedSeconds(job.started_at, job.finished_at)}</small>
                  </span>
                  <span class={`badge ${statusTone(job.status)}`}>{statusLabel(job.status)}</span>
                </button>
                {#if expandedJob === job.id}
                  <div style="padding-bottom:12px;">
                    {#if selectedJob(job).error}
                      <p class="inline-alert error deploy-error">{selectedJob(job).error}</p>
                    {/if}
                    <pre class="job-output">{jobOutput(selectedJob(job))}</pre>
                  </div>
                {/if}
              </div>
            {/each}
          </div>
        {/if}
      </div>
    </section>
  {/if}
</div>
