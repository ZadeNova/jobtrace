import { parseRoute, sectionOf } from './router.js';
import * as format from './format.js';
import overview from './overview.js';
import list from './list.js';
import detail from './detail.js';
import appForm from './form.js';
import stats from './stats.js';
import { focusHeading, setPageTitle } from './page.js';

const THEME_KEY = 'jobtrace-theme';

const PAGE_TITLES = {
  overview: 'Overview',
  list: 'Applications',
  new: 'Add application',
  detail: 'Application',
  edit: 'Edit application',
  stats: 'Stats',
  notfound: 'Page not found',
};

function systemPrefersDark() {
  return window.matchMedia('(prefers-color-scheme: dark)').matches;
}

function effectiveTheme() {
  const set = document.documentElement.getAttribute('data-theme');
  if (set === 'light' || set === 'dark') return set;
  return systemPrefersDark() ? 'dark' : 'light';
}

// Registered before Alpine starts: this module script comes before the Alpine script in
// index.html, and both are deferred, so document order is preserved.
document.addEventListener('alpine:init', () => {
  Alpine.magic('fmt', () => format);
  Alpine.data('overview', overview);
  Alpine.data('list', list);
  Alpine.data('detail', detail);
  Alpine.data('appForm', appForm);
  Alpine.data('stats', stats);
  Alpine.data('shell', () => ({
    route: parseRoute(location.hash),
    theme: effectiveTheme(),

    init() {
      window.addEventListener('hashchange', () => this.navigate());
      window.matchMedia('(prefers-color-scheme: dark)').addEventListener('change', () => {
        this.theme = effectiveTheme();
      });
      setPageTitle(PAGE_TITLES[this.route.name]);
    },

    get section() {
      return sectionOf(this.route);
    },

    navigate() {
      this.route = parseRoute(location.hash);
      setPageTitle(PAGE_TITLES[this.route.name]);
      window.scrollTo(0, 0);
      // Move focus to the new page's heading so keyboard and screen-reader users keep
      // their place. Every view renders its h1 straight away, before its data arrives.
      this.$nextTick(() => focusHeading());
    },

    toggleTheme() {
      const next = this.theme === 'dark' ? 'light' : 'dark';
      const root = document.documentElement;
      root.classList.add('theme-transition');
      root.setAttribute('data-theme', next);
      try {
        localStorage.setItem(THEME_KEY, next);
      } catch {
        // Storage can be blocked; the choice then lasts for this page load only.
      }
      this.theme = next;
      setTimeout(() => root.classList.remove('theme-transition'), 250);
      window.dispatchEvent(new CustomEvent('themechange'));
    },
  }));
});
