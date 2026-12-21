import type { TranslationKey } from './i18n';

export type PrimaryView = 'overview' | 'tasks' | 'apps' | 'knowledge';

export type NavItem = {
  id: PrimaryView;
  key: TranslationKey;
  icon: string;
};

export const NAV_ITEMS: NavItem[] = [
  { id: 'overview', key: 'nav.overview', icon: 'overview' },
  { id: 'tasks', key: 'nav.tasks', icon: 'tasks' },
  { id: 'apps', key: 'nav.apps', icon: 'apps' },
  { id: 'knowledge', key: 'nav.knowledge', icon: 'knowledge' },
];
