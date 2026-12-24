import { detectLanguage, isLang, translate, type Lang, type TranslationKey } from './i18n';

export type Density = 'compact' | 'comfortable';

export type AccentPreset = { id: string; hex: string };

export const ACCENT_HEXES = ['#635bff', '#3b82f6', '#10b981', '#f59e0b'];
export const ACCENT_PRESETS = [
  { id: 'indigo', hex: ACCENT_HEXES[0] },
  { id: 'blue', hex: ACCENT_HEXES[1] },
  { id: 'emerald', hex: ACCENT_HEXES[2] },
  { id: 'amber', hex: ACCENT_HEXES[3] },
] as const;

type StoredSettings = {
  lang: Lang;
  density: Density;
  motion: boolean;
  accent: string;
};

const STORAGE_KEY = 'hub-ui-v1';
const DEFAULT_ACCENT = ACCENT_HEXES[0];

export function normalizeHex(value: unknown): string | null {
  if (typeof value !== 'string') return null;
  const raw = value.trim().toLowerCase();
  const full = raw.match(/^#?([0-9a-f]{6})$/);
  if (full) return `#${full[1]}`;
  const short = raw.match(/^#?([0-9a-f]{3})$/);
  if (short) {
    const [a, b, c] = short[1];
    return `#${a}${a}${b}${b}${c}${c}`;
  }
  return null;
}

function hexToRgb(hex: string): [number, number, number] {
  const normalized = normalizeHex(hex) ?? DEFAULT_ACCENT;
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

function deriveAccent(accent: string) {
  const normalized = normalizeHex(accent) ?? DEFAULT_ACCENT;
  const darkInk = '#090a0d';
  const lightInk = '#ffffff';
  const onAccent =
    contrastRatio(normalized, darkInk) >= contrastRatio(normalized, lightInk) ? darkInk : lightInk;

  let accentText = normalized;
  const accentInk =
    contrastRatio(normalized, darkInk) >= contrastRatio(normalized, lightInk) ? darkInk : lightInk;
  const hover = mixHex(normalized, accentInk === lightInk ? '#000000' : '#ffffff', 0.12);
  for (let step = 0; step < 24; step++) {
    if (
      contrastRatio(accentText, '#0b0d10') >= 4.5 &&
      contrastRatio(accentText, '#111419') >= 4.5
    ) {
      break;
    }
    accentText = mixHex(accentText, '#ffffff', 0.08);
  }
  const [r, g, b] = hexToRgb(normalized);
  return { accent: normalized, accentText, hover, rgb: `${r}, ${g}, ${b}`, onAccent };
}

function loadSettings(): StoredSettings {
  const fallback: StoredSettings = {
    lang: detectLanguage(),
    density: 'compact',
    motion: true,
    accent: DEFAULT_ACCENT,
  };
  if (typeof window === 'undefined') return fallback;
  try {
    const raw = window.localStorage.getItem(STORAGE_KEY);
    if (!raw) return fallback;
    const saved = JSON.parse(raw) as Partial<StoredSettings>;
    return {
      lang: isLang(saved.lang) ? saved.lang : fallback.lang,
      density: saved.density === 'comfortable' || saved.density === 'compact' ? saved.density : fallback.density,
      motion: typeof saved.motion === 'boolean' ? saved.motion : fallback.motion,
      accent: normalizeHex(saved.accent) ?? fallback.accent,
    };
  } catch {
    return fallback;
  }
}

export const settings = $state<StoredSettings>(loadSettings());

export function t(key: TranslationKey, vars?: Record<string, string | number>): string {
  return translate(settings.lang, key, vars);
}

export function applySettings() {
  if (typeof document === 'undefined') return;
  const root = document.documentElement;
  root.lang = settings.lang;
  root.dataset.density = settings.density;
  root.dataset.motion = settings.motion ? 'on' : 'off';
  const derived = deriveAccent(settings.accent);
  root.style.setProperty('--accent', derived.accent);
  root.style.setProperty('--accent-text', derived.accentText);
  root.style.setProperty('--accent-hover', derived.hover);
  root.style.setProperty('--accent-rgb', derived.rgb);
  root.style.setProperty('--on-accent', derived.onAccent);
  try {
    window.localStorage.setItem(STORAGE_KEY, JSON.stringify(settings));
  } catch {
    // Storage can be unavailable in private mode; preferences still apply for this session.
  }
}

export function updateSettings(patch: Partial<StoredSettings>) {
  Object.assign(settings, patch);
  applySettings();
}

export function setLanguage(lang: Lang) {
  if (!isLang(lang)) return;
  settings.lang = lang;
  applySettings();
}

applySettings();
