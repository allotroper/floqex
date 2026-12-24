import { readFileSync, readdirSync } from 'node:fs'
import { resolve, sep } from 'node:path'
import { fileURLToPath } from 'node:url'
import { createServer } from 'vite'

const root = fileURLToPath(new URL('../', import.meta.url))
const policy = JSON.parse(readFileSync(resolve(root, '../.agents/harness.json'), 'utf8'))
const required = policy.admin?.requiredTests
if (!Array.isArray(required) || !required.length) throw new Error('缺少后台必测文件清单')

const files = readdirSync(resolve(root, 'tests'), { recursive: true })
  .filter(name => /\.spec\.tsx?$/.test(name))
  .map(name => 'tests/' + name.split(sep).join('/')).sort()
for (const path of required) {
  if (!files.includes(path)) throw new Error('未发现后台必测文件 ' + path)
}

// Vite resolves the application's TypeScript imports for node:test in memory.
// No project environment, proxy, filesystem watcher or HTTP listener is needed.
const server = await createServer({
  root, mode: 'test', configFile: false, envFile: false, publicDir: false,
  resolve: { alias: { '@': resolve(root, 'src') } },
  esbuild: { jsx: 'automatic' },
  optimizeDeps: { noDiscovery: true },
  server: { middlewareMode: true, hmr: false, watch: null },
})
try {
  for (const path of files) await server.ssrLoadModule('/' + path)
} finally {
  await server.close()
}
