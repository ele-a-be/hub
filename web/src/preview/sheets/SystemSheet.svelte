<script lang="ts">
  import type { TranslationKey } from '../lib/i18n';
  import Icon from '../lib/Icon.svelte';
  import Sheet from '../lib/Sheet.svelte';
  import ControlsPanel from '../lib/ControlsPanel.svelte';
  import type { PreviewSettings } from '../lib/theme';

  let {
    open,
    onclose,
    t,
    settings,
    update,
    showToast,
  }: {
    open: boolean;
    onclose: () => void;
    t: (key: TranslationKey, vars?: Record<string, string | number>) => string;
    settings: PreviewSettings;
    update: (patch: Partial<PreviewSettings>) => void;
    showToast: (message: string) => void;
  } = $props();

  let pairCode = $state('');

  function generatePairing() {
    pairCode = 'HUB-7K2Q';
  }
</script>

<Sheet
  {open}
  {onclose}
  title={t('system.title')}
  subtitle={t('system.subtitle')}
  closeLabel={t('a11y.close')}
  wide
>
  <div class="pv-system-sheet">
    <section class="pv-sys-section">
      <header class="pv-sys-head">
        <h3>{t('system.appearance')}</h3>
        <span class="mono">{t('lab.deviceNote')}</span>
      </header>
      <ControlsPanel {settings} {t} {update} />
    </section>

    <section class="pv-sys-section">
      <header class="pv-sys-head">
        <h3><Icon name="bell" size={16} />{t('system.notifications')}</h3>
      </header>
      <div class="pv-sys-card">
        <div class="pv-sys-row">
          <div class="pv-sys-row-text">
            <strong>Email</strong>
            <span>{t('system.emailHint')}</span>
          </div>
          <button type="button" class="pv-btn pv-btn-sm" onclick={() => showToast(t('system.emailQueued'))}>
            {t('system.emailTest')}
          </button>
        </div>
        <div class="pv-sys-row">
          <div class="pv-sys-row-text">
            <strong>Web Push</strong>
            <span>{t('system.pushOn')}</span>
          </div>
          <button type="button" class="pv-btn pv-btn-sm" onclick={() => showToast(t('system.pushEnabled'))}>
            {t('system.push')}
          </button>
        </div>
      </div>
    </section>

    <section class="pv-sys-section">
      <header class="pv-sys-head">
        <h3><Icon name="shield" size={16} />{t('system.security')}</h3>
      </header>
      <div class="pv-sys-card">
        <div class="pv-sys-row">
          <div class="pv-sys-row-text">
            <strong>{t('system.passkeys')}</strong>
            <span>{t('system.passkeysHint')}</span>
          </div>
          <button type="button" class="pv-btn pv-btn-sm" onclick={() => showToast(t('system.passkeySim'))}>
            <Icon name="key" size={15} />
            {t('system.addPasskey')}
          </button>
        </div>
        <div class="pv-sys-row pv-sys-row-stack">
          <div class="pv-sys-row-text">
            <strong>{t('system.pairing')}</strong>
            <span>{t('system.pairingHint')}</span>
          </div>
          <div class="pv-sys-row-actions">
            <button type="button" class="pv-btn pv-btn-sm" onclick={generatePairing}>
              <Icon name="key" size={15} />
              {t('system.createPairing')}
            </button>
            {#if pairCode}
              <p class="pv-pair-code mono" role="status" aria-live="polite">
                {t('system.pairingReady', { code: pairCode })}
              </p>
            {/if}
          </div>
        </div>
      </div>
    </section>

    <section class="pv-sys-section">
      <header class="pv-sys-head">
        <h3><Icon name="logout" size={16} />{t('cockpit.session')}</h3>
      </header>
      <div class="pv-sys-card">
        <div class="pv-sys-row">
          <div class="pv-sys-row-text">
            <strong>{t('system.logout')}</strong>
            <span>{t('system.logoutHint')}</span>
          </div>
          <button type="button" class="pv-btn pv-btn-sm pv-btn-danger" onclick={() => showToast(t('system.signedOut'))}>
            {t('system.logout')}
          </button>
        </div>
      </div>
    </section>
  </div>
</Sheet>
