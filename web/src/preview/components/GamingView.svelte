<script lang="ts">
  import type { Lang, TranslationKey } from '../lib/i18n';
  import Icon from '../lib/Icon.svelte';
  import { relativeTime } from '../lib/format';
  import {
    gamingClients,
    gamingHosts,
    gamingJobs,
  } from '../lib/mock';

  let {
    t,
    lang,
    showToast,
    onBack,
  }: {
    t: (key: TranslationKey, vars?: Record<string, string | number>) => string;
    lang: Lang;
    showToast: (message: string) => void;
    onBack: () => void;
  } = $props();

  let pairHost = $state('vibepollo');
  let pairClient = $state('moonlight');
  let pairCode = $state('');
  let expandedJob = $state('');
  let pairingPanel: HTMLElement | undefined = $state();
  let pairHostSelect: HTMLSelectElement | undefined = $state();

  function demo(actionKey: TranslationKey) {
    showToast(t('toast.demo', { action: t(actionKey) }));
  }

  function jumpToPairing() {
    pairingPanel?.scrollIntoView({ block: 'nearest' });
    pairHostSelect?.focus();
  }

  function generateCode() {
    pairCode = 'HUB-4K7Q';
    showToast(t('toast.demo', { action: t('gaming.generateCode') }));
  }
</script>

<div class="pv-view pv-gaming">
  <button type="button" class="pv-back-btn" onclick={onBack}>
    <Icon name="arrowLeft" size={16} />
    {t('apps.back')}
  </button>

  <header class="pv-view-head">
    <div class="pv-view-head-main">
      <p class="pv-kicker mono">APP.05 // r4tchet · cl4nk · TCL</p>
      <h1>{t('gaming.title')}</h1>
      <p class="pv-view-sub">{t('apps.gaming.desc')}</p>
    </div>
    <div class="pv-view-head-side">
      <span class="pv-chip tone-ok"><span class="pv-dot ok"></span>{t('gaming.hostOk')}</span>
      <button type="button" class="pv-btn" onclick={() => demo('gaming.refresh')}>
        <Icon name="refresh" size={16} />
        {t('gaming.refresh')}
      </button>
    </div>
  </header>

  <div class="pv-gaming-gate">
    <Icon name="shield" size={16} />
    <span>{t('gaming.gate')}</span>
  </div>

  <div class="pv-gaming-grid">
    <section class="pv-panel pv-gaming-status-card">
      <header class="pv-panel-head">
        <div class="pv-panel-title">
          <span class="pv-panel-code mono">G-01</span>
          <h2>{t('apps.gaming.tower')}</h2>
        </div>
        <span class="pv-chip mono tone-ok">{t('gaming.towerd')} v0.2 · {t('status.online')}</span>
      </header>
      <p class="pv-gaming-host-line">
        <strong>r4tchet</strong>
        <span class="mono">vibepollo</span>
      </p>
      <dl class="pv-gaming-stats">
        <div>
          <dt>{t('gaming.gpu')}</dt>
          <dd class="mono">42%</dd>
        </div>
        <div>
          <dt>{t('gaming.temp')}</dt>
          <dd class="mono">64°C</dd>
        </div>
        <div>
          <dt>{t('gaming.power')}</dt>
          <dd class="mono">88 W</dd>
        </div>
        <div>
          <dt>{t('gaming.vm')}</dt>
          <dd>{t('gaming.hostOk')}</dd>
        </div>
      </dl>
      <div class="pv-chip-row">
        <span class="pv-chip tone-info mono">Apollo stream</span>
        <span class="pv-chip tone-ok mono">G1R process</span>
        <span class="pv-chip mono">Steam2</span>
      </div>
    </section>

    <section class="pv-panel pv-gaming-status-card">
      <header class="pv-panel-head">
        <div class="pv-panel-title">
          <span class="pv-panel-code mono">G-02</span>
          <h2>{t('apps.gaming.tv')}</h2>
        </div>
        <span class="pv-chip mono tone-ok">{t('gaming.device')}</span>
      </header>
      <dl class="pv-kv-grid pv-gaming-kv">
        <div>
          <dt>{t('gaming.adb')}</dt>
          <dd>{t('status.online')} · <span class="mono">192.168.1.134:5555</span></dd>
        </div>
        <div>
          <dt>{t('gaming.wireguard')}</dt>
          <dd class="mono">tun0 · {t('status.ok')}</dd>
        </div>
        <div>
          <dt>{t('gaming.ping')}</dt>
          <dd class="mono">4 ms</dd>
        </div>
        <div>
          <dt>{t('gaming.clients')}</dt>
          <dd>Moonlight · Artemis · Nightjar</dd>
        </div>
      </dl>
    </section>

    <section class="pv-panel pv-gaming-status-card">
      <header class="pv-panel-head">
        <div class="pv-panel-title">
          <span class="pv-panel-code mono">G-03</span>
          <h2>{t('apps.gaming.worker')}</h2>
        </div>
        <span class="pv-chip mono tone-ok"><span class="pv-dot ok"></span>{t('status.online')}</span>
      </header>
      <dl class="pv-kv-grid pv-gaming-kv">
        <div>
          <dt>Worker</dt>
          <dd class="mono">laptop-worker</dd>
        </div>
        <div>
          <dt>{t('kb.status')}</dt>
          <dd>{t('status.idle')}</dd>
        </div>
        <div>
          <dt>{t('gaming.stream')}</dt>
          <dd>{t('gaming.streamOk')}</dd>
        </div>
        <div>
          <dt>{t('gaming.clients')}</dt>
          <dd class="mono">moonlight · artemis · nightjar</dd>
        </div>
      </dl>
    </section>
  </div>

  <section class="pv-panel pv-gaming-quick">
    <header class="pv-panel-head">
      <div class="pv-panel-title">
        <span class="pv-panel-code mono">Q-04</span>
        <h2>{t('gaming.quickActions')}</h2>
      </div>
    </header>
    <div class="pv-quick-actions pv-gaming-actions">
      <button type="button" class="pv-quick-btn" onclick={() => demo('gaming.act.stream')}>
        <Icon name="play" size={17} />
        <span>{t('gaming.act.stream')}</span>
      </button>
      <button type="button" class="pv-quick-btn" onclick={() => demo('gaming.act.matrix')}>
        <Icon name="layers" size={17} />
        <span>{t('gaming.act.matrix')}</span>
      </button>
      <button type="button" class="pv-quick-btn" onclick={() => demo('gaming.act.backup')}>
        <Icon name="hardDrive" size={17} />
        <span>{t('gaming.act.backup')}</span>
      </button>
      <button type="button" class="pv-quick-btn" onclick={jumpToPairing}>
        <Icon name="key" size={17} />
        <span>{t('gaming.act.pairing')}</span>
      </button>
    </div>
  </section>

  <div class="pv-gaming-lower">
    <section class="pv-panel pv-gaming-stream">
      <header class="pv-panel-head">
        <div class="pv-panel-title">
          <span class="pv-panel-code mono">S-05</span>
          <h2>{t('gaming.stream')}</h2>
        </div>
        <span class="pv-chip tone-ok"><span class="pv-dot ok"></span>{t('gaming.streamOk')}</span>
      </header>
      <div class="pv-stream-route">
        <div class="pv-stream-node">
          <span class="pv-stream-label mono">{t('gaming.host')}</span>
          <strong class="mono">vibepollo</strong>
        </div>
        <Icon name="arrowRight" size={18} />
        <div class="pv-stream-node">
          <span class="pv-stream-label mono">{t('gaming.clients')}</span>
          <strong class="mono">moonlight</strong>
        </div>
      </div>
      <dl class="pv-kv-list pv-stream-meta">
        <div>
          <dt>Session</dt>
          <dd class="mono">1280×800 · 60 fps · H.264</dd>
        </div>
        <div>
          <dt>{t('gaming.job.matrix')}</dt>
          <dd class="mono">vibepollo + rubylight → moonlight + artemis + nightjar</dd>
        </div>
      </dl>
    </section>

    <section class="pv-panel pv-gaming-pairing" bind:this={pairingPanel}>
      <header class="pv-panel-head">
        <div class="pv-panel-title">
          <span class="pv-panel-code mono">P-06</span>
          <h2>{t('gaming.pairingTitle')}</h2>
        </div>
        <Icon name="key" size={17} />
      </header>
      <div class="pv-pairing-form">
        <label class="pv-field">
          <span>{t('gaming.pairingHost')}</span>
          <select class="pv-select" bind:this={pairHostSelect} bind:value={pairHost}>
            {#each gamingHosts as host (host)}
              <option value={host}>{host}</option>
            {/each}
          </select>
        </label>
        <label class="pv-field">
          <span>{t('gaming.pairingClient')}</span>
          <select class="pv-select" bind:value={pairClient}>
            {#each gamingClients as client (client)}
              <option value={client}>{client}</option>
            {/each}
          </select>
        </label>
      </div>
      <button type="button" class="pv-btn pv-btn-primary pv-btn-block" onclick={generateCode}>
        <Icon name="key" size={16} />
        {t('gaming.generateCode')}
      </button>
      <p class="pv-pair-code mono" role="status" aria-live="polite">
        {pairCode ? t('system.pairingReady', { code: pairCode }) : '—'}
      </p>
    </section>

    <section class="pv-panel pv-gaming-jobs">
      <header class="pv-panel-head">
        <div class="pv-panel-title">
          <span class="pv-panel-code mono">J-07</span>
          <h2>{t('gaming.history')}</h2>
        </div>
        <span class="pv-chip mono">{gamingJobs.length}</span>
      </header>
      <ul class="pv-job-list">
        {#each gamingJobs as job (job.id)}
          <li>
            <button
              type="button"
              class="pv-job-row"
              aria-expanded={expandedJob === job.id}
              onclick={() => (expandedJob = expandedJob === job.id ? '' : job.id)}
            >
              <span class={`pv-dot tone-${job.tone}`}></span>
              <span class="pv-job-main">
                <strong>{t(job.labelKey)}</strong>
                <span class="mono">{t(job.metaKey)} · {relativeTime(lang, job.minutesAgo)}</span>
              </span>
              <span class={`pv-chip tone-${job.tone}`}>{t(job.statusKey)}</span>
              <Icon name={expandedJob === job.id ? 'chevronDown' : 'chevronRight'} size={15} />
            </button>
            {#if expandedJob === job.id}
              <pre class="pv-job-output mono">{job.output}</pre>
            {/if}
          </li>
        {/each}
      </ul>
    </section>
  </div>
</div>
