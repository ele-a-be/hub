<script lang="ts">
  import {
    passkeysSupported,
    prepareCreationOptions,
    prepareRequestOptions,
    serializeAssertion,
    serializeRegistration,
  } from './webauthn';
  import { t } from './settings.svelte';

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
    if (message === 'authentication_required') return t('auth.signInFirst');
    if (message === 'step_up_required') return t('auth.stepUp');
    if (
      message.includes('NotAllowedError') ||
      message.toLowerCase().includes('cancelled') ||
      message.toLowerCase().includes('timed out')
    ) {
      return t('auth.cancelled');
    }
    return message;
  }

  async function signIn() {
    error = '';
    if (!supported) {
      error = t('auth.noPasskeys');
      return;
    }
    busy = true;
    try {
      const begin = await post<{ ceremony_id: string; options: any }>('/api/auth/login/begin');
      const credential = await navigator.credentials.get({
        publicKey: prepareRequestOptions(begin.options),
      });
      if (!credential) throw new Error('cancelled');
      await post(`/api/auth/login/finish?ceremony=${encodeURIComponent(begin.ceremony_id)}`, serializeAssertion(credential as PublicKeyCredential));
      await onauthed();
    } catch (err) {
      error = explain(err instanceof Error ? err.message : t('auth.signInFailed'));
    } finally {
      busy = false;
    }
  }

  async function register(withPairing: boolean) {
    error = '';
    if (!supported) {
      error = t('auth.noPasskeys');
      return;
    }
    const name = (withPairing ? pairingName : deviceName).trim() || 'Passkey';
    if (withPairing && pairingCode.trim().length === 0) {
      error = t('auth.enterCode');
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
      if (!credential) throw new Error('cancelled');
      await post(`/api/auth/register/finish?ceremony=${encodeURIComponent(begin.ceremony_id)}`, serializeRegistration(credential as PublicKeyCredential));
      await onauthed();
    } catch (err) {
      error = explain(err instanceof Error ? err.message : t('auth.registerFailed'));
    } finally {
      busy = false;
    }
  }
</script>

<div class="auth-wrap">
  <div class="auth-card-wrap">
    <div class="auth-brand">
      <span class="brand-mark" aria-hidden="true">ea</span>
      <span class="brand-copy">
        <span class="brand-name">ele-a-be</span>
        <span class="brand-badge">{t('brand.hub')}</span>
      </span>
    </div>

    <div class="auth-panel">
      {#if status.bootstrap}
        <p class="auth-kicker">{t('auth.setupKicker')}</p>
        <h1 class="auth-title">{t('auth.setupTitle')}</h1>
        <p class="auth-desc">{t('auth.setupDesc')}</p>

        <div class="field top-gap">
          <label class="label" for="device-name">{t('auth.deviceName')}</label>
          <input
            id="device-name"
            class="input"
            bind:value={deviceName}
            maxlength="64"
            autocomplete="off"
            placeholder={t('auth.deviceNamePlaceholder')}
          />
        </div>

        <button
          type="button"
          class="btn btn-primary btn-block top-gap"
          onclick={() => register(false)}
          disabled={busy || !supported}
        >
          {busy ? t('auth.waiting') : t('auth.createPasskey')}
        </button>
      {:else}
        <p class="auth-kicker">{t('auth.welcome')}</p>
        <h1 class="auth-title">{t('auth.signInTitle')}</h1>
        <p class="auth-desc">{t('auth.signInDesc')}</p>

        <button
          type="button"
          class="btn btn-primary btn-block top-gap"
          onclick={signIn}
          disabled={busy || !supported}
        >
          {busy && !pairingMode ? t('auth.waiting') : t('auth.signIn')}
        </button>

        <button
          type="button"
          class="auth-link"
          onclick={() => {
            pairingMode = !pairingMode;
            error = '';
          }}
        >
          {pairingMode ? t('auth.cancelPairing') : t('auth.addDevice')}
        </button>

        {#if pairingMode}
          <div class="auth-pairing form-stack">
            <p class="field-help">{t('auth.pairingDesc')}</p>
            <div class="field">
              <label class="label" for="pairing-name">{t('auth.pairingName')}</label>
              <input
                id="pairing-name"
                class="input"
                bind:value={pairingName}
                maxlength="64"
                autocomplete="off"
                placeholder={t('auth.pairingNamePlaceholder')}
              />
            </div>
            <div class="field">
              <label class="label" for="pairing-code">{t('auth.pairingCode')}</label>
              <input
                id="pairing-code"
                class="input mono"
                bind:value={pairingCode}
                maxlength="12"
                autocomplete="one-time-code"
                autocapitalize="characters"
                style="letter-spacing:0.12em;text-transform:uppercase;"
                placeholder="ABCD2345"
              />
            </div>
            <button
              type="button"
              class="btn btn-secondary btn-block"
              onclick={() => register(true)}
              disabled={busy || !supported}
            >
              {busy ? t('auth.waiting') : t('auth.createWithCode')}
            </button>
          </div>
        {/if}
      {/if}

      {#if !supported}
        <div class="inline-alert warning top-gap" role="alert">
          <span>{t('auth.unsupported')}</span>
        </div>
      {/if}

      {#if error}
        <div class="inline-alert error top-gap" role="alert">
          <span>{error}</span>
        </div>
      {/if}
    </div>

    <p class="auth-footer">{t('auth.footer')}</p>
  </div>
</div>
