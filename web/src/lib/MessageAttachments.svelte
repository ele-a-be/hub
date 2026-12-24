<script lang="ts">
  import { ta } from './attachment-i18n';
  import {
    attachmentURL,
    formatFileSize,
    isSafeImageAttachment,
    type TaskAttachment,
  } from './attachments';

  type Props = {
    taskId: string;
    attachments: TaskAttachment[];
  };

  let { taskId, attachments }: Props = $props();
</script>

{#if attachments && attachments.length > 0}
  <div class="mt-2 flex flex-wrap items-start gap-2">
    {#each attachments as attachment (attachment.id)}
      {#if isSafeImageAttachment(attachment)}
        <a
          href={attachmentURL(taskId, attachment.id)}
          target="_blank"
          rel="noreferrer"
          class="group block overflow-hidden rounded-lg border border-white/10 bg-black/25 transition hover:border-white/25 focus:outline-none focus-visible:ring-2 focus-visible:ring-sky-400/60"
          title={attachment.name}
        >
          <img
            src={attachmentURL(taskId, attachment.id)}
            alt={ta('imageAlt', { name: attachment.name })}
            loading="lazy"
            class="h-24 w-24 object-cover sm:h-28 sm:w-28"
          />
          <span class="block max-w-[7rem] truncate bg-black/35 px-1.5 py-1 text-[10px] text-zinc-300">
            {attachment.name}
          </span>
        </a>
      {:else}
        <a
          href={attachmentURL(taskId, attachment.id, true)}
          download={attachment.name}
          class="inline-flex max-w-full items-center gap-2 rounded-xl border border-white/10 bg-black/25 px-2.5 py-2 text-[11px] text-zinc-200 transition hover:border-white/20 hover:bg-white/5 focus:outline-none focus-visible:ring-2 focus-visible:ring-sky-400/60"
          aria-label={ta('download', { name: attachment.name })}
          title={ta('download', { name: attachment.name })}
        >
          <svg viewBox="0 0 24 24" class="h-4 w-4 shrink-0 text-zinc-400" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
            <path d="M14 2H6a2 2 0 00-2 2v16a2 2 0 002 2h12a2 2 0 002-2V8z" />
            <path d="M14 2v6h6" />
          </svg>
          <span class="max-w-[14rem] truncate font-medium">{attachment.name}</span>
          <span class="shrink-0 text-[10px] text-zinc-500">{formatFileSize(attachment.size)}</span>
        </a>
      {/if}
    {/each}
  </div>
{/if}
