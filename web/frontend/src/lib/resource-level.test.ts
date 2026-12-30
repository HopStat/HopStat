import { describe, expect, it } from 'vitest'
import type { SystemResource, SystemStatus } from '@/types/domain'
import {
  formatBytes,
  formatCpuDetail,
  formatMemoryDetail,
  formatResourcePercent,
  resourceBadgeVariant,
  resourceBarClass,
  resourceLevelLabel,
} from './resource-level'

const t = (key: string) => key
const GB = 1024 ** 3
const MB = 1024 ** 2

describe('resource levels', () => {
  it.each([
    ['critical', 'destructive', 'admin-resource-bar__fill--critical', 'admin.resource_level_critical'],
    ['warning', 'warning', 'admin-resource-bar__fill--warning', 'admin.resource_level_warning'],
    ['ok', 'success', 'admin-resource-bar__fill--ok', 'admin.resource_level_ok'],
  ] as const)('maps %s to its badge, bar and label', (level, badge, bar, label) => {
    expect(resourceBadgeVariant(level)).toBe(badge)
    expect(resourceBarClass(level)).toBe(bar)
    expect(resourceLevelLabel(level, t)).toBe(label)
  })
})

describe('resource figures', () => {
  it('formats a percentage only when it is available', () => {
    const resource = { percent: 41.26 } as SystemResource
    expect(formatResourcePercent(resource)).toBe('41.3%')
    expect(formatResourcePercent(resource, false)).toBe('—')
  })

  it.each([
    [NaN, '—'], [0, '—'], [2048, '2 KB'], [5 * MB, '5 MB'], [1.5 * GB, '1.5 GB'],
  ])('formats %d bytes as %s', (bytes, text) => {
    expect(formatBytes(bytes)).toBe(text)
  })

  it.each([
    [2 * GB, 8 * GB, '2.0/8.0 GB'],
    [128 * MB, 512 * MB, '128/512 MB'],
    [1024, 4096, '1 KB/4 KB'],
    [1024, 0, '—'],
    [NaN, GB, '—'],
    [1024, NaN, '—'],
  ])('formats memory %d of %d as %s', (used, total, text) => {
    expect(formatMemoryDetail({ memory_used_bytes: used, memory_total_bytes: total } as SystemStatus)).toBe(text)
  })

  it.each([
    [{ cpu_available: false, cpu_cores: 4, cpu_load_1: 1 }, '—'],
    [{ cpu_available: true, cpu_cores: 4, cpu_load_1: 0.5 }, '4 admin.resource_cores · admin.resource_load 0.50'],
    [{ cpu_available: true, cpu_cores: 0, cpu_load_1: -1 }, '—'],
    [{ cpu_available: true, cpu_cores: 0, cpu_load_1: NaN }, '—'],
  ])('describes the CPU for %j', (status, text) => {
    expect(formatCpuDetail(status as SystemStatus, t)).toBe(text)
  })
})
