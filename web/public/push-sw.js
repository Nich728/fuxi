// Daily reminder (SYSTEM_DESIGN §11.1, ADR-0022). Imported into the
// generated service worker (vite.config.ts, workbox.importScripts).
// The server sends {title, body, url, tag} as JSON.
self.addEventListener('push', (event) => {
  let m = {}
  try {
    m = event.data ? event.data.json() : {}
  } catch {
    m = { body: event.data ? event.data.text() : '' }
  }
  event.waitUntil(
    self.registration.showNotification(m.title || 'Fuxi', {
      body: m.body || 'Time to review.',
      tag: m.tag || 'fuxi-reminder',
      // The tag replaces yesterday's reminder; renotify still alerts for the new one.
      renotify: true,
      icon: '/icon-192.png',
      // Android draws the badge from its transparency only: a white glyph.
      badge: '/badge-96.png',
      lang: 'en',
      data: { url: m.url || '/' },
    }),
  )
})

// Tapping it focuses an open Fuxi window, or opens one, at the given page.
self.addEventListener('notificationclick', (event) => {
  event.notification.close()
  const url = new URL(event.notification.data?.url || '/', self.location.origin).href
  event.waitUntil(
    self.clients.matchAll({ type: 'window', includeUncontrolled: true }).then((windows) => {
      for (const w of windows) {
        if (new URL(w.url).origin === self.location.origin && 'focus' in w) {
          return w.focus().then((f) => (f && 'navigate' in f ? f.navigate(url) : f))
        }
      }
      return self.clients.openWindow(url)
    }),
  )
})

// The browser replaced the subscription (keys rotated): the next visit to
// Settings saves the new one; nothing to do here without a signed-in fetch.
