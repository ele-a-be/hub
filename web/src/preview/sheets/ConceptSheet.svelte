<script lang="ts">
  import type { TranslationKey } from '../lib/i18n';
  import Sheet from '../lib/Sheet.svelte';
  import type { MockConcept } from '../lib/mock';

  let {
    open,
    onclose,
    t,
    concept,
  }: {
    open: boolean;
    onclose: () => void;
    t: (key: TranslationKey, vars?: Record<string, string | number>) => string;
    concept: MockConcept | null;
  } = $props();
</script>

<Sheet
  {open}
  {onclose}
  title={concept ? t(concept.titleKey) : ''}
  subtitle={t('kb.subtitle')}
  closeLabel={t('a11y.close')}
  wide
>
  {#if concept}
    <div class="pv-concept">
      <div class="pv-concept-head">
        <div class="pv-chip-row">
          <span class="pv-chip mono">{t(concept.typeKey)}</span>
          <span class="pv-chip tone-ok mono">{t('kb.status.stable')}</span>
        </div>
        <p class="pv-concept-desc">{t(concept.descKey)}</p>
        <dl class="pv-kv-list pv-concept-meta">
          <div>
            <dt>{t('kb.source')}</dt>
            <dd class="mono pv-concept-source">{concept.source}</dd>
          </div>
          <div>
            <dt>{t('kb.tags')}</dt>
            <dd class="pv-kb-tags">
              {#each concept.tags as tag (tag)}
                <span class="mono">#{tag}</span>
              {/each}
            </dd>
          </div>
          <div>
            <dt>{t('kb.status')}</dt>
            <dd>{t('kb.status.stable')}</dd>
          </div>
        </dl>
      </div>

      <div class="pv-concept-body">
        <h3>{t('kb.detail.overview')}</h3>
        <p>{t('kb.detail.p1')}</p>
        <ul>
          <li>{t('kb.detail.b1')}</li>
          <li>{t('kb.detail.b2')}</li>
        </ul>
        <pre><code>{t('kb.detail.code')}</code></pre>
      </div>
    </div>
  {/if}
</Sheet>
