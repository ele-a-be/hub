<script lang="ts">
  import type { TranslationKey } from '../lib/i18n';
  import Icon from '../lib/Icon.svelte';
  import Sheet from '../lib/Sheet.svelte';

  let {
    open,
    onclose,
    t,
    showToast,
  }: {
    open: boolean;
    onclose: () => void;
    t: (key: TranslationKey, vars?: Record<string, string | number>) => string;
    showToast: (message: string) => void;
  } = $props();

  let title = $state('');
  let prompt = $state('');
  let repo = $state('auto');
  let agent = $state('build');
  let workerClass = $state('auto');
  let error = $state('');
  let promptEl: HTMLTextAreaElement | undefined = $state();

  function submit(event: SubmitEvent) {
    event.preventDefault();
    if (!prompt.trim()) {
      error = t('tasks.promptRequired');
      promptEl?.focus();
      return;
    }
    error = '';
    showToast(t('toast.taskQueued'));
    title = '';
    prompt = '';
    repo = 'auto';
    agent = 'build';
    workerClass = 'auto';
    onclose();
  }
</script>

<Sheet {open} {onclose} title={t('tasks.formTitle')} closeLabel={t('a11y.close')}>
  <form class="pv-form" onsubmit={submit} novalidate>
    <label class="pv-field">
      <span>
        {t('tasks.titleField')}
        <em>{t('tasks.titleOptional')}</em>
      </span>
      <input
        class="pv-input"
        type="text"
        maxlength="120"
        bind:value={title}
        placeholder={t('tasks.titlePlaceholder')}
      />
    </label>

    <label class="pv-field">
      <span>{t('tasks.prompt')}</span>
      <textarea
        class="pv-input pv-textarea"
        rows="5"
        bind:this={promptEl}
        bind:value={prompt}
        placeholder={t('tasks.promptPlaceholder')}
        aria-invalid={error ? 'true' : undefined}
        aria-describedby={error ? 'pv-task-prompt-error' : undefined}
        oninput={() => {
          if (error) error = '';
        }}
      ></textarea>
    </label>
    {#if error}
      <p id="pv-task-prompt-error" class="pv-field-error" role="alert">{error}</p>
    {/if}

    <div class="pv-form-grid">
      <label class="pv-field">
        <span>{t('tasks.repo')}</span>
        <select class="pv-select" bind:value={repo}>
          <option value="auto">{t('tasks.auto')}</option>
          <option value="generic">{t('tasks.repoGeneric')}</option>
          <option value="ele-a-be/hub">ele-a-be/hub</option>
          <option value="ele-a-be/app-template">ele-a-be/app-template</option>
          <option value="gaming">gaming</option>
        </select>
      </label>

      <label class="pv-field">
        <span>{t('tasks.agent')}</span>
        <select class="pv-select" bind:value={agent}>
          <option value="build">Build</option>
          <option value="plan">{t('status.plan')}</option>
        </select>
      </label>
    </div>

    <label class="pv-field">
      <span>{t('tasks.worker')}</span>
      <select class="pv-select" bind:value={workerClass}>
        <option value="auto">{t('tasks.auto')}</option>
        <option value="light">{t('tasks.workerLight')}</option>
        <option value="heavy">{t('tasks.workerHeavy')}</option>
      </select>
    </label>

    <div class="pv-sheet-actions">
      <button type="button" class="pv-btn" onclick={onclose}>{t('common.cancel')}</button>
      <button type="submit" class="pv-btn pv-btn-primary">
        <Icon name="plus" size={16} />
        {t('tasks.formSubmit')}
      </button>
    </div>
  </form>
</Sheet>
