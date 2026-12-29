import { vi } from 'vitest'

export interface MockCall {
  method: string
  path: string
  body: unknown
}

type Reply = Response | object | null
type Handler = Reply | ((call: MockCall) => Reply | Promise<Reply>)

export function jsonResponse(body: unknown, status = 200): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { 'Content-Type': 'application/json' },
  })
}

/**
 * Replaces fetch with a route table keyed by "METHOD /path" (query string ignored).
 * A plain object is sent as a 200 JSON body; return jsonResponse(body, status) for anything
 * else, or throw from a handler to simulate a network failure. An unrouted request rejects,
 * so a component calling an endpoint the test did not expect fails visibly.
 * Routes can be reassigned on the returned `routes` while a test runs.
 */
export function mockApi(routes: Record<string, Handler>) {
  const calls: MockCall[] = []
  const fetchMock = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
    const url = new URL(input instanceof Request ? input.url : String(input), 'http://localhost')
    const method = (init?.method ?? 'GET').toUpperCase()
    const body = typeof init?.body === 'string' ? JSON.parse(init.body) as unknown : init?.body
    const call = { method, path: url.pathname + url.search, body }
    calls.push(call)
    const key = `${method} ${url.pathname}`
    if (!(key in routes)) throw new Error(`unrouted request: ${key}`)
    const handler = routes[key]
    const reply = typeof handler === 'function' ? await handler(call) : handler
    return reply instanceof Response ? reply.clone() : jsonResponse(reply)
  })
  vi.stubGlobal('fetch', fetchMock)
  return { calls, routes, fetchMock }
}
