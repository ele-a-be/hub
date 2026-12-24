<script lang="ts">
  import { onMount, tick } from 'svelte';
  import { marked } from 'marked';
  import DOMPurify from 'dompurify';
  import Icon from '../Icon.svelte';
  import { roving } from '../a11y';
  import { t } from '../settings.svelte';
  import { replaceUrl } from '../router.svelte';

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
  let selectedId = $state('');
  let selectedLoading = $state(false);
  let lint = $state<LintReport | null>(null);
  let showLint = $state(false);

  async function getJSON<T>(url: string): Promise<T> {
    const response = await fetch(url);
    const body = await response.json().catch(() => ({}));
    if (!response.ok) throw new Error((body as { error?: string }).error || `HTTP ${response.status}`);
    return body as T;
  }

  function syncUrl() {
    const params = new URLSearchParams();
    if (query.trim()) params.set('q', query.trim());
    if (selectedType) params.set('type', selectedType);
    if (selectedId) params.set('concept', selectedId);
    replaceUrl('/knowledge', params);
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
      results = data.results ?? [];
      types = data.types ?? [];
      total = data.total ?? 0;
      if (data.error) error = data.error;
    } catch (err) {
      error = err instanceof Error ? err.message : t('kb.loadFailed');
    } finally {
      loading = false;
    }
  }

  function isNarrowLayout() {
    return window.matchMedia('(max-width: 980px)').matches;
  }

  async function openConcept(id: string) {
    selectedId = id;
    selectedLoading = true;
    error = '';
    syncUrl();
    try {
      const data = await getJSON<{ concept: Concept }>(`/api/kb/concepts/${encodeURIComponent(id)}`);
      selected = data.concept;
    } catch (err) {
      error = err instanceof Error ? err.message : t('kb.conceptFailed');
    } finally {
      selectedLoading = false;
    }
    if (!isNarrowLayout()) return;
    await tick();
    const heading = document.querySelector<HTMLElement>('.kb-article-title');
    if (heading) {
      heading.setAttribute('tabindex', '-1');
      heading.focus({ preventScroll: false });
      return;
    }
    document.querySelector<HTMLElement>('.kb-detail-pane .btn')?.focus();
  }

  async function closeConcept() {
    const previousId = selectedId;
    selected = null;
    selectedId = '';
    syncUrl();
    if (!isNarrowLayout()) return;
    await tick();
    const results = Array.from(document.querySelectorAll<HTMLElement>('[data-result-id]'));
    const target = results.find((item) => item.dataset.resultId === previousId);
    (target ?? document.getElementById('kb-search'))?.focus();
  }

  function selectType(type: string) {
    selectedType = selectedType === type ? '' : type;
    selected = null;
    selectedId = '';
    syncUrl();
    void search();
  }

  function submitSearch(event: SubmitEvent) {
    event.preventDefault();
    selected = null;
    selectedId = '';
    syncUrl();
    void search();
  }

  function renderMarkdown(body: string) {
    return DOMPurify.sanitize(String(marked.parse(body || '')));
  }

  async function loadLint() {
    try {
      lint = await getJSON<LintReport>('/api/kb/lint');
    } catch {
      lint = null;
    }
  }

  let conceptCount = $derived(types.reduce((sum, item) => sum + item.count, 0));

  onMount(() => {
    const params = new URLSearchParams(window.location.search);
    const initialQuery = params.get('q') ?? '';
    const initialType = params.get('type') ?? '';
    const initialConcept = params.get('concept') ?? '';
    query = initialQuery;
    selectedType = initialType;
    void loadLint();
    if (initialConcept) {
      selectedId = initialConcept;
      void search().then(() => openConcept(initialConcept));
    } else {
      void search();
    }
  });
</script>

<div class="page-head">
  <div>
    <h1 class="page-title">{t('kb.title')}</h1>
    <p class="page-sub">{t('kb.hint')} · OKF v0.3</p>
  </div>
  <div class="page-actions">
    {#if lint}
      <button
        type="button"
        class={`btn btn-sm ${lint.ok && lint.warnings === 0 ? 'btn-secondary' : lint.ok ? 'btn-warning' : 'btn-danger-ghost'}`}
        aria-expanded={showLint}
        onclick={() => (showLint = !showLint)}
      >
        <Icon name={lint.ok && lint.warnings === 0 ? 'check' : 'alert'} size={14} />
        {#if lint.ok && lint.warnings === 0}
          {t('kb.lintOk')}
        {:else}
          {t('kb.lintButton', { e: lint.errors, w: lint.warnings })}
        {/if}
      </button>
    {/if}
  </div>
</div>

{#if error}
  <div class="view-alerts">
    <div class="inline-alert error" role="alert">
      <Icon name="alert" size={15} />
      <span>{error}</span>
    </div>
  </div>
{/if}

{#if showLint && lint}
  <section class="surface" style="margin-bottom:16px;" aria-label={t('kb.lintTitle')}>
    <div class={`lint-panel ${lint.ok && lint.issues.length === 0 ? 'ok' : ''}`} style="border-top:0;">
      {#if lint.issues.length === 0}
        <p class="inline-alert success" style="background:transparent;border:0;padding:0;">
          {t('kb.lintClean', { n: lint.concepts })}
        </p>
      {:else}
        <p class="section-title" style="margin-bottom:6px;">{t('kb.lintTitle')}</p>
        {#each lint.issues as issue}
          <div class="lint-issue">
            <span class={`badge ${issue.severity === 'error' ? 'badge-danger' : 'badge-warn'}`}>{issue.severity}</span>
            <span class="file">{issue.file}</span>
            <span>{issue.message}</span>
          </div>
        {/each}
      {/if}
    </div>
  </section>
{/if}

<div class={`kb-layout ${selectedId ? 'has-detail' : ''}`}>
  <div class="kb-results-pane">
    <form class="kb-search-form" onsubmit={submitSearch} role="search">
      <div class="search-input-wrap">
        <Icon name="search" size={15} />
        <input
          id="kb-search"
          class="input"
          type="search"
          bind:value={query}
          placeholder={t('kb.searchPlaceholder')}
          aria-label={t('kb.searchPlaceholder')}
        />
      </div>
      <button type="submit" class="btn btn-primary">{t('common.search')}</button>
    </form>

    {#if types.length > 0}
      <div
        class="kb-filters"
        role="group"
        aria-label={t('kb.filterLabel')}
        {@attach roving({ orientation: 'horizontal' })}
      >
        {#each types as item (item.type)}
          <button
            type="button"
            class={`filter-chip ${selectedType === item.type ? 'active' : ''}`}
            aria-pressed={selectedType === item.type}
            data-roving-item
            onclick={() => selectType(item.type)}
          >
            {item.type}
            <span>{item.count}</span>
          </button>
        {/each}
      </div>
    {/if}

    <section class="surface" aria-label={t('kb.results', { n: total })}>
      <div class="surface-header">
        <span class="surface-meta">{t('kb.results', { n: total })}</span>
        {#if conceptCount > 0}<span class="faint" style="font-size:11px;">{t('kb.conceptsTotal', { n: conceptCount })}</span>{/if}
      </div>
      {#if loading}
        <div class="surface-body stack-sm" aria-hidden="true">
          <div class="skeleton skeleton-row"></div>
          <div class="skeleton skeleton-row"></div>
          <div class="skeleton skeleton-row"></div>
        </div>
      {:else if results.length === 0}
        <div class="empty-state">
          <span class="empty-icon"><Icon name="knowledge" size={17} /></span>
          <strong>{t('kb.empty')}</strong>
          <p>{t('kb.emptyHint')}</p>
        </div>
      {:else}
        <div class="row-list" {@attach roving({ orientation: 'vertical' })}>
          {#each results as result (result.id)}
            <button
              type="button"
              class={`result-row ${selectedId === result.id ? 'active' : ''}`}
              aria-pressed={selectedId === result.id}
              data-roving-item
              data-result-id={result.id}
              onclick={() => openConcept(result.id)}
            >
              <div class="result-meta">
                <span class="badge">{result.type}</span>
                <span class="mono-path">{result.id}</span>
              </div>
              <span class="result-title">{result.title}</span>
              {#if result.description}
                <span class="result-desc">{result.description}</span>
              {:else if result.snippet}
                <span class="result-desc">{result.snippet}</span>
              {/if}
            </button>
          {/each}
        </div>
        {#if total > results.length}
          <div class="surface-foot">
            <span class="faint" style="font-size:11px;">{t('kb.showing', { n: results.length, total })}</span>
          </div>
        {/if}
      {/if}
    </section>
  </div>

  {#if selectedId}
    <div class="kb-detail-pane">
      <section class="surface" aria-label={selected?.title ?? t('kb.title')}>
        <div class="kb-detail-mobile-bar">
          <button type="button" class="btn btn-ghost btn-sm" onclick={closeConcept}>
            <Icon name="arrowLeft" size={14} />
            {t('kb.back')}
          </button>
        </div>
        {#if selectedLoading && !selected}
          <div class="surface-body stack-sm" aria-hidden="true">
            <div class="skeleton skeleton-title"></div>
            <div class="skeleton skeleton-row"></div>
            <div class="skeleton skeleton-block"></div>
          </div>
        {:else if selected}
          <article class="kb-article">
            <header class="kb-article-head">
              <div class="result-meta">
                <span class="badge badge-accent">{selected.type}</span>
                <span class="badge badge-ok">{selected.status || 'stable'}</span>
                {#each selected.tags ?? [] as tag}
                  <span class="mono-path">#{tag}</span>
                {/each}
              </div>
              <h2 class="kb-article-title">{selected.title}</h2>
              {#if selected.description}<p class="kb-article-desc">{selected.description}</p>{/if}
              <p class="kb-article-id">{selected.id}.md</p>
            </header>
            <div class="kb-article-body markdown">{@html renderMarkdown(selected.body ?? '')}</div>
          </article>
        {:else if !selectedLoading}
          <div class="empty-state">
            <p>{t('kb.conceptFailed')}</p>
            <button type="button" class="btn btn-secondary btn-sm top-gap" onclick={closeConcept}>{t('kb.back')}</button>
          </div>
        {/if}
      </section>
    </div>
  {/if}
</div>
