import { afterEach, describe, expect, it, vi } from 'vitest'
import { act, fireEvent, screen, within } from '@testing-library/react'
import { QueryHeader } from './query-header'
import { AddressFamilyBadge } from './address-family-badge'
import { InstallAppButton } from './install-app-button'
import { LocaleSwitcher } from './locale-switcher'
import { useMyIP } from '@/hooks/use-my-ip'
import { VisitorBadge } from './visitor-badge'
import { initInstallPrompt } from '@/lib/install-prompt'
import i18n from '@/i18n/index'
import { jsonResponse, mockApi } from '@/test/mock-api'
import { renderApp } from '@/test/render'
import type { AddressFamily } from '@/types/domain'

const settle = () => act(async () => {})

describe('QueryHeader', () => {
  function setup(props: Partial<React.ComponentProps<typeof QueryHeader>> = {}) {
    mockApi({ 'GET /api/v1/myip': { data: { ip: '192.0.2.1' } } })
    const onHomeClick = vi.fn()
    const onTraceroute = vi.fn()
    const view = renderApp(<QueryHeader siteName="Example LG" onHomeClick={onHomeClick} onTraceroute={onTraceroute} {...props} />)
    return { ...view, onHomeClick, onTraceroute }
  }

  it('goes home from the logo, the name and the description', async () => {
    const { onHomeClick } = setup({ logoPath: '/logo.png', siteDescription: 'Diagnostics' })
    await settle()
    fireEvent.click(screen.getByRole('img', { name: 'Example LG' }))
    fireEvent.click(within(screen.getByRole('heading')).getByRole('button', { name: 'Example LG' }))
    fireEvent.click(screen.getByRole('button', { name: 'Diagnostics' }))
    expect(onHomeClick).toHaveBeenCalledTimes(3)
  })

  it('leaves out a blank logo and an empty description', async () => {
    const { container } = setup({ logoPath: '  ' })
    await settle()
    expect(screen.queryByRole('img', { name: 'Example LG' })).toBeNull()
    expect(container.querySelector('.query-header__subtitle')).toBeNull()
  })

  it('toggles the theme and swaps the icon', async () => {
    const { container } = setup()
    await settle()
    expect(container.querySelector('.lucide-moon')).toBeTruthy()
    fireEvent.click(container.querySelector('.query-header__theme')!)
    expect(container.querySelector('.lucide-sun')).toBeTruthy()
    expect(document.documentElement.classList.contains('dark')).toBe(true)
    fireEvent.click(container.querySelector('.query-header__theme')!)
    expect(document.documentElement.classList.contains('dark')).toBe(false)
  })

  it('traces to the visitor address, from controls assistive technology can reach', async () => {
    const { onTraceroute } = setup()
    // Both the desktop and the mobile copy; CSS shows one of them.
    const badges = await screen.findAllByRole('button', { name: '192.0.2.1' })
    expect(badges).toHaveLength(2)
    fireEvent.click(badges[0])
    expect(onTraceroute).toHaveBeenCalledWith('192.0.2.1')
    expect(screen.getAllByRole('combobox', { name: 'Language' })).toHaveLength(2)
  })
})

it('asks for the visitor address once for both layouts', async () => {
  const { calls } = mockApi({ 'GET /api/v1/myip': { data: { ip: '192.0.2.1' } } })
  renderApp(<QueryHeader siteName="LG" onHomeClick={() => {}} onTraceroute={() => {}} />)
  await settle()
  expect(screen.getAllByRole('button', { name: '192.0.2.1' })).toHaveLength(2)
  expect(calls).toHaveLength(1)
})

describe('VisitorBadge', () => {
  // The badge as the header feeds it.
  function Badge(props: { onTraceroute: (ip: string) => void; addressFamily?: AddressFamily }) {
    return <VisitorBadge info={useMyIP()} {...props} />
  }

  async function setup(data: unknown, addressFamily?: AddressFamily) {
    mockApi({ 'GET /api/v1/myip': data as object })
    const onTraceroute = vi.fn()
    const view = renderApp(<Badge onTraceroute={onTraceroute} addressFamily={addressFamily} />)
    await settle()
    return { ...view, onTraceroute }
  }

  it('shows the address with its network, city and country', async () => {
    const { container } = await setup({
      data: { ip: '192.0.2.1', asn_short: 'EXAMPLE', city: ' Sofia ', country: 'Bulgaria', country_code: 'bg' },
    })
    const button = screen.getByRole('button')
    expect(button.textContent).toBe('192.0.2.1EXAMPLE•Sofia')
    expect(button.title).toBe('192.0.2.1 • EXAMPLE • Sofia • Bulgaria')
    expect(container.querySelector('img')?.getAttribute('src')).toContain('/bg.png')
  })

  it('shows what is known when parts are missing', async () => {
    const network = await setup({ data: { ip: '192.0.2.1', asn_org: 'EXAMPLE' } })
    expect(screen.getByRole('button').textContent).toBe('192.0.2.1EXAMPLE')
    network.unmount()
    await setup({ data: { ip: '192.0.2.1', city: 'Sofia', country_code: 'bg' } })
    expect(screen.getByRole('button').textContent).toBe('192.0.2.1Sofia')
    expect(screen.getByRole('button').title).toBe('192.0.2.1 • Sofia • BG')
  })

  it('stays away when the address is unknown', async () => {
    const empty = await setup({ data: { ip: '' } })
    expect(empty.container.innerHTML).toBe('')
    const failed = await setup(jsonResponse({ error: 'x' }, 500))
    expect(failed.container.innerHTML).toBe('')
  })

  it('refuses the trace and says why when the node cannot reach the address', async () => {
    const { onTraceroute } = await setup({ data: { ip: '192.0.2.1' } }, 'ipv6')
    const button = screen.getByRole('button')
    fireEvent.click(button)
    expect(onTraceroute).not.toHaveBeenCalled()
    expect(button.getAttribute('aria-disabled')).toBe('true')
    expect(button.title).toContain('This node only supports IPv6 destinations.')
  })
})

describe('AddressFamilyBadge', () => {
  it('names a single-family node and says nothing about a dual-stack one', async () => {
    renderApp(<><AddressFamilyBadge node={{ address_family: 'ipv4' }} /><AddressFamilyBadge node={{ address_family: 'dual' }} /></>)
    await settle()
    expect(screen.getAllByText(/only/).map(el => el.textContent)).toEqual(['IPv4 only'])
  })
})

describe('LocaleSwitcher', () => {
  afterEach(async () => { await act(() => i18n.changeLanguage('en')) })

  it('switches the language from the header menu', async () => {
    renderApp(<LocaleSwitcher />)
    await settle()
    fireEvent.keyDown(screen.getByRole('combobox', { name: 'Language' }), { key: 'Enter' })
    expect(screen.getAllByRole('option').map(o => o.textContent)).toEqual(['EN', 'TR'])
    await act(async () => { fireEvent.keyDown(screen.getByRole('option', { name: 'TR' }), { key: 'Enter' }) })
    expect(document.documentElement.lang).toBe('tr')
    expect(screen.getByRole('combobox', { name: 'Dil' }).textContent).toBe('TR')
  })

  it('switches the language from the admin select', async () => {
    renderApp(<LocaleSwitcher variant="admin" />, { settings: { active_languages: 'en,de,fr' } })
    await settle()
    const select = screen.getByRole<HTMLSelectElement>('combobox', { name: 'Language' })
    expect([...select.options].map(o => o.text)).toEqual(['EN', 'DE', 'FR'])
    await act(async () => { fireEvent.change(select, { target: { value: 'de' } }) })
    expect(select.value).toBe('de')
    expect(document.documentElement.lang).toBe('de')
  })

  it('is absent when the site has one language', async () => {
    const { container } = renderApp(<LocaleSwitcher />, { settings: { active_languages: 'en' } })
    await settle()
    expect(container.innerHTML).toBe('')
  })
})

describe('InstallAppButton', () => {
  const button = () => screen.queryByRole('button', { name: 'Add to home screen' })

  it('is absent where the app cannot be installed', async () => {
    renderApp(<InstallAppButton />)
    await settle()
    expect(button()).toBeNull()
  })

  it('explains the steps on iOS, which has no install prompt', async () => {
    vi.spyOn(navigator, 'userAgent', 'get').mockReturnValue('iPhone')
    renderApp(<InstallAppButton />)
    await settle()
    fireEvent.click(button()!)
    expect(within(screen.getByRole('dialog')).getAllByRole('listitem')).toHaveLength(3)
    fireEvent.keyDown(screen.getByRole('dialog'), { key: 'Escape' })
    expect(screen.queryByRole('dialog')).toBeNull()
  })

  it('opens the browser prompt once and survives the browser refusing it', async () => {
    initInstallPrompt()
    renderApp(<InstallAppButton />)
    await settle()
    const prompt = vi.fn(() => Promise.reject(new Error('not allowed')))
    act(() => { window.dispatchEvent(Object.assign(new Event('beforeinstallprompt'), { prompt })) })
    await act(async () => { fireEvent.click(button()!) })
    expect(prompt).toHaveBeenCalledOnce()
    expect(button()).toBeNull()
  })
})
