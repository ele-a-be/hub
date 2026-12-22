<script lang="ts">
  import type { Lang, TranslationKey } from '../lib/i18n';
  import Icon from '../lib/Icon.svelte';
  import {
    concepts,
    kbTypes,
    lintIssues,
    type MockConcept,
    type MockConceptType,
  } from '../lib/mock';
  import type { PreviewUiState } from '../lib/state';

  let {
    t,
    ui,
    openConcept,
  }: {
    t: (key: TranslationKey, vars?: Record<string, string | number>) => string;
    lang: Lang;
    ui: PreviewUiState;
    openConcept: (concept: MockConcept) => void;
  } = $props();

  const filteredConcepts = $derived.by(() => {
    const query = ui.knowledgeQuery.trim().toLowerCase();
    return concepts.filter((concept) => {
      if (ui.knowledgeType && concept.type !== ui.knowledgeType) return false;
      if (!query) return true;
      const haystack = [
        t(concept.titleKey),
        t(concept.descKey),
        concept.id,
        ...concept.tags,
      ]
        .join(' ')
        .toLowerCase();
      return haystack.includes(query);
    });
  });

  function countType(type: '' | MockConceptType): number {
    if (!type) return concepts.length;
    return concepts.filter((concept) => concept.type === type).length;
  }

  function submitSearch(event: SubmitEvent) {
    event.preventDefault();
    const input = document.getElementById('pv-kb-search') as HTMLInputElement | null;
    input?.focus();
  }
</script>

<div class="pv-view pv-knowledge">
  <header class="pv-view-head">
    <div class="pv-view-head-main">
      <p class="pv-kicker mono">KB.04 // OKF v0.3</p>
      <h1>{t('kb.title')}</h1>
      <p class="pv-view-sub">{t('kb.subtitle')}</p>
    </div>
    <div class="pv-view-head-side">
      <button
        type="button"
        class="pv-chip pv-lint-chip tone-warn"
        aria-expanded={ui.showLint}
        onclick={() => (ui.showLint = !ui.showLint)}
      >
        <Icon name="alert" size={14} />
        {t('kb.lintWarn')}
      </button>
    </div>
  </header>

  {#if ui.showLint}
    <section class="pv-lint-panel" aria-label={t('kb.lintTitle')}>
      <header class="pv-lint-head">
        <strong>{t('kb.lintTitle')}</strong>
        <span class="mono">
          {t('kb.lintSummary', { n: concepts.length, w: lintIssues.length })}
        </span>
      </header>
      <ul class="pv-lint-list">
        {#each lintIssues as issue (issue.fileKey)}
          <li>
            <span class="pv-chip tone-warn mono">{issue.severity}</span>
            <span class="mono pv-lint-file">{issue.fileKey}</span>
            <span>{t(issue.issueKey)}</span>
          </li>
        {/each}
      </ul>
    </section>
  {/if}

  <form class="pv-kb-search" role="search" onsubmit={submitSearch}>
    <Icon name="search" size={20} />
    <input
      id="pv-kb-search"
      type="search"
      bind:value={ui.knowledgeQuery}
      placeholder={t('kb.searchPlaceholder')}
      aria-label={t('kb.searchPlaceholder')}
    />
    <button type="submit" class="pv-btn pv-btn-primary">
      {t('common.search')}
    </button>
  </form>

  <div class="pv-kb-filters" role="group" aria-label={t('kb.filterLabel')}>
    {#each kbTypes as type (type.id)}
      <button
        type="button"
        class={`pv-filter-chip ${ui.knowledgeType === type.id ? 'active' : ''}`}
        aria-pressed={ui.knowledgeType === type.id}
        onclick={() => (ui.knowledgeType = type.id)}
      >
        <span>{t(type.key)}</span>
        <span class="pv-filter-count mono">{countType(type.id)}</span>
      </button>
    {/each}
  </div>

  <div class="pv-kb-summary mono">
    {t('kb.results', { n: filteredConcepts.length })}
  </div>

  <div class="pv-kb-results">
    {#each filteredConcepts as concept (concept.id)}
      <button type="button" class="pv-kb-card" onclick={() => openConcept(concept)}>
        <div class="pv-kb-card-top">
          <span class="pv-chip mono">{t(concept.typeKey)}</span>
          <span class="pv-chip tone-ok mono">{t('kb.status.stable')}</span>
          <span class="pv-kb-score mono">{concept.score}</span>
        </div>
        <h3>{t(concept.titleKey)}</h3>
        <p>{t(concept.descKey)}</p>
        <div class="pv-kb-card-foot">
          <span class="pv-kb-tags">
            {#each concept.tags as tag (tag)}
              <span class="mono">#{tag}</span>
            {/each}
          </span>
          <span class="pv-kb-read">
            {t('kb.read')}
            <Icon name="chevronRight" size={14} />
          </span>
        </div>
      </button>
    {:else}
      <div class="pv-empty pv-kb-empty">
        <Icon name="search" size={22} />
        <p>{t('kb.empty')}</p>
      </div>
    {/each}
  </div>
</div>
