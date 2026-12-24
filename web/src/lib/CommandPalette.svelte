<script lang="ts">
  import { tick } from 'svelte';
  import Icon from './Icon.svelte';
  import { trapTab } from './a11y';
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
  let opener: HTMLElement | null = null;
  let lastOpen = false;

  const uid = $props.id();
  const listId = `${uid}-list`;
  const helpId = `${uid}-help`;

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

  function restoreOpener() {
    const target = opener;
    opener = null;
    if (!target?.isConnected) return;
    queueMicrotask(() => {
      const focused = document.activeElement;
      if (!focused || focused === document.body || dialog?.contains(focused)) {
        target.focus({ preventScroll: false });
      }
    });
  }

  $effect(() => {
    if (!dialog) return;
    if (open && !lastOpen) {
      lastOpen = true;
      query = '';
      activeIndex = 0;
      opener = document.activeElement instanceof HTMLElement ? document.activeElement : null;
      if (!dialog.open) dialog.showModal();
      void tick().then(() => input?.focus());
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
    } else if (!open && lastOpen) {
      lastOpen = false;
      if (dialog.open) dialog.close();
      restoreOpener();
    }
  });

  $effect(() => {
    if (activeIndex >= flat.length) activeIndex = 0;
    if (activeIndex < 0) activeIndex = 0;
  });

  $effect(() => {
    const item = flat[activeIndex];
    if (!open || !item) return;
    document.getElementById(`${uid}-${item.id}`)?.scrollIntoView({ block: 'nearest' });
  });

  function runItem(item: PaletteItem) {
    onclose();
    window.setTimeout(() => item.run(), 0);
  }

  function onKeydown(event: KeyboardEvent) {
    if (event.key === 'Escape') return;
    if (event.altKey || event.ctrlKey || event.metaKey) return;
    if (!flat.length) return;
    if (event.key === 'ArrowDown') {
      event.preventDefault();
      activeIndex = (activeIndex + 1) % flat.length;
    } else if (event.key === 'ArrowUp') {
      event.preventDefault();
      activeIndex = (activeIndex - 1 + flat.length) % flat.length;
    } else if (event.key === 'Home') {
      event.preventDefault();
      activeIndex = 0;
    } else if (event.key === 'End') {
      event.preventDefault();
      activeIndex = flat.length - 1;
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
  onkeydown={(event) => {
    if (dialog && event.key === 'Tab' && !event.defaultPrevented) trapTab(event, dialog);
  }}
  oncancel={(event) => {
    event.preventDefault();
    onclose();
  }}
  onclose={() => {
    lastOpen = false;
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
      aria-expanded={open}
      aria-haspopup="listbox"
      aria-controls={listId}
      aria-autocomplete="list"
      aria-activedescendant={flat[activeIndex] ? `${uid}-${flat[activeIndex].id}` : undefined}
      aria-describedby={helpId}
      placeholder={t('palette.placeholder')}
      aria-label={t('palette.placeholder')}
      autocomplete="off"
      spellcheck="false"
      oninput={() => (activeIndex = 0)}
      onkeydown={onKeydown}
    />
    <span class="kbd" aria-hidden="true">Esc</span>
  </div>
  <p id={helpId} class="sr-only">{t('a11y.paletteHelp')}</p>

  <div id={listId} class="palette-list" role="listbox" aria-label={t('palette.title')}>
    {#if flat.length === 0}
      <p class="palette-empty" role="status">
        {tasksLoading ? t('palette.loading') : t('palette.empty')}
      </p>
    {:else}
      {#each grouped as group (group.key)}
        <div role="group" aria-labelledby={`${uid}-group-${group.key}`}>
          <p id={`${uid}-group-${group.key}`} class="palette-group-label">{group.label}</p>
          {#each group.items as item (item.id)}
            <button
              id={`${uid}-${item.id}`}
              type="button"
              role="option"
              tabindex="-1"
              aria-selected={flat.indexOf(item) === activeIndex}
              class={`palette-item ${flat.indexOf(item) === activeIndex ? 'active' : ''}`}
              onmousedown={(event) => event.preventDefault()}
              onmouseenter={() => (activeIndex = flat.indexOf(item))}
              onclick={() => runItem(item)}
            >
              <span class="palette-icon"><Icon name={item.icon} size={16} /></span>
              <span class="palette-item-main">
                <strong>{item.label}</strong>
                {#if item.sub}<small>{item.sub}</small>{/if}
              </span>
              {#if flat.indexOf(item) === activeIndex}<span class="kbd" aria-hidden="true">↵</span>{/if}
            </button>
          {/each}
        </div>
      {/each}
    {/if}
  </div>

  <div class="palette-foot">
    <span>{t('palette.hint')}</span>
    {#if router.route.view}<span class="mono">ele-a-be</span>{/if}
  </div>
</dialog>
