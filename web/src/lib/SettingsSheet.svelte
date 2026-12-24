<script lang="ts">
  import Sheet from './Sheet.svelte';
  import Icon from './Icon.svelte';
  import { roving } from './a11y';
  import { b64urlToBytes, prepareRequestOptions, serializeAssertion } from './webauthn';
  import { formatTime } from './format';
  import {
    ACCENT_PRESETS,
    normalizeHex,
    settings,
    t,
    updateSettings,
  } from './settings.svelte';
  import { LANGUAGE_NAMES, LANGS, type Lang } from './i18n';

  type AuthStatus = {
    authenticated: boolean;
    has_passkey: boolean;
    passkey_count: number;
    bootstrap: boolean;
    push_subscriptions: number;
    elevated: boolean;
    user: { name: string; display_name: string };
  };

  type Props = {
    open: boolean;
    onclose: () => void;
    auth: AuthStatus;
    pushCount: number;
    onrefresh: () => void | Promise<void>;
    onlogout: () => Promise<void>;
  };

  let { open, onclose, auth, pushCount, onrefresh, onlogout }: Props = $props();

  let emailState = $state<'idle' | 'sending' | 'sent' | 'error'>('idle');
  let emailMessage = $state('');
  let pushState = $state<'idle' | 'subscribing' | 'error'>('idle');
  let pushMessage = $state('');
  let pushThisDevice = $state(false);
  let pushTestMessage = $state('');
  let pushTesting = $state(false);
  let pairCode = $state('');
  let pairExpires = $state('');
  let pairError = $state('');
  let pairBusy = $state(false);
  let logoutBusy = $state(false);
  let hexDraft = $state(settings.accent);
  let hexError = $state('');

  async function getJSON<T>(url: string, init?: RequestInit): Promise<T> {
    const response = await fetch(url, init);
    const body = await response.json().catch(() => ({}));
    if (!response.ok) throw new Error((body as { error?: string }).error || `HTTP ${response.status}`);
    return body as T;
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

  $effect(() => {
    if (open) {
      hexDraft = settings.accent;
      hexError = '';
      emailState = 'idle';
      emailMessage = '';
      pushMessage = '';
      pushTestMessage = '';
      pairError = '';
      void syncDevicePush();
    }
  });

  $effect(() => {
    if (open && emailState === 'idle') {
      hexDraft = settings.accent;
    }
  });

  async function sendTestEmail() {
    emailState = 'sending';
    emailMessage = '';
    try {
      const result = await getJSON<{ id?: string }>('/api/email/test', { method: 'POST' });
      emailState = 'sent';
      emailMessage = result.id
        ? t('settings.emailSentId', { id: result.id.slice(0, 8) })
        : t('settings.emailSent');
    } catch {
      emailState = 'error';
      emailMessage = t('settings.emailFailed');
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
      pushMessage = t('settings.pushFailed');
      return;
    }
    pushState = 'subscribing';
    try {
      const permission = await Notification.requestPermission();
      if (permission !== 'granted') throw new Error('permission');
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
      pushMessage = t('settings.pushSubscribed');
      await onrefresh();
    } catch {
      pushState = 'error';
      pushMessage = t('settings.pushFailed');
    }
  }

  async function sendTestPush() {
    pushTesting = true;
    pushTestMessage = '';
    try {
      const result = await getJSON<{ sent: number; failed: number; subscriptions: number }>('/api/push/test', {
        method: 'POST',
      });
      if (result.subscriptions === 0) {
        pushTestMessage = t('settings.noDevices');
      } else {
        const failed = result.failed ? t('settings.pushFailedSuffix', { n: result.failed }) : '';
        pushTestMessage = t('settings.testPushSent', {
          sent: result.sent,
          total: result.subscriptions,
          failed,
        });
      }
      await onrefresh();
    } catch {
      pushTestMessage = t('settings.testPushFailed');
    } finally {
      pushTesting = false;
    }
  }

  async function stepUpLogin() {
    const begin = await getJSON<{ ceremony_id: string; options: any }>('/api/auth/login/begin', { method: 'POST' });
    const credential = await navigator.credentials.get({ publicKey: prepareRequestOptions(begin.options) });
    if (!credential) throw new Error('cancelled');
    await getJSON(`/api/auth/login/finish?ceremony=${encodeURIComponent(begin.ceremony_id)}`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(serializeAssertion(credential as PublicKeyCredential)),
    });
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
      pairExpires = formatTime(data.expires_at);
    } catch {
      pairError = t('settings.pairingFailed');
    } finally {
      pairBusy = false;
    }
  }

  async function signOut() {
    logoutBusy = true;
    try {
      await onlogout();
    } finally {
      logoutBusy = false;
    }
  }

  function commitHex() {
    const normalized = normalizeHex(hexDraft);
    if (!normalized) {
      hexError = t('settings.invalidHex');
      return;
    }
    hexError = '';
    hexDraft = normalized;
    updateSettings({ accent: normalized });
  }

  function onColorInput(event: Event) {
    const value = (event.currentTarget as HTMLInputElement).value;
    hexDraft = value;
    hexError = '';
    updateSettings({ accent: value });
  }

  function choosePreset(hex: string) {
    hexDraft = hex;
    hexError = '';
    updateSettings({ accent: hex });
  }
</script>

<Sheet {open} {onclose} title={t('nav.system')} description={t('system.subtitle')} size="lg">
  <section class="settings-section" aria-labelledby="settings-appearance">
    <h3 id="settings-appearance" class="settings-heading">
      <Icon name="monitor" size={15} />
      {t('system.appearance')}
    </h3>

    <div class="settings-block">
      <div class="settings-row">
        <div class="settings-row-copy">
          <strong>{t('lab.language')}</strong>
        </div>
        <div class="settings-control">
          <select
            class="select"
            aria-label={t('lab.language')}
            value={settings.lang}
            onchange={(event) => updateSettings({ lang: (event.currentTarget as HTMLSelectElement).value as Lang })}
          >
            {#each LANGS as lang}
              <option value={lang}>{LANGUAGE_NAMES[lang]}</option>
            {/each}
          </select>
        </div>
      </div>

      <div class="settings-row">
        <div class="settings-row-copy">
          <strong>{t('lab.density')}</strong>
        </div>
        <div
          class="segmented"
          role="radiogroup"
          aria-label={t('lab.density')}
          {@attach roving({ orientation: 'horizontal', activate: true })}
        >
          <button
            type="button"
            role="radio"
            class={`seg-btn ${settings.density === 'compact' ? 'active' : ''}`}
            aria-checked={settings.density === 'compact'}
            data-roving-item
            onclick={() => updateSettings({ density: 'compact' })}
          >
            {t('lab.density.compact')}
          </button>
          <button
            type="button"
            role="radio"
            class={`seg-btn ${settings.density === 'comfortable' ? 'active' : ''}`}
            aria-checked={settings.density === 'comfortable'}
            data-roving-item
            onclick={() => updateSettings({ density: 'comfortable' })}
          >
            {t('lab.density.comfortable')}
          </button>
        </div>
      </div>

      <div class="settings-row">
        <div class="settings-row-copy">
          <strong>{t('lab.motion')}</strong>
        </div>
        <div
          class="segmented"
          role="radiogroup"
          aria-label={t('lab.motion')}
          {@attach roving({ orientation: 'horizontal', activate: true })}
        >
          <button
            type="button"
            role="radio"
            class={`seg-btn ${settings.motion ? 'active' : ''}`}
            aria-checked={settings.motion}
            data-roving-item
            onclick={() => updateSettings({ motion: true })}
          >
            {t('lab.motion.on')}
          </button>
          <button
            type="button"
            role="radio"
            class={`seg-btn ${!settings.motion ? 'active' : ''}`}
            aria-checked={!settings.motion}
            data-roving-item
            onclick={() => updateSettings({ motion: false })}
          >
            {t('lab.motion.off')}
          </button>
        </div>
      </div>

      <div class="settings-row">
        <div class="settings-row-copy">
          <strong>{t('settings.accent')}</strong>
          <span>{t('settings.accentHint')}</span>
        </div>
        <div
          class="accent-swatches"
          role="group"
          aria-label={t('settings.accent')}
          {@attach roving({ orientation: 'horizontal' })}
        >
          {#each ACCENT_PRESETS as preset}
            <button
              type="button"
              class={`swatch ${settings.accent === preset.hex ? 'active' : ''}`}
              style={`--swatch:${preset.hex}`}
              aria-label={`${t(`accent.${preset.id}`)} ${preset.hex}`}
              aria-pressed={settings.accent === preset.hex}
              data-roving-item
              title={t(`accent.${preset.id}`)}
              onclick={() => choosePreset(preset.hex)}
            ></button>
          {/each}
          <label class="custom-color">
            <input
              type="color"
              value={settings.accent}
              aria-label={t('accent.custom')}
              oninput={onColorInput}
            />
            <span>{t('accent.custom')}</span>
          </label>
        </div>
      </div>
      <div class="settings-row">
        <div class="settings-row-copy">
          <span>{t('settings.customHex')}</span>
        </div>
        <div class="settings-control">
          <input
            class="input hex-input"
            value={hexDraft}
            maxlength="7"
            spellcheck="false"
            aria-label={t('settings.customHex')}
            aria-invalid={hexError ? 'true' : undefined}
            oninput={(event) => {
              hexDraft = (event.currentTarget as HTMLInputElement).value;
              hexError = '';
            }}
            onblur={commitHex}
            onkeydown={(event) => {
              if (event.key === 'Enter') {
                event.preventDefault();
                commitHex();
              }
            }}
          />
          {#if hexError}<p class="form-error" role="alert">{hexError}</p>{/if}
        </div>
      </div>
    </div>
    <p class="settings-note">
      <Icon name="hardDrive" size={13} />
      {t('lab.deviceNote')}
    </p>
  </section>

  <section class="settings-section" aria-labelledby="settings-notifications">
    <h3 id="settings-notifications" class="settings-heading">
      <Icon name="bell" size={15} />
      {t('system.notifications')}
    </h3>

    <div class="settings-block">
      <div class="settings-row">
        <div class="settings-row-copy">
          <strong>{t('settings.emailTitle')}</strong>
          <span>{t('settings.emailDesc')}</span>
        </div>
        <div class="settings-control">
          <button type="button" class="btn btn-secondary btn-block" disabled={emailState === 'sending'} onclick={sendTestEmail}>
            <Icon name="send" size={14} />
            {emailState === 'sending' ? t('settings.sending') : t('system.emailTest')}
          </button>
        </div>
      </div>
      {#if emailMessage}
        <div class={`inline-alert ${emailState === 'error' ? 'error' : 'success'}`} role="status">
          <Icon name={emailState === 'error' ? 'alert' : 'check'} size={14} />
          <span>{emailMessage}</span>
        </div>
      {/if}

      <div class="settings-row">
        <div class="settings-row-copy">
          <strong>{t('settings.pushTitle')}</strong>
          <span>{pushThisDevice ? t('settings.pushEnabled') : t('settings.pushDisabled')}</span>
        </div>
        <div class="settings-control">
          <button type="button" class="btn btn-secondary btn-block" disabled={pushState === 'subscribing'} onclick={enablePush}>
            <Icon name="bell" size={14} />
            {pushState === 'subscribing'
              ? t('settings.sending')
              : pushThisDevice
                ? t('settings.refreshPush')
                : t('settings.enablePush')}
          </button>
          <button
            type="button"
            class="btn btn-ghost btn-block top-gap"
            disabled={pushTesting}
            onclick={sendTestPush}
          >
            {pushTesting ? t('settings.sending') : t('settings.testPush')}
          </button>
        </div>
      </div>
      {#if pushMessage}
        <div class={`inline-alert ${pushState === 'error' ? 'error' : 'success'}`} role="status">
          <Icon name={pushState === 'error' ? 'alert' : 'check'} size={14} />
          <span>{pushMessage}</span>
        </div>
      {/if}
      {#if pushTestMessage}
        <div class="inline-alert info" role="status">{pushTestMessage}</div>
      {/if}
      <p class="settings-note">{t('settings.pushCount', { n: pushCount })}</p>
    </div>
  </section>

  <section class="settings-section" aria-labelledby="settings-access">
    <h3 id="settings-access" class="settings-heading">
      <Icon name="shield" size={15} />
      {t('settings.security')}
    </h3>

    <div class="settings-block">
      <div class="settings-row">
        <div class="settings-row-copy">
          <strong>{t('system.passkeys')}</strong>
          <span>{t('settings.passkeysCount', { n: auth.passkey_count })}</span>
        </div>
        <div class="settings-control">
          <button type="button" class="btn btn-secondary btn-block" disabled={pairBusy} onclick={createPairCode}>
            <Icon name="key" size={14} />
            {pairBusy ? t('settings.waitingPasskey') : t('settings.addPasskey')}
          </button>
        </div>
      </div>
      {#if pairError}
        <div class="inline-alert error" role="alert">
          <Icon name="alert" size={14} />
          <span>{pairError}</span>
        </div>
      {/if}
      {#if pairCode}
        <div class="pair-code" role="status">
          <p class="side-kicker">{t('settings.pairingTitle')}</p>
          <p class="pair-code-code">{pairCode}</p>
          <p>{t('settings.pairingExpires', { time: pairExpires })}</p>
        </div>
      {/if}
    </div>
  </section>

  <section class="settings-section" aria-labelledby="settings-session">
    <h3 id="settings-session" class="settings-heading">
      <Icon name="lock" size={15} />
      {t('settings.session')}
    </h3>
    <div class="settings-block">
      <div class="settings-row">
        <div class="settings-row-copy">
          <strong>{t('settings.signedInAs', { name: auth.user.display_name || auth.user.name })}</strong>
          <span>{t('settings.signOutHint')}</span>
        </div>
        <div class="settings-control">
          <button type="button" class="btn btn-danger-ghost btn-block" disabled={logoutBusy} onclick={signOut}>
            <Icon name="logout" size={14} />
            {logoutBusy ? t('settings.signingOut') : t('system.logout')}
          </button>
        </div>
      </div>
    </div>
  </section>
</Sheet>
