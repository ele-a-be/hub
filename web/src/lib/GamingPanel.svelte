<script lang="ts">
  import { onMount } from 'svelte';
  import { marked } from 'marked';
  import DOMPurify from 'dompurify';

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
      error = err instanceof Error ? err.message : 'Unable to load gaming status';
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
      actionNotice = `Started: ${response.job.label}`;
      expandedJob = response.job.id;
      await load(true);
    } catch (err) {
      actionError = err instanceof Error ? err.message : 'Unable to start action';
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
      actionError = 'Select at least one host and one client for the matrix.';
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

  function formatTime(iso?: string) {
    if (!iso) return '—';
    const date = new Date(iso);
    if (Number.isNaN(date.getTime())) return iso;
    return date.toLocaleString([], { day: '2-digit', month: 'short', hour: '2-digit', minute: '2-digit' });
  }

  function elapsed(job: Job) {
    const start = new Date(job.started_at).getTime();
    const end = job.finished_at ? new Date(job.finished_at).getTime() : Date.now();
    if (Number.isNaN(start) || Number.isNaN(end)) return '';
    const seconds = Math.max(0, Math.round((end - start) / 1000));
    const minutes = Math.floor(seconds / 60);
    const rest = seconds % 60;
    return minutes > 0 ? `${minutes}m ${rest}s` : `${rest}s`;
  }

  function statusTone(status: string) {
    if (status === 'succeeded') return 'border-emerald-400/20 bg-emerald-400/10 text-emerald-300';
    if (status === 'failed') return 'border-rose-400/25 bg-rose-400/10 text-rose-300';
    if (status === 'running') return 'border-sky-400/25 bg-sky-400/10 text-sky-300';
    return 'border-amber-300/20 bg-amber-300/10 text-amber-200';
  }

  function selectedJob(job: Job) {
    return detailJob && detailJob.id === job.id ? detailJob : job;
  }

  function jobOutput(job: Job) {
    if (job.result && typeof job.result === 'object') {
      return JSON.stringify(job.result, null, 2);
    }
    return job.output || job.error || 'No output';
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
    load();
    pollTimer = setInterval(() => {
      if (!document.hidden) load();
    }, 8000);
    return () => {
      if (pollTimer !== null) clearInterval(pollTimer);
    };
  });
</script>

<section id="gaming" class="rounded-2xl border border-white/8 bg-white/[0.03] p-5">
  <div class="flex flex-wrap items-start justify-between gap-3">
    <div>
      <div class="flex flex-wrap items-center gap-2">
        <h2 class="text-sm font-medium text-white">Gaming lab</h2>
        <span class="rounded-full border border-fuchsia-400/20 bg-fuchsia-400/10 px-2.5 py-0.5 text-[11px] font-medium text-fuchsia-300">r4tchet + Android TV</span>
        {#if data?.status?.host?.active?.length}
          <span class="rounded-full border border-emerald-400/20 bg-emerald-400/10 px-2.5 py-0.5 text-[11px] font-medium text-emerald-300">
            {data.status.host.active.join(', ')} active
          </span>
        {/if}
        {#if data?.active_job}
          <span class="inline-flex items-center gap-1.5 rounded-full border border-sky-400/25 bg-sky-400/10 px-2.5 py-0.5 text-[11px] font-medium text-sky-300">
            <span class="h-1.5 w-1.5 animate-pulse rounded-full bg-sky-400"></span>
            running: {data.active_job.label}
          </span>
        {/if}
      </div>
      <p class="mt-1 text-xs leading-5 text-zinc-500">
        Live status and remote control for Vibepollo/Rubylight on r4tchet, the TCL Android TV clients and the streaming benchmark matrix. Actions run through the laptop worker on cl4nk with the same harness used by the agent.
      </p>
    </div>
    <button
      onclick={() => load(true)}
      disabled={refreshing}
      class="rounded-full border border-white/10 bg-white/5 px-3 py-1.5 text-xs font-medium text-zinc-200 transition hover:bg-white/10 disabled:opacity-50"
    >
      {refreshing ? 'Refreshing…' : 'Refresh now'}
    </button>
  </div>

  {#if error}
    <div class="mt-4 rounded-xl border border-rose-400/20 bg-rose-400/10 px-3 py-2 text-xs text-rose-200">{error}</div>
  {/if}
  {#if actionError}
    <div class="mt-3 rounded-xl border border-rose-400/20 bg-rose-400/10 px-3 py-2 text-xs text-rose-200">{actionError}</div>
  {/if}
  {#if actionNotice}
    <div class="mt-3 rounded-xl border border-sky-400/20 bg-sky-400/10 px-3 py-2 text-xs text-sky-200">{actionNotice}</div>
  {/if}

  {#if data?.active_job}
    <div class="mt-4 flex flex-wrap items-center justify-between gap-3 rounded-xl border border-sky-400/20 bg-sky-400/8 px-4 py-3">
      <div class="min-w-0">
        <p class="text-xs font-medium text-sky-200">{data.active_job.label}</p>
        <p class="mt-0.5 text-[11px] text-zinc-400">Started {formatTime(data.active_job.started_at)} · running for {elapsed(data.active_job)}</p>
      </div>
      <span class="inline-flex items-center gap-2 text-[11px] text-sky-200">
        <span class="h-2 w-2 animate-pulse rounded-full bg-sky-400"></span>
        working on cl4nk…
      </span>
    </div>
  {/if}

  {#if loading && !data}
    <div class="mt-5 h-40 animate-pulse rounded-xl bg-white/5"></div>
  {:else if st}
    <div class="mt-5 grid gap-4 lg:grid-cols-2">
      <article class="rounded-xl border border-white/6 bg-black/20 p-4">
        <div class="flex items-start justify-between gap-2">
          <div>
            <h3 class="text-xs font-semibold uppercase tracking-[0.14em] text-zinc-500">Host PC</h3>
            <p class="mt-1 text-sm font-medium text-white">
              {st.host?.active?.length ? st.host.active.join(' + ') : 'no host active'}
            </p>
          </div>
          <span class={`rounded-full border px-2 py-0.5 text-[10px] font-medium ${st.host?.ok ? 'border-emerald-400/20 bg-emerald-400/10 text-emerald-300' : 'border-rose-400/25 bg-rose-400/10 text-rose-300'}`}>
            {st.host?.ok ? 'host-status ok' : 'host-status failed'}
          </span>
        </div>
        {#if st.host?.error}
          <p class="mt-2 text-xs text-rose-300">{st.host.error}</p>
        {:else}
          <div class="mt-3 flex flex-wrap gap-1.5">
            {#each Object.entries(st.host?.services ?? {}) as [name, state]}
              <span class="inline-flex items-center gap-1.5 rounded-full border border-white/10 bg-white/[0.03] px-2.5 py-1 text-[11px] text-zinc-300">
                <span class={`h-1.5 w-1.5 rounded-full ${state === 'Running' ? 'bg-emerald-400' : 'bg-zinc-600'}`}></span>
                {name}: {state}
              </span>
            {/each}
          </div>
          <dl class="mt-4 grid grid-cols-2 gap-2 text-[11px]">
            <div class="rounded-lg bg-white/[0.03] px-2.5 py-2">
              <dt class="text-zinc-500">Game process</dt>
              <dd class="mt-0.5 font-medium text-zinc-200">{(st.host.game_pids ?? []).length ? `PID ${(st.host.game_pids ?? []).join(', ')}` : 'not running'}</dd>
            </div>
            <div class="rounded-lg bg-white/[0.03] px-2.5 py-2">
              <dt class="text-zinc-500">Steam2 / main Steam</dt>
              <dd class="mt-0.5 font-medium text-zinc-200">{(st.host.steam2_pids ?? []).length ? 'Steam2 running' : 'Steam2 idle'} · {(st.host.main_steam_processes ?? []).length ? 'MAIN STEAM!' : 'main Steam clean'}</dd>
            </div>
            <div class="rounded-lg bg-white/[0.03] px-2.5 py-2">
              <dt class="text-zinc-500">Active session</dt>
              <dd class="mt-0.5 font-medium text-zinc-200">{st.host_api?.session?.appName || (st.host_api?.session?.running ? 'active (no app)' : 'idle')}</dd>
            </div>
            <div class="rounded-lg bg-white/[0.03] px-2.5 py-2">
              <dt class="text-zinc-500">Listening ports</dt>
              <dd class="mt-0.5 font-mono text-[10px] text-zinc-300">{(st.host.listening ?? []).join(', ') || '—'}</dd>
            </div>
          </dl>
          {#if st.host_api?.error}
            <p class="mt-3 text-[11px] text-amber-200">Host API: {st.host_api.error}</p>
          {:else if st.host_api?.host}
            <div class="mt-4 border-t border-white/8 pt-3">
              <p class="text-[11px] text-zinc-500">Apps exposed by {st.host_api.host}: <span class="text-zinc-300">{(st.host_api.apps ?? []).join(', ') || '—'}</span></p>
              <div class="mt-2 space-y-1.5">
                {#each st.host_api.clients ?? [] as client}
                  <div class="flex flex-wrap items-center justify-between gap-2 text-[11px]">
                    <span class="text-zinc-300">{client.name}</span>
                    <span class="flex flex-wrap items-center gap-1.5">
                      <span class={`rounded-full px-2 py-0.5 text-[10px] ${client.can_launch ? 'bg-emerald-400/10 text-emerald-300' : 'bg-amber-300/10 text-amber-200'}`}>{client.can_launch ? 'can launch' : 'view only'}</span>
                      {#if client.connected}<span class="rounded-full bg-sky-400/10 px-2 py-0.5 text-[10px] text-sky-300">connected</span>{/if}
                    </span>
                  </div>
                {/each}
              </div>
            </div>
          {/if}
        {/if}
      </article>

      <article class="rounded-xl border border-white/6 bg-black/20 p-4">
        <div class="flex items-start justify-between gap-2">
          <div>
            <h3 class="text-xs font-semibold uppercase tracking-[0.14em] text-zinc-500">towerd · worker VM</h3>
            <p class="mt-1 text-sm font-medium text-white">{st.towerd?.busy ? 'busy' : 'idle'} · VM {st.towerd?.vm_state ?? '—'}</p>
          </div>
          <span class={`rounded-full border px-2 py-0.5 text-[10px] font-medium ${st.towerd?.ok ? 'border-emerald-400/20 bg-emerald-400/10 text-emerald-300' : 'border-rose-400/25 bg-rose-400/10 text-rose-300'}`}>
            {st.towerd?.ok ? `towerd ${String(st.towerd?.version ?? '').slice(0, 7)}` : 'towerd unreachable'}
          </span>
        </div>
        {#if st.towerd?.error}
          <p class="mt-2 text-xs text-rose-300">{st.towerd.error}</p>
        {:else}
          <p class="mt-2 text-[11px] text-zinc-400">reason: {st.towerd?.reason || '—'} · force: {st.towerd?.force_mode || '—'}</p>
          {#each st.towerd?.gpus ?? [] as gpu}
            <div class="mt-3 grid grid-cols-4 gap-2 text-[11px]">
              <div class="rounded-lg bg-white/[0.03] px-2.5 py-2">
                <p class="text-zinc-500">GPU</p>
                <p class="mt-0.5 font-semibold text-white">{gpu.util_gpu ?? 0}%</p>
              </div>
              <div class="rounded-lg bg-white/[0.03] px-2.5 py-2">
                <p class="text-zinc-500">Temp</p>
                <p class="mt-0.5 font-semibold text-white">{gpu.temp_c ?? '—'}°C</p>
              </div>
              <div class="rounded-lg bg-white/[0.03] px-2.5 py-2">
                <p class="text-zinc-500">Power</p>
                <p class="mt-0.5 font-semibold text-white">{gpu.power_w ?? '—'} W</p>
              </div>
              <div class="rounded-lg bg-white/[0.03] px-2.5 py-2">
                <p class="text-zinc-500">VRAM</p>
                <p class="mt-0.5 font-semibold text-white">{gpu.mem_used_mb ?? 0}/{gpu.mem_total_mb ?? 0} MB</p>
              </div>
            </div>
            <p class="mt-1.5 text-[11px] text-zinc-500">{gpu.name ?? 'GPU'}</p>
          {/each}
          <div class="mt-3 flex flex-wrap gap-1.5 text-[10px]">
            <span class={`rounded-full border px-2 py-0.5 ${activeProcess(st.towerd?.processes, 'g1r') ? 'border-emerald-400/20 bg-emerald-400/10 text-emerald-300' : 'border-white/10 bg-white/[0.03] text-zinc-500'}`}>G1R process</span>
            <span class={`rounded-full border px-2 py-0.5 ${activeProcess(st.towerd?.processes, 'steam.exe') ? 'border-emerald-400/20 bg-emerald-400/10 text-emerald-300' : 'border-white/10 bg-white/[0.03] text-zinc-500'}`}>steam.exe</span>
            <span class={`rounded-full border px-2 py-0.5 ${st.towerd?.apollo_stream ? 'border-sky-400/25 bg-sky-400/10 text-sky-300' : 'border-white/10 bg-white/[0.03] text-zinc-500'}`}>Apollo stream</span>
          </div>
        {/if}
      </article>

      <article class="rounded-xl border border-white/6 bg-black/20 p-4">
        <div class="flex items-start justify-between gap-2">
          <div>
            <h3 class="text-xs font-semibold uppercase tracking-[0.14em] text-zinc-500">Android TV</h3>
            <p class="mt-1 text-sm font-medium text-white">{st.tv?.ok ? 'connected over ADB' : 'ADB offline'}</p>
          </div>
          <span class={`rounded-full border px-2 py-0.5 text-[10px] font-medium ${st.tv?.ok ? 'border-emerald-400/20 bg-emerald-400/10 text-emerald-300' : 'border-rose-400/25 bg-rose-400/10 text-rose-300'}`}>
            {st.tv?.adb_target ?? '192.168.1.134:5555'}
          </span>
        </div>
        {#if st.tv?.error}
          <p class="mt-2 text-xs text-rose-300">{st.tv.error}</p>
        {:else}
          <dl class="mt-3 grid grid-cols-2 gap-2 text-[11px]">
            <div class="rounded-lg bg-white/[0.03] px-2.5 py-2">
              <dt class="text-zinc-500">WireGuard</dt>
              <dd class="mt-0.5 font-medium text-zinc-200">{st.tv?.wireguard?.tun_ip || 'no tun'} · route {st.tv?.wireguard?.route ? 'ok' : 'missing'}</dd>
            </div>
            <div class="rounded-lg bg-white/[0.03] px-2.5 py-2">
              <dt class="text-zinc-500">Ping to host</dt>
              <dd class="mt-0.5 font-medium text-zinc-200">{st.tv?.ping?.avg_ms != null ? `${st.tv.ping.avg_ms} ms avg · ${st.tv.ping.mdev_ms ?? 0} mdev · ${st.tv.ping.loss_pct ?? 0}% loss` : '—'}</dd>
            </div>
            <div class="rounded-lg bg-white/[0.03] px-2.5 py-2">
              <dt class="text-zinc-500">Current app</dt>
              <dd class="mt-0.5 truncate font-medium text-zinc-200">{st.tv?.focus?.package || '—'}</dd>
            </div>
            <div class="rounded-lg bg-white/[0.03] px-2.5 py-2">
              <dt class="text-zinc-500">Clients</dt>
              <dd class="mt-0.5 flex flex-wrap gap-1">
                {#each st.tv?.clients ?? [] as client}
                  <span class={`rounded-full px-2 py-0.5 text-[10px] ${client.installed ? 'bg-emerald-400/10 text-emerald-300' : 'bg-rose-400/10 text-rose-300'}`}>{client.label} {client.version ?? ''}</span>
                {/each}
              </dd>
            </div>
          </dl>
        {/if}
      </article>

      <article class="rounded-xl border border-white/6 bg-black/20 p-4">
        <h3 class="text-xs font-semibold uppercase tracking-[0.14em] text-zinc-500">Latest results</h3>
        {#if st.results?.error}
          <p class="mt-2 text-xs text-rose-300">{st.results.error}</p>
        {:else}
          <div class="mt-3 overflow-x-auto">
            <table class="w-full min-w-[560px] text-left text-[11px]">
              <thead class="text-zinc-500">
                <tr>
                  <th class="pb-2 font-medium">Cell</th>
                  <th class="pb-2 font-medium">Status</th>
                  <th class="pb-2 font-medium">FPS avg</th>
                  <th class="pb-2 font-medium">1% low</th>
                  <th class="pb-2 font-medium">p95</th>
                  <th class="pb-2 font-medium">Ping</th>
                  <th class="pb-2 font-medium">Session</th>
                </tr>
              </thead>
              <tbody class="divide-y divide-white/5">
                {#each (st.results?.runs ?? []).slice(0, 12) as run}
                  <tr>
                    <td class="py-1.5 pr-2 text-zinc-200">{resultLabel(run)}</td>
                    <td class="py-1.5 pr-2">
                      <span class={`rounded-full px-1.5 py-0.5 text-[10px] ${run.ok ? 'bg-emerald-400/10 text-emerald-300' : 'bg-rose-400/10 text-rose-300'}`}>{run.ok ? 'ok' : 'failed'}</span>
                    </td>
                    <td class="py-1.5 pr-2 tabular-nums text-zinc-200">{run.fps_avg != null ? Number(run.fps_avg).toFixed(2) : '—'}</td>
                    <td class="py-1.5 pr-2 tabular-nums text-zinc-200">{run.fps_1pct_low != null ? Number(run.fps_1pct_low).toFixed(2) : '—'}</td>
                    <td class="py-1.5 pr-2 tabular-nums text-zinc-300">{run.p95_ms != null ? `${Number(run.p95_ms).toFixed(1)} ms` : '—'}</td>
                    <td class="py-1.5 pr-2 tabular-nums text-zinc-300">{run.ping_avg_ms != null ? `${Number(run.ping_avg_ms).toFixed(1)} ms` : '—'}</td>
                    <td class="py-1.5 text-zinc-400">{sessionLabel(run)}</td>
                  </tr>
                  {#if !run.ok && run.error}
                    <tr>
                      <td colspan="7" class="pb-2 text-[10px] text-rose-300">{run.error}</td>
                    </tr>
                  {/if}
                {/each}
                {#if (st.results?.runs ?? []).length === 0}
                  <tr><td colspan="7" class="py-3 text-zinc-500">No runs yet.</td></tr>
                {/if}
              </tbody>
            </table>
          </div>
          {#if st.results?.summary?.markdown}
            <details class="mt-3 rounded-lg border border-white/8 bg-black/20 p-3">
              <summary class="cursor-pointer text-[11px] font-medium text-zinc-300">Latest matrix report · {st.results.summary.path}</summary>
              <div class="markdown mt-3 max-h-96 overflow-y-auto text-xs">{@html summaryMarkdown()}</div>
            </details>
          {/if}
        {/if}
      </article>
    </div>

    <div class="mt-5 grid gap-4 lg:grid-cols-2">
      <article class="rounded-xl border border-white/6 bg-black/20 p-4">
        <h3 class="text-xs font-semibold uppercase tracking-[0.14em] text-zinc-500">Quick actions</h3>
        <div class="mt-3 flex flex-wrap gap-2">
          <button onclick={() => startJob('preflight')} disabled={!!data.active_job} class="rounded-full border border-white/10 bg-white/5 px-3.5 py-2 text-xs font-medium text-zinc-100 transition hover:bg-white/10 disabled:opacity-40">Preflight checks</button>
          <button onclick={() => startJob('tv_ensure')} disabled={!!data.active_job} class="rounded-full border border-white/10 bg-white/5 px-3.5 py-2 text-xs font-medium text-zinc-100 transition hover:bg-white/10 disabled:opacity-40">Ensure TV + WireGuard</button>
          <button onclick={() => startJob('tv_network')} disabled={!!data.active_job} class="rounded-full border border-white/10 bg-white/5 px-3.5 py-2 text-xs font-medium text-zinc-100 transition hover:bg-white/10 disabled:opacity-40">TV network test</button>
          <button onclick={() => startJob('cleanup')} disabled={!!data.active_job} class="rounded-full border border-rose-400/25 bg-rose-400/10 px-3.5 py-2 text-xs font-medium text-rose-200 transition hover:bg-rose-400/15 disabled:opacity-40">Stop clients + cleanup saves</button>
        </div>
        <div class="mt-4 border-t border-white/8 pt-3">
          <h3 class="text-xs font-semibold uppercase tracking-[0.14em] text-zinc-500">Hosts</h3>
          <div class="mt-2 space-y-2">
            {#each ['vibepollo', 'rubylight'] as host}
              <div class="flex flex-wrap items-center justify-between gap-2 rounded-lg bg-white/[0.03] px-3 py-2">
                <span class="text-xs font-medium text-zinc-200">{host === 'vibepollo' ? 'Vibepollo (Apollo)' : 'Rubylight'}</span>
                <div class="flex flex-wrap gap-1.5">
                  <button onclick={() => startJob('host_activate', { host })} disabled={!!data.active_job} class="rounded-full border border-white/10 bg-white/5 px-2.5 py-1 text-[11px] font-medium text-zinc-200 transition hover:bg-white/10 disabled:opacity-40">Activate</button>
                  <button onclick={() => startJob('host_configure', { host })} disabled={!!data.active_job} class="rounded-full border border-white/10 bg-white/5 px-2.5 py-1 text-[11px] font-medium text-zinc-200 transition hover:bg-white/10 disabled:opacity-40">Configure lab</button>
                </div>
              </div>
            {/each}
          </div>
          <div class="mt-2 flex flex-wrap gap-2">
            <button onclick={() => startJob('host_backup', { label: 'mobile' })} disabled={!!data.active_job} class="rounded-full border border-white/10 bg-white/5 px-3 py-1.5 text-[11px] font-medium text-zinc-200 transition hover:bg-white/10 disabled:opacity-40">Backup both hosts</button>
            <button onclick={() => startJob('restore_hosts')} disabled={!!data.active_job} class="rounded-full border border-amber-300/25 bg-amber-300/10 px-3 py-1.5 text-[11px] font-medium text-amber-200 transition hover:bg-amber-300/15 disabled:opacity-40">Restore normal host apps</button>
          </div>
        </div>
      </article>

      <article class="rounded-xl border border-white/6 bg-black/20 p-4">
        <h3 class="text-xs font-semibold uppercase tracking-[0.14em] text-zinc-500">Pairing</h3>
        <div class="mt-3 grid grid-cols-2 gap-2">
          <label class="text-[11px] text-zinc-400">
            Host
            <select bind:value={pairHost} class="mt-1 w-full rounded-lg border border-white/10 bg-zinc-950 px-2.5 py-2 text-xs text-zinc-100">
              <option value="vibepollo">Vibepollo</option>
              <option value="rubylight">Rubylight</option>
            </select>
          </label>
          <label class="text-[11px] text-zinc-400">
            Client
            <select bind:value={pairClient} class="mt-1 w-full rounded-lg border border-white/10 bg-zinc-950 px-2.5 py-2 text-xs text-zinc-100">
              <option value="moonlight">Moonlight</option>
              <option value="artemis">Artemis</option>
              <option value="nightjar">Nightjar</option>
            </select>
          </label>
        </div>
        <button onclick={() => startJob('pair', { host: pairHost, client: pairClient })} disabled={!!data.active_job} class="mt-3 w-full rounded-lg bg-white px-3 py-2 text-xs font-semibold text-zinc-950 transition hover:bg-zinc-200 disabled:opacity-40">
          Pair / repair launch permission
        </button>
        <p class="mt-2 text-[11px] leading-4 text-zinc-500">Uses the TV UI to read the PIN, pairs with the active host profile and grants launch + input permissions.</p>

        <div class="mt-4 border-t border-white/8 pt-3">
          <h3 class="text-xs font-semibold uppercase tracking-[0.14em] text-zinc-500">Single stream cell</h3>
          <div class="mt-2 grid grid-cols-2 gap-2">
            <label class="text-[11px] text-zinc-400">
              Host
              <select bind:value={streamHost} class="mt-1 w-full rounded-lg border border-white/10 bg-zinc-950 px-2.5 py-2 text-xs text-zinc-100">
                <option value="vibepollo">Vibepollo</option>
                <option value="rubylight">Rubylight</option>
              </select>
            </label>
            <label class="text-[11px] text-zinc-400">
              Client
              <select bind:value={streamClient} class="mt-1 w-full rounded-lg border border-white/10 bg-zinc-950 px-2.5 py-2 text-xs text-zinc-100">
                <option value="moonlight">Moonlight</option>
                <option value="artemis">Artemis</option>
                <option value="nightjar">Nightjar</option>
              </select>
            </label>
            <label class="text-[11px] text-zinc-400">
              Rep
              <input type="number" min="0" max="20" bind:value={streamRep} class="mt-1 w-full rounded-lg border border-white/10 bg-zinc-950 px-2.5 py-2 text-xs text-zinc-100" />
            </label>
            <label class="text-[11px] text-zinc-400">
              Duration (s)
              <input type="number" min="5" max="600" bind:value={streamDuration} class="mt-1 w-full rounded-lg border border-white/10 bg-zinc-950 px-2.5 py-2 text-xs text-zinc-100" />
            </label>
            <label class="text-[11px] text-zinc-400">
              Warmup (s)
              <input type="number" min="0" max="120" bind:value={streamWarmup} class="mt-1 w-full rounded-lg border border-white/10 bg-zinc-950 px-2.5 py-2 text-xs text-zinc-100" />
            </label>
            <label class="text-[11px] text-zinc-400">
              PresentMon (s)
              <input type="number" min="3" max="600" bind:value={streamPresentmon} class="mt-1 w-full rounded-lg border border-white/10 bg-zinc-950 px-2.5 py-2 text-xs text-zinc-100" />
            </label>
          </div>
          <label class="mt-2 flex items-center gap-2 text-[11px] text-zinc-400">
            <input type="checkbox" bind:checked={streamKeepBusy} class="h-4 w-4 rounded border-white/20 bg-zinc-950" />
            Keep host busy after run (skips VM save; release with cleanup)
          </label>
          <button onclick={runStream} disabled={!!data.active_job} class="mt-3 w-full rounded-lg border border-white/10 bg-white/10 px-3 py-2 text-xs font-semibold text-white transition hover:bg-white/15 disabled:opacity-40">
            Run single stream cell
          </button>
        </div>
      </article>
    </div>

    <article class="mt-4 rounded-xl border border-white/6 bg-black/20 p-4">
      <h3 class="text-xs font-semibold uppercase tracking-[0.14em] text-zinc-500">Full streaming benchmark matrix</h3>
      <p class="mt-1 text-[11px] leading-4 text-zinc-500">Runs rotated host × client cells, snapshots/restores Gothic saves and normal host apps after the matrix, and notifies via Web Push when finished.</p>
      <div class="mt-3 grid gap-3 sm:grid-cols-2 lg:grid-cols-4">
        <div>
          <p class="text-[11px] text-zinc-400">Hosts</p>
          <div class="mt-1 flex flex-wrap gap-2">
            {#each ['vibepollo', 'rubylight'] as host}
              <label class="flex items-center gap-1.5 rounded-lg bg-white/[0.03] px-2.5 py-2 text-[11px] text-zinc-300">
                <input type="checkbox" checked={matrixHosts.includes(host)} onchange={() => (matrixHosts = toggleList(matrixHosts, host))} class="h-4 w-4 rounded border-white/20 bg-zinc-950" />
                {host}
              </label>
            {/each}
          </div>
        </div>
        <div>
          <p class="text-[11px] text-zinc-400">Clients</p>
          <div class="mt-1 flex flex-wrap gap-2">
            {#each ['moonlight', 'artemis', 'nightjar'] as client}
              <label class="flex items-center gap-1.5 rounded-lg bg-white/[0.03] px-2.5 py-2 text-[11px] text-zinc-300">
                <input type="checkbox" checked={matrixClients.includes(client)} onchange={() => (matrixClients = toggleList(matrixClients, client))} class="h-4 w-4 rounded border-white/20 bg-zinc-950" />
                {client}
              </label>
            {/each}
          </div>
        </div>
        <div class="grid grid-cols-2 gap-2">
          <label class="text-[11px] text-zinc-400">
            Reps
            <input type="number" min="1" max="5" bind:value={matrixReps} class="mt-1 w-full rounded-lg border border-white/10 bg-zinc-950 px-2.5 py-2 text-xs text-zinc-100" />
          </label>
          <label class="text-[11px] text-zinc-400">
            Duration (s)
            <input type="number" min="5" max="600" bind:value={matrixDuration} class="mt-1 w-full rounded-lg border border-white/10 bg-zinc-950 px-2.5 py-2 text-xs text-zinc-100" />
          </label>
          <label class="text-[11px] text-zinc-400">
            Warmup (s)
            <input type="number" min="0" max="120" bind:value={matrixWarmup} class="mt-1 w-full rounded-lg border border-white/10 bg-zinc-950 px-2.5 py-2 text-xs text-zinc-100" />
          </label>
          <label class="text-[11px] text-zinc-400">
            PresentMon (s)
            <input type="number" min="3" max="600" bind:value={matrixPresentmon} class="mt-1 w-full rounded-lg border border-white/10 bg-zinc-950 px-2.5 py-2 text-xs text-zinc-100" />
          </label>
        </div>
        <div class="flex flex-col justify-between gap-2">
          <label class="flex items-center gap-2 text-[11px] text-zinc-400">
            <input type="checkbox" bind:checked={matrixStopOnError} class="h-4 w-4 rounded border-white/20 bg-zinc-950" />
            Stop matrix on first failed cell
          </label>
          <button onclick={runMatrix} disabled={!!data.active_job} class="w-full rounded-lg bg-fuchsia-500 px-3 py-2.5 text-xs font-semibold text-white transition hover:bg-fuchsia-400 disabled:opacity-40">
            Start full matrix
          </button>
        </div>
      </div>
      <p class="mt-2 text-[11px] text-zinc-500">Selected: {matrixHosts.length} host(s) × {matrixClients.length} client(s) × {matrixReps} rep(s) = {matrixHosts.length * matrixClients.length * Number(matrixReps)} cells.</p>
    </article>

    <article class="mt-4 rounded-xl border border-white/6 bg-black/20 p-4">
      <div class="flex flex-wrap items-center justify-between gap-2">
        <h3 class="text-xs font-semibold uppercase tracking-[0.14em] text-zinc-500">Job history</h3>
        <span class="text-[11px] text-zinc-600">last {data.jobs.length} job{data.jobs.length === 1 ? '' : 's'}</span>
      </div>
      {#if data.jobs.length === 0}
        <p class="mt-3 text-xs text-zinc-500">No gaming jobs yet.</p>
      {:else}
        <div class="mt-3 space-y-2">
          {#each data.jobs.slice(0, 10) as job (job.id)}
            <div class="rounded-lg border border-white/6 bg-black/20">
              <button onclick={() => openJob(job.id)} class="flex w-full flex-wrap items-center justify-between gap-2 px-3 py-2.5 text-left">
                <span class="min-w-0">
                  <span class="block truncate text-xs font-medium text-zinc-200">{job.label}</span>
                  <span class="mt-0.5 block text-[10px] text-zinc-500">{formatTime(job.created_at)} · {elapsed(job)}</span>
                </span>
                <span class={`rounded-full border px-2 py-0.5 text-[10px] font-medium ${statusTone(job.status)}`}>{job.status}</span>
              </button>
              {#if expandedJob === job.id}
                <div class="border-t border-white/8 px-3 py-3">
                  {#if selectedJob(job).error}
                    <p class="mb-2 text-[11px] text-rose-300">{selectedJob(job).error}</p>
                  {/if}
                  <pre class="max-h-80 overflow-auto whitespace-pre-wrap break-words rounded-lg bg-black/40 p-3 text-[10px] leading-4 text-zinc-300">{jobOutput(selectedJob(job))}</pre>
                </div>
              {/if}
            </div>
          {/each}
        </div>
      {/if}
    </article>
  {/if}
</section>
