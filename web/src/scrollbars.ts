const idleDelay = 900;

export function installScrollbars() {
  const root = document.documentElement;
  const forcedColors = window.matchMedia('(forced-colors: active)');
  const timers = new Map<Element, number>();

  function hideAll() {
    for (const [element, timer] of timers) {
      window.clearTimeout(timer);
      element.removeAttribute('data-scrollbar-active');
    }
    timers.clear();
  }

  function applyPreference() {
    root.toggleAttribute('data-workbench-scrollbars', !forcedColors.matches);
    if (forcedColors.matches) hideAll();
  }

  function reveal(event: Event) {
    if (forcedColors.matches) return;
    const target = event.target === document ? document.scrollingElement : event.target;
    if (!(target instanceof Element)) return;
    const previous = timers.get(target);
    if (previous === undefined) target.setAttribute('data-scrollbar-active', '');
    else window.clearTimeout(previous);
    const timer = window.setTimeout(() => {
      target.removeAttribute('data-scrollbar-active');
      timers.delete(target);
    }, idleDelay);
    timers.set(target, timer);
  }

  applyPreference();
  forcedColors.addEventListener('change', applyPreference);
  document.addEventListener('scroll', reveal, { capture: true, passive: true });
  window.addEventListener('pagehide', hideAll);

  return () => {
    root.removeAttribute('data-workbench-scrollbars');
    hideAll();
    forcedColors.removeEventListener('change', applyPreference);
    document.removeEventListener('scroll', reveal, true);
    window.removeEventListener('pagehide', hideAll);
  };
}
