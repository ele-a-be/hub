<script lang="ts">
  import { onMount, tick } from 'svelte';
  import AuthScreen from './lib/AuthScreen.svelte';
  import Icon from './lib/Icon.svelte';
  import NewTaskSheet from './lib/NewTaskSheet.svelte';
  import SettingsSheet from './lib/SettingsSheet.svelte';
  import CommandPalette from './lib/CommandPalette.svelte';
  import OverviewView from './lib/views/OverviewView.svelte';
  import TasksView from './lib/views/TasksView.svelte';
  import TaskCockpit from './lib/TaskCockpit.svelte';
  import AppsView from './lib/views/AppsView.svelte';
  import KnowledgeView from './lib/views/KnowledgeView.svelte';
  import { initRouter, navigate, router } from './lib/router.svelte';
  import { focusViewHeading, roving } from './lib/a11y';
  import { settings, t } from './lib/settings.svelte';

  type Meter = { status?: string; percent?: number; resetsAt?: string };
  type Usage = { rolling?: Meter; weekly?: Meter; monthly?: Meter };
  type Service = { id: string; name: string; active: boolean };
  type Host = {
    hostname: string;
    uptime_seconds: number;
    loadavg: string;
    mem_total_kb: number;
    mem_available_kb: number;
    mem_used_kb: number;
  };
  type Overview = {
    host: Host;
    services: Service[];
    meta: { version: string; alert_email: string; from_email: string; environment: string };
    generated_at: string;
  };
  type AuthStatus = {
    authenticated: boolean;
    has_passkey: boolean;
    passkey_count: number;
    bootstrap: boolean;
    push_subscriptions: number;
    elevated: boolean;
    user: { name: string; display_name: string };
  };

  let auth = $state<AuthStatus | null>(null);
  let authLoading = $state(true);
  let authError = $state<string | null>(null);
  let overview = $state<Overview | null>(null);
  let usage = $state<Usage | null>(null);
  let overviewError = $state<string | null>(null);
  let usageError = $state<string | null>(null);
  let lastUpdated = $state('');
  let pushCount = $state(0);
  let logoutBusy = $state(false);
  let newTaskOpen = $state(false);
  let settingsOpen = $state(false);
  let paletteOpen = $state(false);

  const navItems = [
    { view: 'overview' as const, href: '/', icon: 'overview', key: 'nav.overview' as const },
    { view: 'tasks' as const, href: '/tasks', icon: 'tasks', key: 'nav.tasks' as const },
    { view: 'apps' as const, href: '/apps', icon: 'apps', key: 'nav.apps' as const },
    { view: 'knowledge' as const, href: '/knowledge', icon: 'knowledge', key: 'nav.knowledge' as const },
  ];

  const appsTabKeys = {
    apps: 'apps.title',
    deployments: 'apps.tab.deployments',
    github: 'apps.tab.github',
    gaming: 'gaming.title',
  } as const;

  let routeLabel = $derived.by(() => {
    const route = router.route;
    if (route.view === 'overview') return t('nav.overview');
    if (route.view === 'tasks') return route.taskId ? t('nav.tasks') : t('nav.tasks');
    if (route.view === 'apps') return t(appsTabKeys[route.appsTab]);
    return t('nav.knowledge');
  });

  let servicesDown = $derived((overview?.services ?? []).filter((service) => !service.active).length);
  let statusLabel = $derived.by(() => {
    if (!overview) return t('status.online');
    if (servicesDown > 0) return t('status.degraded', { n: servicesDown });
    return t('status.allNominal');
  });
  let userInitial = $derived((auth?.user.display_name || auth?.user.name || '?').slice(0, 1).toUpperCase());

  let routeKey = $derived(`${router.route.view}:${router.route.taskId}:${router.route.appsTab}`);
  let previousAuthed = false;
  let sawSignInScreen = false;
  let lastRouteKey = '';

  $effect(() => {
    const status = auth;
    const authed = Boolean(status?.authenticated);
    const key = routeKey;
    if (status && !authed && !authLoading) sawSignInScreen = true;
    if (!authed) {
      previousAuthed = false;
      return;
    }
    if (!previousAuthed) {
      previousAuthed = true;
      lastRouteKey = key;
      if (sawSignInScreen) {
        sawSignInScreen = false;
        void tick().then(() => focusViewHeading());
      }
      return;
    }
    if (key === lastRouteKey) return;
    lastRouteKey = key;
    void tick().then(() => {
      if (routeKey === key) focusViewHeading();
    });
  });

  async function getJSON<T>(url: string, init?: RequestInit): Promise<T> {
    const response = await fetch(url, init);
    const body = await response.json().catch(() => ({}));
    if (!response.ok) {
      throw new Error((body as { error?: string }).error || `HTTP ${response.status}`);
    }
    return body as T;
  }

  let retryTimer: ReturnType<typeof setTimeout> | null = null;

  function errorMessage(error: unknown) {
    return error instanceof Error ? error.message : 'unavailable';
  }

  function scheduleRetry() {
    if (retryTimer !== null) return;
    retryTimer = setTimeout(() => {
      retryTimer = null;
      if (auth?.authenticated) void refreshData();
    }, 3000);
  }

  async function refreshData() {
    if (!auth?.authenticated) return;
    const [overviewResult, usageResult, pushResult] = await Promise.allSettled([
      getJSON<Overview>('/api/overview'),
      getJSON<Usage>('/api/usage'),
      getJSON<{ public_key: string; subscriptions: number }>('/api/push/key'),
    ]);
    let updated = false;
    if (overviewResult.status === 'fulfilled') {
      overview = overviewResult.value;
      overviewError = null;
      updated = true;
    } else {
      const message = errorMessage(overviewResult.reason);
      if (message === 'authentication_required') {
        await loadAuth();
        return;
      }
      overviewError = message;
      scheduleRetry();
    }
    if (usageResult.status === 'fulfilled') {
      usage = usageResult.value;
      usageError = null;
      updated = true;
    } else {
      const message = errorMessage(usageResult.reason);
      if (message === 'authentication_required') {
        await loadAuth();
        return;
      }
      usageError = message;
    }
    if (pushResult.status === 'fulfilled') {
      pushCount = pushResult.value.subscriptions;
    } else {
      const message = errorMessage(pushResult.reason);
      if (message === 'authentication_required') {
        await loadAuth();
        return;
      }
    }
    if (updated) {
      lastUpdated = new Date().toLocaleTimeString(settings.lang, { hour: '2-digit', minute: '2-digit' });
    }
  }

  async function loadAuth() {
    authLoading = true;
    authError = null;
    try {
      auth = await getJSON<AuthStatus>('/api/auth/status');
      if (auth.authenticated) {
        await refreshData();
      } else {
        overview = null;
        usage = null;
      }
    } catch (error) {
      authError = error instanceof Error ? error.message : t('auth.errNetwork');
    } finally {
      authLoading = false;
    }
  }

  async function logout() {
    logoutBusy = true;
    try {
      await fetch('/api/auth/logout', { method: 'POST' });
      settingsOpen = false;
      paletteOpen = false;
      newTaskOpen = false;
      await loadAuth();
    } finally {
      logoutBusy = false;
    }
  }

  function handleKeydown(event: KeyboardEvent) {
    if (!auth?.authenticated) return;
    const target = event.target as HTMLElement | null;
    const typing =
      target &&
      (target.tagName === 'INPUT' ||
        target.tagName === 'TEXTAREA' ||
        target.tagName === 'SELECT' ||
        target.isContentEditable);
    if ((event.metaKey || event.ctrlKey) && event.key.toLowerCase() === 'k') {
      event.preventDefault();
      if (paletteOpen) paletteOpen = false;
      else if (!settingsOpen && !newTaskOpen) paletteOpen = true;
      return;
    }
    if (event.key === '/' && !typing && !event.metaKey && !event.ctrlKey && !event.altKey) {
      if (!paletteOpen && !settingsOpen && !newTaskOpen) {
        event.preventDefault();
        paletteOpen = true;
      }
    }
  }

  $effect(() => {
    document.title = `${routeLabel} · ele-a-be Hub`;
  });

  onMount(() => {
    const stopRouter = initRouter();
    const params = new URLSearchParams(window.location.search);
    if (params.has('github_app')) {
      navigate(`/apps/github?${params.toString()}`, { replace: true });
    }
    void loadAuth();
    const timer = setInterval(() => {
      if (auth?.authenticated && !document.hidden) void refreshData();
    }, 15000);
    const onVisibility = () => {
      if (!document.hidden && auth?.authenticated) void refreshData();
    };
    window.addEventListener('keydown', handleKeydown);
    document.addEventListener('visibilitychange', onVisibility);
    return () => {
      stopRouter();
      clearInterval(timer);
      window.removeEventListener('keydown', handleKeydown);
      document.removeEventListener('visibilitychange', onVisibility);
      if (retryTimer !== null) clearTimeout(retryTimer);
    };
  });
</script>

<svelte:head>
  <title>ele-a-be Hub</title>
</svelte:head>

{#if authLoading && !auth}
  <div class="boot-screen" role="status">
    <span class="dot accent pulse"></span>
    <span>{t('auth.connecting')}</span>
  </div>
{:else if authError && !auth}
  <div class="auth-wrap">
    <div class="auth-card-wrap">
      <div class="auth-brand">
        <span class="brand-mark" aria-hidden="true">ea</span>
        <div class="brand-copy">
          <span class="brand-name">ele-a-be</span>
          <span class="brand-badge">{t('brand.hub')}</span>
        </div>
      </div>
      <div class="auth-panel">
        <p class="auth-kicker">{t('auth.errNetwork')}</p>
        <h1 class="auth-title">{t('auth.connecting')}</h1>
        <p class="auth-desc">{authError}</p>
        <button type="button" class="btn btn-primary btn-block top-gap" onclick={() => void loadAuth()}>
          {t('common.retry')}
        </button>
      </div>
    </div>
  </div>
{:else if auth && !auth.authenticated}
  <AuthScreen status={auth} onauthed={loadAuth} />
{:else if auth}
  <a class="skip-link" href="#main-content">{t('a11y.skip')}</a>
  <div class="app-shell">
    <aside class="sidebar" aria-label={t('a11y.sidebar')}>
      <a class="sidebar-brand" href="/" aria-label="ele-a-be Hub">
        <span class="brand-mark" aria-hidden="true">ea</span>
        <span class="brand-copy">
          <span class="brand-name">ele-a-be</span>
          <span class="brand-badge">{t('brand.hub')}</span>
        </span>
      </a>

      <nav
        class="side-nav"
        aria-label={t('a11y.primaryNav')}
        {@attach roving({ orientation: 'vertical' })}
      >
        {#each navItems as item (item.view)}
          <a
            href={item.href}
            class={`nav-item ${router.route.view === item.view ? 'active' : ''}`}
            aria-current={router.route.view === item.view ? 'page' : undefined}
            data-roving-item
          >
            <Icon name={item.icon} size={17} />
            <span>{t(item.key)}</span>
          </a>
        {/each}
      </nav>

      <div class="sidebar-foot">
        <div class="side-status">
          <span class={`dot ${servicesDown > 0 ? 'warn' : 'ok'}`}></span>
          <span>{statusLabel}</span>
        </div>
        <button type="button" class="nav-item" onclick={() => (settingsOpen = true)}>
          <Icon name="settings" size={17} />
          <span>{t('nav.system')}</span>
        </button>
        <div class="side-user">
          <span class="avatar" aria-hidden="true">{userInitial}</span>
          <div class="side-user-text">
            <strong>{auth.user.display_name || auth.user.name}</strong>
            <span>{t('user.session')}</span>
          </div>
          <button
            type="button"
            class="btn-icon"
            aria-label={t('system.logout')}
            title={t('system.logout')}
            disabled={logoutBusy}
            onclick={() => void logout()}
          >
            <Icon name="logout" size={16} />
          </button>
        </div>
      </div>
    </aside>

    <div class="main-col">
      <header class="topbar">
        <div class="topbar-inner">
          <div class="topbar-left desktop-only">
            <div class="breadcrumb">
              <span>ele-a-be</span>
              <span class="sep">/</span>
              <strong>{routeLabel}</strong>
            </div>
          </div>

          <div class="topbar-right desktop-only">
            {#if lastUpdated}
              <span class="updated-text">{t('context.updated', { time: lastUpdated })}</span>
            {/if}
            <button
              type="button"
              class="search-trigger"
              aria-label={t('shell.searchAria')}
              aria-keyshortcuts="Meta+K Control+K"
              onclick={() => (paletteOpen = true)}
            >
              <Icon name="search" size={14} />
              <span>{t('shell.searchPlaceholder')}</span>
              <span class="kbd">⌘K</span>
            </button>
            <button type="button" class="btn btn-primary btn-sm" onclick={() => (newTaskOpen = true)}>
              <Icon name="plus" size={14} />
              <span>{t('tasks.new')}</span>
            </button>
          </div>

          <a class="mobile-brand mobile-only" href="/">
            <span class="brand-mark" aria-hidden="true">ea</span>
            <span>ele-a-be</span>
          </a>

          <div class="topbar-right mobile-only">
            <button
              type="button"
              class="btn-icon"
              aria-label={t('shell.searchAria')}
              aria-keyshortcuts="Meta+K Control+K"
              onclick={() => (paletteOpen = true)}
            >
              <Icon name="search" size={18} />
            </button>
            <button
              type="button"
              class="btn btn-primary btn-sm"
              aria-label={t('tasks.new')}
              onclick={() => (newTaskOpen = true)}
            >
              <Icon name="plus" size={15} />
              <span>{t('tasks.new')}</span>
            </button>
            <button
              type="button"
              class="btn-icon"
              aria-label={t('a11y.openSettings')}
              onclick={() => (settingsOpen = true)}
            >
              <Icon name="settings" size={18} />
            </button>
          </div>
        </div>
      </header>

      <main id="main-content" class="content" tabindex="-1" aria-label={routeLabel}>
        {#key `${router.route.view}:${router.route.taskId}:${router.route.appsTab}`}
          <div class="view-enter">
            {#if router.route.view === 'overview'}
              <OverviewView {overview} {usage} {overviewError} {usageError} />
            {:else if router.route.view === 'tasks' && router.route.taskId}
              <TaskCockpit taskId={router.route.taskId} />
            {:else if router.route.view === 'tasks'}
              <TasksView onnewtask={() => (newTaskOpen = true)} />
            {:else if router.route.view === 'apps'}
              <AppsView tab={router.route.appsTab} />
            {:else}
              <KnowledgeView />
            {/if}
          </div>
        {/key}
      </main>
    </div>
  </div>

  <nav
    class="bottom-nav"
    aria-label={t('a11y.primaryNav')}
    {@attach roving({ orientation: 'horizontal' })}
  >
    {#each navItems as item (item.view)}
      <a
        href={item.href}
        class={`bottom-nav-item ${router.route.view === item.view ? 'active' : ''}`}
        aria-current={router.route.view === item.view ? 'page' : undefined}
        data-roving-item
      >
        <Icon name={item.icon} size={19} />
        <span>{t(item.key)}</span>
      </a>
    {/each}
  </nav>

  <NewTaskSheet
    open={newTaskOpen}
    onclose={() => (newTaskOpen = false)}
    oncreated={(id) => navigate(`/tasks/${id}`)}
  />
  <SettingsSheet
    open={settingsOpen}
    onclose={() => (settingsOpen = false)}
    {auth}
    {pushCount}
    onrefresh={refreshData}
    onlogout={logout}
  />
  <CommandPalette
    open={paletteOpen}
    onclose={() => (paletteOpen = false)}
    onNewTask={() => (newTaskOpen = true)}
    onOpenSettings={() => (settingsOpen = true)}
  />
{/if}
