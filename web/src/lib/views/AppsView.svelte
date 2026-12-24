<script lang="ts">
  import AppsList from './apps/AppsList.svelte';
  import DeploymentsView from './apps/DeploymentsView.svelte';
  import GitHubView from './apps/GitHubView.svelte';
  import GamingView from './apps/GamingView.svelte';
  import Icon from '../Icon.svelte';
  import { roving } from '../a11y';
  import { t } from '../settings.svelte';
  import type { AppsTab } from '../router.svelte';

  let { tab }: { tab: AppsTab } = $props();

  const tabs = [
    { id: 'apps' as const, href: '/apps', label: 'apps.title' as const, icon: 'apps' },
    { id: 'deployments' as const, href: '/apps/deployments', label: 'apps.tab.deployments' as const, icon: 'layers' },
    { id: 'github' as const, href: '/apps/github', label: 'apps.tab.github' as const, icon: 'terminal' },
    { id: 'gaming' as const, href: '/apps/gaming', label: 'gaming.title' as const, icon: 'gamepad' },
  ] as const;
</script>

<div class="page-head">
  <div>
    <h1 class="page-title">{t('apps.title')}</h1>
    <p class="page-sub">{t('apps.subtitle')}</p>
  </div>
</div>

<nav class="tabs" aria-label={t('apps.title')} {@attach roving({ orientation: 'horizontal' })}>
  {#each tabs as item (item.id)}
    <a href={item.href} class={`tab ${tab === item.id ? 'active' : ''}`} aria-current={tab === item.id ? 'page' : undefined} data-roving-item>
      <Icon name={item.icon} size={15} />
      {t(item.label)}
    </a>
  {/each}
</nav>

{#if tab === 'apps'}
  <AppsList />
{:else if tab === 'deployments'}
  <DeploymentsView />
{:else if tab === 'github'}
  <GitHubView />
{:else}
  <GamingView />
{/if}
