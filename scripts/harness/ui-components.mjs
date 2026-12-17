import { existsSync, readdirSync } from 'node:fs'
import { createRequire } from 'node:module'
import { join, relative } from 'node:path'

const clients = ['frontend', 'admin']
const require = createRequire(import.meta.url)

export function loadTypeScript(root) {
  for (const client of clients) {
    const path = join(root, client, 'node_modules/typescript')
    if (existsSync(path)) return require(path)
  }
}

function rendersCheckbox(ts, checker, node) {
  if (!ts.isJsxSelfClosingElement(node) && !ts.isJsxOpeningElement(node)) return false
  if (!ts.isIdentifier(node.tagName) || node.tagName.text !== 'input') return false
  const type = node.attributes.properties.find(p => ts.isJsxAttribute(p) && p.name.text === 'type')?.initializer
  if (!type) return false
  if (ts.isStringLiteral(type)) return type.text.toLowerCase() === 'checkbox'
  if (!ts.isJsxExpression(type) || !type.expression) return false
  const value = checker.getTypeAtLocation(type.expression)
  return (value.isUnion() ? value.types : [value]).some(t => t.isStringLiteral() && t.value.toLowerCase() === 'checkbox')
}

export function checkUIComponents(root, ts, { forbiddenBrowserDialogs: names, forbiddenDropdownTags, checkboxComponents }) {
  if (!Array.isArray(names) || !names.length) throw new Error('缺少 ui.forbiddenBrowserDialogs 配置')
  if (!Array.isArray(forbiddenDropdownTags) || !forbiddenDropdownTags.length) throw new Error('缺少 ui.forbiddenDropdownTags 配置')
  if (!checkboxComponents || !Object.keys(checkboxComponents).length) throw new Error('缺少 ui.checkboxComponents 配置')
  const files = clients.flatMap(client => {
    const src = join(root, client, 'src')
    return readdirSync(src, { recursive: true })
      .filter(file => /\.[cm]?[jt]sx?$/.test(file) && !file.endsWith('.d.ts'))
      .map(file => join(src, file))
  })
  const program = ts.createProgram(files, {
    allowJs: true, jsx: ts.JsxEmit.ReactJSX, moduleDetection: ts.ModuleDetectionKind.Force,
    noResolve: true, types: [], lib: ['lib.es2020.d.ts', 'lib.dom.d.ts'],
  })
  const checker = program.getTypeChecker()
  const dom = program.getSourceFiles().find(file => file.fileName.endsWith('/lib.dom.d.ts'))
  if (!dom) throw new Error('无法加载 TypeScript 的浏览器类型声明')
  const violations = []
  function report(node, message) {
    const source = node.getSourceFile()
    const { line, character } = source.getLineAndCharacterOfPosition(node.getStart())
    violations.push(`${relative(root, source.fileName)}:${line + 1}:${character + 1} ${message}`)
  }

  function visit(node) {
    if ((ts.isJsxOpeningElement(node) || ts.isJsxSelfClosingElement(node)) &&
      ts.isIdentifier(node.tagName) && forbiddenDropdownTags.includes(node.tagName.text)) {
      report(node, `禁止使用原生下拉框 <${node.tagName.text}>，请使用所属端的 Select 或前台 GroupedSelect`)
    }
    if (rendersCheckbox(ts, checker, node)) {
      const file = relative(root, node.getSourceFile().fileName).replaceAll('\\', '/')
      const owner = ts.findAncestor(node, ts.isFunctionLike)
      if (!checkboxComponents[file]?.includes(owner?.name?.text)) {
        report(node, '请使用项目复选框组件，前台使用 Checkbox，后台开关使用 Toggle')
      }
    }
    // Resolve the DOM declaration so local confirm callbacks, role="alert",
    // prompts and code examples inside strings remain valid.
    if ((ts.isIdentifier(node) || ts.isStringLiteralLike(node)) && names.includes(node.text)) {
      const parent = node.parent
      let symbol = checker.getSymbolAtLocation(node)
      if (ts.isShorthandPropertyAssignment(parent) && node === parent.name) symbol = checker.getShorthandAssignmentValueSymbol(parent)
      if (ts.isBindingElement(parent) && node === parent.name && !parent.propertyName) {
        symbol = checker.getTypeAtLocation(parent.parent).getProperty(node.text)
      }
      if (symbol?.declarations?.some(d => d.getSourceFile() === dom &&
        (ts.isFunctionDeclaration(d) || d.parent.name?.text === 'Window'))) {
        report(node, `禁止使用浏览器原生 ${node.text}，请使用项目弹窗或提示组件`)
      }
    }
    ts.forEachChild(node, visit)
  }
  for (const file of files) visit(program.getSourceFile(file))
  if (violations.length) throw new Error(violations.join('\n'))
}
