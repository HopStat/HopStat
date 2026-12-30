import { render, screen } from '@testing-library/react'
import { describe, expect, it } from 'vitest'
import { ReleaseNotesContent, ReleaseNotesPanel } from './release-notes'
import { formatReleaseVersion, stripReleaseTitleHeadings } from './release-notes-format'

describe('ReleaseNotesContent', () => {
  it('renders headings and bullet lists from markdown', () => {
    render(
      <ReleaseNotesContent markdown={'## Fixes\n- Standalone ping loopback\n- BGP peering select'} />,
    )
    expect(screen.getByRole('heading', { level: 3, name: 'Fixes' })).toBeTruthy()
    expect(screen.getByText('Standalone ping loopback')).toBeTruthy()
    expect(screen.getByText('BGP peering select')).toBeTruthy()
  })

  it('renders inline links', () => {
    render(<ReleaseNotesContent markdown="See [release notes](https://example.com/release)" />)
    const link = screen.getByRole('link', { name: 'release notes' })
    expect(link.getAttribute('href')).toBe('https://example.com/release')
  })

  it('renders horizontal rules between aggregated sections', () => {
    const { container } = render(<ReleaseNotesContent markdown={'## v2.1.64\n- one\n---\n## v2.1.65\n- two'} />)
    expect(container.querySelectorAll('hr').length).toBe(1)
  })

  it('strips duplicate HopStat version headings from markdown', () => {
    const raw = '# HopStat v2.1.66\n\nSummary line.\n\n## Fixes\n- one'
    expect(stripReleaseTitleHeadings(raw)).toBe('Summary line.\n\n## Fixes\n- one')
    const agg = '# HopStat v2.1.64\n\nA\n\n---\n\n# HopStat v2.1.65\n\nB'
    expect(stripReleaseTitleHeadings(agg)).toBe('A\n\n---\n\nB')
  })

  it('normalizes version labels with a v prefix', () => {
    expect(formatReleaseVersion('2.1.63')).toBe('v2.1.63')
    expect(formatReleaseVersion('v2.1.66')).toBe('v2.1.66')
  })

  it('renders per-version sections for aggregated release notes', () => {
    const markdown = [
      '# HopStat v2.1.64\n\nA\n\n---\n\n# HopStat v2.1.65\n\nB\n\n---\n\n# HopStat v2.1.66\n\n## Fixes\n- BGP fix',
    ].join('')
    render(
      <ReleaseNotesPanel
        markdown={markdown}
        releaseVersions={['v2.1.64', 'v2.1.65', 'v2.1.66']}
      />,
    )
    expect(screen.getByRole('heading', { level: 3, name: 'v2.1.64' })).toBeTruthy()
    expect(screen.getByRole('heading', { level: 3, name: 'v2.1.65' })).toBeTruthy()
    expect(screen.getByRole('heading', { level: 3, name: 'v2.1.66' })).toBeTruthy()
    expect(screen.getByText('BGP fix')).toBeTruthy()
  })
})

describe('release note edge cases', () => {
  it('renders every block type', () => {
    const { container } = render(<ReleaseNotesContent markdown={'# Top\r\n### Small\n* **bold** and **open\n\nPlain'} />)
    expect(screen.getByRole('heading', { level: 3, name: 'Top' })).toBeTruthy()
    expect(screen.getByRole('heading', { level: 4, name: 'Small' })).toBeTruthy()
    expect(container.querySelector('li')?.innerHTML).toBe('<strong>bold</strong> and **open')
    expect(container.querySelector('p')?.textContent).toBe('Plain')
  })

  it('leaves an unclosed bold marker as text', () => {
    const { container } = render(<ReleaseNotesContent markdown="**open" />)
    expect(container.textContent).toBe('**open')
  })

  it('shows notes that have only a title, or nothing', () => {
    const { container, rerender } = render(<ReleaseNotesPanel markdown="# HopStat v2.2.0" />)
    expect(container.textContent).toBe('HopStat v2.2.0')
    rerender(<ReleaseNotesPanel markdown="" />)
    expect(container.textContent).toBe('')
    expect(formatReleaseVersion(' v ')).toBe('')
  })

  it('keeps everything after a rule inside one release', () => {
    render(<ReleaseNotesPanel markdown={'# HopStat v2.2.0\n\nFirst\n\n---\n\nSecond'} releaseVersions={['2.2.0']} />)
    expect(screen.getByText('First')).toBeTruthy()
    expect(screen.getByText('Second')).toBeTruthy()
  })

  // The server lists every version but leaves out the ones without notes.
  it('does not put the wrong version over a section when one has no notes', () => {
    render(
      <ReleaseNotesPanel
        markdown={'# HopStat v2.1.65\n\nB\n\n---\n\n# HopStat v2.1.66\n\nC'}
        releaseVersions={['2.1.64', '2.1.65', '2.1.66']}
      />,
    )
    expect(screen.getAllByRole('heading').map(el => el.textContent)).toEqual(['HopStat v2.1.65', 'HopStat v2.1.66'])
  })
})
