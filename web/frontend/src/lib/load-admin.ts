type AdminPages = typeof import('@/pages/admin')

const RELOADED_KEY = 'hopstat-admin-reloaded'

/**
 * Loads the admin bundle. Its file name changes with every release, so a tab opened before an
 * update asks for a file that is gone; reloading once picks up the new name.
 */
export async function loadAdmin(load: () => Promise<AdminPages> = () => import('@/pages/admin')): Promise<AdminPages> {
  try {
    const pages = await load()
    sessionStorage.removeItem(RELOADED_KEY)
    return pages
  } catch (err) {
    if (sessionStorage.getItem(RELOADED_KEY)) throw err
    sessionStorage.setItem(RELOADED_KEY, '1')
    window.location.reload()
    // The page is going away; show nothing rather than an error.
    return new Promise(() => {})
  }
}
