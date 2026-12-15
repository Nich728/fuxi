import { screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, beforeEach, describe, expect, it, vi, type Mock } from 'vitest'
import { localReminder } from '../lib/push'
import { fakeApi, renderAt } from '../test/fakeApi'
import { SettingsScreen } from './Settings'

const KEY = 'BCVxsr7N_eNgVRqvHtD0zTZsEc6-VV-JvLexhqUzORcxaOzi6-AYWXvTBHm4bjyPjs7Vd8pZGH6SRpkNtoIAiw4'
const browserSub = {
  endpoint: 'https://push.example.com/abc',
  keys: { p256dh: 'p256dh-key', auth: 'auth-secret' },
}

let unsubscribe: Mock<() => Promise<boolean>>
let subscribe: Mock<(opts: unknown) => Promise<unknown>>

// A browser with push: Notification, a ready service worker and PushManager.
function stubPushBrowser(permission: NotificationPermission = 'default') {
  unsubscribe = vi.fn(async () => true)
  subscribe = vi.fn(async () => ({ toJSON: () => browserSub, unsubscribe }))
  let current: unknown = null
  const pushManager = {
    getSubscription: vi.fn(async () => current),
    subscribe: vi.fn(async (opts: unknown) => (current = await subscribe(opts))),
  }
  const reg = { pushManager }
  vi.stubGlobal('Notification', { permission, requestPermission: vi.fn(async () => 'granted') })
  vi.stubGlobal('PushManager', function PushManager() {})
  Object.defineProperty(navigator, 'serviceWorker', {
    configurable: true,
    value: { ready: Promise.resolve(reg), getRegistration: async () => reg },
  })
}

beforeEach(() => localStorage.clear())
afterEach(() => {
  vi.unstubAllGlobals()
  // @ts-expect-error: removing the stub so the next test starts without push
  delete navigator.serviceWorker
})

describe('Daily reminder (PRD R12)', () => {
  it('turns on with the server key, sends a test and turns off', async () => {
    stubPushBrowser()
    const { calls } = fakeApi({
      'GET /push/key': () => ({ public_key: KEY }),
      'PUT /push/subscriptions/:id': (c) => ({ id: c.path.split('/').pop(), ...(c.body as object) }),
      'POST /push/subscriptions/:id/test': () => new Response(null, { status: 204 }),
      'DELETE /push/subscriptions/:id': () => new Response(null, { status: 204 }),
    })
    const user = userEvent.setup()
    renderAt('/settings', <SettingsScreen />)

    expect(screen.getByText('On this device, when cards are due')).toBeInTheDocument()
    await user.click(screen.getByRole('switch', { name: 'Remind me to review' }))

    await screen.findByText('Reminders are on')
    expect(subscribe).toHaveBeenCalledWith(expect.objectContaining({ userVisibleOnly: true }))
    const save = calls.find((c) => c.method === 'PUT')!
    expect(save.body).toEqual({ endpoint: browserSub.endpoint, keys: browserSub.keys, remind_at: '20:00' })
    const id = save.path.split('/').pop()!
    expect(id).toMatch(/^[0-9a-f-]{36}$/)
    expect(localReminder()).toEqual({ id, remindAt: '20:00' })
    expect(screen.getByLabelText('Time')).toHaveValue('20:00')

    await user.click(screen.getByRole('button', { name: 'Send a test' }))
    await waitFor(() => expect(calls.some((c) => c.method === 'POST' && c.path === `/push/subscriptions/${id}/test`)).toBe(true))

    await user.click(screen.getByRole('switch', { name: 'Remind me to review' }))
    await waitFor(() => expect(localReminder()).toBeNull())
    expect(calls.some((c) => c.method === 'DELETE' && c.path === `/push/subscriptions/${id}`)).toBe(true)
    expect(unsubscribe).toHaveBeenCalled()
    expect(screen.queryByLabelText('Time')).not.toBeInTheDocument()
  })

  it('shows the reminder this device already has, as the server knows it', async () => {
    stubPushBrowser('granted')
    localStorage.setItem('fuxi.reminder', JSON.stringify({ id: 'r1', remindAt: '20:00' }))
    fakeApi({ 'GET /push/subscriptions/:id': () => ({ id: 'r1', remind_at: '07:30', last_sent_at: null, created_at: '' }) })
    renderAt('/settings', <SettingsScreen />)
    await waitFor(() => expect(screen.getByLabelText('Time')).toHaveValue('07:30'))
    expect(screen.getByRole('switch', { name: 'Remind me to review' })).toBeChecked()
  })

  it('forgets a reminder the server dropped', async () => {
    stubPushBrowser('granted')
    localStorage.setItem('fuxi.reminder', JSON.stringify({ id: 'gone', remindAt: '20:00' }))
    fakeApi({})
    renderAt('/settings', <SettingsScreen />)
    await waitFor(() => expect(screen.getByRole('switch', { name: 'Remind me to review' })).not.toBeChecked())
    expect(localReminder()).toBeNull()
  })

  it('asks iPhone users to add Fuxi to the Home Screen first', () => {
    vi.stubGlobal('navigator', { ...navigator, userAgent: 'Mozilla/5.0 (iPhone; CPU iPhone OS 18_0 like Mac OS X)' })
    fakeApi({})
    renderAt('/settings', <SettingsScreen />)
    expect(screen.getByText(/add Fuxi to your Home Screen first/)).toBeInTheDocument()
    expect(screen.getByRole('switch', { name: 'Remind me to review' })).toBeDisabled()
  })
})

describe('Update button', () => {
  // A registered service worker; update() may find a new build waiting.
  function stubRegistration(found: 'new' | 'none' | 'offline') {
    const postMessage = vi.fn()
    const listeners: Record<string, () => void> = {}
    const reg = {
      waiting: null as null | { postMessage: typeof postMessage },
      installing: null,
      update: vi.fn(async () => {
        if (found === 'offline') throw new TypeError('Failed to fetch')
        if (found === 'new') reg.waiting = { postMessage }
      }),
    }
    Object.defineProperty(navigator, 'serviceWorker', {
      configurable: true,
      value: {
        getRegistration: async () => reg,
        addEventListener: (type: string, fn: () => void) => (listeners[type] = fn),
      },
    })
    return { reg, postMessage, listeners }
  }

  it('hands over to a newer build waiting on the server', async () => {
    const { reg, postMessage, listeners } = stubRegistration('new')
    fakeApi({})
    const user = userEvent.setup()
    renderAt('/settings', <SettingsScreen />)

    await user.click(screen.getByRole('button', { name: 'Update' }))
    await waitFor(() => expect(postMessage).toHaveBeenCalledWith({ type: 'SKIP_WAITING' }))
    expect(reg.update).toHaveBeenCalled()
    // The page reloads once the new build controls it.
    expect(listeners.controllerchange).toBeTypeOf('function')
    expect(screen.getByRole('button', { name: 'Checking' })).toBeDisabled()
  })

  it('says so when this is already the latest build', async () => {
    stubRegistration('none')
    fakeApi({})
    const user = userEvent.setup()
    renderAt('/settings', <SettingsScreen />)

    await user.click(screen.getByRole('button', { name: 'Update' }))
    await screen.findByText('You have the latest version')
    expect(screen.getByRole('button', { name: 'Update' })).toBeEnabled()
  })

  it('explains when the check fails offline', async () => {
    stubRegistration('offline')
    fakeApi({})
    const user = userEvent.setup()
    renderAt('/settings', <SettingsScreen />)

    await user.click(screen.getByRole('button', { name: 'Update' }))
    await screen.findByText("Couldn't check for updates. Are you online?")
  })
})
