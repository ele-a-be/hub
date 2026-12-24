import { ta } from './attachment-i18n';

export type TaskAttachment = {
  id: string;
  name: string;
  mime: string;
  size: number;
  kind: string;
};

export const MAX_ATTACHMENTS = 5;
export const MAX_ATTACHMENT_BYTES = 10 * 1024 * 1024;
export const MAX_TOTAL_ATTACHMENT_BYTES = 25 * 1024 * 1024;

export function formatFileSize(bytes: number): string {
  if (!Number.isFinite(bytes) || bytes < 0) return '0 B';
  if (bytes < 1024) return `${bytes} B`;
  if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KB`;
  return `${(bytes / (1024 * 1024)).toFixed(1)} MB`;
}

export function isSafeImageAttachment(attachment: { mime: string; kind?: string }): boolean {
  return (
    (attachment.kind === undefined || attachment.kind === 'image') &&
    ['image/png', 'image/jpeg', 'image/webp', 'image/gif'].includes(attachment.mime.toLowerCase())
  );
}

export function addPendingFiles(current: File[], incoming: File[]): { files: File[]; error?: string } {
  const next = [...current, ...incoming];
  if (next.length > MAX_ATTACHMENTS) {
    return { files: current, error: ta('tooMany', { n: MAX_ATTACHMENTS }) };
  }
  for (const file of incoming) {
    if (file.size > MAX_ATTACHMENT_BYTES) {
      return {
        files: current,
        error: ta('tooLarge', { name: file.name, size: formatFileSize(MAX_ATTACHMENT_BYTES) }),
      };
    }
  }
  const total = next.reduce((sum, file) => sum + file.size, 0);
  if (total > MAX_TOTAL_ATTACHMENT_BYTES) {
    return { files: current, error: ta('totalTooLarge', { size: formatFileSize(MAX_TOTAL_ATTACHMENT_BYTES) }) };
  }
  return { files: next };
}

export async function uploadAttachments(files: File[]): Promise<TaskAttachment[]> {
  const form = new FormData();
  for (const file of files) {
    form.append('files', file, file.name);
  }
  const response = await fetch('/api/uploads', { method: 'POST', body: form });
  const body = await response.json().catch(() => ({}));
  if (!response.ok) {
    throw new Error((body as { error?: string }).error || ta('uploadFailed'));
  }
  return ((body as { attachments?: TaskAttachment[] }).attachments ?? []) as TaskAttachment[];
}

export function attachmentURL(taskId: string, attachmentId: string, download = false): string {
  const base = `/api/tasks/${encodeURIComponent(taskId)}/attachments/${encodeURIComponent(attachmentId)}`;
  return download ? `${base}?download=1` : base;
}

export function clipboardFiles(data: DataTransfer | null): File[] {
  if (!data) return [];
  const files = Array.from(data.files || []);
  if (files.length > 0) return files;
  if (data.items) {
    for (const item of Array.from(data.items)) {
      if (item.kind !== 'file') continue;
      const file = item.getAsFile();
      if (file) files.push(file);
    }
  }
  return files;
}
