import { useState } from 'react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { fireEvent, screen } from '@testing-library/react'
import { QueryTargetSuggestions } from './query-target-suggestions'
import type { RankedQueryHistoryRecord } from '@/lib/query-history-search'
import { renderApp } from '@/test/render'

function entry(target: string, extra: Partial<RankedQueryHistoryRecord> = {}): RankedQueryHistoryRecord {
  return { key: target, target, command: 'ping', nodeId: 1, nodeName: 'Istanbul', usedAt: 1, score: 1, ...extra }
}

function setup(props: Partial<React.ComponentProps<typeof QueryTargetSuggestions>> = {}, rect: Partial<DOMRect> = {}) {
  const anchor = document.createElement('div')
  const box = { top: 100, bottom: 140, left: 20, width: 300, ...rect } as DOMRect
  anchor.getBoundingClientRect = () => box
  const onSelect = vi.fn()
  const onDelete = vi.fn()
  const view = renderApp(
    <QueryTargetSuggestions
      open
      query=""
      suggestions={[entry('8.8.8.8'), entry('1.1.1.1')]}
      activeIndex={-1}
      keyboardNavActive={false}
      anchorRef={{ current: anchor }}
      onSelect={onSelect}
      onDelete={onDelete}
      {...props}
    />,
  )
  return { ...view, anchor, box, onSelect, onDelete }
}

const panel = () => document.getElementById('query-target-suggestions')

describe('QueryTargetSuggestions', () => {
  afterEach(() => { window.innerHeight = 768 })

  it.each([
    ['closed', { open: false }],
    ['empty', { suggestions: [] }],
    ['without an anchor', { anchorRef: { current: null } }],
  ])('renders nothing when %s', (_, props) => {
    setup(props)
    expect(panel()).toBeNull()
  })

  it('names the command and node, and marks the matching part', () => {
    setup({
      query: '8.8',
      suggestions: [entry('x8.8.4.4'), entry('9.9.9.9', { command: 'mtr', nodeName: '' })],
    })
    const [first, second] = screen.getAllByRole('option')
    expect(first.textContent).toBe('x8.8.4.4Ping · Istanbul')
    expect(first.querySelector('strong')?.textContent).toBe('8.8')
    expect(second.textContent).toBe('9.9.9.9mtr')
    expect(second.querySelector('strong')).toBeNull()
  })

  it('selects and removes on a primary press only, keeping the field focused', () => {
    const { onSelect, onDelete } = setup()
    const option = screen.getAllByRole('option')[1]
    const remove = screen.getAllByRole('button', { name: 'Remove from history' })[1]
    expect(fireEvent.mouseDown(option, { button: 2 })).toBe(false)
    expect(fireEvent.mouseDown(remove, { button: 2 })).toBe(false)
    expect(onSelect).not.toHaveBeenCalled()
    expect(onDelete).not.toHaveBeenCalled()

    fireEvent.mouseDown(option)
    expect(onSelect).toHaveBeenCalledWith(expect.objectContaining({ target: '1.1.1.1' }))
    fireEvent.mouseDown(remove)
    expect(onDelete).toHaveBeenCalledWith('1.1.1.1')
    expect(onSelect).toHaveBeenCalledOnce()
  })

  it('scrolls the entry reached by keyboard into view and marks it selected', () => {
    const scrolled: Element[] = []
    vi.spyOn(Element.prototype, 'scrollIntoView').mockImplementation(function (this: Element) { scrolled.push(this) })
    function Host() {
      const [active, setActive] = useState(-1)
      const [anchor] = useState(() => document.createElement('div'))
      return (
        <>
          <button onClick={() => setActive(1)}>down</button>
          <QueryTargetSuggestions
            open
            query=""
            suggestions={[entry('8.8.8.8'), entry('1.1.1.1')]}
            activeIndex={active}
            keyboardNavActive={active >= 0}
            anchorRef={{ current: anchor }}
            onSelect={() => {}}
            onDelete={() => {}}
          />
        </>
      )
    }
    renderApp(<Host />)
    expect(scrolled).toEqual([])
    fireEvent.click(screen.getByText('down'))
    const options = screen.getAllByRole('option')
    expect(options.map(o => o.getAttribute('aria-selected'))).toEqual(['false', 'true'])
    expect(scrolled).toEqual([options[1]])
  })

  it('does not scroll while no entry is active', () => {
    const scroll = vi.spyOn(Element.prototype, 'scrollIntoView')
    setup({ activeIndex: -1, keyboardNavActive: true })
    expect(scroll).not.toHaveBeenCalled()
  })

  it('sits below the field and follows it', () => {
    const { box } = setup()
    expect(panel()!.style).toMatchObject({ top: '146px', left: '20px', width: '300px', transform: '' })
    expect(screen.getByRole('listbox').style.maxHeight).toBe('256px')
    Object.assign(box, { bottom: 240, left: 5 })
    fireEvent(window, new Event('resize'))
    expect(panel()!.style).toMatchObject({ top: '246px', left: '5px' })
  })

  it('opens upwards when there is no room below, never shorter than 120px', () => {
    window.innerHeight = 300
    setup({}, { top: 250, bottom: 290 })
    expect(panel()!.style).toMatchObject({ top: '244px', transform: 'translateY(-100%)' })
    expect(screen.getByRole('listbox').style.maxHeight).toBe('236px')
  })

  it('stays below, at the minimum height, when neither side has room', () => {
    window.innerHeight = 100
    setup({}, { top: 30, bottom: 60 })
    expect(panel()!.style.top).toBe('66px')
    expect(screen.getByRole('listbox').style.maxHeight).toBe('120px')
  })

  it('keeps clear of an on-screen keyboard, and stops listening when it goes', () => {
    const viewport = Object.assign(new EventTarget(), { offsetTop: 0, height: 768 })
    vi.stubGlobal('visualViewport', viewport)
    const { anchor, unmount } = setup({}, { top: 300, bottom: 340 })
    expect(panel()!.style.transform).toBe('')
    viewport.height = 380
    fireEvent(viewport as unknown as Window, new Event('resize'))
    expect(panel()!.style.transform).toBe('translateY(-100%)')
    unmount()
    const measure = vi.spyOn(anchor, 'getBoundingClientRect')
    viewport.dispatchEvent(new Event('scroll'))
    window.dispatchEvent(new Event('resize'))
    expect(measure).not.toHaveBeenCalled()
    expect(panel()).toBeNull()
  })
})
