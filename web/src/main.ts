import App from './App.svelte';
import './app.css';
import { mount } from 'svelte';

const scrollbarTimers = new WeakMap<Element, number>();
document.addEventListener(
  'scroll',
  (event) => {
    const target = event.target === document ? document.documentElement : event.target;
    if (!(target instanceof Element)) return;
    target.classList.add('scrollbar-active');
    const previous = scrollbarTimers.get(target);
    if (previous !== undefined) window.clearTimeout(previous);
    scrollbarTimers.set(
      target,
      window.setTimeout(() => {
        target.classList.remove('scrollbar-active');
        scrollbarTimers.delete(target);
      }, 2_000),
    );
  },
  { capture: true, passive: true },
);

performance.mark('g0litellama:frontend-start');
mount(App, {
  target: document.getElementById('app')!,
});
performance.mark('g0litellama:frontend-ready');
performance.measure('g0litellama:frontend-init', 'g0litellama:frontend-start', 'g0litellama:frontend-ready');
