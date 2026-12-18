import { spawnSync } from 'node:child_process'
import { mkdtempSync, readFileSync, rmSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join, resolve } from 'node:path'
import { checkUIComponents, loadTypeScript } from './ui-components.mjs'
import { checkDocs } from './docs.mjs'
import { summarizeGo, validateGoPolicy } from './go.mjs'
import { checkProto } from './proto.mjs'
import { checkTestLayout } from './test-layout.mjs'

const root = resolve(import.meta.dirname, '../..')
const targets = ['api', 'microservice', 'frontend', 'admin', 'compose']
const usage = `node scripts/harness/check.mjs [${targets.join(' | ')} | all]`

function run(dir, command, args, capture = false) {
  console.log(`[${dir}] ${command} ${args.join(' ')}`)
  const result = spawnSync(command, args, {
    cwd: join(root, dir),
    stdio: capture ? ['ignore', 'pipe', 'inherit'] : 'inherit',
    encoding: 'utf8',
    maxBuffer: 32 * 1024 * 1024,
    env: command === 'go' ? { ...process.env, GOWORK: 'off' } : process.env,
  })
  if (result.error) throw result.error
  if (result.status !== 0) {
    if (capture) {
      for (const line of result.stdout.trim().split('\n').filter(Boolean)) {
        const event = JSON.parse(line)
        if (event.Action === 'fail' || event.Action === 'build-fail') {
          console.error(event.Package ?? event.ImportPath, event.Test ?? '')
        }
      }
    }
    throw new Error(`${dir} 执行失败 (${result.signal ?? result.status})，请在该目录单独运行上述命令排查`)
  }
  return result.stdout
}

function checkGo(dir, policy) {
  const mod = readFileSync(join(root, dir, 'go.mod'), 'utf8').match(/^module\s+(\S+)/m)[1]
  // A developer's GOFLAGS may narrow tests, including individual subtests.
  const output = run(dir, 'go', ['test', '-count=1', '-mod=readonly', '-json', '-run=.', '-skip=^$', './...'], true)
  const events = output.trim().split('\n').map(line => JSON.parse(line))
  const { passed, skipped } = summarizeGo(events, mod, policy, Boolean(process.env.FLOQEX_TEST_REDIS_ADDR))
  console.log(passed ? `${dir} 通过 ${passed} 个顶层用例` : `${dir} 仅完成编译，实际通过的顶层用例为 0`)
  for (const name of skipped) console.warn(`跳过 ${name}`)
  run(dir, 'go', ['vet', '-mod=readonly', './...'])
}

function checkWeb(dir) {
  if (dir === 'frontend') run(dir, 'npm', ['test'])
  run(dir, process.execPath, ['node_modules/typescript/bin/tsc', '--noEmit'])
  const out = mkdtempSync(join(tmpdir(), `floqex-${dir}-`))
  try {
    run(dir, process.execPath, ['node_modules/vite/bin/vite.js', 'build', '--outDir', out, '--emptyOutDir'])
  } finally {
    rmSync(out, { recursive: true, force: true })
  }
}

function main(args) {
  if (args.includes('--help')) return console.log(usage + '\n默认检查规则、协议和自测。可组合多个模块。')
  if (args.some(name => !targets.includes(name) && name !== 'all')) throw new Error(usage)
  const policy = JSON.parse(readFileSync(join(root, '.agents/harness.json'), 'utf8'))
  validateGoPolicy('api', policy.api)
  validateGoPolicy('microservice', policy.microservice)
  const tests = checkTestLayout(root)
  checkDocs(root, policy.noteClasses)
  checkProto(root)
  console.log('测试目录、工程文档、技能、决策记录与 RPC 定义检查通过')
  const ts = loadTypeScript(root)
  if (ts) {
    checkUIComponents(root, ts, policy.ui)
    console.log('前台和管理后台弹窗、复选框、下拉框组件检查通过')
  } else if (args.some(name => ['all', 'frontend', 'admin'].includes(name))) {
    throw new Error('检查界面组件需要 TypeScript，请先在对应 Web 包运行 npm ci')
  } else {
    console.warn('跳过界面组件检查，前后台均未安装 TypeScript。请在任一 Web 包运行 npm ci 后重试')
  }
  run('.', process.execPath, ['--test', ...tests])

  for (const dir of args.includes('all') ? targets : new Set(args)) {
    if (dir === 'compose') {
      for (const file of ['docker-compose.yaml', 'docker-compose-dev.yaml']) {
        run('docker', 'docker', ['compose', '--env-file', '.env.example', '-f', file, 'config', '--no-env-resolution', '--quiet'])
      }
    } else if (dir === 'api' || dir === 'microservice') {
      checkGo(dir, policy[dir])
    } else {
      checkWeb(dir)
    }
  }
}

try {
  main(process.argv.slice(2))
} catch (error) {
  console.error(error.message)
  process.exitCode = 1
}
