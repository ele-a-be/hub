<script lang="ts">
  import Sheet from './Sheet.svelte';
  import Icon from './Icon.svelte';
  import { t } from './settings.svelte';

  type Worker = { id: string; name: string; kind: string; online: boolean };
  type Repo = { full_name: string; slug: string; kind: string };

  type Props = {
    open: boolean;
    onclose: () => void;
    oncreated: (taskId: string) => void;
  };

  let { open, onclose, oncreated }: Props = $props();

  let repos = $state<Repo[]>([]);
  let workers = $state<Worker[]>([]);
  let optionsLoading = $state(false);
  let submitting = $state(false);
  let error = $state('');
  let form = $state({
    title: '',
    prompt: '',
    repo: 'auto',
    agent: 'build',
    worker_class: 'auto',
  });

  let anyWorkerOnline = $derived(workers.some((worker) => worker.online));

  async function getJSON<T>(url: string, init?: RequestInit): Promise<T> {
    const response = await fetch(url, init);
    const body = await response.json().catch(() => ({}));
    if (!response.ok) throw new Error((body as { error?: string }).error || `HTTP ${response.status}`);
    return body as T;
  }

  async function loadOptions() {
    optionsLoading = true;
    try {
      const [repoResult, workerResult] = await Promise.allSettled([
        getJSON<{ repos: Repo[] }>('/api/repos'),
        getJSON<{ workers: Worker[] }>('/api/workers'),
      ]);
      if (repoResult.status === 'fulfilled') repos = repoResult.value.repos ?? [];
      if (workerResult.status === 'fulfilled') workers = workerResult.value.workers ?? [];
    } finally {
      optionsLoading = false;
    }
  }

  $effect(() => {
    if (open) {
      error = '';
      void loadOptions();
    }
  });

  async function createTask() {
    error = '';
    if (!form.prompt.trim()) {
      error = t('tasks.promptRequired');
      return;
    }
    submitting = true;
    try {
      const created = await getJSON<{ task: { id: string } }>('/api/tasks', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({
          title: form.title,
          prompt: form.prompt,
          repo: form.repo,
          agent: form.agent,
          worker_class: form.worker_class,
        }),
      });
      form.title = '';
      form.prompt = '';
      onclose();
      oncreated(created.task.id);
    } catch (err) {
      error = err instanceof Error ? err.message : t('tasks.createFailed');
    } finally {
      submitting = false;
    }
  }
</script>

<Sheet {open} {onclose} title={t('tasks.formTitle')} description={t('tasks.formHint')}>
  <form
    id="new-task-form"
    class="form-stack"
    onsubmit={(event) => {
      event.preventDefault();
      void createTask();
    }}
  >
    {#if error}
      <div class="inline-alert error" role="alert">
        <Icon name="alert" size={15} />
        <span>{error}</span>
      </div>
    {/if}

    <div class="field">
      <label class="label" for="new-task-title">{t('tasks.titleField')} <small>{t('tasks.titleOptional')}</small></label>
      <input
        id="new-task-title"
        class="input"
        bind:value={form.title}
        maxlength="120"
        data-autofocus
        placeholder={t('tasks.titlePlaceholder')}
        autocomplete="off"
      />
    </div>

    <div class="field">
      <label class="label" for="new-task-prompt">{t('tasks.prompt')}</label>
      <textarea
        id="new-task-prompt"
        class="textarea"
        bind:value={form.prompt}
        rows="6"
        placeholder={t('tasks.promptPlaceholder')}
      ></textarea>
    </div>

    <div class="form-grid">
      <div class="field">
        <label class="label" for="new-task-repo">{t('tasks.repo')}</label>
        <select id="new-task-repo" class="select" bind:value={form.repo} disabled={optionsLoading}>
          <option value="auto">{t('tasks.auto')}</option>
          <option value="generic">{t('tasks.repoGeneric')}</option>
          {#each repos as repo (repo.full_name)}
            <option value={repo.slug}>{repo.slug} · {repo.kind}</option>
          {/each}
        </select>
      </div>
      <div class="field">
        <label class="label" for="new-task-agent">{t('tasks.agent')}</label>
        <select id="new-task-agent" class="select" bind:value={form.agent}>
          <option value="build">Build</option>
          <option value="plan">Plan</option>
        </select>
      </div>
    </div>

    <div class="field">
      <label class="label" for="new-task-worker">{t('tasks.worker')}</label>
      <select id="new-task-worker" class="select" bind:value={form.worker_class}>
        <option value="auto">{t('tasks.auto')}</option>
        <option value="light">{t('tasks.workerLight')}</option>
        <option value="heavy">{t('tasks.workerHeavy')}</option>
      </select>
    </div>

    {#if workers.length > 0 && !anyWorkerOnline}
      <div class="inline-alert warning">
        <Icon name="alert" size={15} />
        <span>{t('tasks.noWorkers')}</span>
      </div>
    {/if}
  </form>

  {#snippet footer()}
    <button type="button" class="btn btn-ghost" onclick={onclose}>{t('common.cancel')}</button>
    <button type="submit" form="new-task-form" class="btn btn-primary" disabled={submitting}>
      {submitting ? t('tasks.queueing') : t('tasks.formSubmit')}
    </button>
  {/snippet}
</Sheet>
