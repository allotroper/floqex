import assert from 'node:assert/strict'
import { appendFileSync, cpSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import test from 'node:test'
import { checkProto } from '../proto.mjs'

function fixture(t) {
  const root = mkdtempSync(join(tmpdir(), 'floqex-proto-'))
  t.after(() => rmSync(root, { recursive: true, force: true }))
  for (const project of ['api', 'microservice']) {
    for (const path of ['go.mod', 'protobuf', 'app/rpc/pb']) {
      cpSync(join(import.meta.dirname, '../../..', project, path), join(root, project, path), { recursive: true })
    }
  }
  return root
}

test('允许空行及行尾空白，拒绝单边协议变更', t => {
  const root = fixture(t)
  const file = join(root, 'microservice/protobuf/client/callback_service.proto')
  writeFileSync(file, readFileSync(file, 'utf8').replaceAll('\n', '  \r\n\n'))
  checkProto(root)
  appendFileSync(file, 'message Extra {}\n')
  assert.throws(() => checkProto(root), /RPC 定义不一致.*callback_service\.proto/)
})

test('单边 chat 仍校验 go_package', t => {
  const root = fixture(t)
  const file = join(root, 'api/protobuf/client/chat_service.proto')
  writeFileSync(file, readFileSync(file, 'utf8').replace('/client/chat', '/server/chat'))
  assert.throws(() => checkProto(root), /chat_service\.proto.*go_package/)
})

for (const file of [
  'api/protobuf/client/dataset_service.proto',
  'microservice/app/rpc/pb/server/inference/inference_service.pb.go',
  'api/app/rpc/pb/client/chat/chat_service_grpc.pb.go',
]) {
  test(`拒绝缺少 ${file}`, t => {
    const root = fixture(t)
    rmSync(join(root, file))
    assert.throws(() => checkProto(root), error => error.message.includes(join(root, file)))
  })
}

test('拒绝未登记协议', t => {
  const root = fixture(t)
  writeFileSync(join(root, 'microservice/protobuf/server/chat_service.proto'), '')
  assert.throws(() => checkProto(root), /未登记协议.*chat_service\.proto/)
})
