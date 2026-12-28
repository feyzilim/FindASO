import { defineConfig } from 'vite'
import react from '@vitejs/plugin-react'
import tailwindcss from '@tailwindcss/vite'
import { fileURLToPath } from 'node:url'

// Only a public GitHub owner/repository slug may enter the dashboard bundle.
export function repositoryURL(slug?: string) {
  if (!slug || !/^[a-zA-Z0-9](?:[a-zA-Z0-9-]{0,37}[a-zA-Z0-9])?\/[a-zA-Z0-9._-]{1,100}$/.test(slug)) return ''
  if (slug.endsWith('/.') || slug.endsWith('/..') || slug.toLowerCase().endsWith('.git')) return ''
  return 'https://github.com/' + slug
}

// The project name is also interpolated into a copyable shell command.
export function composeProject(name?: string) {
  if (!name) return 'findaso'
  if (!/^[a-z0-9][a-z0-9_-]*$/.test(name)) throw new Error('Invalid Compose project name')
  return name
}

export default defineConfig({
  plugins: [react(), tailwindcss()],
  define: {
    __FINDASO_STAR_URL__: JSON.stringify(repositoryURL(process.env.FINDASO_REPO ?? process.env.OPENASO_REPO ?? 'feyzilim/FindASO')),
    __FINDASO_PROJECT__: JSON.stringify(composeProject(process.env.FINDASO_PROJECT)),
  },
  build: { assetsInlineLimit: 0 },
  resolve: { alias: { '@': fileURLToPath(new URL('./src', import.meta.url)) } },
  server: { host: '127.0.0.1', proxy: { '/api': { target: 'http://127.0.0.1:8080', changeOrigin: false } } },
})
