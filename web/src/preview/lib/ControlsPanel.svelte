<script lang="ts">
  import type { Lang, TranslationKey } from './i18n';
  import {
    DENSITIES,
    FONTS,
    FONT_LABELS,
    LANGS,
    LANGUAGE_NAMES,
    PALETTES,
    PALETTE_ACCENTS,
    VARIANTS,
    currentAccent,
    type Density,
    type FontId,
    type PaletteId,
    type PreviewSettings,
    type Variant,
  } from './theme';

  let {
    settings,
    t,
    update,
    includeVariant = false,
  }: {
    settings: PreviewSettings;
    t: (key: TranslationKey, vars?: Record<string, string | number>) => string;
    update: (patch: Partial<PreviewSettings>) => void;
    includeVariant?: boolean;
  } = $props();

  const variantDescKey: Record<Variant, TranslationKey> = {
    rail: 'lab.variantDesc.rail',
    hud: 'lab.variantDesc.hud',
    console: 'lab.variantDesc.console',
  };
  const variantKey: Record<Variant, TranslationKey> = {
    rail: 'lab.variant.rail',
    hud: 'lab.variant.hud',
    console: 'lab.variant.console',
  };
  const paletteKey: Record<PaletteId, TranslationKey> = {
    cyan: 'lab.palette.cyan',
    amber: 'lab.palette.amber',
    matrix: 'lab.palette.matrix',
    magenta: 'lab.palette.magenta',
  };
  const densityKey: Record<Density, TranslationKey> = {
    compact: 'lab.density.compact',
    comfortable: 'lab.density.comfortable',
  };
</script>

<div class={`pv-controls ${includeVariant ? 'stacked' : ''}`}>
  {#if includeVariant}
    <div class="pv-control pv-control-block">
      <span class="pv-control-label">{t('lab.variant')}</span>
      <div class="pv-variant-options" role="group" aria-label={t('lab.variant')}>
        {#each VARIANTS as item (item)}
          <button
            type="button"
            class={`pv-variant-option ${settings.variant === item ? 'active' : ''}`}
            aria-pressed={settings.variant === item}
            onclick={() => update({ variant: item })}
          >
            <span class="pv-variant-index">0{VARIANTS.indexOf(item) + 1}</span>
            <span>{t(variantKey[item])}</span>
          </button>
        {/each}
      </div>
      <p class="pv-variant-desc">{t(variantDescKey[settings.variant])}</p>
    </div>
  {/if}

  <label class="pv-control">
    <span class="pv-control-label">{t('lab.font')}</span>
    <select
      class="pv-select"
      value={settings.font}
      onchange={(e) => update({ font: (e.currentTarget as HTMLSelectElement).value as FontId })}
    >
      {#each FONTS as item (item)}
        <option value={item}>{FONT_LABELS[item]}</option>
      {/each}
    </select>
  </label>

  <div class="pv-control">
    <span class="pv-control-label">
      {t('lab.palette')}
      <span class="pv-control-current">
        {settings.customAccent ? t('lab.palette.custom') : t(paletteKey[settings.palette])}
      </span>
    </span>
    <div class="pv-palette-row">
      <div class="pv-swatches" role="group" aria-label={t('lab.palette')}>
        {#each PALETTES as item (item)}
          <button
            type="button"
            class={`pv-swatch ${!settings.customAccent && settings.palette === item ? 'active' : ''}`}
            style={`--swatch:${PALETTE_ACCENTS[item]}`}
            aria-pressed={!settings.customAccent && settings.palette === item}
            aria-label={t(paletteKey[item])}
            title={t(paletteKey[item])}
            onclick={() => update({ palette: item, customAccent: false })}
          >
            <span class="pv-swatch-chip"></span>
          </button>
        {/each}
      </div>
      <label class={`pv-accent-picker ${settings.customAccent ? 'active' : ''}`}>
        <span class="pv-sr-only">{t('lab.accent')}</span>
        <input
          type="color"
          value={currentAccent(settings)}
          aria-label={t('lab.accent')}
          oninput={(e) =>
            update({
              customAccent: true,
              customAccentHex: (e.currentTarget as HTMLInputElement).value,
            })}
        />
        <span class="pv-accent-code">{currentAccent(settings).toUpperCase()}</span>
      </label>
    </div>
  </div>

  <div class="pv-control">
    <span class="pv-control-label">{t('lab.density')}</span>
    <div class="pv-segmented" role="group" aria-label={t('lab.density')}>
      {#each DENSITIES as item (item)}
        <button
          type="button"
          class={settings.density === item ? 'active' : ''}
          aria-pressed={settings.density === item}
          onclick={() => update({ density: item })}
        >
          {t(densityKey[item])}
        </button>
      {/each}
    </div>
  </div>

  <div class="pv-control">
    <span class="pv-control-label">{t('lab.motion')}</span>
    <button
      type="button"
      class={`pv-switch ${settings.motion ? 'on' : ''}`}
      role="switch"
      aria-checked={settings.motion}
      aria-label={t('lab.motion')}
      onclick={() => update({ motion: !settings.motion })}
    >
      <span class="pv-switch-track"><span class="pv-switch-thumb"></span></span>
      <span>{settings.motion ? t('lab.motion.on') : t('lab.motion.off')}</span>
    </button>
  </div>

  <label class="pv-control">
    <span class="pv-control-label">
      {t('lab.language')}
      <span class="pv-control-current">{t('lab.deviceNote')}</span>
    </span>
    <select
      class="pv-select pv-select-lang"
      value={settings.lang}
      onchange={(e) => update({ lang: (e.currentTarget as HTMLSelectElement).value as Lang })}
    >
      {#each LANGS as item (item)}
        <option value={item}>{LANGUAGE_NAMES[item]}</option>
      {/each}
    </select>
  </label>
</div>
