/* apply the saved / system colour scheme before first paint (no inline script) */
(() => {
  try {
    const saved = localStorage.getItem('mtun.theme');
    let theme = saved === 'light' || saved === 'dark' ? saved : '';
    if (!theme) {
      theme = window.matchMedia && window.matchMedia('(prefers-color-scheme: light)').matches ? 'light' : 'dark';
    }
    document.documentElement.dataset.theme = theme;
  } catch (e) {
    document.documentElement.dataset.theme = 'dark';
  }
})();
