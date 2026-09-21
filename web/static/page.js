// Small helpers shared by the shell and the views for keyboard focus and the tab title.

export function focusHeading() {
  const heading = document.querySelector('main h1');
  if (!heading) return;
  heading.setAttribute('tabindex', '-1');
  heading.focus({ preventScroll: true });
}

export function setPageTitle(text) {
  document.title = `${text} · JobTrace`;
}
