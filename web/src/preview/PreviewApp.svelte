<script lang="ts">
  import { onMount, tick } from 'svelte';
  import type { TranslationKey } from './lib/i18n';
  import { translate } from './lib/i18n';
  import {
    FONT_LABELS,
    LANGUAGE_NAMES,
    applyTheme,
    applyUrlOverrides,
    currentAccent,
    loadSettings,
    persistSettings,
    type PreviewSettings,
  } from './lib/theme';
  import type { AppsMode, PreviewUiState } from './lib/state';
  import { concepts, tasks, type MockConcept } from './lib/mock';
  import type { PrimaryView } from './lib/nav';
  import LabBar from './lib/LabBar.svelte';
  import AppShell from './lib/AppShell.svelte';
  import Toast from './lib/Toast.svelte';
  import OverviewView from './components/OverviewView.svelte';
  import TasksView from './components/TasksView.svelte';
  import AppsView from './components/AppsView.svelte';
  import KnowledgeView from './components/KnowledgeView.svelte';
  import SystemSheet from './sheets/SystemSheet.svelte';
  import NewTaskSheet from './sheets/NewTaskSheet.svelte';
  import ConceptSheet from './sheets/ConceptSheet.svelte';

  const variantKeyMap = {
    rail: 'lab.variant.rail',
    hud: 'lab.variant.hud',
    console: 'lab.variant.console',
  } as const;

  const paletteKeyMap = {
    cyan: 'lab.palette.cyan',
    amber: 'lab.palette.amber',
    matrix: 'lab.palette.matrix',
    magenta: 'lab.palette.magenta',
  } as const;

  function initialUi(): PreviewUiState {
    const params = typeof window !== 'undefined' ? new URLSearchParams(window.location.search) : null;
    const rawView = params?.get('view') ?? '';
    const view: PrimaryView = (['overview', 'tasks', 'apps', 'knowledge'] as string[]).includes(rawView)
      ? (rawView as PrimaryView)
      : 'overview';
    const rawApps = params?.get('apps') ?? '';
    const appsMode: AppsMode = (['apps', 'deployments', 'github', 'gaming'] as string[]).includes(rawApps)
      ? (rawApps as AppsMode)
      : 'apps';
    const taskParam = params?.get('task');
    const selectedTaskId = tasks.some((task) => task.id === taskParam)
      ? (taskParam as string)
      : tasks[0].id;
    return {
      view,
      appsMode,
      selectedTaskId,
      taskFilter: 'all',
      taskMobileCockpit: false,
      selectedAppId: '',
      selectedConceptId: '',
      knowledgeQuery: '',
      knowledgeType: '',
      showLint: false,
    };
  }

  let settings = $state<PreviewSettings>(applyUrlOverrides(loadSettings()));
  let ui = $state<PreviewUiState>(initialUi());
  let isMobile = $state(
    typeof window !== 'undefined' && window.matchMedia('(max-width: 767px)').matches
  );
  let controlsOpen = $state(typeof window !== 'undefined' && window.innerWidth >= 1280);
  let copied = $state(false);
  let toastMessage = $state('');
  let systemOpen = $state(false);
  let newTaskOpen = $state(false);
  let conceptOpen = $state(false);
  let selectedConcept = $state<MockConcept | null>(null);

  let toastTimer: ReturnType<typeof setTimeout> | null = null;
  let copiedTimer: ReturnType<typeof setTimeout> | null = null;

  const t = $derived((key: TranslationKey, vars?: Record<string, string | number>) =>
    translate(settings.lang, key, vars)
  );

  $effect(() => {
    applyTheme(settings);
  });

  onMount(() => {
    const media = window.matchMedia('(max-width: 767px)');
    const onChange = (event: MediaQueryListEvent) => {
      isMobile = event.matches;
      controlsOpen = false;
    };
    media.addEventListener('change', onChange);
    return () => {
      media.removeEventListener('change', onChange);
      if (toastTimer !== null) clearTimeout(toastTimer);
      if (copiedTimer !== null) clearTimeout(copiedTimer);
    };
  });

  function update(patch: Partial<PreviewSettings>) {
    Object.assign(settings, patch);
    persistSettings(settings);
  }

  function showToast(message: string) {
    if (toastTimer !== null) clearTimeout(toastTimer);
    toastMessage = message;
    toastTimer = setTimeout(() => {
      toastMessage = '';
      toastTimer = null;
    }, 2600);
  }

  function navigate(view: PrimaryView) {
    ui.view = view;
    ui.taskMobileCockpit = false;
    if (view === 'apps') {
      ui.appsMode = 'apps';
      ui.selectedAppId = '';
    }
    window.scrollTo(0, 0);
  }

  async function openKnowledge() {
    ui.view = 'knowledge';
    ui.taskMobileCockpit = false;
    window.scrollTo(0, 0);
    await tick();
    const input = document.getElementById('pv-kb-search') as HTMLInputElement | null;
    input?.focus();
  }

  function openTask(id: string) {
    ui.selectedTaskId = id;
    ui.taskMobileCockpit = true;
    ui.view = 'tasks';
    window.scrollTo(0, 0);
  }

  function openConcept(concept: MockConcept) {
    selectedConcept = concept;
    ui.selectedConceptId = concept.id;
    conceptOpen = true;
  }

  function buildSummary(): string {
    const accent = currentAccent(settings);
    const variantName = t(variantKeyMap[settings.variant]);
    const paletteName = settings.customAccent
      ? `${t('lab.palette.custom')} (${settings.palette} base)`
      : t(paletteKeyMap[settings.palette]);
    const densityName = t(
      settings.density === 'compact' ? 'lab.density.compact' : 'lab.density.comfortable'
    );
    const motionName = t(settings.motion ? 'lab.motion.on' : 'lab.motion.off');
    return [
      'Hub UI preview selection',
      `variant: ${settings.variant} — ${variantName}`,
      `font: ${settings.font} — ${FONT_LABELS[settings.font]}`,
      `palette: ${settings.customAccent ? 'custom' : settings.palette} — ${paletteName} (${accent})`,
      `density: ${settings.density} — ${densityName}`,
      `motion: ${settings.motion ? 'on' : 'off'} — ${motionName}`,
      `language: ${settings.lang} — ${LANGUAGE_NAMES[settings.lang]}`,
    ].join('\n');
  }

  function markCopied() {
    copied = true;
    if (copiedTimer !== null) clearTimeout(copiedTimer);
    copiedTimer = setTimeout(() => {
      copied = false;
      copiedTimer = null;
    }, 1800);
  }

  function fallbackCopy(text: string): boolean {
    const area = document.createElement('textarea');
    area.value = text;
    area.setAttribute('readonly', '');
    area.style.position = 'fixed';
    area.style.opacity = '0';
    document.body.appendChild(area);
    area.select();
    let ok = false;
    try {
      ok = document.execCommand('copy');
    } catch {
      ok = false;
    }
    area.remove();
    return ok;
  }

  async function copySummary() {
    const text = buildSummary();
    try {
      if (navigator.clipboard?.writeText) {
        await navigator.clipboard.writeText(text);
        markCopied();
        showToast(t('toast.summaryCopied'));
        return;
      }
    } catch {
      // Fall through to the selection-based fallback.
    }
    if (fallbackCopy(text)) {
      markCopied();
      showToast(t('toast.summaryCopied'));
    } else {
      showToast(t('toast.summaryFailed'));
    }
  }
</script>

<LabBar
  {settings}
  {t}
  update={update}
  onCopy={copySummary}
  {copied}
  {isMobile}
  {controlsOpen}
  onToggleControls={() => (controlsOpen = !controlsOpen)}
  onCloseControls={() => (controlsOpen = false)}
/>

<AppShell
  variant={settings.variant}
  {t}
  lang={settings.lang}
  view={ui.view}
  onNavigate={navigate}
  onOpenSettings={() => (systemOpen = true)}
  onOpenNewTask={() => (newTaskOpen = true)}
>
  {#if ui.view === 'overview'}
    <OverviewView
      {t}
      lang={settings.lang}
      {ui}
      navigate={navigate}
      openKnowledge={openKnowledge}
      openTask={openTask}
      openNewTask={() => (newTaskOpen = true)}
      openSystem={() => (systemOpen = true)}
    />
  {:else if ui.view === 'tasks'}
    <TasksView
      {t}
      lang={settings.lang}
      {ui}
      openNewTask={() => (newTaskOpen = true)}
      openTask={openTask}
      showToast={showToast}
    />
  {:else if ui.view === 'apps'}
    <AppsView {t} lang={settings.lang} {ui} showToast={showToast} />
  {:else}
    <KnowledgeView
      {t}
      lang={settings.lang}
      {ui}
      openConcept={openConcept}
    />
  {/if}
</AppShell>

<SystemSheet
  open={systemOpen}
  onclose={() => (systemOpen = false)}
  {t}
  {settings}
  update={update}
  showToast={showToast}
/>

<NewTaskSheet
  open={newTaskOpen}
  onclose={() => (newTaskOpen = false)}
  {t}
  showToast={showToast}
/>

<ConceptSheet
  open={conceptOpen}
  onclose={() => (conceptOpen = false)}
  {t}
  concept={selectedConcept}
/>

<Toast message={toastMessage} />
