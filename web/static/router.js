// Frontend routes are hash-based, so they never collide with the /api paths.
//   #/                          overview
//   #/applications              list (optional ?company=&role=&status=&after=&before=&page=)
//   #/applications/new          create
//   #/applications/{id}         detail
//   #/applications/{id}/edit    edit
//   #/stats                     stats

// A route may carry a query string (#/applications?status=offer&page=2); the list uses it
// so the back button restores the filters. The result always has a query object.
export function parseRoute(hash) {
  const [path, queryText = ''] = String(hash || '').replace(/^#/, '').split('?');
  const query = Object.fromEntries(new URLSearchParams(queryText));
  const segments = path.split('/').filter(Boolean);

  if (segments.length === 0) return { name: 'overview', query };
  if (segments.length === 1 && segments[0] === 'stats') return { name: 'stats', query };

  if (segments[0] === 'applications') {
    if (segments.length === 1) return { name: 'list', query };
    if (segments.length === 2 && segments[1] === 'new') return { name: 'new', query };

    const id = Number(segments[1]);
    if (Number.isInteger(id) && id > 0) {
      if (segments.length === 2) return { name: 'detail', id, query };
      if (segments.length === 3 && segments[2] === 'edit') return { name: 'edit', id, query };
    }
  }

  return { name: 'notfound', query };
}

// The nav highlights the section a route belongs to.
export function sectionOf(route) {
  if (route.name === 'overview') return 'overview';
  if (route.name === 'stats') return 'stats';
  if (route.name === 'notfound') return '';
  return 'applications';
}
