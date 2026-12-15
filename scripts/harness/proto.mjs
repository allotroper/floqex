import { readFileSync, readdirSync, statSync } from 'node:fs'
import { join } from 'node:path'

// Service, API role, microservice role. Chat has no local server definition.
const services = [
  ['dataset', 'client', 'server'],
  ['inference', 'client', 'server'],
  ['callback', 'server', 'client'],
  ['chat', 'client', null],
]

export function checkProto(root) {
  const contracts = new Map()
  for (const project of ['api', 'microservice']) {
    const mod = join(root, project, 'go.mod')
    const modulePath = readFileSync(mod, 'utf8').match(/^module[ \t]+(\S+)/m)?.[1]
    if (!modulePath) throw new Error(`${mod}: 缺少 module 声明`)
    const dir = join(root, project, 'protobuf')
    const expected = new Set()

    for (const [name, api, microservice] of services) {
      const role = project === 'api' ? api : microservice
      if (!role) continue
      const base = `${name}_service`
      const file = join(role, `${base}.proto`)
      expected.add(file)
      const source = join(dir, file)
      const pb = `app/rpc/pb/${role}/${name}`
      const lines = readFileSync(source, 'utf8').split('\n').map(line => line.trimEnd()).filter(Boolean)
      const options = lines.filter(line => /^\s*option\s+go_package\b/.test(line))
      const path = `${modulePath}/${pb}`
      const declared = options[0]?.match(/^\s*option\s+go_package\s*=\s*"([^"]+)"\s*;(?:\s*\/\/.*)?$/)?.[1]
      if (options.length !== 1 || declared !== path) {
        throw new Error(`${source}: go_package 应为 "${path}"`)
      }
      for (const suffix of ['.pb.go', '_grpc.pb.go']) {
        const output = join(root, project, pb, base + suffix)
        if (!statSync(output, { throwIfNoEntry: false })?.isFile()) throw new Error(`缺少生成文件 ${output}`)
      }
      lines[lines.indexOf(options[0])] = options[0].replace(`"${path}"`, '""')
      const pair = contracts.get(name)
      if (pair && pair.lines.join('\n') !== lines.join('\n')) {
        throw new Error(`RPC 定义不一致 ${pair.source} 与 ${source}`)
      }
      contracts.set(name, { source, lines })
    }
    for (const file of readdirSync(dir, { recursive: true })) {
      if (file.endsWith('.proto') && !expected.has(file)) throw new Error(`未登记协议 ${join(dir, file)}`)
    }
  }
}
