// Small helpers shared by the shell and the views: keyboard focus, the tab title, and noticing
// that the user has come back to the page.

export function focusHeading() {
  const heading = document.querySelector('main h1');
  if (!heading) return;
  heading.setAttribute('tabindex', '-1');
  heading.focus({ preventScroll: true });
}

export function setPageTitle(text) {
  document.title = `${text} · JobTrace`;
}

// Calls callback when the user comes back to the page, and returns a function that stops it.
// Both events are needed: switching tabs changes the visibility, while coming back from another
// window that did not cover this one only changes the focus.
export function onReturn(callback) {
  const handler = () => {
    if (document.visibilityState === 'visible') callback();
  };
  document.addEventListener('visibilitychange', handler);
  window.addEventListener('focus', handler);
  return () => {
    document.removeEventListener('visibilitychange', handler);
    window.removeEventListener('focus', handler);
  };
}
