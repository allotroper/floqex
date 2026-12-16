export function validateGoPolicy(module, policy) {
  const tests = policy?.requiredTests
  if (!Array.isArray(tests) || !tests.length ||
      !(module === 'api' ? [...tests, policy.redisTest] : tests).every(id => typeof id === 'string' && id.trim())) {
    throw new Error(`缺少 ${module} 必测用例配置`)
  }
}

// Package-level skip events are Go's normal output for packages with no test files.
export function summarizeGo(events, modulePath, policy, redisEnabled) {
  const passed = new Set()
  const skipped = new Set()
  let topLevel = 0
  for (const { Package, Test, Action } of events) {
    if (!Test || (Package !== modulePath && !Package.startsWith(modulePath + '/'))) continue
    const id = `${Package.slice(modulePath.length + 1) || '.'}/${Test}`
    if (Action === 'pass') {
      passed.add(id)
      if (!Test.includes('/')) topLevel++
    }
    if (Action === 'skip') skipped.add(id)
  }

  if (policy) {
    const { requiredTests, redisTest } = policy
    const required = redisTest ? [...requiredTests, redisTest] : requiredTests
    const missing = required.filter(id => {
      if (id === redisTest && !redisEnabled && skipped.has(id)) return false
      return !passed.has(id) || [...skipped].some(name => name.startsWith(id + '/'))
    })
    if (missing.length) throw new Error(`必测用例未执行或未完整通过 — ${missing.join(', ')}`)
  }
  return { passed: topLevel, skipped: [...skipped] }
}
