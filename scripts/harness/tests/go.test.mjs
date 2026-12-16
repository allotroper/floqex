import assert from 'node:assert/strict'
import test from 'node:test'
import { summarizeGo, validateGoPolicy } from '../go.mjs'

const policy = { requiredTests: ['auth/TestLogin'], redisTest: 'auth/TestRedis' }
const pass = { Package: 'demo/auth', Test: 'TestLogin', Action: 'pass' }
const skip = { ...pass, Test: 'TestRedis', Action: 'skip' }

test('策略缺失或必测列表为空时拒绝运行', () => {
  validateGoPolicy('api', policy)
  assert.throws(() => validateGoPolicy('api', undefined), /必测用例配置/)
  assert.throws(() => validateGoPolicy('api', { ...policy, requiredTests: [] }), /必测用例配置/)
})

test('区分未配置 Redis 的跳过与已指定 Redis 的必测用例', () => {
  const events = [pass, skip]
  assert.deepEqual(summarizeGo(events, 'demo', policy, false), { passed: 1, skipped: ['auth/TestRedis'] })
  assert.throws(() => summarizeGo(events, 'demo', policy, true), /auth\/TestRedis/)
  assert.throws(() => summarizeGo([pass], 'demo', policy, false), /auth\/TestRedis/)
  assert.equal(summarizeGo([pass, { ...skip, Action: 'pass' }], 'demo', policy, true).passed, 2)
})

test('其他包的同名用例及跳过的子场景不能代替必测覆盖', () => {
  assert.throws(() => summarizeGo([{ ...pass, Package: 'demo/other' }, skip], 'demo', policy), /auth\/TestLogin/)
  assert.throws(() => summarizeGo([pass, skip, { ...skip, Test: 'TestLogin/disabled' }], 'demo', policy), /auth\/TestLogin/)
})

test('不把无用例的包计为通过或跳过的测试', () => {
  assert.deepEqual(summarizeGo([{ Package: 'demo/worker', Action: 'skip' }], 'demo'), { passed: 0, skipped: [] })
})

test('统计根包用例且单独核对必测的子场景', () => {
  const required = { ...policy, requiredTests: ['./TestLogin', 'auth/TestLogin/disabled'] }
  const events = [pass, skip, { ...pass, Package: 'demo' }]
  assert.throws(() => summarizeGo(events, 'demo', required), /TestLogin\/disabled/)
  events.push({ ...pass, Test: 'TestLogin/disabled' })
  assert.equal(summarizeGo(events, 'demo', required).passed, 2)
})

test('微服务必须执行指定用例且不要求 Redis', () => {
  const jobs = { requiredTests: ['jobs/TestIndex'] }
  validateGoPolicy('microservice', jobs)
  assert.throws(() => validateGoPolicy('microservice', undefined), /必测用例配置/)
  assert.throws(() => validateGoPolicy('api', jobs), /必测用例配置/)
  assert.throws(() => summarizeGo([], 'demo', jobs), /jobs\/TestIndex/)
  const event = { Package: 'demo/jobs', Test: 'TestIndex', Action: 'pass' }
  assert.equal(summarizeGo([event], 'demo', jobs).passed, 1)
})
