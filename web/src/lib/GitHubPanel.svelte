<script lang="ts">
  import { onMount } from 'svelte';

  type GitHubEvent = {
    id: string;
    event: string;
    repo?: string;
    action?: string;
    ref?: string;
    actor?: string;
    summary: string;
    received_at: string;
  };

  type GitHubStatus = {
    configured: boolean;
    name?: string;
    slug?: string;
    app_id?: number;
    html_url?: string;
    install_url?: string;
    webhook_url: string;
    manifest_url?: string;
  };

  let status = $state<GitHubStatus | null>(null);
  let events = $state<GitHubEvent[]>([]);
  let loading = $state(true);
  let error = $state('');
  let busy = $state(false);
  let notice = $state('');

  async function getJSON<T>(url: string, init?: RequestInit): Promise<T> {
    const response = await fetch(url, init);
    const body = await response.json().catch(() => ({}));
    if (!response.ok) throw new Error((body as { error?: string }).error || `HTTP ${response.status}`);
    return body as T;
  }

  async function load() {
    try {
      const data = await getJSON<{ status: GitHubStatus; events: GitHubEvent[] }>('/api/github/status');
      status = data.status;
      events = data.events ?? [];
      error = '';
    } catch (err) {
      error = err instanceof Error ? err.message : 'Unable to load GitHub App status';
    } finally {
      loading = false;
    }
  }

  async function createApp() {
    busy = true;
    error = '';
    try {
      const data = await getJSON<{ action_url: string; manifest: Record<string, unknown> }>('/api/github/app/manifest', {
        method: 'POST',
      });
      const form = document.createElement('form');
      form.method = 'POST';
      form.action = data.action_url;
      const input = document.createElement('input');
      input.type = 'hidden';
      input.name = 'manifest';
      input.value = JSON.stringify(data.manifest);
      form.appendChild(input);
      document.body.appendChild(form);
      form.submit();
    } catch (err) {
      error = err instanceof Error ? err.message : 'Unable to start GitHub App creation';
      busy = false;
    }
  }

  function formatTime(iso: string) {
    const date = new Date(iso);
    if (Number.isNaN(date.getTime())) return '';
    return date.toLocaleString([], { day: '2-digit', month: 'short', hour: '2-digit', minute: '2-digit' });
  }

  function eventTone(event: string) {
    if (event === 'pull_request') return 'border-violet-400/25 bg-violet-400/10 text-violet-300';
    if (event === 'workflow_run') return 'border-sky-400/20 bg-sky-400/10 text-sky-300';
    if (event === 'push') return 'border-emerald-400/20 bg-emerald-400/10 text-emerald-300';
    if (event.startsWith('installation')) return 'border-amber-300/20 bg-amber-300/10 text-amber-200';
    return 'border-white/10 bg-white/5 text-zinc-400';
  }

  onMount(() => {
    const param = new URLSearchParams(window.location.search).get('github_app');
    if (param === 'configured') {
      notice = 'GitHub App created and credentials stored. Install it on the repositories you want to connect.';
    } else if (param === 'error') {
      error = 'GitHub App creation failed. Check Hub logs and try again.';
    } else if (param === 'cancelled') {
      notice = 'GitHub App creation was cancelled.';
    }
    if (param) {
      window.history.replaceState({}, '', window.location.pathname);
    }
    load();
    const timer = setInterval(load, 15000);
    return () => clearInterval(timer);
  });
</script>

<section id="github" class="rounded-2xl border border-white/8 bg-white/[0.03] p-5">
  <div class="flex flex-wrap items-start justify-between gap-3">
    <div>
      <div class="flex flex-wrap items-center gap-2">
        <h2 class="text-sm font-medium text-white">GitHub App</h2>
        {#if status?.configured}
          <span class="inline-flex items-center gap-1.5 rounded-full border border-emerald-400/20 bg-emerald-400/10 px-2.5 py-0.5 text-[11px] font-medium text-emerald-300">
            <span class="h-1.5 w-1.5 rounded-full bg-emerald-400"></span>
            {status.slug || 'configured'}
          </span>
        {:else if !loading}
          <span class="rounded-full border border-white/10 bg-white/5 px-2.5 py-0.5 text-[11px] font-medium text-zinc-400">not configured</span>
        {/if}
        <span class="text-[11px] text-zinc-500">{events.length} event{events.length === 1 ? '' : 's'} recorded</span>
      </div>
      <p class="mt-1 text-xs leading-5 text-zinc-500">
        Manifest-created GitHub App with HMAC-SHA256 webhook verification for push, pull request, workflow run and installation events. Deploy authentication uses GitHub Actions OIDC; secrets stay on vps1.
      </p>
    </div>
  </div>

  {#if notice}
    <div class="mt-4 rounded-xl border border-emerald-400/20 bg-emerald-400/10 px-3 py-2 text-xs text-emerald-200">{notice}</div>
  {/if}
  {#if error}
    <div class="mt-4 rounded-xl border border-rose-400/20 bg-rose-400/10 px-3 py-2 text-xs text-rose-200">{error}</div>
  {/if}

  {#if loading}
    <div class="mt-5 h-28 animate-pulse rounded-xl bg-white/5"></div>
  {:else if status && !status.configured}
    <div class="mt-4 rounded-xl border border-dashed border-white/10 bg-black/10 p-4">
      <p class="text-xs leading-5 text-zinc-400">
        Create the app once in your GitHub account. GitHub redirects back to the Hub, credentials are written to <span class="font-mono text-zinc-300">/var/lib/hub/github-app.json</span> (mode 0600, never displayed), and you then choose which repositories to install it on.
      </p>
      <button
        onclick={createApp}
        disabled={busy}
        class="mt-4 inline-flex items-center gap-2 rounded-full bg-white px-4 py-2 text-xs font-semibold text-zinc-950 transition hover:bg-zinc-200 disabled:cursor-wait disabled:opacity-60"
      >
        {busy ? 'Opening GitHub…' : 'Create GitHub App'}
      </button>
      <p class="mt-3 font-mono text-[10px] text-zinc-600">webhook: {status.webhook_url}</p>
    </div>
  {:else if status}
    <div class="mt-4 grid gap-4 lg:grid-cols-5">
      <div class="rounded-xl border border-white/6 bg-black/20 p-4 lg:col-span-2">
        <p class="text-sm font-semibold text-white">{status.name}</p>
        <p class="mt-1 font-mono text-[11px] text-zinc-500">app id {status.app_id} · {status.slug}</p>
        <div class="mt-4 flex flex-wrap gap-2">
          {#if status.install_url}
            <a
              href={status.install_url}
              target="_blank"
              rel="noreferrer"
              class="inline-flex items-center gap-1.5 rounded-full bg-white px-3.5 py-1.5 text-[11px] font-semibold text-zinc-950 transition hover:bg-zinc-200"
            >
              Install / configure ↗
            </a>
          {/if}
          {#if status.html_url}
            <a
              href={status.html_url}
              target="_blank"
              rel="noreferrer"
              class="rounded-full border border-white/10 bg-white/5 px-3.5 py-1.5 text-[11px] font-medium text-zinc-300 transition hover:bg-white/10"
            >
              App settings ↗
            </a>
          {/if}
        </div>
        <p class="mt-4 break-all font-mono text-[10px] text-zinc-600">webhook: {status.webhook_url}</p>
      </div>

      <div class="rounded-xl border border-white/6 bg-black/20 p-4 lg:col-span-3">
        <p class="text-[10px] font-medium uppercase tracking-[0.14em] text-zinc-600">Recent webhook events</p>
        {#if events.length === 0}
          <p class="mt-3 text-xs text-zinc-500">No GitHub events received yet. Installation, push, PR and workflow events will appear here.</p>
        {:else}
          <ul class="mt-3 max-h-64 space-y-2 overflow-y-auto pr-1">
            {#each events.slice(0, 12) as event (event.id)}
              <li class="flex items-start gap-2 border-t border-white/6 pt-2 first:border-0 first:pt-0">
                <span class={`mt-0.5 shrink-0 rounded-full border px-2 py-0.5 text-[9px] font-medium ${eventTone(event.event)}`}>{event.event}</span>
                <div class="min-w-0 flex-1">
                  <p class="truncate text-[11px] text-zinc-300">{event.summary}</p>
                  <p class="truncate font-mono text-[10px] text-zinc-600">
                    {event.repo || 'no repository'}{event.actor ? ` · ${event.actor}` : ''} · {formatTime(event.received_at)}
                  </p>
                </div>
              </li>
            {/each}
          </ul>
        {/if}
      </div>
    </div>
  {/if}
</section>
