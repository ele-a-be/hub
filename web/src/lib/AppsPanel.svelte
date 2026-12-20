<script lang="ts">
  import { onMount } from 'svelte';

  type Revision = {
    image: string;
    ref?: string;
    sha?: string;
    deployed_at: string;
  };

  type App = {
    repo: string;
    name: string;
    host: string;
    url: string;
    status: string;
    health?: string;
    health_error?: string;
    sha?: string;
    ref?: string;
    image: string;
    port: number;
    revision_count: number;
    revisions?: Revision[];
    previous?: Revision;
    preview_count: number;
    deployed_at: string;
    updated_at: string;
  };

  let apps = $state<App[]>([]);
  let loading = $state(true);
  let error = $state('');

  async function load() {
    try {
      const response = await fetch('/api/apps');
      const body = await response.json().catch(() => ({}));
      if (!response.ok) throw new Error((body as { error?: string }).error || `HTTP ${response.status}`);
      apps = (body as { apps?: App[] }).apps ?? [];
      error = '';
    } catch (err) {
      error = err instanceof Error ? err.message : 'Unable to load apps';
    } finally {
      loading = false;
    }
  }

  function revisionLabel(revision?: Revision) {
    if (!revision) return '';
    if (revision.sha) return revision.sha.slice(0, 7);
    return revision.image.split(':').pop() || revision.image;
  }

  function currentRevision(app: App) {
    if (app.sha) return app.sha.slice(0, 7);
    return app.image.split(':').pop() || app.image;
  }

  function formatTime(iso: string) {
    const date = new Date(iso);
    if (Number.isNaN(date.getTime())) return '';
    return date.toLocaleString([], { day: '2-digit', month: 'short', hour: '2-digit', minute: '2-digit' });
  }

  function healthTone(app: App) {
    if (app.health === 'healthy') return 'border-emerald-400/20 bg-emerald-400/10 text-emerald-300';
    if (app.health === 'unhealthy' || app.status === 'failed') return 'border-rose-400/25 bg-rose-400/10 text-rose-300';
    return 'border-amber-300/20 bg-amber-300/10 text-amber-200';
  }

  function healthLabel(app: App) {
    if (app.status === 'failed') return 'deploy failed';
    return app.health || 'checking';
  }

  onMount(() => {
    load();
    const timer = setInterval(load, 10000);
    return () => clearInterval(timer);
  });
</script>

<section id="apps" class="rounded-2xl border border-white/8 bg-white/[0.03] p-5">
  <div class="flex flex-wrap items-start justify-between gap-3">
    <div>
      <div class="flex flex-wrap items-center gap-2">
        <h2 class="text-sm font-medium text-white">Apps</h2>
        <span class="rounded-full border border-violet-400/20 bg-violet-400/10 px-2.5 py-0.5 text-[11px] font-medium text-violet-300">production registry</span>
        <span class="text-[11px] text-zinc-500">{apps.length} app{apps.length === 1 ? '' : 's'}</span>
      </div>
      <p class="mt-1 text-xs leading-5 text-zinc-500">
        One card per production app deployed through the Hub: live URL, health, current revision, preview count and rollback target.
      </p>
    </div>
  </div>

  {#if error}
    <div class="mt-4 rounded-xl border border-rose-400/20 bg-rose-400/10 px-3 py-2 text-xs text-rose-200">{error}</div>
  {/if}

  <div class="mt-5">
    {#if loading}
      <div class="grid gap-3 sm:grid-cols-2">
        {#each Array(2) as _}
          <div class="h-36 animate-pulse rounded-xl bg-white/5"></div>
        {/each}
      </div>
    {:else if apps.length === 0}
      <div class="rounded-xl border border-dashed border-white/10 bg-black/10 px-4 py-10 text-center">
        <p class="text-xs font-medium text-zinc-300">No production apps yet.</p>
        <p class="mt-1 text-[11px] text-zinc-500">Create one with <code class="text-zinc-400">scripts/new-app.sh &lt;slug&gt;</code> or deploy from a workflow calling the production API.</p>
      </div>
    {:else}
      <div class="grid gap-3 md:grid-cols-2 xl:grid-cols-3">
        {#each apps as app (app.repo)}
          <article class="flex flex-col rounded-xl border border-white/6 bg-black/20 p-4">
            <div class="flex items-start justify-between gap-2">
              <div class="min-w-0">
                <p class="truncate text-sm font-semibold text-white">{app.name}</p>
                <p class="truncate font-mono text-[10px] text-zinc-600">{app.repo}</p>
              </div>
              <span class={`inline-flex shrink-0 items-center gap-1 rounded-full border px-2 py-0.5 text-[10px] font-medium ${healthTone(app)}`}>
                <span class={`h-1.5 w-1.5 rounded-full ${app.health === 'healthy' ? 'bg-emerald-400' : app.health === 'unhealthy' || app.status === 'failed' ? 'bg-rose-400' : 'bg-amber-300'}`}></span>
                {healthLabel(app)}
              </span>
            </div>

            <p class="mt-2 truncate font-mono text-[11px] text-zinc-400">{app.host}</p>

            <dl class="mt-3 grid grid-cols-2 gap-x-3 gap-y-2 border-t border-white/6 pt-3 text-[11px]">
              <div>
                <dt class="text-zinc-600">Revision</dt>
                <dd class="mt-0.5 truncate font-mono text-zinc-300">{currentRevision(app)}{app.ref ? ` · ${app.ref}` : ''}</dd>
              </div>
              <div>
                <dt class="text-zinc-600">History</dt>
                <dd class="mt-0.5 text-zinc-300">{app.revision_count} revision{app.revision_count === 1 ? '' : 's'}</dd>
              </div>
              <div>
                <dt class="text-zinc-600">Previews</dt>
                <dd class="mt-0.5 text-zinc-300">{app.preview_count}</dd>
              </div>
              <div>
                <dt class="text-zinc-600">Port</dt>
                <dd class="mt-0.5 font-mono text-zinc-300">{app.port}</dd>
              </div>
            </dl>

            {#if app.previous}
              <p class="mt-3 text-[10px] text-zinc-500">
                Rollback target: <span class="font-mono text-amber-200/80">{revisionLabel(app.previous)}</span>
              </p>
            {/if}
            {#if app.health_error}
              <p class="mt-2 rounded-lg border border-rose-400/20 bg-rose-400/10 px-2.5 py-1.5 text-[10px] leading-4 text-rose-200">{app.health_error}</p>
            {/if}

            <div class="mt-4 flex items-center justify-between gap-2 border-t border-white/6 pt-3">
              {#if app.status === 'running'}
                <a
                  href={app.url}
                  target="_blank"
                  rel="noreferrer"
                  class="inline-flex items-center gap-1.5 rounded-full bg-white px-3 py-1.5 text-[11px] font-semibold text-zinc-950 transition hover:bg-zinc-200"
                >
                  Open app ↗
                </a>
              {:else}
                <span class="text-[11px] text-rose-300">{app.status}</span>
              {/if}
              <span class="text-[10px] text-zinc-600">{formatTime(app.deployed_at)}</span>
            </div>
          </article>
        {/each}
      </div>
    {/if}
  </div>
</section>
