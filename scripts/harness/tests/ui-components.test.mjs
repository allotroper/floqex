import assert from 'node:assert/strict'
import { mkdirSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join, resolve } from 'node:path'
import test from 'node:test'
import { checkUIComponents, loadTypeScript } from '../ui-components.mjs'

const root = resolve(import.meta.dirname, '../../..')
const policy = JSON.parse(readFileSync(join(root, '.agents/harness.json'), 'utf8')).ui
const ts = loadTypeScript(root)
const options = { skip: ts ? false : '需要在 frontend 或 admin 安装 TypeScript' }

function fixture(t, sources) {
  const dir = mkdtempSync(join(tmpdir(), 'floqex-dialogs-'))
  t.after(() => rmSync(dir, { recursive: true, force: true }))
  for (const client of ['frontend', 'admin']) {
    mkdirSync(join(dir, client, 'src/pages'), { recursive: true })
  }
  mkdirSync(join(dir, 'frontend/src/components'))
  for (const [file, text] of Object.entries(sources)) writeFileSync(join(dir, file), text)
  return dir
}

test('拒绝前后台直接调用、条件调用和提取浏览器弹窗函数，定位到源码行', options, t => {
  const dir = fixture(t, {
    'frontend/src/pages/Edit.tsx': [
      'if (!window.confirm("删除？")) return',
      'const ask = globalThis["prompt"]',
      'const { alert: warn } = self',
      'const callbacks = { confirm }',
      'const frame = window; frame?.alert?.("error")',
    ].join('\n'),
    'admin/src/users.js': 'alert("错误")\nconfirm("继续？")\nprompt("名字")',
    'admin/src/settings.ts': 'const { confirm } = window',
  })
  assert.throws(() => checkUIComponents(dir, ts, policy), error => {
    const lines = error.message.replaceAll('\\', '/').split('\n')
    assert.equal(lines.length, 9)
    for (const [path, expected] of [
      ['frontend/src/pages/Edit.tsx', ['confirm', 'prompt', 'alert', 'confirm', 'alert']],
      ['admin/src/users.js', ['alert', 'confirm', 'prompt']],
      ['admin/src/settings.ts', ['confirm']],
    ]) {
      expected.forEach((name, i) => assert.ok(lines.some(line =>
        line.startsWith(`${path}:${i + 1}:`) && line.includes(`原生 ${name}`)), error.message))
    }
    return true
  })
})

test('允许项目弹窗、同名局部函数、提示词字段、注释、文案和无障碍属性', options, t => {
  const dir = fixture(t, {
    'frontend/src/pages/Edit.tsx': `
      // window.confirm('old')
      const confirm = () => true
      const props = { confirm, prompt: 'alert()' }
      const { prompt } = props
      const ui = <div role="alert"><ConfirmDialog open={props.confirm()} onConfirm={confirm} /></div>
    `,
    'admin/src/users.ts': 'function save(prompt: () => void) { prompt() }',
    'admin/src/pages/form.jsx': 'const text = "window.prompt()"',
  })
  checkUIComponents(dir, ts, policy)
})

test('拒绝业务代码自行渲染复选框，包含表达式和组件文件中的其他函数', options, t => {
  const dir = fixture(t, {
    'frontend/src/pages/Edit.tsx': 'const view = <input type="checkbox" checked />',
    'frontend/src/components/Checkbox.tsx': 'function Other() { return <input type={"checkbox"}></input> }',
    'admin/src/pages/Settings.jsx': 'const kind = "CHECKBOX"\nconst control = <input type={kind} />',
  })
  assert.throws(() => checkUIComponents(dir, ts, policy), error => {
    const message = error.message.replaceAll('\\', '/')
    assert.match(message, /frontend\/src\/pages\/Edit\.tsx:1:.*复选框/)
    assert.match(message, /frontend\/src\/components\/Checkbox\.tsx:1:.*复选框/)
    assert.match(message, /admin\/src\/pages\/Settings\.jsx:2:.*复选框/)
    return true
  })
})

test('允许共享组件内的语义输入、页面组件引用、其他输入和文案', options, t => {
  const dir = fixture(t, {
    'frontend/src/components/Checkbox.tsx': 'export default function Checkbox() { return <input type="checkbox" /> }',
    'admin/src/ui.tsx': 'export function Toggle() { return <input type="checkbox" role="switch" /> }',
    'frontend/src/pages/Edit.tsx': `
      const note = '<input type="checkbox" />'
      const view = <><Checkbox label="启用" /><input type="text" /><Field type="checkbox" /></>
    `,
    'admin/src/pages/Users.tsx': 'const setting = <Toggle />',
  })
  checkUIComponents(dir, ts, policy)
})

test('拒绝前后台的原生下拉选择框和浏览器候选列表', options, t => {
  const dir = fixture(t, {
    'frontend/src/pages/Policy.tsx': 'const policy = <select><option>立即停止</option></select>',
    'admin/src/pages/Files.jsx': 'const format = <select aria-label="格式" />',
    'frontend/src/pages/Edit.tsx': 'const values = <datalist id="names" />',
  })
  assert.throws(() => checkUIComponents(dir, ts, policy), error => {
    const message = error.message.replaceAll('\\', '/')
    assert.match(message, /frontend\/src\/pages\/Policy\.tsx:1:.*下拉框/)
    assert.match(message, /admin\/src\/pages\/Files\.jsx:1:.*下拉框/)
    assert.match(message, /frontend\/src\/pages\/Edit\.tsx:1:.*下拉框/)
    return true
  })
})

test('允许下拉框组件、列表语义以及文案中的示例标签', options, t => {
  const dir = fixture(t, {
    'frontend/src/pages/Edit.tsx': `
      const example = "<select />"
      const view = <><Select /><GroupedSelect /><div role="listbox"><div role="option" /></div></>
    `,
    'admin/src/pages/Files.jsx': 'const view = <Select label="文件格式" />',
  })
  checkUIComponents(dir, ts, policy)
})
