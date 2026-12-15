// Updating the installed app on request (Settings → About).
//
// A new deploy is fetched in the background, but its service worker waits
// until every Fuxi window is closed before it takes over. That keeps a
// review from reloading under the learner; this lets them skip the wait.

export type UpdateResult = 'reloading' | 'latest'

/** Waits until a new service worker has finished installing. */
function installed(sw: ServiceWorker): Promise<ServiceWorker | null> {
  return new Promise((resolve) => {
    const check = () => {
      if (sw.state === 'installed' || sw.state === 'activated') resolve(sw)
      else if (sw.state === 'redundant') resolve(null)
      else return
      sw.removeEventListener('statechange', check)
    }
    sw.addEventListener('statechange', check)
    check()
  })
}

/**
 * Checks the server for a newer build. If there is one, it takes over and the
 * page reloads ('reloading'); otherwise this build is current ('latest').
 * Without a service worker (development) it just reloads.
 */
export async function updateApp(): Promise<UpdateResult> {
  const reg = 'serviceWorker' in navigator ? await navigator.serviceWorker.getRegistration() : undefined
  if (!reg) {
    location.reload()
    return 'reloading'
  }
  await reg.update()
  const next = reg.waiting ?? (reg.installing ? await installed(reg.installing) : null)
  if (!next) return 'latest'
  navigator.serviceWorker.addEventListener('controllerchange', () => location.reload(), { once: true })
  next.postMessage({ type: 'SKIP_WAITING' })
  return 'reloading'
}
