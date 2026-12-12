// The daily reminder on this device (SYSTEM_DESIGN §11.1, ADR-0022).
// The subscription id and time are kept per device, like the theme.

import { api } from '../api/client'
import { uuidv7 } from '../api/ids'

const KEY = 'fuxi.reminder'

export interface LocalReminder {
  id: string
  remindAt: string // HH:MM
}

export const DEFAULT_TIME = '20:00'

/**
 * Whether this browser can get reminders: 'ok'; 'install' on an iPhone or
 * iPad that has push only once Fuxi is on the Home Screen; 'denied' when
 * notifications were blocked; 'unsupported' otherwise.
 */
export type PushSupport = 'ok' | 'install' | 'denied' | 'unsupported'

export function pushSupport(): PushSupport {
  const hasPush = 'serviceWorker' in navigator && 'PushManager' in window && 'Notification' in window
  if (!hasPush) {
    const ios = /iPhone|iPad|iPod/.test(navigator.userAgent) || (navigator.maxTouchPoints > 1 && /Mac/.test(navigator.userAgent))
    const standalone = typeof matchMedia === 'function' && matchMedia('(display-mode: standalone)').matches
    return ios && !standalone ? 'install' : 'unsupported'
  }
  return Notification.permission === 'denied' ? 'denied' : 'ok'
}

export function localReminder(): LocalReminder | null {
  try {
    const v = JSON.parse(localStorage.getItem(KEY) ?? 'null') as LocalReminder | null
    return v && typeof v.id === 'string' && typeof v.remindAt === 'string' ? v : null
  } catch {
    return null
  }
}

function keep(r: LocalReminder | null) {
  try {
    if (r) localStorage.setItem(KEY, JSON.stringify(r))
    else localStorage.removeItem(KEY)
  } catch {
    // private mode: the reminder still works until the page is closed
  }
}

/** The VAPID key as the bytes PushManager wants. */
export function keyBytes(base64url: string): Uint8Array<ArrayBuffer> {
  const b64 = (base64url + '='.repeat((4 - (base64url.length % 4)) % 4)).replace(/-/g, '+').replace(/_/g, '/')
  const raw = atob(b64)
  const out = new Uint8Array(new ArrayBuffer(raw.length))
  for (let i = 0; i < raw.length; i++) out[i] = raw.charCodeAt(i)
  return out
}

/**
 * Turns the reminder on, or changes its time. Must run from a tap: iOS asks
 * for permission only then. Throws with a message for the user.
 */
export async function enableReminder(remindAt: string): Promise<LocalReminder> {
  const permission = await Notification.requestPermission()
  if (permission !== 'granted') {
    throw new Error('Notifications are blocked for Fuxi. Allow them in your browser or phone settings.')
  }
  const key = await api.pushKey()
  const reg = await navigator.serviceWorker.ready
  const sub =
    (await reg.pushManager.getSubscription()) ??
    (await reg.pushManager.subscribe({ userVisibleOnly: true, applicationServerKey: keyBytes(key) }))
  const id = localReminder()?.id ?? uuidv7()
  await api.savePushSubscription(id, sub.toJSON(), remindAt)
  const r = { id, remindAt }
  keep(r)
  return r
}

/** Turns the reminder off on this device. */
export async function disableReminder(): Promise<void> {
  const r = localReminder()
  if (r) {
    try {
      await api.deletePushSubscription(r.id)
    } catch (e) {
      // Already gone on the server is fine.
      if ((e as { status?: number }).status !== 404) throw e
    }
  }
  try {
    const reg = await navigator.serviceWorker.getRegistration()
    await (await reg?.pushManager.getSubscription())?.unsubscribe()
  } catch {
    // nothing to unsubscribe
  }
  keep(null)
}

/** Checks the server still has this device's reminder (it drops ones the browser revoked). */
export async function checkReminder(): Promise<LocalReminder | null> {
  const r = localReminder()
  if (!r) return null
  try {
    const s = await api.pushSubscription(r.id)
    const synced = { id: r.id, remindAt: s.remind_at }
    keep(synced)
    return synced
  } catch (e) {
    if ((e as { status?: number }).status === 404) {
      keep(null)
      return null
    }
    return r // offline: trust what this device knows
  }
}
