import type { Lang } from './i18n';

export type Variant = 'rail' | 'hud' | 'console';
export type FontId = 'chakra' | 'rajdhani' | 'orbitron';
export type PaletteId = 'cyan' | 'amber' | 'matrix' | 'magenta';
export type Density = 'compact' | 'comfortable';

export type PreviewSettings = {
  variant: Variant;
  font: FontId;
  palette: PaletteId;
  density: Density;
  motion: boolean;
  lang: Lang;
  customAccent: boolean;
  customAccentHex: string;
};

export const STORAGE_KEY = 'hub-preview-v1';

export const VARIANTS: Variant[] = ['rail', 'hud', 'console'];
export const FONTS: FontId[] = ['chakra', 'rajdhani', 'orbitron'];
export const PALETTES: PaletteId[] = ['cyan', 'amber', 'matrix', 'magenta'];
export const DENSITIES: Density[] = ['compact', 'comfortable'];
export const LANGS: Lang[] = ['en', 'es', 'fr', 'de', 'pt', 'it'];

export const FONT_LABELS: Record<FontId, string> = {
  chakra: 'Chakra Petch + JetBrains Mono',
  rajdhani: 'Rajdhani + IBM Plex Mono',
  orbitron: 'Orbitron + JetBrains Mono',
};

export const PALETTE_ACCENTS: Record<PaletteId, string> = {
  cyan: '#22d3ee',
  amber: '#ffb020',
  matrix: '#3ddc84',
  magenta: '#ff4fd8',
};

export const LANGUAGE_NAMES: Record<Lang, string> = {
  en: 'English',
  es: 'Español',
  fr: 'Français',
  de: 'Deutsch',
  pt: 'Português',
  it: 'Italiano',
};

export const DEFAULT_SETTINGS: Omit<PreviewSettings, 'lang'> = {
  variant: 'rail',
  font: 'chakra',
  palette: 'cyan',
  density: 'compact',
  motion: true,
  customAccent: false,
  customAccentHex: '#22d3ee',
};

export function isVariant(value: unknown): value is Variant {
  return typeof value === 'string' && (VARIANTS as string[]).includes(value);
}

export function isFont(value: unknown): value is FontId {
  return typeof value === 'string' && (FONTS as string[]).includes(value);
}

export function isPalette(value: unknown): value is PaletteId {
  return typeof value === 'string' && (PALETTES as string[]).includes(value);
}

export function isDensity(value: unknown): value is Density {
  return typeof value === 'string' && (DENSITIES as string[]).includes(value);
}

export function isLang(value: unknown): value is Lang {
  return typeof value === 'string' && (LANGS as string[]).includes(value);
}

export function normalizeHex(value: unknown): string | null {
  if (typeof value !== 'string') return null;
  const raw = value.trim().toLowerCase();
  const match = raw.match(/^#?([0-9a-f]{6})$/);
  if (match) return `#${match[1]}`;
  const short = raw.match(/^#?([0-9a-f]{3})$/);
  if (short) {
    const [a, b, c] = short[1];
    return `#${a}${a}${b}${b}${c}${c}`;
  }
  return null;
}

function hexToRgb(hex: string): [number, number, number] {
  const normalized = normalizeHex(hex) ?? '#22d3ee';
  return [
    parseInt(normalized.slice(1, 3), 16),
    parseInt(normalized.slice(3, 5), 16),
    parseInt(normalized.slice(5, 7), 16),
  ];
}

function channelLuminance(value: number): number {
  const channel = value / 255;
  return channel <= 0.04045 ? channel / 12.92 : ((channel + 0.055) / 1.055) ** 2.4;
}

function relativeLuminance(hex: string): number {
  const [r, g, b] = hexToRgb(hex);
  return 0.2126 * channelLuminance(r) + 0.7152 * channelLuminance(g) + 0.0722 * channelLuminance(b);
}

export function contrastRatio(a: string, b: string): number {
  const l1 = relativeLuminance(a);
  const l2 = relativeLuminance(b);
  return (Math.max(l1, l2) + 0.05) / (Math.min(l1, l2) + 0.05);
}

function mixHex(hex: string, target: string, amount: number): string {
  const [r1, g1, b1] = hexToRgb(hex);
  const [r2, g2, b2] = hexToRgb(target);
  const mix = (a: number, b: number) => Math.round(a + (b - a) * amount);
  return `#${[mix(r1, r2), mix(g1, g2), mix(b1, b2)]
    .map((value) => value.toString(16).padStart(2, '0'))
    .join('')}`;
}

export type DerivedAccent = {
  accent: string;
  accentText: string;
  accentRgb: string;
  onAccent: string;
};

export function deriveAccent(accent: string, surface: string, background: string): DerivedAccent {
  const normalized = normalizeHex(accent) ?? '#22d3ee';
  const darkInk = '#05080a';
  const lightInk = '#f8fafc';
  const onAccent =
    contrastRatio(normalized, darkInk) >= contrastRatio(normalized, lightInk) ? darkInk : lightInk;

  let accentText = normalized;
  for (let step = 0; step < 24; step++) {
    if (contrastRatio(accentText, surface) >= 5 && contrastRatio(accentText, background) >= 5) {
      break;
    }
    accentText = mixHex(accentText, '#ffffff', 0.08);
  }

  const [r, g, b] = hexToRgb(normalized);
  return { accent: normalized, accentText, accentRgb: `${r}, ${g}, ${b}`, onAccent };
}

export function detectLanguage(): Lang {
  if (typeof navigator === 'undefined') return 'en';
  const candidates = navigator.languages?.length ? navigator.languages : [navigator.language];
  for (const candidate of candidates) {
    if (!candidate) continue;
    const code = candidate.toLowerCase().split('-')[0];
    if (isLang(code)) return code;
  }
  return 'en';
}

export function loadSettings(): PreviewSettings {
  const fallback: PreviewSettings = { ...DEFAULT_SETTINGS, lang: detectLanguage() };
  if (typeof window === 'undefined') return fallback;
  try {
    const raw = window.localStorage.getItem(STORAGE_KEY);
    if (!raw) return fallback;
    const saved = JSON.parse(raw) as Partial<PreviewSettings>;
    const accentHex = normalizeHex(saved.customAccentHex);
    return {
      variant: isVariant(saved.variant) ? saved.variant : fallback.variant,
      font: isFont(saved.font) ? saved.font : fallback.font,
      palette: isPalette(saved.palette) ? saved.palette : fallback.palette,
      density: isDensity(saved.density) ? saved.density : fallback.density,
      motion: typeof saved.motion === 'boolean' ? saved.motion : fallback.motion,
      lang: isLang(saved.lang) ? saved.lang : fallback.lang,
      customAccent: saved.customAccent === true,
      customAccentHex: accentHex ?? PALETTE_ACCENTS[fallback.palette],
    };
  } catch {
    return fallback;
  }
}

export function applyUrlOverrides(settings: PreviewSettings): PreviewSettings {
  if (typeof window === 'undefined') return settings;
  const params = new URLSearchParams(window.location.search);
  const next = { ...settings };
  const variant = params.get('variant');
  if (isVariant(variant)) next.variant = variant;
  const font = params.get('font');
  if (isFont(font)) next.font = font;
  const palette = params.get('palette');
  if (isPalette(palette)) {
    next.palette = palette;
    next.customAccent = false;
  }
  const density = params.get('density');
  if (isDensity(density)) next.density = density;
  const motion = params.get('motion');
  if (motion === 'on') next.motion = true;
  if (motion === 'off') next.motion = false;
  const lang = params.get('lang');
  if (isLang(lang)) next.lang = lang;
  const accent = normalizeHex(params.get('accent'));
  if (accent) {
    next.customAccent = true;
    next.customAccentHex = accent;
  }
  return next;
}

export function persistSettings(settings: PreviewSettings) {
  try {
    window.localStorage.setItem(STORAGE_KEY, JSON.stringify(settings));
  } catch {
    // Storage can be disabled; the preview still works for this session.
  }
}

export function applyTheme(settings: PreviewSettings) {
  if (typeof document === 'undefined') return;
  const root = document.documentElement;
  root.dataset.palette = settings.palette;
  root.dataset.font = settings.font;
  root.dataset.density = settings.density;
  root.dataset.motion = settings.motion ? 'on' : 'off';
  root.lang = settings.lang;

  const styles = window.getComputedStyle(root);
  const surface = normalizeHex(styles.getPropertyValue('--surface').trim()) ?? '#0d1114';
  const background = normalizeHex(styles.getPropertyValue('--bg').trim()) ?? '#080a0c';
  const baseAccent = PALETTE_ACCENTS[settings.palette];
  const accentHex = settings.customAccent
    ? normalizeHex(settings.customAccentHex) ?? baseAccent
    : baseAccent;
  const derived = deriveAccent(accentHex, surface, background);
  root.style.setProperty('--accent', derived.accent);
  root.style.setProperty('--accent-text', derived.accentText);
  root.style.setProperty('--accent-rgb', derived.accentRgb);
  root.style.setProperty('--on-accent', derived.onAccent);
  root.style.setProperty('--focus', derived.accentText);

  const meta = document.querySelector('meta[name="theme-color"]');
  if (meta) meta.setAttribute('content', background);
}

export function currentAccent(settings: PreviewSettings): string {
  if (settings.customAccent) {
    return normalizeHex(settings.customAccentHex) ?? PALETTE_ACCENTS[settings.palette];
  }
  return PALETTE_ACCENTS[settings.palette];
}
