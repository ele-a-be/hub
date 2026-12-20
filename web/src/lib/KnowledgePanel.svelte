<script lang="ts">
  import { onMount } from 'svelte';
  import { marked } from 'marked';
  import DOMPurify from 'dompurify';

  type TypeCount = { type: string; count: number };
  type SearchResult = {
    id: string;
    type: string;
    title: string;
    description: string;
    status: string;
    tags: string[];
    score: number;
    snippet: string;
  };
  type Concept = SearchResult & { body?: string; links?: string[]; modified_at?: string };
  type LintIssue = { severity: string; file: string; message: string };
  type LintReport = { ok: boolean; concepts: number; errors: number; warnings: number; issues: LintIssue[] };

  let query = $state('');
  let selectedType = $state('');
  let results = $state<SearchResult[]>([]);
  let types = $state<TypeCount[]>([]);
  let total = $state(0);
  let loading = $state(true);
  let error = $state('');
  let selected = $state<Concept | null>(null);
  let selectedLoading = $state(false);
  let lint = $state<LintReport | null>(null);
  let showLint = $state(false);

  async function getJSON<T>(url: string): Promise<T> {
    const response = await fetch(url);
    const body = await response.json().catch(() => ({}));
    if (!response.ok) throw new Error((body as { error?: string }).error || `HTTP ${response.status}`);
    return body as T;
  }

  async function search() {
    loading = true;
    error = '';
    try {
      const params = new URLSearchParams();
      if (query.trim()) params.set('q', query.trim());
      if (selectedType) params.set('type', selectedType);
      params.set('limit', '40');
      const data = await getJSON<{ results: SearchResult[]; types: TypeCount[]; total: number; error?: string }>(
        `/api/kb/search?${params.toString()}`
      );
      results = data.results;
      types = data.types;
      total = data.total;
      if (data.error) error = data.error;
    } catch (err) {
      error = err instanceof Error ? err.message : 'Unable to search the knowledge base';
    } finally {
      loading = false;
    }
  }

  async function openConcept(id: string) {
    selectedLoading = true;
    error = '';
    try {
      const data = await getJSON<{ concept: Concept }>(`/api/kb/concepts/${id}`);
      selected = data.concept;
    } catch (err) {
      error = err instanceof Error ? err.message : 'Unable to load concept';
    } finally {
      selectedLoading = false;
    }
  }

  function selectType(type: string) {
    selectedType = selectedType === type ? '' : type;
    search();
  }

  function submitSearch(event: SubmitEvent) {
    event.preventDefault();
    selected = null;
    search();
  }

  function renderMarkdown(body: string) {
    return DOMPurify.sanitize(String(marked.parse(body || '')));
  }

  function conceptCount() {
    return types.reduce((sum, item) => sum + item.count, 0);
  }

  async function loadLint() {
    try {
      lint = await getJSON<LintReport>('/api/kb/lint');
    } catch {
      lint = null;
    }
  }

  onMount(() => {
    search();
    loadLint();
  });
</script>

<section id="knowledge" class="rounded-2xl border border-white/8 bg-white/[0.03] p-5">
  <div class="flex flex-wrap items-start justify-between gap-3">
    <div>
      <div class="flex flex-wrap items-center gap-2">
        <h2 class="text-sm font-medium text-white">Knowledge base</h2>
        <span class="rounded-full border border-sky-400/20 bg-sky-400/10 px-2.5 py-0.5 text-[11px] font-medium text-sky-300">OKF v0.3</span>
        <span class="text-[11px] text-zinc-500">{conceptCount()} concepts</span>
        {#if lint}
          <button
            onclick={() => (showLint = !showLint)}
            class={`rounded-full border px-2.5 py-0.5 text-[11px] font-medium transition ${lint.ok && lint.warnings === 0 ? 'border-emerald-400/20 bg-emerald-400/10 text-emerald-300' : lint.ok ? 'border-amber-300/20 bg-amber-300/10 text-amber-200 hover:bg-amber-300/15' : 'border-rose-400/25 bg-rose-400/10 text-rose-300 hover:bg-rose-400/15'}`}
          >
            {#if lint.ok && lint.warnings === 0}
              lint ok
            {:else}
              lint: {lint.errors} errors · {lint.warnings} warnings
            {/if}
          </button>
        {/if}
      </div>
      <p class="mt-1 text-xs leading-5 text-zinc-500">
        Durable engineering knowledge: architecture, runbooks, decisions and gotchas. Agents query the same bundle through the MCP endpoint (<span class="font-mono">/api/kb/mcp</span>) and maintain it via git.
      </p>
    </div>
    {#if selected}
      <button
        onclick={() => (selected = null)}
        class="rounded-full border border-white/10 bg-white/5 px-3 py-1.5 text-xs font-medium text-zinc-300 transition hover:bg-white/10"
      >
        Back to results
      </button>
    {/if}
  </div>

  {#if error}
    <div class="mt-4 rounded-xl border border-amber-300/20 bg-amber-300/10 px-3 py-2 text-xs text-amber-100">{error}</div>
  {/if}

  {#if showLint && lint}
    <div class="mt-4 rounded-xl border border-white/8 bg-black/20 p-3">
      {#if lint.issues.length === 0}
        <p class="text-xs text-emerald-300">No lint issues found across {lint.concepts} concepts.</p>
      {:else}
        <ul class="max-h-56 space-y-1.5 overflow-y-auto">
          {#each lint.issues as issue}
            <li class="flex items-start gap-2 text-[11px] leading-4">
              <span class={`mt-0.5 rounded-full px-1.5 py-px text-[9px] font-semibold uppercase ${issue.severity === 'error' ? 'bg-rose-400/15 text-rose-300' : 'bg-amber-300/15 text-amber-200'}`}>{issue.severity}</span>
              <span class="font-mono text-zinc-500">{issue.file}</span>
              <span class="text-zinc-300">{issue.message}</span>
            </li>
          {/each}
        </ul>
      {/if}
    </div>
  {/if}

  {#if selected}
    <div class="mt-5">
      {#if selectedLoading}
        <div class="h-40 animate-pulse rounded-xl bg-white/5"></div>
      {:else}
        <div class="flex flex-wrap items-center gap-2">
          <span class="rounded-full border border-white/10 bg-white/5 px-2.5 py-0.5 text-[11px] text-zinc-300">{selected.type}</span>
          <span class="rounded-full border border-emerald-400/20 bg-emerald-400/10 px-2.5 py-0.5 text-[11px] text-emerald-300">{selected.status || 'stable'}</span>
          {#each selected.tags ?? [] as tag}
            <span class="text-[11px] text-zinc-600">#{tag}</span>
          {/each}
        </div>
        <h3 class="mt-3 text-2xl font-semibold tracking-tight text-white">{selected.title}</h3>
        {#if selected.description}
          <p class="mt-2 text-sm leading-6 text-zinc-400">{selected.description}</p>
        {/if}
        <p class="mt-2 font-mono text-[10px] text-zinc-600">{selected.id}.md</p>
        <div class="markdown mt-6 border-t border-white/8 pt-5">
          {@html renderMarkdown(selected.body ?? '')}
        </div>
      {/if}
    </div>
  {:else}
    <form onsubmit={submitSearch} class="mt-5 flex flex-col gap-2 sm:flex-row">
      <input
        bind:value={query}
        type="search"
        placeholder="Search concepts: hosts, backups, worker, secrets…"
        class="min-w-0 flex-1 rounded-xl border border-white/10 bg-black/30 px-3.5 py-2.5 text-sm text-white outline-none placeholder:text-zinc-600 focus:border-sky-400/50 focus:ring-2 focus:ring-sky-400/15"
      />
      <button type="submit" class="rounded-xl bg-white px-5 py-2.5 text-sm font-semibold text-zinc-950 transition hover:bg-zinc-200">
        Search
      </button>
    </form>

    {#if types.length > 0}
      <div class="mt-3 flex flex-wrap gap-1.5">
        {#each types as item (item.type)}
          <button
            onclick={() => selectType(item.type)}
            class={`rounded-full border px-2.5 py-1 text-[11px] transition ${selectedType === item.type ? 'border-sky-400/40 bg-sky-400/15 text-sky-200' : 'border-white/10 bg-white/[0.03] text-zinc-400 hover:bg-white/[0.06]'}`}
          >
            {item.type} <span class="text-zinc-600">{item.count}</span>
          </button>
        {/each}
      </div>
    {/if}

    <div class="mt-5">
      {#if loading}
        <div class="grid gap-2 sm:grid-cols-2">
          {#each Array(4) as _}
            <div class="h-20 animate-pulse rounded-xl bg-white/5"></div>
          {/each}
        </div>
      {:else if results.length === 0}
        <div class="rounded-xl border border-dashed border-white/10 bg-black/10 px-4 py-10 text-center">
          <p class="text-xs font-medium text-zinc-300">No matching concepts.</p>
          <p class="mt-1 text-[11px] text-zinc-500">Try another term or clear the type filter.</p>
        </div>
      {:else}
        <div class="grid gap-2 md:grid-cols-2">
          {#each results as result (result.id)}
            <button
              onclick={() => openConcept(result.id)}
              class="group rounded-xl border border-white/6 bg-black/20 p-4 text-left transition hover:border-white/15 hover:bg-white/[0.03]"
            >
              <div class="flex items-center gap-2">
                <span class="rounded-full border border-white/10 bg-white/5 px-2 py-0.5 text-[10px] text-zinc-400">{result.type}</span>
                <span class="font-mono text-[10px] text-zinc-600">{result.id}</span>
              </div>
              <p class="mt-2 text-sm font-medium text-zinc-100 group-hover:text-white">{result.title}</p>
              {#if result.description}
                <p class="mt-1 line-clamp-2 text-[11px] leading-5 text-zinc-500">{result.description}</p>
              {:else if result.snippet}
                <p class="mt-1 line-clamp-2 text-[11px] leading-5 text-zinc-500">{result.snippet}</p>
              {/if}
            </button>
          {/each}
        </div>
        {#if total > results.length}
          <p class="mt-3 text-[11px] text-zinc-600">Showing {results.length} of {total} matches.</p>
        {/if}
      {/if}
    </div>
  {/if}
</section>
