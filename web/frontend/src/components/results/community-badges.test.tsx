import { fireEvent, render, screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import type { CommunityRule } from '@/types/domain'
import { CommunityTag, RouteCommunities } from './community-badges'

function rule(community: string, message_i18n = '', severity: CommunityRule['severity'] = 'info'): CommunityRule {
  return { id: 1, community, severity, message_i18n, scope: 'global', node_id: null, active: true, created_at: '', updated_at: '' }
}

describe('CommunityTag', () => {
  it('explains the community on hover, above the badge', () => {
    vi.spyOn(Element.prototype, 'getBoundingClientRect').mockReturnValue(new DOMRect(100, 50, 40, 20))
    render(<CommunityTag rule={rule('65000:666', ' Blackhole ', 'alert')} />)
    const badge = screen.getByText('65000:666')
    expect(badge.className).toContain('destructive')
    // The styled tooltip carries the message; a title would show it a second time.
    expect(badge.title).toBe('')
    expect(badge.tabIndex).toBe(0)

    fireEvent.mouseEnter(badge.parentElement!)
    const tip = screen.getByRole('tooltip')
    expect(tip.textContent).toBe('Blackhole')
    expect([tip.style.left, tip.style.top]).toEqual(['120px', '42px'])

    fireEvent.mouseLeave(badge.parentElement!)
    expect(screen.queryByRole('tooltip')).toBeNull()
  })

  it('has no tooltip for a rule without a message', () => {
    render(<CommunityTag rule={rule('65000:1', '  ')} />)
    const badge = screen.getByText('65000:1')
    fireEvent.mouseEnter(badge.parentElement!)
    expect(screen.queryByRole('tooltip')).toBeNull()
    expect(badge.title).toBe('65000:1')
  })
})

describe('RouteCommunities', () => {
  const labels = (container: HTMLElement) =>
    [...container.querySelectorAll('.font-mono')].map(el => el.textContent)

  it('lists each community once, dressing the ones a rule matches', () => {
    const { container } = render(
      <RouteCommunities
        communities={['65000:1', 'RT:65000:2', '65000:1', ' ']}
        rules={[rule('rt:65000:2', 'Customer', 'success'), rule('65000:9', 'Matched only'), rule('')]}
      />,
    )
    expect(labels(container)).toEqual(['65000:1', 'rt:65000:2', '65000:9'])
    expect(screen.getByText('rt:65000:2').className).toContain('success')
    expect(screen.getByText('65000:1').title).toBe('65000:1')
  })

  it('renders nothing without communities', () => {
    const { container } = render(<RouteCommunities communities={[]} rules={[]} />)
    expect(container.innerHTML).toBe('')
  })
})
