export type RovingOrientation = 'vertical' | 'horizontal' | 'both';
export type RovingEdge = 'up' | 'down' | 'left' | 'right';

export type RovingOptions = {
  selector?: string;
  orientation?: RovingOrientation;
  activate?: boolean;
  onEdge?: (edge: RovingEdge, event: KeyboardEvent) => boolean;
};

const ROVING_SELECTOR = '[data-roving-item]';

function isVisible(el: HTMLElement): boolean {
  if (el.hidden) return false;
  if (el.closest('[hidden]')) return false;
  const style = window.getComputedStyle(el);
  if (style.display === 'none' || style.visibility === 'hidden') return false;
  return el.getClientRects().length > 0;
}

function isUsable(el: HTMLElement): boolean {
  if ((el as HTMLButtonElement).disabled) return false;
  if (el.getAttribute('aria-disabled') === 'true') return false;
  return isVisible(el);
}

/**
 * Query keyboard-focusable elements within a container, skipping disabled,
 * hidden and untabbable nodes (including roving items with tabindex=-1).
 */
export function getFocusable(root: ParentNode): HTMLElement[] {
  const selector =
    'a[href], button, input:not([type="hidden"]), select, textarea, summary, [tabindex]';
  return Array.from(root.querySelectorAll<HTMLElement>(selector)).filter((el) => {
    if ((el as HTMLButtonElement).disabled) return false;
    if (el.getAttribute('aria-disabled') === 'true') return false;
    if (el.tabIndex < 0) return false;
    return isVisible(el);
  });
}

/** Keep Tab/Shift+Tab cycling inside a non-native dialog/popover container. */
export function trapTab(event: KeyboardEvent, container: HTMLElement) {
  if (event.key !== 'Tab') return;
  const focusables = getFocusable(container);
  if (focusables.length === 0) {
    event.preventDefault();
    return;
  }
  const first = focusables[0];
  const last = focusables[focusables.length - 1];
  const active = document.activeElement instanceof HTMLElement ? document.activeElement : null;
  if (event.shiftKey) {
    if (!active || active === first || !container.contains(active)) {
      event.preventDefault();
      last.focus();
    }
  } else if (!active || active === last || !container.contains(active)) {
    event.preventDefault();
    first.focus();
  }
}

/** Returns true when a modal native dialog (sheet, palette) is currently open. */
export function hasOpenModal(): boolean {
  if (typeof document === 'undefined') return false;
  return Boolean(document.querySelector('dialog[open]'));
}

/**
 * Move focus to the current view heading after a client-side navigation, or
 * to the main landmark when the heading has not rendered yet (task loading).
 */
export function focusViewHeading() {
  if (typeof document === 'undefined') return;
  const main = document.getElementById('main-content');
  const heading = main?.querySelector<HTMLElement>('h1') ?? main;
  if (!heading) return;
  if (heading.tabIndex < 0) heading.setAttribute('tabindex', '-1');
  heading.focus({ preventScroll: false });
}

/**
 * Svelte attachment factory for roving tabindex groups: one Tab stop for the
 * group and arrow/Home/End navigation between items. Items opt in via
 * [data-roving-item]. Usage: {@attach roving({ orientation: 'vertical' })}
 */
export function roving(options: RovingOptions = {}) {
  const opts = options;
  return (node: HTMLElement) => {

  function selector() {
    return opts.selector ?? ROVING_SELECTOR;
  }

  function items(): HTMLElement[] {
    return Array.from(node.querySelectorAll<HTMLElement>(selector())).filter(isUsable);
  }

  function sync(preferred?: HTMLElement | null) {
    const all = Array.from(node.querySelectorAll<HTMLElement>(selector()));
    if (all.length === 0) return;
    const usable = all.filter(isUsable);
    const existing = all.find((item) => item.getAttribute('tabindex') === '0');
    const active =
      preferred && usable.includes(preferred)
        ? preferred
        : existing && usable.includes(existing)
          ? existing
          : usable[0] ?? existing ?? all[0];
    for (const item of all) {
      const value = item === active ? '0' : '-1';
      if (item.getAttribute('tabindex') !== value) item.setAttribute('tabindex', value);
    }
  }

  function focusAt(index: number) {
    const list = items();
    if (list.length === 0) return;
    const target = list[(index + list.length) % list.length];
    for (const item of list) item.setAttribute('tabindex', item === target ? '0' : '-1');
    target.focus();
    if (opts.activate) target.click();
  }

  function onKeyDown(event: KeyboardEvent) {
    if (event.defaultPrevented || event.altKey || event.ctrlKey || event.metaKey) return;
    const origin =
      event.target instanceof Element ? event.target.closest<HTMLElement>(selector()) : null;
    if (!origin || !node.contains(origin)) return;
    const list = items();
    const index = list.indexOf(origin);
    if (index < 0) return;
    const orientation = opts.orientation ?? 'vertical';
    let delta = 0;
    let edge: RovingEdge | null = null;
    switch (event.key) {
      case 'ArrowDown':
        if (orientation === 'horizontal') return;
        delta = 1;
        edge = 'down';
        break;
      case 'ArrowUp':
        if (orientation === 'horizontal') return;
        delta = -1;
        edge = 'up';
        break;
      case 'ArrowRight':
        if (orientation === 'vertical') return;
        delta = 1;
        edge = 'right';
        break;
      case 'ArrowLeft':
        if (orientation === 'vertical') return;
        delta = -1;
        edge = 'left';
        break;
      case 'Home':
        event.preventDefault();
        focusAt(0);
        return;
      case 'End':
        event.preventDefault();
        focusAt(list.length - 1);
        return;
      default:
        return;
    }
    event.preventDefault();
    const next = index + delta;
    if (next < 0 || next >= list.length) {
      if (edge && opts.onEdge && opts.onEdge(edge, event)) return;
    }
    focusAt(next);
  }

  function onFocusIn(event: FocusEvent) {
    const target =
      event.target instanceof Element ? event.target.closest<HTMLElement>(selector()) : null;
    if (!target || !node.contains(target)) return;
    sync(target);
  }

  function onMutation() {
    const active =
      document.activeElement instanceof HTMLElement && node.contains(document.activeElement)
        ? document.activeElement
        : null;
    sync(active);
  }

  const observer = new MutationObserver(onMutation);
  observer.observe(node, {
    childList: true,
    subtree: true,
    attributes: true,
    attributeFilter: ['disabled', 'aria-disabled', 'hidden'],
  });
  node.addEventListener('keydown', onKeyDown);
  node.addEventListener('focusin', onFocusIn);
  sync();

    return () => {
      observer.disconnect();
      node.removeEventListener('keydown', onKeyDown);
      node.removeEventListener('focusin', onFocusIn);
    };
  };
}
