<script lang="ts">
  import {
    passkeysSupported,
    prepareCreationOptions,
    prepareRequestOptions,
    serializeAssertion,
    serializeRegistration,
  } from './webauthn';

  type Props = {
    status: {
      has_passkey: boolean;
      bootstrap: boolean;
      passkey_count: number;
    };
    onauthed: () => void | Promise<void>;
  };

  let { status, onauthed }: Props = $props();

  let deviceName = $state('Laptop');
  let pairingMode = $state(false);
  let pairingName = $state('Phone');
  let pairingCode = $state('');
  let busy = $state(false);
  let error = $state('');
  const supported = passkeysSupported();

  async function post<T>(url: string, body?: unknown): Promise<T> {
    const response = await fetch(url, {
      method: 'POST',
      headers: body === undefined ? undefined : { 'Content-Type': 'application/json' },
      body: body === undefined ? undefined : JSON.stringify(body),
    });
    const payload = await response.json().catch(() => ({}));
    if (!response.ok) {
      throw new Error((payload as { error?: string }).error || `HTTP ${response.status}`);
    }
    return payload as T;
  }

  function explain(message: string) {
    if (message === 'authentication_required') return 'Sign in first.';
    if (message === 'step_up_required') return 'Confirm your identity with your passkey and try again.';
    if (message.includes('NotAllowedError')) return 'The passkey prompt was cancelled or timed out.';
    return message;
  }

  async function signIn() {
    error = '';
    if (!supported) {
      error = 'This browser does not support passkeys.';
      return;
    }
    busy = true;
    try {
      const begin = await post<{ ceremony_id: string; options: any }>('/api/auth/login/begin');
      const credential = await navigator.credentials.get({
        publicKey: prepareRequestOptions(begin.options),
      });
      if (!credential) throw new Error('Passkey prompt was cancelled.');
      await post(`/api/auth/login/finish?ceremony=${encodeURIComponent(begin.ceremony_id)}`, serializeAssertion(credential as PublicKeyCredential));
      await onauthed();
    } catch (err) {
      error = explain(err instanceof Error ? err.message : 'Sign in failed.');
    } finally {
      busy = false;
    }
  }

  async function register(withPairing: boolean) {
    error = '';
    if (!supported) {
      error = 'This browser does not support passkeys.';
      return;
    }
    const name = (withPairing ? pairingName : deviceName).trim() || 'Passkey';
    if (withPairing && pairingCode.trim().length === 0) {
      error = 'Enter the pairing code shown on your other device.';
      return;
    }
    busy = true;
    try {
      const begin = await post<{ ceremony_id: string; options: any }>('/api/auth/register/begin', {
        name,
        pairing_code: withPairing ? pairingCode.trim().toUpperCase() : undefined,
      });
      const credential = await navigator.credentials.create({
        publicKey: prepareCreationOptions(begin.options),
      });
      if (!credential) throw new Error('Passkey creation was cancelled.');
      await post(`/api/auth/register/finish?ceremony=${encodeURIComponent(begin.ceremony_id)}`, serializeRegistration(credential as PublicKeyCredential));
      await onauthed();
    } catch (err) {
      error = explain(err instanceof Error ? err.message : 'Passkey creation failed.');
    } finally {
      busy = false;
    }
  }
</script>

<div class="flex min-h-screen items-center justify-center px-5 py-10">
  <div class="w-full max-w-md">
    <div class="mb-8 flex items-center gap-3">
      <span class="flex h-10 w-10 items-center justify-center rounded-xl bg-white text-sm font-bold tracking-tight text-zinc-950">ea</span>
      <div class="flex items-baseline gap-2">
        <span class="text-base font-semibold tracking-tight text-white">ele-a-be</span>
        <span class="rounded-full border border-white/10 px-2 py-0.5 text-[10px] font-medium uppercase tracking-[0.18em] text-zinc-400">Hub</span>
      </div>
    </div>

    <div class="rounded-3xl border border-white/10 bg-white/[0.035] p-6 shadow-2xl shadow-black/40 sm:p-8">
      {#if status.bootstrap}
        <p class="text-[11px] font-medium uppercase tracking-[0.18em] text-emerald-300">First-run setup</p>
        <h1 class="mt-2 text-2xl font-semibold tracking-tight text-white">Create your passkey.</h1>
        <p class="mt-2 text-sm leading-6 text-zinc-400">
          This Hub is reachable only from your tailnet. The first passkey becomes the key to the control plane; it is protected by your device screen lock.
        </p>

        <label class="mt-6 block text-xs font-medium text-zinc-400" for="device-name">This device</label>
        <input
          id="device-name"
          bind:value={deviceName}
          maxlength="64"
          autocomplete="off"
          class="mt-2 w-full rounded-xl border border-white/10 bg-black/30 px-3.5 py-2.5 text-sm text-white outline-none transition placeholder:text-zinc-600 focus:border-emerald-400/50 focus:ring-2 focus:ring-emerald-400/15"
          placeholder="Laptop"
        />

        <button
          onclick={() => register(false)}
          disabled={busy || !supported}
          class="mt-6 flex w-full items-center justify-center gap-2 rounded-xl bg-white px-4 py-3 text-sm font-semibold text-zinc-950 transition hover:bg-zinc-200 disabled:cursor-not-allowed disabled:opacity-50"
        >
          {busy ? 'Waiting for passkey…' : 'Create passkey'}
        </button>
      {:else}
        <p class="text-[11px] font-medium uppercase tracking-[0.18em] text-emerald-300">Welcome back</p>
        <h1 class="mt-2 text-2xl font-semibold tracking-tight text-white">Sign in to the Hub.</h1>
        <p class="mt-2 text-sm leading-6 text-zinc-400">
          Use a passkey registered on this or another of your devices. Access still requires Tailscale.
        </p>

        <button
          onclick={signIn}
          disabled={busy || !supported}
          class="mt-6 flex w-full items-center justify-center gap-2 rounded-xl bg-white px-4 py-3 text-sm font-semibold text-zinc-950 transition hover:bg-zinc-200 disabled:cursor-not-allowed disabled:opacity-50"
        >
          {busy && !pairingMode ? 'Waiting for passkey…' : 'Sign in with passkey'}
        </button>

        <button
          type="button"
          onclick={() => { pairingMode = !pairingMode; error = ''; }}
          class="mt-4 w-full text-center text-xs font-medium text-zinc-400 transition hover:text-zinc-200"
        >
          {pairingMode ? 'Cancel pairing' : 'Add this device with a pairing code'}
        </button>

        {#if pairingMode}
          <div class="mt-4 space-y-3 rounded-2xl border border-white/8 bg-black/20 p-4">
            <p class="text-xs leading-5 text-zinc-400">
              Generate a one-time code from an already signed-in device (Dashboard → Notifications & access → Add a passkey on another device), then create a passkey here.
            </p>
            <div>
              <label class="block text-xs font-medium text-zinc-400" for="pairing-name">Device name</label>
              <input
                id="pairing-name"
                bind:value={pairingName}
                maxlength="64"
                autocomplete="off"
                class="mt-1.5 w-full rounded-xl border border-white/10 bg-black/30 px-3.5 py-2.5 text-sm text-white outline-none focus:border-emerald-400/50 focus:ring-2 focus:ring-emerald-400/15"
                placeholder="Phone"
              />
            </div>
            <div>
              <label class="block text-xs font-medium text-zinc-400" for="pairing-code">Pairing code</label>
              <input
                id="pairing-code"
                bind:value={pairingCode}
                maxlength="12"
                autocomplete="one-time-code"
                autocapitalize="characters"
                class="mt-1.5 w-full rounded-xl border border-white/10 bg-black/30 px-3.5 py-2.5 font-mono text-sm uppercase tracking-[0.2em] text-white outline-none focus:border-emerald-400/50 focus:ring-2 focus:ring-emerald-400/15"
                placeholder="ABCD2345"
              />
            </div>
            <button
              onclick={() => register(true)}
              disabled={busy || !supported}
              class="flex w-full items-center justify-center rounded-xl border border-emerald-400/30 bg-emerald-400/10 px-4 py-2.5 text-sm font-semibold text-emerald-200 transition hover:bg-emerald-400/15 disabled:cursor-not-allowed disabled:opacity-50"
            >
              {busy ? 'Waiting for passkey…' : 'Create passkey with code'}
            </button>
          </div>
        {/if}
      {/if}

      {#if !supported}
        <p class="mt-4 rounded-xl border border-amber-300/20 bg-amber-300/10 px-3 py-2 text-xs text-amber-100">
          This browser or insecure context does not support WebAuthn passkeys. Open the Hub through its HTTPS Tailscale URL.
        </p>
      {/if}

      {#if error}
        <p class="mt-4 rounded-xl border border-rose-400/20 bg-rose-400/10 px-3 py-2 text-xs text-rose-200">{error}</p>
      {/if}
    </div>

    <p class="mt-5 text-center text-[11px] text-zinc-600">
      Tailnet only · passkeys never leave your devices · vps1.tail0f9c2d.ts.net
    </p>
  </div>
</div>
