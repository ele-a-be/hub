<script lang="ts">
  import { ta } from './attachment-i18n';
  import { formatFileSize } from './attachments';

  type Props = {
    files: File[];
    disabled?: boolean;
    onremove: (index: number) => void;
  };

  let { files, disabled = false, onremove }: Props = $props();

  function fileKey(file: File, index: number): string {
    return `${file.name}:${file.size}:${file.lastModified}:${index}`;
  }

  let previews = $state<Record<string, string>>({});

  $effect(() => {
    const next: Record<string, string> = {};
    const created: string[] = [];
    files.forEach((file, index) => {
      if (!file.type.startsWith('image/')) return;
      const key = fileKey(file, index);
      const url = URL.createObjectURL(file);
      next[key] = url;
      created.push(url);
    });
    previews = next;
    return () => {
      for (const url of created) URL.revokeObjectURL(url);
    };
  });
</script>

{#if files.length > 0}
  <ul class="mt-2 flex flex-wrap gap-2" aria-live="polite">
    {#each files as file, index (fileKey(file, index))}
      <li class="flex max-w-full items-center gap-2 rounded-xl border border-white/10 bg-black/25 px-2.5 py-2">
        {#if previews[fileKey(file, index)]}
          <img
            src={previews[fileKey(file, index)]}
            alt={ta('imageAlt', { name: file.name })}
            class="h-10 w-10 shrink-0 rounded-lg border border-white/10 object-cover"
          />
        {:else}
          <span
            class="flex h-10 w-10 shrink-0 items-center justify-center rounded-lg border border-white/10 bg-white/5 text-zinc-400"
            role="img"
            aria-label={ta('fileIcon', { name: file.name })}
          >
            <svg viewBox="0 0 24 24" class="h-5 w-5" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
              <path d="M14 2H6a2 2 0 00-2 2v16a2 2 0 002 2h12a2 2 0 002-2V8z" />
              <path d="M14 2v6h6" />
            </svg>
          </span>
        {/if}
        <span class="min-w-0">
          <span class="block max-w-[13rem] truncate text-[11px] font-medium text-zinc-200">{file.name}</span>
          <span class="block text-[10px] text-zinc-500">{formatFileSize(file.size)}</span>
        </span>
        <button
          type="button"
          onclick={() => onremove(index)}
          {disabled}
          aria-label={ta('remove', { name: file.name })}
          title={ta('remove', { name: file.name })}
          class="ml-1 inline-flex h-10 w-10 shrink-0 items-center justify-center rounded-full border border-white/10 bg-white/5 text-zinc-300 transition hover:bg-white/10 hover:text-rose-200 focus:outline-none focus-visible:ring-2 focus-visible:ring-sky-400/60 disabled:cursor-not-allowed disabled:opacity-50"
        >
          <svg viewBox="0 0 24 24" class="h-3.5 w-3.5" fill="none" stroke="currentColor" stroke-width="2.2" stroke-linecap="round" aria-hidden="true">
            <path d="M6 6l12 12M18 6L6 18" />
          </svg>
        </button>
      </li>
    {/each}
  </ul>
{/if}
