// Theme: follows the system unless the user picked dark or light.

const KEY = 'matrixclaw.theme';
const ORDER = ['auto', 'dark', 'light'];
let chosen = null;

export function currentTheme() {
  if (chosen) return chosen;
  try {
    const value = localStorage.getItem(KEY);
    return ORDER.includes(value) ? value : 'auto';
  } catch {
    return 'auto';
  }
}

export function applyTheme(theme = currentTheme()) {
  if (theme === 'auto') delete document.documentElement.dataset.theme;
  else document.documentElement.dataset.theme = theme;
}

export function cycleTheme() {
  const next = ORDER[(ORDER.indexOf(currentTheme()) + 1) % ORDER.length];
  chosen = next;
  try {
    localStorage.setItem(KEY, next);
  } catch {
    // Without storage the choice lasts until the page reloads.
  }
  applyTheme(next);
  return next;
}
