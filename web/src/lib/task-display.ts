import { t } from './settings.svelte';

export type TaskLike = {
  id: string;
  title: string;
  prompt: string;
  agent: string;
  status: string;
  stage?: string;
  error?: string;
  summary?: string;
  repo?: string;
  branch?: string;
  worker_id?: string;
  worker_class?: string;
  automation_attempts?: number;
  messages?: { role: string; text: string; time: string }[];
  pending_form?: { id: string; title?: string };
  permissions?: { id: string; action: string; resources: string[] }[];
  review_verdict?: string;
  kb_status?: string;
  pr_url?: string;
  pr_number?: number;
  preview_url?: string;
  production_url?: string;
  created_at: string;
  updated_at: string;
};

export function taskStatusLabel(task: TaskLike): string {
  if (task.status === 'waiting') {
    return task.pending_form ? t('task.status.waitingAnswers') : t('task.status.waitingPermission');
  }
  switch (task.status) {
    case 'queued':
      return t('task.status.queued');
    case 'running':
      switch (task.stage) {
        case 'review':
          return t('task.status.reviewing');
        case 'fixing':
          return t('task.status.fixing', { n: task.automation_attempts || 1 });
        case 'merge':
          return t('task.status.merging');
        case 'kb':
          return t('task.status.kb');
        case 'deploy':
          return t('task.status.deploying');
        default:
          return t('task.status.running');
      }
    case 'completed':
      return task.agent === 'plan' ? t('task.status.planReady') : t('task.status.completed');
    case 'failed':
      return t('task.status.failed');
    case 'cancelled':
      return t('task.status.cancelled');
    default:
      return task.status;
  }
}

export function taskBadgeClass(task: TaskLike): string {
  if (task.status === 'failed') return 'badge-danger';
  if (task.status === 'waiting') return 'badge-warn';
  if (task.status === 'completed') return 'badge-ok';
  if (task.status === 'running') return 'badge-info';
  return '';
}

export function taskDotClass(task: TaskLike): string {
  if (task.status === 'failed') return 'danger';
  if (task.status === 'waiting') return 'warn';
  if (task.status === 'completed') return 'ok';
  if (task.status === 'running') return 'info pulse';
  return '';
}

export function taskSnippet(task: TaskLike): string {
  if (task.pending_form) return task.pending_form.title || t('task.needsAnswers');
  if (task.permissions && task.permissions.length > 0) {
    return t('task.permissionSummary', { action: task.permissions[0].action });
  }
  if (task.error) return task.error;
  if (task.summary) return task.summary;
  const messages = task.messages || [];
  if (messages.length > 0) {
    const last = messages[messages.length - 1];
    return `${last.role === 'user' ? t('cockpit.you') : t('cockpit.agent')}: ${last.text}`;
  }
  return task.prompt;
}
