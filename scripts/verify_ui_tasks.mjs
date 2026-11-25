import assert from 'node:assert/strict'
import { readFileSync, existsSync } from 'node:fs'
import { resolve, dirname } from 'node:path'
import { createRequire } from 'node:module'
import vm from 'node:vm'

// 使用项目已有 TypeScript/Vue 运行纯状态与计数回归，不连接数据库。
const root = resolve(import.meta.dirname, '..')
const frontendRequire = createRequire(resolve(root, 'frontend/package.json'))
const ts = frontendRequire('typescript')
const cache = new Map()
function load(relative) {
  const file = resolve(root, relative)
  if (cache.has(file)) return cache.get(file).exports
  const module = { exports: {} }
  cache.set(file, module)
  const code = ts.transpileModule(readFileSync(file, 'utf8'), {
    compilerOptions: { module: ts.ModuleKind.CommonJS, target: ts.ScriptTarget.ES2022 }
  }).outputText
  const localRequire = name => {
    if (!name.startsWith('.')) return frontendRequire(name)
    const target = resolve(dirname(file), name)
    return load(existsSync(target) ? target : target + '.ts')
  }
  vm.runInThisContext(`(function(require, module, exports) { ${code}\n})`, { filename: file })(localRequire, module, module.exports)
  return module.exports
}
const { homepageIssue, uploadFileIssue } = load('frontend/src/utils/submission.ts')
const { quarkNextStep } = load('frontend/src/utils/quark.ts')
let cases = 0
function check(label, fn) { fn(); cases++; console.log('PASS', label) }
check('提报只接受完整主页且核对所选平台', () => {
  assert.equal(homepageIssue('https://www.douyin.com/user/demo'), '')
  assert.equal(homepageIssue('https://www.xiaohongshu.com/user/profile/demo?x=1', '小红书'), '')
  for (const url of ['https://v.douyin.com/demo', 'http://www.douyin.com/user/demo', 'https://douyin.com/video/demo', 'https://douyin.com.evil.test/user/demo', 'https://www.douyin.com/user/']) assert.ok(homepageIssue(url))
  assert.ok(homepageIssue('https://www.douyin.com/user/demo', '小红书'))
})
check('授权附件在上传前拦截不支持格式、空文件和超限文件', () => {
  assert.equal(uploadFileIssue({ name: 'demo.xlsx', size: 1024 }, 'book'), '')
  assert.equal(uploadFileIssue({ name: 'demo.PNG', size: 8 * 1024 * 1024 }, 'shot'), '')
  assert.ok(uploadFileIssue({ name: 'demo.heic', size: 1024 }, 'shot'))
  assert.ok(uploadFileIssue({ name: 'demo.png', size: 8 * 1024 * 1024 + 1 }, 'shot'))
  assert.ok(uploadFileIssue({ name: 'demo.xlsx', size: 50 * 1024 * 1024 + 1 }, 'customer'))
  assert.equal(uploadFileIssue({ name: 'demo.CSV', size: 1024 }, 'customer'), '')
  assert.ok(uploadFileIssue({ name: 'demo.csv', size: 1024 }, 'book'))
  assert.ok(uploadFileIssue({ name: 'demo.xlsx', size: 0 }, 'book'))
  assert.ok(uploadFileIssue({ name: 'demo.rar', size: 1024 }, 'zip'))
})
check('渠道成功不能覆盖未关联状态或账号标签', () => {
  const row = { linked_at: '', platform_auth: '授权成功', customer_level: '2' }
  assert.equal(quarkNextStep(row, true).action, 'sync')
  assert.match(quarkNextStep(row, true).description, /两个状态相互独立/)
  assert.equal(row.customer_level, '2')
})
check('已关联但无结果仍需同步', () => {
  assert.equal(quarkNextStep({ linked_at: '2026-11-05', platform_auth: '' }, true).action, 'sync')
})
check('已关联的渠道失败不会显示成功', () => {
  assert.equal(quarkNextStep({ linked_at: '2026-11-05', platform_auth: '授权失败' }, true).action, 'records')
})
check('普通用户不获得授权管理写操作入口', () => {
  for (const platform_auth of ['', '授权成功', '授权失败', '解除授权']) {
    assert.equal(quarkNextStep({ platform_auth }, false, 123).action, '')
  }
})
check('仅真实待确认记录提供精确确认入口', () => {
  assert.equal(quarkNextStep({ linked_at: '2026-11-05', platform_auth: '授权成功' }, true, 123).action, 'confirm')
  assert.equal(quarkNextStep({ linked_at: '2026-11-05', platform_auth: '授权成功' }, true).action, '')
})
const { createSSRApp } = frontendRequire('vue')
const { renderToString } = frontendRequire('vue/server-renderer')
const { useTaskCounts } = load('frontend/src/composables/useTaskCounts.ts')
let counts
const resolvers = new Map()
await renderToString(createSSRApp({ setup() {
  counts = useTaskCounts(['all', 'pending'], (key, scope) => new Promise((resolve, reject) => resolvers.set(scope + key, { resolve, reject })))
  return () => null
} }))
const oldRequest = counts.refresh('old')
const currentRequest = counts.refresh('new')
resolvers.get('newall').resolve(18)
resolvers.get('newpending').resolve(6)
await currentRequest
resolvers.get('oldall').resolve(999)
resolvers.get('oldpending').resolve(999)
await oldRequest
check('较慢旧请求不能覆盖新筛选计数', () => assert.deepEqual(counts.counts.value, { all: 18, pending: 6 }))
const failedRequest = counts.refresh('failure')
resolvers.get('failureall').resolve(0)
resolvers.get('failurepending').reject(new Error('offline'))
await failedRequest
check('统计失败区别于真实零，已成功数量仍可用', () => {
  assert.deepEqual(counts.counts.value, { all: 0, pending: null })
  assert.equal(counts.failed.value, true)
  assert.equal(counts.loading.value, false)
})
// 执行实际加载器和审核组件脚本，以可控 Promise 验证请求乱序及页面退出。
function compileTest(source, dependencies, globals = {}) {
  const module = { exports: {} }
  const code = ts.transpileModule(source, { compilerOptions: { module: ts.ModuleKind.CommonJS, target: ts.ScriptTarget.ES2022 } }).outputText
  vm.runInNewContext(code, {
    require: dependencies, module, exports: module.exports,
    defineProps: () => ({ organizations: [], groups: [] }), defineEmits: () => () => {},
    window: { addEventListener() {}, removeEventListener() {} }, URLSearchParams, console,
    ...globals
  })
  return module.exports
}
const vue = frontendRequire('vue')
const messages = []
const loaderModule = compileTest(readFileSync(resolve(root, 'frontend/src/composables/useLoader.ts'), 'utf8'), name => name === 'vue' ? vue : { ElMessage: { error: message => messages.push(message) } })
const loaderScope = vue.effectScope()
let loader, finishLoad, appliedLoads = []
loaderScope.run(() => {
  loader = loaderModule.useLoader(() => new Promise(resolve => { finishLoad = resolve }), data => appliedLoads.push(data))
})
const pendingLoad = loader.refresh()
loaderScope.stop()
finishLoad('late result')
await pendingLoad
await loader.refresh()
check('退出页面后不再回填结果或启动后续加载', () => assert.deepEqual(appliedLoads, []))

const filterRequests = []
let review
await renderToString(createSSRApp({ setup() {
  const script = readFileSync(resolve(root, 'frontend/src/views/ReviewPanel.vue'), 'utf8').match(/<script setup lang="ts">([\s\S]*?)<\/script>/)[1]
  review = compileTest(script + '\nexport { fetchFilterOptions, filterOptions, filterLoading, filterError, filterForm, onOrgChange, applyFiltersAndRefresh, applied, selected, onReviewKey, decide, sessionStats, sampling };', name => {
    if (name === 'vue') return vue
    if (name === '../api') return { api: (...args) => new Promise((resolve, reject) => filterRequests.push({ args, resolve, reject })) }
    if (name === '../plugins/element') return { ElMessage: { error() {}, warning() {}, info() {}, success() {} } }
    return {}
  })
  return () => null
} }))
const filterA = review.fetchFilterOptions(1, 0)
const filterB = review.fetchFilterOptions(2, 0)
filterRequests[1].resolve({ total: 2, users: [{ id: 2 }], dates: [] })
await filterB
filterRequests[0].resolve({ total: 99, users: [{ id: 1 }], dates: [] })
await filterA
check('审核机构筛选旧响应不能覆盖新机构选项', () => assert.equal(review.filterOptions.value.users[0].id, 2))
const filterFailure = review.fetchFilterOptions(3, 0)
filterRequests[2].reject(new Error('offline'))
await filterFailure
review.filterForm.value.org = 3
review.applyFiltersAndRefresh()
check('筛选失败清空旧选项并阻止应用', () => {
  assert.equal(review.filterOptions.value.users.length, 0)
  assert.ok(review.filterError.value)
  assert.equal(review.applied.value.org, 0)
})
review.filterForm.value.dates = ['2026-11-05']
const changedOrg = review.onOrgChange()
check('切换机构清除不属于新范围的日期', () => assert.equal(review.filterForm.value.dates.length, 0))
filterRequests[3].resolve({ total: 0, users: [], dates: [] })
await changedOrg
review.selected.value = { id: 1 }
let prevented = 0
for (const event of [{ key: ' ', repeat: false }, { key: 'Enter', repeat: true }, { key: 'Enter', ctrlKey: true }]) review.onReviewKey({ ...event, target: null, preventDefault() { prevented++ } })
check('空格、长按和组合键不会误触审核通过', () => {
  assert.equal(prevented, 0)
  assert.equal(filterRequests.length, 4)
})
const ordinaryDecision = review.decide('APPROVED')
filterRequests[4].resolve({})
await new Promise(setImmediate)
filterRequests[5].resolve([])
await ordinaryDecision
check('普通审核成功计入本轮统计且不污染抽查统计', () => {
  assert.equal(review.sessionStats.value.approved, 1)
  assert.equal(review.sessionStats.value.rejected, 0)
  assert.equal(review.sampling.value.reviewed, 0)
})
review.selected.value = { id: 2 }
const failedDecision = review.decide('REJECTED', '需要核对')
filterRequests[6].reject(new Error('conflict'))
await failedDecision
check('冲突或失败的审核不会增加本轮已审数', () => {
  assert.equal(review.sessionStats.value.approved, 1)
  assert.equal(review.sessionStats.value.rejected, 0)
})

const appSource = readFileSync(resolve(root, 'frontend/src/App.vue'), 'utf8')
const routesSource = readFileSync(resolve(root, 'frontend/src/composables/useWorkspaceRoutes.ts'), 'utf8')
const frontstageSource = readFileSync(resolve(root, 'frontend/src/components/containers/FrontstageWorkspaceContainer.vue'), 'utf8')
const quarkContainerSource = readFileSync(resolve(root, 'frontend/src/components/containers/QuarkWorkspaceContainer.vue'), 'utf8')
const centerContainerSource = readFileSync(resolve(root, 'frontend/src/components/containers/PersonalCenterContainer.vue'), 'utf8')
const refreshCode = routesSource.match(/  async function refreshPage\(\) \{[\s\S]*?\n  \}/)[0]
const importCode = appSource.match(/async function checkCurrentImport\(force = false\) \{[\s\S]*?\n\}/)[0]
let completedRefreshes = 0, shellRefreshes = 0
const importState = { value: { id: 1, state: 'RUNNING' } }
const importOwner = { value: { id: 1 } }
const importPoll = compileTest(refreshCode + '\n' + importCode + '\nexport { checkCurrentImport };', () => ({}), {
  selfLoadedPages: ['accounts'], page: { value: 'accounts' },
  load: async () => { shellRefreshes++ },
  refreshShellCounts: async () => {},
  activeView: { value: { refresh: async () => { completedRefreshes++ } } },
  me: importOwner, currentImport: importState, importProgressError: { value: '' },
  checkingImport: false, api: async () => ({ id: 1, state: 'COMPLETED', accepted: 1 })
})
await importPoll.checkCurrentImport()
check('导入完成刷新自加载账号页，回执和列表同步', () => {
  assert.equal(importState.value.state, 'COMPLETED')
  assert.equal(completedRefreshes, 1)
  assert.equal(shellRefreshes, 0)
  assert.match(appSource, /useWorkspaceRoutes\(/)
  assert.match(appSource, /ref="activeView"/)
  for (const containerSource of [frontstageSource, quarkContainerSource, centerContainerSource]) {
    assert.match(containerSource, /defineExpose\(\{\s*refresh:\s*\([^)]*\)\s*=>\s*childView\.value\?\.refresh\?\.\(/)
  }
})

let dismissSync = true
const syncMessages = [], syncEvents = [], syncAlerts = []
const distributionScript = readFileSync(resolve(root, 'frontend/src/components/DistributionPanel.vue'), 'utf8').match(/<script setup lang="ts">([\s\S]*?)<\/script>/)[1]
const distribution = compileTest(distributionScript.replace('import.meta.env.DEV', 'false') + '\nexport { finishSync, selectedFile };', name => {
  if (name === 'vue') return vue
  if (name === '../plugins/element') return {
    ElMessage: { success: text => syncMessages.push(text) },
    ElMessageBox: { alert: async text => { syncAlerts.push(text); if (dismissSync) throw 'cancel' } }
  }
  return {}
}, { defineEmits: () => (...args) => syncEvents.push(args) })
distribution.selectedFile.value = { name: 'saved.xlsx' }
await distribution.finishSync({ total: 2, matched: 1, synced: 1, batch_id: 1 }, '2026-11-05')
check('关闭已同步弹窗保持成功、清空文件且不强制跳转', () => {
  assert.equal(distribution.selectedFile.value, null)
  assert.equal(syncEvents.length, 0)
  assert.match(syncMessages[0], /已同步 1 条/)
})
dismissSync = false
await distribution.finishSync({ total: 2, matched: 1, synced: 1, batch_id: 1 }, '2026-11-05')
check('确认同步完成弹窗后正常跳转并携带已保存批次', () => {
  assert.equal(syncEvents.length, 1)
  assert.equal(syncEvents[0][0], 'synced')
  assert.equal(syncEvents[0][1].batchId, 1)
})
distribution.selectedFile.value = { name: 'conflict.xlsx' }
const beforeConflictSuccesses = syncMessages.length
await distribution.finishSync({ total: 2, matched: 2, synced: 0, skipped_manual: 1, skipped_unexported: 1 }, '2026-11-05')
check('评级全部跳过时明确显示人工冲突与未导出数量，并留在当前页面', () => {
  assert.equal(distribution.selectedFile.value, null)
  assert.equal(syncEvents.length, 1)
  assert.equal(syncMessages.length, beforeConflictSuccesses)
  assert.match(syncAlerts.at(-1), /本次没有账号写入数据看板/)
  assert.match(syncAlerts.at(-1), /1 条与人工评级冲突，已保留人工结果/)
  assert.match(syncAlerts.at(-1), /1 条命中尚未导出的账号/)
})
const ratingRequests = []
let ratingDialog
await renderToString(createSSRApp({ setup() {
  const script = readFileSync(resolve(root, 'frontend/src/components/CustomerRatingDialog.vue'), 'utf8').match(/<script setup lang="ts">([\s\S]*?)<\/script>/)[1]
  ratingDialog = compileTest(script + '\nexport { loadHistory, history, loadingHistory, error };', name => {
    if (name === 'vue') return vue
    if (name === '../api') return { api: () => new Promise((resolve, reject) => ratingRequests.push({ resolve, reject })) }
    if (name === '../plugins/element') return { ElMessage: { success() {} } }
    return {}
  })
  return () => null
} }))
const ratingA = ratingDialog.loadHistory(1)
const ratingB = ratingDialog.loadHistory(2)
ratingRequests[1].resolve([{ id: 2 }])
await ratingB
ratingRequests[0].reject(new Error('old request failed'))
await ratingA
check('旧账号评级历史及错误不会覆盖新账号', () => {
  assert.equal(ratingDialog.history.value[0].id, 2)
  assert.equal(ratingDialog.error.value, '')
  assert.equal(ratingDialog.loadingHistory.value, false)
})
const batchScript = readFileSync(resolve(root, 'frontend/src/views/QuarkBatchesView.vue'), 'utf8').match(/<script setup lang="ts">([\s\S]*?)<\/script>/)[1]
const confirmationRows = [
  { id: 1, choices: [{ id: 101 }], org_name: '机构甲' },
  { id: 2, choices: [{ id: 102 }], org_name: '机构乙' }
]
let pendingConfirmations = confirmationRows
const submittedConfirmations = []
const batchView = compileTest(batchScript + '\nexport { load, queue, selectedRows, batchItems, batchFailures, openBatchDialog, submitBatchResolve };', name => {
  if (name === 'vue') return { ...vue, onMounted() {}, onUnmounted() {} }
  if (name === '../composables/useLoader') return loaderModule
  if (name === '../plugins/element') return { ElMessage: { success() {} } }
  if (name !== '../api') return {}
  return { api: async (path, _method, body) => {
    if (path === '/quark/confirmations/batch') {
      submittedConfirmations.push(body.items)
      if (submittedConfirmations.length === 1) {
        pendingConfirmations = [confirmationRows[1]]
        return { succeeded: 1, failed: 1, failures: [{ id: 2, reason: '候选变化' }] }
      }
      pendingConfirmations = []
      return { succeeded: 1, failed: 0, failures: [] }
    }
    return { items: path === '/quark/confirmations' ? pendingConfirmations : [] }
  } }
}, { defineProps: () => ({ global: true }), defineExpose() {}, setTimeout, clearTimeout })
await batchView.load()
batchView.selectedRows.value = [...batchView.queue.value]
batchView.openBatchDialog(false)
await batchView.submitBatchResolve()
check('批量确认部分成功后立即刷新列表且弹窗仅保留失败的原目标', () => {
  assert.equal(JSON.stringify(batchView.queue.value.map(row => row.id)), '[2]')
  assert.equal(JSON.stringify(batchView.batchItems.value.map(row => [row.id, row.target_id])), '[[2,102]]')
  assert.equal(batchView.batchFailures.value[0].id, 2)
})
await batchView.submitBatchResolve()
check('重试只提交失败记录，完成后清空队列和弹窗待处理项', () => {
  assert.equal(JSON.stringify(submittedConfirmations[1]), '[{"id":2,"target_id":102}]')
  assert.equal(batchView.queue.value.length, 0)
  assert.equal(batchView.batchItems.value.length, 0)
})
console.log(`Verified ${cases} UI state/count regressions without data writes.`)
