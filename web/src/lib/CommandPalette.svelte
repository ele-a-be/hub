<script lang="ts">
  import Icon from './Icon.svelte';
  import { navigate, router } from './router.svelte';
  import { t } from './settings.svelte';

  type Task = { id: string; title: string; status: string; repo?: string; agent: string; updated_at: string };
  type PaletteItem = {
    id: string;
    group: 'pages' | 'actions' | 'tasks';
    label: string;
    sub?: string;
    icon: string;
    run: () => void;
  };

  type Props = {
    open: boolean;
    onclose: () => void;
    onNewTask: () => void;
    onOpenSettings: () => void;
  };

  let { open, onclose, onNewTask, onOpenSettings }: Props = $props();

  let dialog = $state<HTMLDialogElement>();
  let input = $state<HTMLInputElement>();
  let query = $state('');
  let tasks = $state<Task[]>([]);
  let tasksLoading = $state(false);
  let activeIndex = $state(0);
  let loadedTasks = false;

  const pages: PaletteItem[] = [
    { id: 'page-overview', group: 'pages', label: 'nav.overview', icon: 'overview', run: () => navigate('/') },
    { id: 'page-tasks', group: 'pages', label: 'nav.tasks', icon: 'tasks', run: () => navigate('/tasks') },
    { id: 'page-apps', group: 'pages', label: 'nav.apps', icon: 'apps', run: () => navigate('/apps') },
    { id: 'page-deployments', group: 'pages', label: 'apps.tab.deployments', icon: 'layers', run: () => navigate('/apps/deployments') },
    { id: 'page-github', group: 'pages', label: 'github.title', icon: 'terminal', run: () => navigate('/apps/github') },
    { id: 'page-gaming', group: 'pages', label: 'gaming.title', icon: 'gamepad', run: () => navigate('/apps/gaming') },
    { id: 'page-knowledge', group: 'pages', label: 'nav.knowledge', icon: 'knowledge', run: () => navigate('/knowledge') },
  ];

  const actions: PaletteItem[] = [
    { id: 'action-new-task', group: 'actions', label: 'palette.newTask', icon: 'plus', run: () => onNewTask() },
    { id: 'action-settings', group: 'actions', label: 'palette.settings', icon: 'settings', run: () => onOpenSettings() },
    {
      id: 'action-search-kb',
      group: 'actions',
      label: 'palette.searchKb',
      icon: 'search',
      run: () => {
        navigate('/knowledge');
        window.setTimeout(() => document.getElementById('kb-search')?.focus(), 80);
      },
    },
  ];

  let items = $derived.by<PaletteItem[]>(() => {
    const q = query.trim().toLowerCase();
    const mapItem = (item: PaletteItem): PaletteItem => ({ ...item, label: t(item.label as any) });
    const match = (item: PaletteItem) => !q || `${item.label} ${item.sub ?? ''}`.toLowerCase().includes(q);
    const result: PaletteItem[] = [...pages, ...actions].map(mapItem).filter(match);
    if (q) {
      const taskItems = tasks
        .filter((task) => `${task.title} ${task.repo ?? ''} ${task.agent}`.toLowerCase().includes(q))
        .slice(0, 6)
        .map((task) => ({
          id: `task-${task.id}`,
          group: 'tasks' as const,
          label: task.title || task.id,
          sub: `${task.repo || 'generic'} · ${task.agent} · ${task.status}`,
          icon: 'tasks',
          run: () => navigate(`/tasks/${task.id}`),
        }));
      result.push(...taskItems);
    }
    return result;
  });

  let grouped = $derived.by(() => {
    const groups: { key: 'pages' | 'actions' | 'tasks'; label: string; items: PaletteItem[] }[] = [
      { key: 'pages', label: t('palette.pages'), items: items.filter((item) => item.group === 'pages') },
      { key: 'actions', label: t('palette.actions'), items: items.filter((item) => item.group === 'actions') },
      { key: 'tasks', label: t('palette.tasks'), items: items.filter((item) => item.group === 'tasks') },
    ];
    return groups.filter((group) => group.items.length > 0);
  });

  let flat = $derived(grouped.flatMap((group) => group.items));

  $effect(() => {
    if (!dialog) return;
    if (open && !dialog.open) {
      query = '';
      activeIndex = 0;
      dialog.showModal();
      window.setTimeout(() => input?.focus(), 0);
      if (!loadedTasks) {
        loadedTasks = true;
        tasksLoading = true;
        fetch('/api/tasks')
          .then((response) => (response.ok ? response.json() : { tasks: [] }))
          .then((data) => {
            tasks = Array.isArray(data.tasks) ? data.tasks : [];
          })
          .catch(() => {
            tasks = [];
          })
          .finally(() => {
            tasksLoading = false;
          });
      }
    } else if (!open && dialog.open) {
      dialog.close();
    }
  });

  $effect(() => {
    if (activeIndex >= flat.length) activeIndex = 0;
  });

  function runItem(item: PaletteItem) {
    onclose();
    window.setTimeout(() => item.run(), 0);
  }

  function onKeydown(event: KeyboardEvent) {
    if (!flat.length) return;
    if (event.key === 'ArrowDown') {
      event.preventDefault();
      activeIndex = (activeIndex + 1) % flat.length;
    } else if (event.key === 'ArrowUp') {
      event.preventDefault();
      activeIndex = (activeIndex - 1 + flat.length) % flat.length;
    } else if (event.key === 'Enter') {
      event.preventDefault();
      const item = flat[activeIndex];
      if (item) runItem(item);
    }
  }

  function onBackdrop(event: MouseEvent) {
    if (event.target === dialog) onclose();
  }
</script>

<dialog
  bind:this={dialog}
  class="palette-dialog palette"
  aria-label={t('palette.title')}
  oncancel={(event) => {
    event.preventDefault();
    onclose();
  }}
  onclose={() => {
    if (open) onclose();
  }}
  onclick={onBackdrop}
>
  <div class="palette-search">
    <Icon name="search" size={17} />
    <input
      bind:this={input}
      bind:value={query}
      type="text"
      role="combobox"
      aria-expanded="true"
      aria-controls="palette-list"
      aria-autocomplete="list"
      aria-activedescendant={flat[activeIndex] ? `palette-${flat[activeIndex].id}` : undefined}
      placeholder={t('palette.placeholder')}
      autocomplete="off"
      spellcheck="false"
      oninput={() => (activeIndex = 0)}
      onkeydown={onKeydown}
    />
    <span class="kbd">Esc</span>
  </div>

  <div id="palette-list" class="palette-list" role="listbox" aria-label={t('palette.title')}>
    {#if flat.length === 0}
      <p class="palette-empty">
        {tasksLoading ? t('palette.loading') : t('palette.empty')}
      </p>
    {:else}
      {#each grouped as group (group.key)}
        <p class="palette-group-label">{group.label}</p>
        {#each group.items as item (item.id)}
          <button
            id={`palette-${item.id}`}
            type="button"
            role="option"
            aria-selected={flat.indexOf(item) === activeIndex}
            class={`palette-item ${flat.indexOf(item) === activeIndex ? 'active' : ''}`}
            onmouseenter={() => (activeIndex = flat.indexOf(item))}
            onclick={() => runItem(item)}
          >
            <span class="palette-icon"><Icon name={item.icon} size={16} /></span>
            <span class="palette-item-main">
              <strong>{item.label}</strong>
              {#if item.sub}<small>{item.sub}</small>{/if}
            </span>
            {#if flat.indexOf(item) === activeIndex}<span class="kbd">↵</span>{/if}
          </button>
        {/each}
      {/each}
    {/if}
  </div>

  <div class="palette-foot">
    <span>{t('palette.hint')}</span>
    {#if router.route.view}<span class="mono">ele-a-be</span>{/if}
  </div>
</dialog>
