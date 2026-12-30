import { lazy, Suspense } from 'react'
import { createBrowserRouter, RouterProvider, Navigate } from 'react-router-dom'
import { PublicLayout } from '@/components/layout/public-layout'
import { QueryPage } from '@/pages/public/query-page'
import { NotFoundPage } from '@/pages/not-found-page'
import { useAuth } from '@/contexts/auth-context'
import { loadAdmin } from '@/lib/load-admin'
import { QUERY_PATH_SLUGS } from '@/lib/query-share'

function adminPage(name: keyof typeof import('@/pages/admin')) {
  return lazy(async () => ({ default: (await loadAdmin())[name] }))
}

const AdminLayout = adminPage('AdminLayout')
const AuditPage = adminPage('AuditPage')
const BGPNeighborsPage = adminPage('BGPNeighborsPage')
const CommunityRulesPage = adminPage('CommunityRulesPage')
const DashboardPage = adminPage('DashboardPage')
const GeoIPLookupPage = adminPage('GeoIPLookupPage')
const LoginPage = adminPage('LoginPage')
const NodesPage = adminPage('NodesPage')
const QuickQueriesPage = adminPage('QuickQueriesPage')
const SettingsPage = adminPage('SettingsPage')

function RequireAuth({ children }: { children: React.ReactNode }) {
  const { isAuthenticated, ready } = useAuth()
  if (!ready) return null
  if (!isAuthenticated) return <Navigate to="/admin/login" replace />
  return <>{children}</>
}

const router = createBrowserRouter([
  {
    element: <PublicLayout />,
    children: [
      { path: '/', element: <QueryPage /> },
      { path: '/communities', element: <QueryPage /> },
      // Shareable query links: /bgp/1.1.1.0/24 on the default node, /sofia/ping/8.8.8.8
      // on a named one. The splat keeps prefix slashes; the literal command segment keeps
      // unrelated two-segment paths (e.g. /foo/bar) on the 404 page.
      ...QUERY_PATH_SLUGS.flatMap(slug => [
        { path: `/${slug}/*`, element: <QueryPage /> },
        { path: `/:node/${slug}/*`, element: <QueryPage /> },
      ]),
    ],
  },
  {
    path: '/admin/login',
    element: <Suspense><LoginPage /></Suspense>,
  },
  {
    path: '/admin',
    element: <RequireAuth><Suspense><AdminLayout /></Suspense></RequireAuth>,
    children: [
      { index: true, element: <DashboardPage /> },
      { path: 'nodes', element: <NodesPage /> },
      { path: 'audit', element: <AuditPage /> },
      { path: 'community-rules', element: <CommunityRulesPage /> },
      { path: 'quick-queries', element: <QuickQueriesPage /> },
      { path: 'bgp-neighbors', element: <BGPNeighborsPage /> },
      { path: 'geoip', element: <GeoIPLookupPage /> },
      { path: 'settings', element: <SettingsPage /> },
    ],
  },
  { path: '*', element: <NotFoundPage /> },
])

export default function App() {
  return <RouterProvider router={router} />
}
