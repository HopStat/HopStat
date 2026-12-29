import { createRef } from 'react'
import { fireEvent, render, screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import { renderApp } from '@/test/render'
import { Badge } from './badge'
import { Button } from './button'
import { Card, CardContent, CardDescription, CardFooter, CardHeader, CardTitle } from './card'
import { Collapsible, CollapsibleContent, CollapsibleTrigger } from './collapsible'
import { CountryFlag } from './country-flag'
import { Dialog, DialogClose, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle, DialogTrigger } from './dialog'
import { Input } from './input'
import { Label } from './label'
import { PageHeader } from './page-header'
import { Select, SelectContent, SelectGroup, SelectItem, SelectTrigger, SelectValue } from './select'
import { Separator } from './separator'
import { Skeleton } from './skeleton'
import { Switch } from './switch'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from './table'

describe('Button', () => {
  it('is a button that lets a caller override its classes', () => {
    const onClick = vi.fn()
    render(<Button variant="outline" size="sm" className="px-9" onClick={onClick}>Save</Button>)
    const button = screen.getByRole('button', { name: 'Save' })
    fireEvent.click(button)
    expect(onClick).toHaveBeenCalledTimes(1)
    expect(button.className).toContain('px-9')
    expect(button.className).not.toContain('px-3')
  })

  it('lends its styling to the child element', () => {
    render(<Button asChild><a href="/docs">Docs</a></Button>)
    expect(screen.queryByRole('button')).toBeNull()
    expect(screen.getByRole('link', { name: 'Docs' }).className).toContain('bg-brand')
  })
})

describe('Badge', () => {
  it('uses the default look unless given a variant', () => {
    render(<><Badge>plain</Badge><Badge variant="warning">careful</Badge></>)
    expect(screen.getByText('plain').className).toContain('bg-brand')
    expect(screen.getByText('careful').className).toContain('bg-warning-surface')
  })
})

describe('Card', () => {
  it('lays out every part and forwards refs', () => {
    const ref = createRef<HTMLDivElement>()
    render(
      <Card ref={ref} className="extra">
        <CardHeader><CardTitle>Title</CardTitle><CardDescription>About</CardDescription></CardHeader>
        <CardContent>Body</CardContent>
        <CardFooter>Foot</CardFooter>
      </Card>,
    )
    expect(ref.current?.className).toContain('extra')
    expect(ref.current?.textContent).toBe('TitleAboutBodyFoot')
    expect(screen.getByRole('heading', { name: 'Title' })).toBeTruthy()
  })
})

describe('Collapsible', () => {
  it('reveals its content on demand', () => {
    render(<Collapsible><CollapsibleTrigger>More</CollapsibleTrigger><CollapsibleContent>Details</CollapsibleContent></Collapsible>)
    expect(screen.queryByText('Details')).toBeNull()
    fireEvent.click(screen.getByText('More'))
    expect(screen.getByText('Details')).toBeTruthy()
  })
})

describe('CountryFlag', () => {
  it('requests the flag for a code in any case', () => {
    const { container } = render(<CountryFlag code=" TR " />)
    const img = container.querySelector('img')!
    expect(img.getAttribute('src')).toBe('https://flagcdn.com/16x12/tr.png')
    expect(img.getAttribute('srcset')).toBe('https://flagcdn.com/32x24/tr.png 2x')
    expect([img.width, img.height]).toEqual([16, 12])
  })

  it('takes a custom size', () => {
    const { container } = render(<CountryFlag code="de" width={32} height={24} />)
    expect([container.querySelector('img')!.width, container.querySelector('img')!.height]).toEqual([32, 24])
  })

  it.each(['', 'T', 'TUR', '../'])('renders nothing for %j', code => {
    const { container } = render(<CountryFlag code={code} />)
    expect(container.innerHTML).toBe('')
  })
})

describe('Dialog', () => {
  const dialog = (
    <Dialog>
      <DialogTrigger>Open</DialogTrigger>
      <DialogContent>
        <DialogHeader><DialogTitle>Delete node</DialogTitle><DialogDescription>This is final.</DialogDescription></DialogHeader>
        <DialogFooter><DialogClose>Cancel</DialogClose></DialogFooter>
      </DialogContent>
    </Dialog>
  )

  it('opens with its title and description announced, and closes from the footer', () => {
    renderApp(dialog)
    expect(screen.queryByRole('dialog')).toBeNull()
    fireEvent.click(screen.getByText('Open'))
    const box = screen.getByRole('dialog', { name: 'Delete node' })
    expect(document.getElementById(box.getAttribute('aria-describedby')!)?.textContent).toBe('This is final.')
    fireEvent.click(screen.getByText('Cancel'))
    expect(screen.queryByRole('dialog')).toBeNull()
  })

  it('closes from the corner button and with Escape', () => {
    renderApp(dialog)
    fireEvent.click(screen.getByText('Open'))
    fireEvent.click(screen.getByRole('button', { name: 'Close' }))
    expect(screen.queryByRole('dialog')).toBeNull()

    fireEvent.click(screen.getByText('Open'))
    fireEvent.keyDown(screen.getByRole('dialog'), { key: 'Escape' })
    expect(screen.queryByRole('dialog')).toBeNull()
  })
})

describe('Input and Label', () => {
  it('associates the label and reports typing', () => {
    const onChange = vi.fn()
    const ref = createRef<HTMLInputElement>()
    render(<><Label htmlFor="host">Host</Label><Input id="host" type="email" ref={ref} onChange={onChange} /></>)
    const input = screen.getByLabelText<HTMLInputElement>('Host')
    expect(input).toBe(ref.current)
    expect(input.type).toBe('email')
    fireEvent.change(input, { target: { value: 'a@b.c' } })
    expect(onChange).toHaveBeenCalledTimes(1)
  })
})

describe('PageHeader', () => {
  it('shows only the title by default', () => {
    const { container } = render(<PageHeader title="Nodes" />)
    expect(container.textContent).toBe('Nodes')
    expect(container.querySelector('.admin-page-header__actions')).toBeNull()
  })

  it('shows the optional parts when given', () => {
    const { container } = render(<PageHeader title="Nodes" eyebrow="Admin" description="All nodes"><button>Add</button></PageHeader>)
    expect(container.textContent).toBe('AdminNodesAll nodesAdd')
    expect(screen.getByRole('heading', { level: 1 }).textContent).toBe('Nodes')
  })
})

describe('Select', () => {
  it.each(['popper', 'item-aligned'] as const)('picks an option (%s)', position => {
    const onValueChange = vi.fn()
    render(
      <Select defaultValue="a" onValueChange={onValueChange}>
        <SelectTrigger aria-label="Node"><SelectValue /></SelectTrigger>
        <SelectContent position={position}>
          <SelectGroup><SelectItem value="a">Bursa</SelectItem><SelectItem value="b">Sofia</SelectItem></SelectGroup>
        </SelectContent>
      </Select>,
    )
    const trigger = screen.getByRole('combobox', { name: 'Node' })
    expect(trigger.textContent).toBe('Bursa')
    fireEvent.keyDown(trigger, { key: 'ArrowDown' })
    expect(screen.getByRole('option', { name: 'Bursa' }).getAttribute('aria-selected')).not.toBeNull()
    fireEvent.keyDown(screen.getByRole('option', { name: 'Sofia' }), { key: 'Enter' })
    expect(onValueChange).toHaveBeenCalledWith('b')
    expect(trigger.textContent).toBe('Sofia')
  })

  it('uses the popper layout unless told otherwise', () => {
    render(
      <Select defaultOpen defaultValue="a">
        <SelectTrigger><SelectValue /></SelectTrigger>
        <SelectContent><SelectItem value="a">Bursa</SelectItem></SelectContent>
      </Select>,
    )
    expect(screen.getByRole('listbox').className).toContain('data-[side=bottom]:translate-y-1')
  })
})

describe('Separator', () => {
  it('is decorative and horizontal unless told otherwise', () => {
    const { container, rerender } = render(<Separator />)
    const line = container.firstElementChild!
    expect(line.getAttribute('role')).toBe('none')
    expect(line.className).toContain('h-[1px]')
    rerender(<Separator orientation="vertical" decorative={false} />)
    expect(screen.getByRole('separator').getAttribute('aria-orientation')).toBe('vertical')
    expect(screen.getByRole('separator').className).toContain('w-[1px]')
  })
})

describe('Skeleton', () => {
  it('pulses at the size it is given', () => {
    const { container } = render(<Skeleton className="h-4" />)
    expect(container.firstElementChild?.className).toContain('animate-pulse')
    expect(container.firstElementChild?.className).toContain('h-4')
  })
})

describe('Switch', () => {
  it('toggles, unless disabled', () => {
    const onCheckedChange = vi.fn()
    const { rerender } = render(<Switch onCheckedChange={onCheckedChange} />)
    fireEvent.click(screen.getByRole('switch'))
    expect(onCheckedChange).toHaveBeenCalledWith(true)
    expect(screen.getByRole('switch').getAttribute('aria-checked')).toBe('true')
    rerender(<Switch disabled onCheckedChange={onCheckedChange} />)
    fireEvent.click(screen.getByRole('switch'))
    expect(onCheckedChange).toHaveBeenCalledTimes(1)
  })
})

describe('Table', () => {
  it('keeps table semantics inside a scrolling container', () => {
    const { container } = render(
      <Table containerClassName="wrap" className="inner">
        <TableHeader><TableRow><TableHead>Name</TableHead></TableRow></TableHeader>
        <TableBody><TableRow><TableCell>BURSA</TableCell></TableRow></TableBody>
      </Table>,
    )
    expect(container.querySelector('.wrap > table.inner')).toBeTruthy()
    expect(screen.getByRole('columnheader', { name: 'Name' })).toBeTruthy()
    expect(screen.getByRole('cell', { name: 'BURSA' })).toBeTruthy()
  })
})
