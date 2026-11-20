export const themeKey = 'g0litellama.shell.theme.v1';
export const accentKey = 'g0litellama.shell.accent.v1';

export const themeChoices = ['system', 'dark', 'light'] as const;
export const accentChoices = ['bone', 'iris', 'peony'] as const;
const darkPreference = '(prefers-color-scheme: dark)';
const preferences = new Map<string, string>();
const listeners = new Set<() => void>();

function readPreference(key: string): string | null {
  if (preferences.has(key)) return preferences.get(key)!;
  try {
    return localStorage.getItem(key);
  } catch {
    return null;
  }
}

export function validPreference<T extends string>(value: string | null, choices: readonly [T, ...T[]]): T {
  return choices.find((choice) => choice === value) ?? choices[0];
}

export const readTheme = () => validPreference(readPreference(themeKey), themeChoices);
export const readAccent = () => validPreference(readPreference(accentKey), accentChoices);

export function subscribeTheme(listener: () => void) {
  listeners.add(listener);
  return () => { listeners.delete(listener); };
}

function applyTheme() {
  const savedTheme = readTheme();
  const savedAccent = readAccent();
  const theme = savedTheme === 'light' || savedTheme === 'dark'
    ? savedTheme
    : matchMedia(darkPreference).matches ? 'dark' : 'light';

  document.documentElement.dataset.theme = theme;
  document.documentElement.dataset.accent = savedAccent;
  document.querySelector('meta[name="theme-color"]')?.setAttribute(
    'content',
    theme === 'dark' ? '#09090b' : '#f3f5fd',
  );
  listeners.forEach((listener) => listener());
}

export function installTheme(): void {
  applyTheme();
  matchMedia(darkPreference).addEventListener('change', applyTheme);
  window.addEventListener('storage', (event) => {
    if (event.key === themeKey || event.key === accentKey || event.key === null) applyTheme();
  });
}

export function setPreference(key: typeof themeKey | typeof accentKey, value: string): void {
  const next = key === themeKey ? validPreference(value, themeChoices) : validPreference(value, accentChoices);
  try {
    localStorage.setItem(key, next);
    preferences.delete(key);
  } catch {
    preferences.set(key, next);
  }
  applyTheme();
}

function cyclePreference(key: typeof themeKey | typeof accentKey, choices: readonly [string, ...string[]]): string {
  const current = choices.indexOf(validPreference(readPreference(key), choices));
  const next = choices[(current + 1) % choices.length]!;
  setPreference(key, next);
  return next;
}

export const cycleTheme = () => cyclePreference(themeKey, themeChoices);
export const cycleAccent = () => cyclePreference(accentKey, accentChoices);
