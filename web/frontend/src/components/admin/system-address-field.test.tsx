import { fireEvent, screen } from '@testing-library/react'
import { useState, type ComponentProps } from 'react'
import { describe, expect, it, vi } from 'vitest'
import { SystemAddressField } from './system-address-field'
import { choose, tr, type } from '@/test/admin-form'
import { renderApp } from '@/test/render'

type Props = ComponentProps<typeof SystemAddressField>
const options = [{ ip: '10.0.0.2', interface: 'eth0' }, { ip: 'fe80::1', link_local: true }]
const onChange = vi.fn()

function Harness({ value: initial, options: first, later, family }: Partial<Props> & { later?: Props['options'] }) {
  const [value, setValue] = useState(initial ?? '')
  const [current, setCurrent] = useState(first ?? options)
  return (
    <>
      <button data-testid="refresh" onClick={() => setCurrent(later ?? [...current])} />
      <SystemAddressField value={value} options={current} family={family} onChange={v => { onChange(v); setValue(v) }} />
    </>
  )
}
const setup = (props: ComponentProps<typeof Harness> = {}) => { onChange.mockReset(); renderApp(<Harness {...props} />) }
const button = (key: Parameters<typeof tr>[0]) => screen.getByRole('button', { name: tr(key) })

describe('SystemAddressField', () => {
  it('picks a system address', () => {
    setup()
    expect(screen.getByRole('combobox').textContent).toBe(tr('admin.bgp_select_peering_ip'))
    choose(screen.getByRole('combobox'), `fe80::1 (${tr('admin.bgp_link_local')})`)
    expect(onChange).toHaveBeenCalledWith('fe80::1')
    choose(screen.getByRole('combobox'), '10.0.0.2 · eth0')
    expect(screen.getByRole('combobox').textContent).toBe('10.0.0.2 · eth0')
  })

  it('stays in manual mode while typing, clearing and refreshing', () => {
    setup()
    choose(screen.getByRole('combobox'), tr('admin.bgp_enter_manually'))
    const input = screen.getByPlaceholderText(tr('admin.bgp_manual_ipv4_placeholder'))
    type(input, '192.0.2.1')
    type(input, '')
    fireEvent.click(screen.getByTestId('refresh'))
    expect(screen.getByRole('textbox')).toBeTruthy()
    expect(onChange.mock.calls).toEqual([['192.0.2.1'], ['']])
  })

  it('drops an unknown address when going back to the list, and keeps a known one', () => {
    setup({ value: '192.0.2.1' })
    fireEvent.click(button('admin.bgp_pick_system_address'))
    expect(onChange).toHaveBeenLastCalledWith('')
    choose(screen.getByRole('combobox'), tr('admin.bgp_enter_manually'))
    type(screen.getByRole('textbox'), '10.0.0.2')
    onChange.mockReset()
    fireEvent.click(button('admin.bgp_pick_system_address'))
    expect(onChange).not.toHaveBeenCalled()
    expect(screen.getByRole('combobox').textContent).toBe('10.0.0.2 · eth0')
  })

  it('shows the address as text when a refresh no longer lists it', () => {
    setup({ value: '10.0.0.2', later: [] })
    expect(screen.queryByRole('textbox')).toBeNull()
    fireEvent.click(screen.getByTestId('refresh'))
    expect(screen.getByRole('textbox')).toHaveProperty('value', '10.0.0.2')
    expect(screen.queryByRole('button', { name: tr('admin.bgp_pick_system_address') })).toBeNull()
  })

  it.each([
    ['ipv4', 'admin.bgp_no_system_ipv4', 'admin.bgp_manual_ipv4_placeholder'],
    ['ipv6', 'admin.bgp_no_system_ipv6', 'admin.bgp_manual_ipv6_placeholder'],
  ] as const)('offers manual entry when the host has no %s address', (family, hint, placeholder) => {
    setup({ options: [], family })
    expect(screen.getByRole('combobox')).toHaveProperty('disabled', true)
    expect(screen.getByText(tr(hint))).toBeTruthy()
    fireEvent.click(button('admin.bgp_enter_manually'))
    expect(screen.getByPlaceholderText(tr(placeholder))).toBeTruthy()
  })
})
