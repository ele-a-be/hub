<script lang="ts">
  import Icon from './Icon.svelte';

  let { message = '' }: { message?: string } = $props();
</script>

<div class="pv-toast-wrap" role="status" aria-live="polite" aria-atomic="true">
  {#if message}
    <div class="pv-toast">
      <Icon name="check" size={15} />
      <span>{message}</span>
    </div>
  {/if}
</div>
