export type PrimaryView = 'overview' | 'tasks' | 'apps' | 'knowledge';
export type AppsTab = 'apps' | 'github' | 'gaming';

export type Route = {
  view: PrimaryView;
  taskId: string;
  appsTab: AppsTab;
  search: string;
};

function canonicalPath(pathname: string): string {
  if (/^\/apps\/deployments\/?$/.test(pathname)) return '/apps';
  return pathname;
}

function parseRoute(pathname: string, search: string): Route {
  const route: Route = { view: 'overview', taskId: '', appsTab: 'apps', search: search || '' };
  const taskMatch = pathname.match(/^\/tasks\/([^/]+)\/?$/);
  if (taskMatch) {
    route.view = 'tasks';
    route.taskId = decodeURIComponent(taskMatch[1]);
    return route;
  }
  if (/^\/tasks\/?$/.test(pathname)) {
    route.view = 'tasks';
    return route;
  }
  if (/^\/apps\/?$/.test(pathname)) {
    route.view = 'apps';
    route.appsTab = 'apps';
    return route;
  }
  if (/^\/apps\/deployments\/?$/.test(pathname)) {
    route.view = 'apps';
    route.appsTab = 'apps';
    return route;
  }
  const appsMatch = pathname.match(/^\/apps\/(github|gaming)\/?$/);
  if (appsMatch) {
    route.view = 'apps';
    route.appsTab = appsMatch[1] as AppsTab;
    return route;
  }
  if (/^\/knowledge\/?$/.test(pathname)) {
    route.view = 'knowledge';
    return route;
  }
  return route;
}

export const router = $state<{ pathname: string; search: string; route: Route }>({
  pathname: typeof window !== 'undefined' ? window.location.pathname : '/',
  search: typeof window !== 'undefined' ? window.location.search : '',
  route:
    typeof window !== 'undefined'
      ? parseRoute(window.location.pathname, window.location.search)
      : { view: 'overview', taskId: '', appsTab: 'apps', search: '' },
});

function sync() {
  const pathname = window.location.pathname;
  const search = window.location.search;
  router.pathname = pathname;
  router.search = search;
  router.route = parseRoute(pathname, search);
}

export function navigate(href: string, options: { replace?: boolean } = {}) {
  if (typeof window === 'undefined') return;
  const url = new URL(href, window.location.origin);
  if (url.origin !== window.location.origin) {
    window.location.href = href;
    return;
  }
  url.pathname = canonicalPath(url.pathname);
  const next = `${url.pathname}${url.search}${url.hash}`;
  const current = `${window.location.pathname}${window.location.search}${window.location.hash}`;
  if (next === current) {
    if (!url.hash) window.scrollTo({ top: 0, behavior: 'auto' });
    return;
  }
  const samePath = url.pathname === window.location.pathname;
  if (options.replace) window.history.replaceState({}, '', next);
  else window.history.pushState({}, '', next);
  sync();
  if (!samePath) window.scrollTo({ top: 0, behavior: 'auto' });
}

export function replaceUrl(pathname: string, params?: URLSearchParams) {
  if (typeof window === 'undefined') return;
  const query = params && params.toString() ? `?${params.toString()}` : '';
  window.history.replaceState({}, '', `${pathname}${query}`);
  sync();
}

export function initRouter() {
  if (typeof window === 'undefined') return () => {};
  const canonical = canonicalPath(window.location.pathname);
  if (canonical !== window.location.pathname) {
    window.history.replaceState({}, '', `${canonical}${window.location.search}${window.location.hash}`);
  }
  sync();
  const onPop = () => sync();
  window.addEventListener('popstate', onPop);
  const onClick = (event: MouseEvent) => {
    if (event.defaultPrevented || event.button !== 0 || event.metaKey || event.ctrlKey || event.shiftKey || event.altKey) {
      return;
    }
    const target = event.target as Element | null;
    const anchor = target?.closest('a');
    if (!anchor) return;
    if (anchor.target && anchor.target !== '_self') return;
    if (anchor.hasAttribute('download')) return;
    const href = anchor.getAttribute('href');
    if (!href || href.startsWith('#') || href.startsWith('mailto:') || href.startsWith('tel:')) return;
    if (anchor.dataset.native !== undefined) return;
    const url = new URL(anchor.href, window.location.href);
    if (url.origin !== window.location.origin) return;
    if (url.pathname.startsWith('/api/') || url.pathname.startsWith('/github/')) return;
    event.preventDefault();
    navigate(`${url.pathname}${url.search}${url.hash}`);
  };
  document.addEventListener('click', onClick);
  return () => {
    window.removeEventListener('popstate', onPop);
    document.removeEventListener('click', onClick);
  };
}
