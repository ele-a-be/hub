<script lang="ts">
  import Icon from './Icon.svelte';
  import { formatDateTime } from './format';
  import { t } from './settings.svelte';
  import {
    taskBadgeClass,
    taskDotClass,
    taskSnippet,
    taskStatusLabel,
    type TaskLike,
  } from './task-display';

  type Props = { task: TaskLike };
  let { task }: Props = $props();
</script>

<a href={`/tasks/${task.id}`} class="row-item" data-roving-item>
  <span class={`dot row-dot ${taskDotClass(task)}`}></span>
  <div class="row-main">
    <div class="row-title-line">
      <span class="row-title">{task.title || task.id}</span>
      <span class={`badge ${taskBadgeClass(task)}`}>{taskStatusLabel(task)}</span>
      {#if task.agent === 'plan'}
        <span class="badge badge-accent">{t('status.plan')}</span>
      {/if}
      {#if task.review_verdict}
        <span class={`badge ${task.review_verdict === 'approved' ? 'badge-ok' : 'badge-warn'}`}>
          {task.review_verdict === 'approved'
            ? t('status.reviewApproved')
            : `${t('tasks.review')}: ${t('tasks.reviewChanges')}`}
        </span>
      {/if}
    </div>
    <p class="row-snippet">{taskSnippet(task)}</p>
    <div class="row-meta">
      <span class="mono">{task.repo || 'generic'}</span>
      <span>{task.agent}</span>
      <span>{task.worker_id || task.worker_class || t('tasks.auto')}</span>
      {#if task.pr_url}
        <span>PR #{task.pr_number ?? ''}</span>
      {/if}
      {#if task.preview_url}<span>{t('deploy.preview')}</span>{/if}
      {#if task.production_url}<span>{t('deploy.production')}</span>{/if}
    </div>
  </div>
  <div class="row-side">
    <span class="row-time">{formatDateTime(task.created_at)}</span>
    <Icon name="chevronRight" size={16} className="row-chevron" />
  </div>
</a>
