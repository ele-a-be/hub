<script lang="ts">
  import { onMount } from 'svelte';

  type Revision = {
    image: string;
    ref?: string;
    sha?: string;
    deployed_at: string;
  };

  type Deployment = {
    id: string;
    repo: string;
    ref?: string;
    sha?: string;
    image: string;
    host: string;
    url: string;
    port: number;
    kind: string;
    preview_user?: string;
    preview_password?: string;
    status: string;
    error?: string;
    health?: string;
    health_error?: string;
    revisions?: Revision[];
    created_at: string;
  };

  type SystemRevision = {
    sha: string;
    url?: string;
    sha256?: string;
    deployed_at: string;
  };

  type SystemDeployment = {
    id: string;
    repo: string;
    target?: string;
    sha: string;
    status: string;
    phase?: string;
    error?: string;
    summary?: string;
    rollback_of?: string;
    revisions?: SystemRevision[];
    created_at: string;
    finished_at?: string;
  };

  let deployments = $state<Deployment[]>([]);
  let systemDeployments = $state<SystemDeployment[]>([]);
  let loading = $state(true);
  let error = $state('');
  let busyId = $state('');
  let busyRollbackId = $state('');

  async function getJSON<T>(url: string, init?: RequestInit): Promise<T> {
    const response = await fetch(url, init);
    const body = await response.json().catch(() => ({}));
    if (!response.ok) throw new Error((body as { error?: string }).error || `HTTP ${response.status}`);
    return body as T;
  }

  async function load() {
    try {
      const [data, systemData] = await Promise.all([
        getJSON<{ deployments: Deployment[] }>('/api/deployments'),
        getJSON<{ deployments: SystemDeployment[] }>('/api/system/deployments'),
      ]);
      deployments = data.deployments;
      systemDeployments = systemData.deployments ?? [];
      error = '';
    } catch (err) {
      error = err instanceof Error ? err.message : 'Unable to load deployments';
    } finally {
      loading = false;
    }
  }

  async function remove(id: string) {
    busyId = id;
    try {
      await getJSON(`/api/deployments/${id}`, { method: 'DELETE' });
      await load();
    } catch (err) {
      error = err instanceof Error ? err.message : 'Unable to delete deployment';
    } finally {
      busyId = '';
    }
  }

  async function rollback(id: string) {
    busyRollbackId = id;
    error = '';
    try {
      await getJSON(`/api/deployments/${id}/rollback`, { method: 'POST' });
      await load();
    } catch (err) {
      error = err instanceof Error ? err.message : 'Unable to roll back deployment';
    } finally {
      busyRollbackId = '';
    }
  }

  async function rollbackSystem(id: string) {
    busyRollbackId = id;
    error = '';
    try {
      await getJSON(`/api/system/deployments/${id}/rollback`, { method: 'POST' });
      await load();
    } catch (err) {
      error = err instanceof Error ? err.message : 'Unable to roll back system deployment';
    } finally {
      busyRollbackId = '';
    }
  }

  function systemPrevious(deployment: SystemDeployment): SystemRevision | null {
    if (!deployment.revisions || deployment.revisions.length === 0) return null;
    for (let i = deployment.revisions.length - 1; i >= 0; i--) {
      const revision = deployment.revisions[i];
      if (revision.sha && revision.sha !== deployment.sha) return revision;
    }
    return null;
  }

  function previousRevision(deployment: Deployment): Revision | null {
    if (deployment.kind !== 'production' || !deployment.revisions || deployment.revisions.length < 2) return null;
    for (let i = deployment.revisions.length - 2; i >= 0; i--) {
      const revision = deployment.revisions[i];
      if (revision.image && (revision.image !== deployment.image || (revision.sha ?? '') !== (deployment.sha ?? ''))) {
        return revision;
      }
    }
    return null;
  }

  function revisionLabel(revision: Revision) {
    if (revision.sha) return revision.sha.slice(0, 7);
    const tag = revision.image.split(':').pop();
    return tag || revision.image;
  }

  function formatTime(iso: string) {
    const date = new Date(iso);
    if (Number.isNaN(date.getTime())) return '';
    return date.toLocaleString([], { day: '2-digit', month: 'short', hour: '2-digit', minute: '2-digit' });
  }

  function tone(status: string) {
    if (status === 'running') return 'border-emerald-400/20 bg-emerald-400/10 text-emerald-300';
    if (status === 'failed') return 'border-rose-400/20 bg-rose-400/10 text-rose-300';
    return 'border-amber-300/20 bg-amber-300/10 text-amber-200';
  }

  onMount(() => {
    load();
    const timer = setInterval(load, 5000);
    return () => clearInterval(timer);
  });
</script>

<section id="deployments" class="rounded-2xl border border-white/8 bg-white/[0.03] p-5">
  <div class="flex flex-wrap items-start justify-between gap-3">
    <div>
      <div class="flex flex-wrap items-center gap-2">
        <h2 class="text-sm font-medium text-white">Previews &amp; deployments</h2>
        <span class="rounded-full border border-violet-400/20 bg-violet-400/10 px-2.5 py-0.5 text-[11px] font-medium text-violet-300">Public · previews basic auth</span>
      </div>
      <p class="mt-1 text-xs leading-5 text-zinc-500">
        Every push publishes an immutable container image and runs it on a local port. Previews live under preview.ele-a-be.com behind basic auth and expire automatically after 72 hours; main deploys to the app's production host under apps.ele-a-be.com with blue/green replacement and automatic rollback when the new healthcheck fails. Running production apps are probed every minute; unhealthy transitions and recoveries send Web Push and email alerts. Production keeps the last 10 revisions so you can roll back explicitly.
      </p>
    </div>
    <span class="text-[11px] text-zinc-600">{deployments.length} active record{deployments.length === 1 ? '' : 's'}</span>
  </div>

  {#if error}
    <div class="mt-4 rounded-xl border border-rose-400/20 bg-rose-400/10 px-3 py-2 text-xs text-rose-200">{error}</div>
  {/if}

  <div class="mt-5">
    {#if loading}
      <div class="h-24 animate-pulse rounded-xl bg-white/5"></div>
    {:else if deployments.length === 0}
      <div class="rounded-xl border border-dashed border-white/10 bg-black/10 px-4 py-10 text-center">
        <p class="text-xs font-medium text-zinc-300">No previews yet.</p>
        <p class="mt-1 text-[11px] text-zinc-500">Push to an app repo whose workflow calls <code class="text-zinc-400">POST https://deploy.ele-a-be.com/api/deployments/preview</code>.</p>
      </div>
    {:else}
      <div class="grid gap-3 lg:grid-cols-2">
        {#each deployments as deployment (deployment.id)}
          <article class="rounded-xl border border-white/6 bg-black/20 p-4">
            <div class="flex items-start justify-between gap-3">
              <div class="min-w-0">
                <div class="flex flex-wrap items-center gap-2">
                  <span class={`inline-flex items-center gap-1.5 rounded-full border px-2 py-0.5 text-[10px] font-medium ${tone(deployment.status)}`}>
                    <span class={`h-1.5 w-1.5 rounded-full ${deployment.status === 'running' ? 'bg-emerald-400' : deployment.status === 'failed' ? 'bg-rose-400' : 'bg-amber-300'}`}></span>
                    {deployment.status}
                  </span>
                  <span class={`rounded-full border px-2 py-0.5 text-[10px] font-medium ${deployment.kind === 'production' ? 'border-violet-400/25 bg-violet-400/10 text-violet-300' : 'border-white/10 bg-white/5 text-zinc-400'}`}>
                    {deployment.kind === 'production' ? 'production' : 'preview'}
                  </span>
                  {#if deployment.kind === 'production' && deployment.status === 'running'}
                    <span class={`inline-flex items-center gap-1 rounded-full border px-2 py-0.5 text-[10px] font-medium ${deployment.health === 'healthy' ? 'border-emerald-400/20 bg-emerald-400/10 text-emerald-300' : deployment.health === 'unhealthy' ? 'border-rose-400/25 bg-rose-400/10 text-rose-300' : 'border-white/10 bg-white/5 text-zinc-400'}`}>
                      <span class={`h-1.5 w-1.5 rounded-full ${deployment.health === 'healthy' ? 'bg-emerald-400' : deployment.health === 'unhealthy' ? 'bg-rose-400' : 'bg-zinc-500'}`}></span>
                      {deployment.health || 'checking'}
                    </span>
                  {/if}
                  <span class="font-mono text-[10px] text-zinc-600">{deployment.repo}{deployment.sha ? `@${deployment.sha.slice(0, 7)}` : ''}</span>
                </div>
                <p class="mt-2 truncate font-mono text-xs text-zinc-200">{deployment.host}</p>
              </div>
              <button
                onclick={() => remove(deployment.id)}
                disabled={busyId === deployment.id}
                class="shrink-0 rounded-full border border-white/10 bg-white/5 px-2.5 py-1 text-[10px] font-medium text-zinc-400 transition hover:bg-white/10 hover:text-rose-300 disabled:opacity-50"
              >
                {busyId === deployment.id ? 'Removing…' : 'Delete'}
              </button>
            </div>

            {#if deployment.error}
              <p class="mt-3 rounded-lg border border-rose-400/20 bg-rose-400/10 px-3 py-2 text-[11px] leading-5 text-rose-200">{deployment.error}</p>
            {/if}
            {#if deployment.kind === 'production' && deployment.health === 'unhealthy' && deployment.health_error}
              <p class="mt-3 rounded-lg border border-rose-400/20 bg-rose-400/10 px-3 py-2 text-[11px] leading-5 text-rose-200">{deployment.health_error}</p>
            {/if}

            {#if deployment.status === 'running'}
              <div class="mt-3 flex flex-wrap items-center gap-2">
                <a
                  href={deployment.url}
                  target="_blank"
                  rel="noreferrer"
                  class="inline-flex items-center gap-1.5 rounded-full bg-white px-3.5 py-1.5 text-[11px] font-semibold text-zinc-950 transition hover:bg-zinc-200"
                >
                  {deployment.kind === 'production' ? 'Open app ↗' : 'Open preview ↗'}
                </a>
                <span class="text-[10px] text-zinc-600">port {deployment.port} · {formatTime(deployment.created_at)}</span>
              </div>
              {#if deployment.kind === 'preview' && deployment.preview_password}
                <div class="mt-3 rounded-lg border border-white/6 bg-white/[0.02] px-3 py-2 font-mono text-[11px] text-zinc-400">
                  basic auth: <span class="text-zinc-200">{deployment.preview_user}</span> / <span class="text-zinc-200">{deployment.preview_password}</span>
                </div>
              {/if}
              {#if previousRevision(deployment)}
                <div class="mt-3 flex flex-wrap items-center gap-2">
                  <button
                    onclick={() => rollback(deployment.id)}
                    disabled={busyRollbackId === deployment.id}
                    class="rounded-full border border-amber-300/20 bg-amber-300/10 px-3 py-1.5 text-[11px] font-medium text-amber-200 transition hover:bg-amber-300/15 disabled:opacity-50"
                  >
                    {busyRollbackId === deployment.id ? 'Rolling back…' : `Rollback to ${revisionLabel(previousRevision(deployment)!)}`}
                  </button>
                  <span class="text-[10px] text-zinc-600">{deployment.revisions?.length ?? 0} revisions</span>
                </div>
              {/if}
            {/if}
            <p class="mt-2 truncate font-mono text-[10px] text-zinc-600">{deployment.image}</p>
          </article>
        {/each}
      </div>
    {/if}
  </div>

  <div class="mt-8 border-t border-white/6 pt-6">
    <div class="flex flex-wrap items-start justify-between gap-3">
      <div>
        <h3 class="text-sm font-medium text-white">System deployments</h3>
        <p class="mt-1 text-xs leading-5 text-zinc-500">
          Config-as-code deployments for <code class="text-zinc-400">gaming</code> (towerd apply/restore on r4tchet),
          <code class="text-zinc-400">towerd</code> (release self-update), <code class="text-zinc-400">hub</code>
          (verified binary self-update with health check) and <code class="text-zinc-400">nixos</code> (vps1,
          tower_worker and cl4nk rebuild via the deploy agent). Failures roll back automatically when a previous
          revision exists.
        </p>
      </div>
      <span class="text-[11px] text-zinc-600">{systemDeployments.length} recent</span>
    </div>
    {#if systemDeployments.length === 0}
      <div class="mt-4 rounded-xl border border-dashed border-white/10 bg-black/10 px-4 py-6 text-center">
        <p class="text-xs text-zinc-400">No system deployments yet.</p>
      </div>
    {:else}
      <div class="mt-4 grid gap-3 lg:grid-cols-2">
        {#each systemDeployments as deployment (deployment.id)}
          <article class="rounded-xl border border-white/6 bg-black/20 p-4">
            <div class="flex items-start justify-between gap-3">
              <div class="min-w-0">
                <div class="flex flex-wrap items-center gap-2">
                  <span class={`inline-flex items-center gap-1.5 rounded-full border px-2 py-0.5 text-[10px] font-medium ${tone(deployment.status)}`}>
                    <span class={`h-1.5 w-1.5 rounded-full ${deployment.status === 'running' ? 'bg-emerald-400' : deployment.status === 'failed' ? 'bg-rose-400' : 'bg-amber-300'}`}></span>
                    {deployment.status}
                  </span>
                  <span class="rounded-full border border-sky-400/20 bg-sky-400/10 px-2 py-0.5 text-[10px] font-medium text-sky-300">system</span>
                  {#if deployment.rollback_of}
                    <span class="rounded-full border border-amber-300/20 bg-amber-300/10 px-2 py-0.5 text-[10px] font-medium text-amber-200">rollback</span>
                  {/if}
                  <span class="font-mono text-[10px] text-zinc-500">{deployment.repo}@{deployment.sha.slice(0, 7)}{deployment.target ? ` · ${deployment.target}` : ''}</span>
                </div>
                {#if deployment.summary}
                  <p class="mt-2 text-[11px] leading-5 text-zinc-300">{deployment.summary}</p>
                {/if}
                {#if deployment.phase && deployment.status !== 'running'}
                  <p class="mt-1 text-[11px] text-zinc-500">{deployment.phase}</p>
                {/if}
              </div>
              <span class="shrink-0 text-[10px] text-zinc-600">{formatTime(deployment.created_at)}</span>
            </div>
            {#if deployment.error}
              <p class="mt-3 rounded-lg border border-rose-400/20 bg-rose-400/10 px-3 py-2 text-[11px] leading-5 text-rose-200">{deployment.error}</p>
            {/if}
            {#if (deployment.status === 'running' || deployment.status === 'failed') && systemPrevious(deployment)}
              <div class="mt-3 flex flex-wrap items-center gap-2">
                <button
                  onclick={() => rollbackSystem(deployment.id)}
                  disabled={busyRollbackId === deployment.id}
                  class="rounded-full border border-amber-300/20 bg-amber-300/10 px-3 py-1.5 text-[11px] font-medium text-amber-200 transition hover:bg-amber-300/15 disabled:opacity-50"
                >
                  {busyRollbackId === deployment.id ? 'Rolling back…' : `Rollback to ${systemPrevious(deployment)!.sha.slice(0, 7)}`}
                </button>
                <span class="text-[10px] text-zinc-600">{deployment.revisions?.length ?? 0} revisions</span>
              </div>
            {/if}
          </article>
        {/each}
      </div>
    {/if}
  </div>
</section>
