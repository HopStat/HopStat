// Caches nothing: it exists only because some browsers still require a service worker before
// they offer installation, and a caching one would serve stale bundles after an update.
self.addEventListener('install', () => self.skipWaiting())
self.addEventListener('activate', event => event.waitUntil(self.clients.claim()))
self.addEventListener('fetch', () => {})
