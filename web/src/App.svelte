<script lang="ts">
  import { onMount } from 'svelte';
  import AuthScreen from './lib/AuthScreen.svelte';
  import TasksPanel from './lib/TasksPanel.svelte';
  import AppsPanel from './lib/AppsPanel.svelte';
  import DeploymentsPanel from './lib/DeploymentsPanel.svelte';
  import GitHubPanel from './lib/GitHubPanel.svelte';
  import KnowledgePanel from './lib/KnowledgePanel.svelte';
  import GamingPanel from './lib/GamingPanel.svelte';
  import TaskCockpit from './lib/TaskCockpit.svelte';
  import { b64urlToBytes, prepareRequestOptions, serializeAssertion } from './lib/webauthn';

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

  let taskId = $state('');
  let auth = $state<AuthStatus | null>(null);
  let authLoading = $state(true);
  let authError = $state<string | null>(null);

  let overview = $state<Overview | null>(null);
  let usage = $state<Usage | null>(null);
  let overviewError = $state<string | null>(null);
  let usageError = $state<string | null>(null);
  let lastUpdated = $state('');

  let emailState = $state<'idle' | 'sending' | 'sent' | 'error'>('idle');
  let emailMessage = $state('');
  let pushState = $state<'idle' | 'subscribing' | 'error'>('idle');
  let pushMessage = $state('');
  let pushCount = $state(0);
  let pushThisDevice = $state(false);
  let pushTestMessage = $state('');
  let pushTesting = $state(false);
  let pairCode = $state('');
  let pairExpires = $state('');
  let pairError = $state('');
  let pairBusy = $state(false);
  let logoutBusy = $state(false);

  let memoryPercent = $derived(
    overview && overview.host.mem_total_kb > 0
      ? Math.round((overview.host.mem_used_kb / overview.host.mem_total_kb) * 100)
      : 0
  );
  let meterList = $derived(
    usage
      ? [
          { key: 'rolling', label: 'Rolling 5h', hint: '5-hour window', meter: usage.rolling },
          { key: 'weekly', label: 'Weekly', hint: 'Resets Monday 00:00 UTC', meter: usage.weekly },
          { key: 'monthly', label: 'Monthly', hint: 'Monthly billing cycle', meter: usage.monthly },
        ]
      : []
  );

  async function getJSON<T>(url: string, init?: RequestInit): Promise<T> {
    const response = await fetch(url, init);
    const body = await response.json().catch(() => ({}));
    if (!response.ok) {
      throw new Error((body as { error?: string }).error || `HTTP ${response.status}`);
    }
    return body as T;
  }

  function syncRoute() {
    const match = window.location.pathname.match(/^\/tasks\/([^/]+)\/?$/);
    taskId = match ? decodeURIComponent(match[1]) : '';
  }

  async function loadAuth() {
    authLoading = true;
    authError = null;
    try {
      auth = await getJSON<AuthStatus>('/api/auth/status');
      if (auth.authenticated) {
        await refreshData();
        void syncDevicePush();
      } else {
        overview = null;
        usage = null;
      }
    } catch (error) {
      authError = error instanceof Error ? error.message : 'Hub is unreachable';
    } finally {
      authLoading = false;
    }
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
      lastUpdated = new Date().toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' });
    }
  }

  async function syncDevicePush() {
    if (!('serviceWorker' in navigator) || !('PushManager' in window)) return;
    try {
      const registration = await navigator.serviceWorker.ready;
      pushThisDevice = !!(await registration.pushManager.getSubscription());
    } catch {
      pushThisDevice = false;
    }
  }

  async function stepUpLogin() {
    const begin = await getJSON<{ ceremony_id: string; options: any }>('/api/auth/login/begin', { method: 'POST' });
    const credential = await navigator.credentials.get({ publicKey: prepareRequestOptions(begin.options) });
    if (!credential) throw new Error('Passkey prompt was cancelled.');
    await getJSON(`/api/auth/login/finish?ceremony=${encodeURIComponent(begin.ceremony_id)}`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(serializeAssertion(credential as PublicKeyCredential)),
    });
    auth = await getJSON<AuthStatus>('/api/auth/status');
  }

  async function sendTestEmail() {
    emailState = 'sending';
    emailMessage = '';
    try {
      const result = await getJSON<{ id?: string }>('/api/email/test', { method: 'POST' });
      emailState = 'sent';
      emailMessage = result.id ? `Delivered to Resend (${result.id.slice(0, 8)}…)` : 'Queued';
    } catch (error) {
      emailState = 'error';
      emailMessage = error instanceof Error ? error.message : 'Send failed';
    }
  }

  async function enablePush() {
    pushMessage = '';
    pushState = 'idle';
    if (
      !('serviceWorker' in navigator) ||
      !('PushManager' in window) ||
      !('Notification' in window)
    ) {
      pushState = 'error';
      pushMessage = 'This browser does not support Web Push.';
      return;
    }
    pushState = 'subscribing';
    try {
      const permission = await Notification.requestPermission();
      if (permission !== 'granted') throw new Error('Notification permission was not granted.');
      const registration = await navigator.serviceWorker.ready;
      const { public_key } = await getJSON<{ public_key: string }>('/api/push/key');
      let subscription = await registration.pushManager.getSubscription();
      if (!subscription) {
        subscription = await registration.pushManager.subscribe({
          userVisibleOnly: true,
          applicationServerKey: b64urlToBytes(public_key),
        });
      }
      await getJSON('/api/push/subscribe', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify(subscription.toJSON()),
      });
      pushThisDevice = true;
      pushMessage = 'Push notifications are enabled on this device.';
      await refreshData();
    } catch (error) {
      pushState = 'error';
      pushMessage = error instanceof Error ? error.message : 'Push subscription failed.';
    }
  }

  async function sendTestPush() {
    pushTesting = true;
    pushTestMessage = '';
    try {
      const result = await getJSON<{ sent: number; failed: number; subscriptions: number }>('/api/push/test', { method: 'POST' });
      if (result.subscriptions === 0) {
        pushTestMessage = 'No devices subscribed yet. Enable push on this device first.';
      } else {
        pushTestMessage = `Sent to ${result.sent} of ${result.subscriptions} device(s)${result.failed ? `, ${result.failed} failed` : ''}.`;
      }
      await refreshData();
    } catch (error) {
      pushTestMessage = error instanceof Error ? error.message : 'Push test failed.';
    } finally {
      pushTesting = false;
    }
  }

  async function createPairCode() {
    pairError = '';
    pairBusy = true;
    pairCode = '';
    try {
      let response = await fetch('/api/auth/pair', { method: 'POST' });
      if (response.status === 403) {
        const payload = await response.json().catch(() => ({}));
        if ((payload as { error?: string }).error === 'step_up_required') {
          await stepUpLogin();
          response = await fetch('/api/auth/pair', { method: 'POST' });
        }
      }
      const payload = await response.json().catch(() => ({}));
      if (!response.ok) throw new Error((payload as { error?: string }).error || `HTTP ${response.status}`);
      const data = payload as { code: string; expires_at: string };
      pairCode = data.code;
      pairExpires = new Date(data.expires_at).toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' });
    } catch (error) {
      pairError = error instanceof Error ? error.message : 'Unable to create pairing code.';
    } finally {
      pairBusy = false;
    }
  }

  async function logout() {
    logoutBusy = true;
    try {
      await fetch('/api/auth/logout', { method: 'POST' });
      pairCode = '';
      pushThisDevice = false;
      await loadAuth();
    } finally {
      logoutBusy = false;
    }
  }

  function formatUptime(seconds: number) {
    const days = Math.floor(seconds / 86400);
    const hours = Math.floor((seconds % 86400) / 3600);
    const minutes = Math.floor((seconds % 3600) / 60);
    if (days > 0) return `${days}d ${hours}h ${minutes}m`;
    if (hours > 0) return `${hours}h ${minutes}m`;
    return `${minutes}m`;
  }

  function formatGB(kb: number) {
    return (kb / 1024 / 1024).toFixed(2);
  }

  function formatReset(iso?: string) {
    if (!iso) return '—';
    const date = new Date(iso);
    if (Number.isNaN(date.getTime())) return iso;
    return date.toLocaleString([], { weekday: 'short', hour: '2-digit', minute: '2-digit' });
  }

  function meterTone(percent: number | undefined) {
    const value = percent ?? 0;
    if (value >= 90) return 'bg-rose-400';
    if (value >= 70) return 'bg-amber-300';
    return 'bg-emerald-400';
  }

  onMount(() => {
    syncRoute();
    window.addEventListener('popstate', syncRoute);
    loadAuth();
    const timer = setInterval(() => {
      if (auth?.authenticated) void refreshData();
    }, 15000);
    return () => {
      window.removeEventListener('popstate', syncRoute);
      clearInterval(timer);
      if (retryTimer !== null) clearTimeout(retryTimer);
    };
  });
</script>

<svelte:head>
  <title>ele-a-be Hub</title>
</svelte:head>

{#if authLoading && !auth}
  <div class="flex min-h-screen items-center justify-center px-5">
    <div class="flex items-center gap-3 text-sm text-zinc-400">
      <span class="h-2 w-2 animate-pulse rounded-full bg-emerald-400"></span>
      Connecting to the control plane…
    </div>
  </div>
{:else if authError && !auth}
  <div class="flex min-h-screen items-center justify-center px-5">
    <div class="max-w-sm rounded-2xl border border-rose-400/20 bg-rose-400/10 p-5 text-sm text-rose-100">
      <p class="font-medium">Hub is unreachable</p>
      <p class="mt-1 text-xs text-rose-200/80">{authError}</p>
      <button onclick={loadAuth} class="mt-4 rounded-full bg-white px-4 py-1.5 text-xs font-semibold text-zinc-950">Retry</button>
    </div>
  </div>
{:else if auth && !auth.authenticated}
  <AuthScreen status={auth} onauthed={loadAuth} />
{:else if auth}
  <div class="min-h-screen">
    <header class="sticky top-0 z-10 border-b border-white/8 bg-[#08090c]/80 backdrop-blur-xl">
      <div class="mx-auto flex max-w-6xl items-center justify-between gap-4 px-5 py-4">
        <a href="/" class="flex items-center gap-3">
          <span class="flex h-9 w-9 items-center justify-center rounded-xl bg-white text-sm font-bold tracking-tight text-zinc-950">ea</span>
          <span class="flex items-baseline gap-2">
            <span class="text-sm font-semibold tracking-tight text-white">ele-a-be</span>
            <span class="rounded-full border border-white/10 px-2 py-0.5 text-[10px] font-medium uppercase tracking-[0.18em] text-zinc-400">Hub</span>
          </span>
        </a>
        <div class="flex items-center gap-2">
          <span class="hidden text-xs text-zinc-500 md:inline">
            {lastUpdated ? `Updated ${lastUpdated}` : 'Connecting…'}
          </span>
          <span class="hidden rounded-full border border-white/10 px-3 py-1.5 text-xs text-zinc-300 sm:inline">
            {auth.user.display_name}
          </span>
          <button
            onclick={logout}
            disabled={logoutBusy}
            class="rounded-full border border-white/10 bg-white/5 px-3 py-1.5 text-xs font-medium text-zinc-300 transition hover:bg-white/10 disabled:opacity-50"
          >
            {logoutBusy ? 'Signing out…' : 'Sign out'}
          </button>
          <button
            onclick={refreshData}
            class="rounded-full border border-white/10 bg-white/5 px-3 py-1.5 text-xs font-medium text-zinc-200 transition hover:bg-white/10 active:scale-[0.98]"
          >
            Refresh
          </button>
        </div>
      </div>
    </header>

    <main class="mx-auto max-w-6xl space-y-8 px-5 py-8 sm:py-10">
      {#if taskId}
        <TaskCockpit taskId={taskId} />
      {:else}
      <section class="flex flex-col gap-6 sm:flex-row sm:items-end sm:justify-between">
        <div class="space-y-3">
          <div class="flex flex-wrap items-center gap-2">
            <span class="inline-flex items-center gap-1.5 rounded-full border border-emerald-400/20 bg-emerald-400/10 px-2.5 py-1 text-[11px] font-medium text-emerald-300">
              <span class="h-1.5 w-1.5 rounded-full bg-emerald-400"></span>
              Passkey session
            </span>
            <span class="rounded-full border border-white/10 px-2.5 py-1 text-[11px] text-zinc-400">
              {overview?.host.hostname ?? 'vps1'} · Tailscale only
            </span>
            <span class="rounded-full border border-white/10 px-2.5 py-1 text-[11px] text-zinc-400">
              v{overview?.meta.version ?? '…'}
            </span>
          </div>
          <div>
            <h1 class="text-3xl font-semibold tracking-tight text-white sm:text-4xl">Everything in one place.</h1>
            <p class="mt-2 max-w-xl text-sm leading-6 text-zinc-400">
              The private cockpit for the app factory: workers, previews, CI, knowledge and infrastructure.
            </p>
          </div>
        </div>
      </section>

      {#if overviewError}
        <div class="rounded-2xl border border-rose-400/20 bg-rose-400/10 px-4 py-3 text-sm text-rose-200">
          Overview: {overviewError}
        </div>
      {/if}

      <section class="flex flex-wrap gap-2">
        {#if overview}
          {#each overview.services as service}
            <span class="inline-flex items-center gap-2 rounded-full border border-white/10 bg-white/[0.03] px-3 py-1.5 text-xs text-zinc-300">
              <span class={`h-1.5 w-1.5 rounded-full ${service.active ? 'bg-emerald-400' : 'bg-rose-400'}`}></span>
              {service.name}
              <span class="text-zinc-500">{service.active ? 'up' : 'down'}</span>
            </span>
          {/each}
        {:else}
          <span class="text-xs text-zinc-500">Loading services…</span>
        {/if}
      </section>

      <section class="grid grid-cols-1 gap-4 md:grid-cols-3">
        <article class="rounded-2xl border border-white/8 bg-white/[0.03] p-5 md:col-span-1">
          <div class="flex items-start justify-between gap-3">
            <div>
              <h2 class="text-sm font-medium text-white">Host</h2>
              <p class="mt-1 text-xs text-zinc-500">{overview?.host.hostname ?? 'vps1'} · Netcup</p>
            </div>
            <span class="rounded-lg bg-white/5 px-2 py-1 text-[10px] uppercase tracking-[0.14em] text-zinc-500">2 vCPU</span>
          </div>

          {#if overview}
            <div class="mt-6 space-y-2">
              <div class="flex items-baseline justify-between text-xs">
                <span class="text-zinc-400">Memory</span>
                <span class="font-medium text-zinc-200">
                  {formatGB(overview.host.mem_used_kb)} / {formatGB(overview.host.mem_total_kb)} GiB
                </span>
              </div>
              <div class="h-2 overflow-hidden rounded-full bg-white/8">
                <div
                  class={`h-full rounded-full transition-all duration-700 ${memoryPercent >= 90 ? 'bg-rose-400' : memoryPercent >= 75 ? 'bg-amber-300' : 'bg-emerald-400'}`}
                  style={`width: ${Math.min(memoryPercent, 100)}%`}
                ></div>
              </div>
              <p class="text-[11px] text-zinc-500">
                {formatGB(overview.host.mem_available_kb)} GiB available · {memoryPercent}% used
              </p>
            </div>

            <dl class="mt-6 grid grid-cols-2 gap-3 border-t border-white/8 pt-4 text-xs">
              <div>
                <dt class="text-zinc-500">Uptime</dt>
                <dd class="mt-1 font-medium text-zinc-200">{formatUptime(overview.host.uptime_seconds)}</dd>
              </div>
              <div>
                <dt class="text-zinc-500">Load average</dt>
                <dd class="mt-1 truncate font-medium text-zinc-200">{overview.host.loadavg.split(' ').slice(0, 2).join(' / ')}</dd>
              </div>
            </dl>
          {:else}
            <div class="mt-6 h-24 animate-pulse rounded-xl bg-white/5"></div>
          {/if}
        </article>

        <article class="rounded-2xl border border-white/8 bg-white/[0.03] p-5 md:col-span-2">
          <div class="flex flex-wrap items-start justify-between gap-3">
            <div>
              <h2 class="text-sm font-medium text-white">OpenCode Go</h2>
              <p class="mt-1 text-xs text-zinc-500">Shared model allowance · DeepSeek V4.1 Flash · max reasoning</p>
            </div>
            {#if usage}
              <span class="rounded-full border border-emerald-400/20 bg-emerald-400/10 px-2.5 py-1 text-[11px] font-medium text-emerald-300">
                Within allowance
              </span>
            {/if}
          </div>

          {#if usageError}
            <div class="mt-5 rounded-xl border border-amber-300/20 bg-amber-300/10 px-3 py-2 text-xs text-amber-100">
              Usage unavailable: {usageError}
            </div>
          {:else if usage}
            <div class="mt-5 grid gap-5 sm:grid-cols-3">
              {#each meterList as item (item.key)}
                <div class="space-y-2">
                  <div class="flex items-baseline justify-between gap-2">
                    <span class="text-xs font-medium text-zinc-300">{item.label}</span>
                    <span class="text-sm font-semibold tabular-nums text-white">{item.meter?.percent ?? 0}%</span>
                  </div>
                  <div class="h-2 overflow-hidden rounded-full bg-white/8">
                    <div
                      class={`h-full rounded-full transition-all duration-700 ${meterTone(item.meter?.percent)}`}
                      style={`width: ${Math.min(item.meter?.percent ?? 0, 100)}%`}
                    ></div>
                  </div>
                  <p class="text-[11px] text-zinc-500">
                    {item.hint}
                    {#if item.meter?.resetsAt}· resets {formatReset(item.meter.resetsAt)}{/if}
                  </p>
                </div>
              {/each}
            </div>
            <p class="mt-5 border-t border-white/8 pt-4 text-[11px] text-zinc-500">
              No parallelism cap. When the allowance is exhausted the Hub alerts you and tasks wait for the reset.
            </p>
          {:else}
            <div class="mt-6 h-16 animate-pulse rounded-xl bg-white/5"></div>
          {/if}
        </article>
      </section>

      <GamingPanel />

      <section class="grid grid-cols-1 gap-4 md:grid-cols-3">
        <article class="rounded-2xl border border-white/8 bg-white/[0.03] p-5">
          <h2 class="text-sm font-medium text-white">Access</h2>
          <p class="mt-1 text-xs leading-5 text-zinc-500">
            {auth.passkey_count} passkey{auth.passkey_count === 1 ? '' : 's'} registered. Sign-in always requires this tailnet.
          </p>

          <button
            onclick={createPairCode}
            disabled={pairBusy}
            class="mt-5 inline-flex items-center gap-2 rounded-full border border-white/10 bg-white/5 px-4 py-2 text-xs font-semibold text-zinc-100 transition hover:bg-white/10 disabled:opacity-50"
          >
            {pairBusy ? 'Waiting for passkey…' : 'Add a passkey on another device'}
          </button>

          {#if pairCode}
            <div class="mt-4 rounded-xl border border-emerald-400/20 bg-emerald-400/8 p-4">
              <p class="text-[11px] uppercase tracking-[0.16em] text-emerald-300">One-time pairing code</p>
              <p class="mt-2 font-mono text-2xl font-semibold tracking-[0.28em] text-white">{pairCode}</p>
              <p class="mt-2 text-[11px] leading-5 text-zinc-400">
                On the new device, open this Hub, choose “Add this device with a pairing code” and enter it before {pairExpires}. It can be used once.
              </p>
            </div>
          {/if}
          {#if pairError}
            <p class="mt-3 text-xs text-rose-300">{pairError}</p>
          {/if}
        </article>

        <article class="rounded-2xl border border-white/8 bg-white/[0.03] p-5 md:col-span-2">
          <div class="flex flex-wrap items-start justify-between gap-3">
            <div>
              <h2 class="text-sm font-medium text-white">Notifications</h2>
              <p class="mt-1 text-xs text-zinc-500">Email to {overview?.meta.alert_email ?? 'lucasab2000@gmail.com'} · Web Push to subscribed devices</p>
            </div>
            <span class="rounded-full border border-white/10 px-2.5 py-1 text-[11px] text-zinc-400">
              {pushCount} push device{pushCount === 1 ? '' : 's'}
            </span>
          </div>

          <div class="mt-5 grid gap-5 sm:grid-cols-2">
            <div class="rounded-xl border border-white/6 bg-black/20 p-4">
              <div class="flex items-center gap-2">
                <span class={`h-1.5 w-1.5 rounded-full ${emailState === 'sent' ? 'bg-emerald-400' : 'bg-zinc-600'}`}></span>
                <h3 class="text-xs font-medium text-zinc-200">Alerts email</h3>
              </div>
              <p class="mt-2 text-[11px] leading-5 text-zinc-500">
                Resend transactional mail from alerts@ele-a-be.com. Use it to verify delivery.
              </p>
              <button
                onclick={sendTestEmail}
                disabled={emailState === 'sending'}
                class="mt-4 inline-flex items-center gap-2 rounded-full bg-white px-4 py-2 text-xs font-semibold text-zinc-950 transition hover:bg-zinc-200 disabled:cursor-wait disabled:opacity-60"
              >
                {emailState === 'sending' ? 'Sending…' : 'Send test email'}
              </button>
              {#if emailMessage}
                <p class={`mt-3 text-xs ${emailState === 'sent' ? 'text-emerald-300' : emailState === 'error' ? 'text-rose-300' : 'text-zinc-400'}`}>
                  {emailMessage}
                </p>
              {/if}
            </div>

            <div class="rounded-xl border border-white/6 bg-black/20 p-4">
              <div class="flex items-center gap-2">
                <span class={`h-1.5 w-1.5 rounded-full ${pushThisDevice ? 'bg-emerald-400' : 'bg-zinc-600'}`}></span>
                <h3 class="text-xs font-medium text-zinc-200">Web Push</h3>
              </div>
              <p class="mt-2 text-[11px] leading-5 text-zinc-500">
                {pushThisDevice ? 'This device is subscribed to Hub notifications.' : 'Enable notifications on this device, then send a test.'}
              </p>
              <div class="mt-4 flex flex-wrap gap-2">
                <button
                  onclick={enablePush}
                  disabled={pushState === 'subscribing'}
                  class="inline-flex items-center gap-2 rounded-full bg-white px-4 py-2 text-xs font-semibold text-zinc-950 transition hover:bg-zinc-200 disabled:cursor-wait disabled:opacity-60"
                >
                  {pushState === 'subscribing' ? 'Enabling…' : pushThisDevice ? 'Refresh push subscription' : 'Enable push on this device'}
                </button>
                <button
                  onclick={sendTestPush}
                  disabled={pushTesting}
                  class="inline-flex items-center gap-2 rounded-full border border-white/10 bg-white/5 px-4 py-2 text-xs font-semibold text-zinc-100 transition hover:bg-white/10 disabled:opacity-60"
                >
                  {pushTesting ? 'Sending…' : 'Send test push'}
                </button>
              </div>
              {#if pushMessage}
                <p class={`mt-3 text-xs ${pushState === 'error' ? 'text-rose-300' : 'text-emerald-300'}`}>{pushMessage}</p>
              {/if}
              {#if pushTestMessage}
                <p class="mt-2 text-xs text-zinc-400">{pushTestMessage}</p>
              {/if}
            </div>
          </div>
        </article>
      </section>

      <AppsPanel />

      <DeploymentsPanel />

      <GitHubPanel />

      <TasksPanel />

      <KnowledgePanel />

      <section class="rounded-2xl border border-white/8 bg-white/[0.03] p-5">
        <div class="flex items-start justify-between gap-4">
          <div>
            <h2 class="text-sm font-medium text-white">Factory modules</h2>
            <p class="mt-1 text-xs text-zinc-500">The remaining pieces land here as they are wired up.</p>
          </div>
          <span class="rounded-full border border-white/10 px-2.5 py-1 text-[10px] uppercase tracking-[0.16em] text-zinc-500">Roadmap</span>
        </div>
        <div class="mt-5 grid gap-2 sm:grid-cols-2 lg:grid-cols-4">
          {#each [
            ['App factory', 'templates, auto-merge and production deploys'],
            ['Knowledge capture', 'automatic ingest, lint and MCP'],
            ['Android lab', 'Redmi device gateway and emulator tests'],
            ['Observability', 'alerts, metrics and release health'],
          ] as [name, description]}
            <div class="flex items-start gap-3 rounded-xl border border-white/6 bg-black/20 px-3 py-2.5">
              <span class="mt-1.5 h-1.5 w-1.5 shrink-0 rounded-full bg-zinc-600"></span>
              <div>
                <p class="text-xs font-medium text-zinc-300">{name}</p>
                <p class="mt-0.5 text-[11px] leading-4 text-zinc-500">{description}</p>
              </div>
            </div>
          {/each}
        </div>
      </section>

      <footer class="flex flex-col gap-1 border-t border-white/8 pt-5 text-[11px] text-zinc-600 sm:flex-row sm:items-center sm:justify-between">
        <span>ele-a-be Hub · {overview?.meta.from_email ?? 'Ele-a-be Alerts <alerts@ele-a-be.com>'}</span>
        <span>{overview?.generated_at ? `State at ${new Date(overview.generated_at).toLocaleTimeString()}` : 'Private by design'}</span>
      </footer>
      {/if}
    </main>
  </div>
{/if}
