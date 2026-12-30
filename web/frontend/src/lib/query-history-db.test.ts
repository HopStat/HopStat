import { beforeEach, describe, expect, it, vi } from 'vitest'
import {
  deleteQueryHistory,
  historyKey,
  listQueryHistory,
  QUERY_HISTORY_LIMIT,
  saveSuccessfulQuery,
  type QueryHistoryRecord,
} from './query-history-db'

type Step = 'open' | 'put' | 'getAll' | 'delete' | 'commit'

/** jsdom has no IndexedDB. This keeps what the module relies on: requests answer in a later
 *  task, and a transaction commits once no request is pending. */
class FakeIndexedDB {
  records: Map<string, QueryHistoryRecord> | null = null
  /** Steps that fail, with the error the browser reports (null when it gives none). */
  failing: Partial<Record<Step, Error | null>> = {}
  openConnections = 0

  private request<T>(step: Step, run: () => T, done: () => void = () => {}, failed: () => void = () => {}) {
    const req = { result: undefined as T, error: null as Error | null, onsuccess: () => {}, onerror: () => {}, onupgradeneeded: () => {} }
    setTimeout(() => {
      if (step in this.failing) {
        req.error = this.failing[step] ?? null
        req.onerror()
        failed()
      } else {
        req.result = run()
        if (step === 'open') req.onupgradeneeded()
        req.onsuccess()
        setTimeout(done)
      }
    })
    return req
  }

  open() {
    const database = {
      objectStoreNames: { contains: () => this.records !== null },
      createObjectStore: (_name: string, options: { keyPath: string }) => {
        expect(options.keyPath).toBe('key')
        this.records = new Map()
      },
      close: () => { this.openConnections-- },
      transaction: () => this.transaction(),
    }
    return this.request('open', () => { this.openConnections++; return database })
  }

  private transaction() {
    let pending = 0
    let over = false
    const tx = { error: null as Error | null, oncomplete: () => {}, onerror: () => {}, onabort: () => {}, objectStore: () => store }
    const abort = (error: Error | null) => {
      over = true
      tx.error = error
      tx.onabort()
    }
    const run = <T>(step: Step, op: () => T) => {
      pending++
      return this.request(step, op, () => {
        if (--pending > 0 || over) return
        over = true
        if ('commit' in this.failing) abort(this.failing.commit ?? null)
        else tx.oncomplete()
      }, () => abort(this.failing[step] ?? null))
    }
    const store = {
      put: (record: QueryHistoryRecord) => run('put', () => { this.records!.set(record.key, record) }),
      getAll: () => run('getAll', () => [...this.records!.values()]),
      delete: (key: string) => run('delete', () => { this.records!.delete(key) }),
    }
    return tx
  }
}

let db: FakeIndexedDB
const input = (target: string, command = 'ping') => ({ target, command, nodeId: 1, nodeName: ' Sofia ' })
const seed = (count: number) => {
  db.records = new Map(Array.from({ length: count }, (_, i) => {
    const record = { ...input(`10.0.0.${i}`), key: `k${i}`, usedAt: i }
    return [record.key, record]
  }))
}

beforeEach(() => {
  db = new FakeIndexedDB()
  vi.stubGlobal('indexedDB', db)
})

describe('query history', () => {
  it('stores queries and lists the newest first', async () => {
    const now = vi.spyOn(Date, 'now')
    now.mockReturnValue(1000)
    await saveSuccessfulQuery(input(' 8.8.8.8 '))
    now.mockReturnValue(2000)
    await saveSuccessfulQuery(input('1.1.1.1'))

    await expect(listQueryHistory()).resolves.toEqual([
      { key: 'ping|1|1.1.1.1', target: '1.1.1.1', command: 'ping', nodeId: 1, nodeName: 'Sofia', usedAt: 2000 },
      { key: 'ping|1|8.8.8.8', target: '8.8.8.8', command: 'ping', nodeId: 1, nodeName: 'Sofia', usedAt: 1000 },
    ])
    expect(db.openConnections).toBe(0)
  })

  it('updates a repeated query instead of adding it again', async () => {
    await saveSuccessfulQuery(input('Example.com'))
    await saveSuccessfulQuery(input('example.com '))
    const entries = await listQueryHistory()
    expect(entries.map(entry => entry.target)).toEqual(['example.com'])
    expect(historyKey(input(' Example.COM '))).toBe(entries[0].key)
  })

  it('ignores a blank target', async () => {
    await saveSuccessfulQuery(input('  '))
    await expect(listQueryHistory()).resolves.toEqual([])
  })

  it('drops the oldest entries beyond the limit', async () => {
    seed(QUERY_HISTORY_LIMIT + 1)
    await saveSuccessfulQuery(input('8.8.8.8'))
    const keys = (await listQueryHistory()).map(entry => entry.key)
    expect(keys).toHaveLength(QUERY_HISTORY_LIMIT)
    expect(keys[0]).toBe('ping|1|8.8.8.8')
    expect(keys).not.toContain('k0')
    expect(keys).not.toContain('k1')
    expect(keys).toContain('k2')
  })

  it('deletes one entry, and nothing for an empty key', async () => {
    seed(2)
    await deleteQueryHistory('')
    await deleteQueryHistory('k0')
    expect((await listQueryHistory()).map(entry => entry.key)).toEqual(['k1'])
  })
})

describe('query history failures', () => {
  const save = () => saveSuccessfulQuery(input('8.8.8.8'))

  it('rejects when the browser has no IndexedDB', async () => {
    vi.stubGlobal('indexedDB', undefined)
    await expect(listQueryHistory()).rejects.toThrow('indexedDB unavailable')
  })

  it.each<[Step, () => Promise<unknown>, string]>([
    ['open', listQueryHistory, 'indexedDB open failed'],
    ['put', save, 'indexedDB request failed'],
    ['getAll', save, 'indexedDB read failed'],
    ['getAll', listQueryHistory, 'indexedDB read failed'],
    // A full disk fails the commit after every request succeeded; the browser then only
    // aborts the transaction, which used to leave the caller waiting forever.
    ['commit', save, 'indexedDB transaction failed'],
  ])('rejects and closes the database when %s fails (%#)', async (step, action, fallback) => {
    seed(1)
    db.failing = { [step]: new Error('from the browser') }
    await expect(action()).rejects.toThrow('from the browser')
    db.failing = { [step]: null }
    await expect(action()).rejects.toThrow(fallback)
    expect(db.openConnections).toBe(0)
  })
})
