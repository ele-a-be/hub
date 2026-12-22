import type { Lang } from './i18n';

const rtfCache = new Map<string, Intl.RelativeTimeFormat>();

function relativeFormatter(lang: Lang): Intl.RelativeTimeFormat {
  const key = `${lang}:short`;
  let formatter = rtfCache.get(key);
  if (!formatter) {
    formatter = new Intl.RelativeTimeFormat(lang, { numeric: 'auto', style: 'short' });
    rtfCache.set(key, formatter);
  }
  return formatter;
}

export function relativeTime(lang: Lang, minutesAgo: number): string {
  const formatter = relativeFormatter(lang);
  if (minutesAgo < 1) return formatter.format(0, 'minute');
  if (minutesAgo < 60) return formatter.format(-Math.round(minutesAgo), 'minute');
  if (minutesAgo < 60 * 24) return formatter.format(-Math.round(minutesAgo / 60), 'hour');
  const days = Math.round(minutesAgo / (60 * 24));
  return formatter.format(-days, 'day');
}

export function resetClock(lang: Lang, offsetMinutes: number): string {
  const date = new Date(Date.now() + offsetMinutes * 60_000);
  return new Intl.DateTimeFormat(lang, { hour: '2-digit', minute: '2-digit' }).format(date);
}

export function resetDayClock(lang: Lang, offsetMinutes: number): string {
  const date = new Date(Date.now() + offsetMinutes * 60_000);
  return new Intl.DateTimeFormat(lang, {
    weekday: 'short',
    hour: '2-digit',
    minute: '2-digit',
  }).format(date);
}

export function clockNow(lang: Lang): string {
  return new Intl.DateTimeFormat(lang, { hour: '2-digit', minute: '2-digit' }).format(new Date());
}

export function formatPercent(lang: Lang, value: number): string {
  return new Intl.NumberFormat(lang, { style: 'percent', maximumFractionDigits: 0 }).format(value / 100);
}

export function formatNumber(lang: Lang, value: number): string {
  return new Intl.NumberFormat(lang).format(value);
}
