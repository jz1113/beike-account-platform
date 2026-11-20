<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { ElDialog } from 'element-plus/es/components/dialog/index'
import { ElEmpty } from 'element-plus/es/components/empty/index'
import { ElSelect, ElOption } from 'element-plus/es/components/select/index'
import { ElSwitch } from 'element-plus/es/components/switch/index'
import { ElTable, ElTableColumn } from 'element-plus/es/components/table/index'
import { ElTag } from 'element-plus/es/components/tag/index'
import 'element-plus/es/components/dialog/style/css'
import 'element-plus/es/components/empty/style/css'
import 'element-plus/es/components/select/style/css'
import 'element-plus/es/components/switch/style/css'
import 'element-plus/es/components/table/style/css'
import 'element-plus/es/components/table-column/style/css'
import 'element-plus/es/components/tag/style/css'
import { Plus, Search } from '@element-plus/icons-vue'
import { api } from '../api'
import { useAction } from '../composables/useAction'
import { useLoader } from '../composables/useLoader'
import { roleNames } from '../constants/labels'
import { byteLength } from '../utils/format'
import { aliasOrgName, orgFieldLabel } from '../utils/orgAlias'
import { ElMessage, ElMessageBox } from '../plugins/element'

type AdminPage = 'organizations' | 'users'
type DialogKind = '' | 'organization' | 'group' | 'user'

const props = defineProps<{
  page: AdminPage
  me: any
  orgs: any[]
  groupList: any[]
}>()
const emit = defineEmits<{
  /** 机构/群组/用户发生变化，壳层需要重新拉取机构目录。 */
  changed: []
  /** 修改了自己的账号，会话已失效。 */
  relogin: []
  loaded: []
}>()

const isSuper = computed(() => props.me.role === 'SUPER_ADMIN')
const showOrg = (name?: string) => aliasOrgName(name, props.orgs, isSuper.value)
const orgLabel = computed(() => orgFieldLabel(isSuper.value))
const supplierOrgs = computed(() => props.orgs.filter((o) => o.kind === 'SUPPLIER' && o.active))

// ---- 机构树 ----
const expanded = ref<number[]>([])
const toggleOrganization = (id: number) => {
  expanded.value = expanded.value.includes(id)
    ? expanded.value.filter((x) => x !== id)
    : [...expanded.value, id]
}
const expandAll = () => (expanded.value = props.orgs.map((o) => o.id))
const collapseAll = () => (expanded.value = [])

// ---- 用户列表 ----
const users = ref<any[]>([])
const userOrgFilter = ref(0)
const userGroupFilter = ref(0)
const search = ref('')
const { loading, refresh: loadUsers } = useLoader(
  () =>
    api(
      '/users?q=' +
        encodeURIComponent(search.value) +
        '&org_id=' +
        userOrgFilter.value +
        '&group_id=' +
        userGroupFilter.value
    ),
  (data) => {
    users.value = data
    emit('loaded')
  }
)
const refresh = () => (props.page === 'users' ? loadUsers() : Promise.resolve())
function filterUsers(orgId: number) {
  userOrgFilter.value = orgId
  userGroupFilter.value = 0
  void loadUsers()
}
watch(
  () => props.page,
  (page) => {
    if (page === 'users') void loadUsers()
  },
  { immediate: true }
)

// ---- 新增/编辑弹窗 ----
const dialog = ref<DialogKind>('')
const form = ref<any>({})
const formErrors = ref<Record<string, string>>({})
const error = ref('')
const { busy, run } = useAction()

const defaultOrgId = () =>
  isSuper.value ? supplierOrgs.value[0]?.id || props.me.org_id : props.me.org_id
function edit(kind: Exclude<DialogKind, ''>, row?: any) {
  error.value = ''
  formErrors.value = {}
  dialog.value = kind
  if (row) form.value = { ...row, password: '' }
  else if (kind === 'user')
    form.value = {
      org_id: defaultOrgId(),
      group_id: null,
      username: '',
      nickname: '',
      role: 'OPERATOR',
      password: '',
      can_import: true,
      active: true
    }
  else if (kind === 'group') form.value = { org_id: defaultOrgId(), name: '' }
  else form.value = { name: '', active: true }
}
function newChildOrganization(id: number) {
  edit('group')
  form.value.org_id = id
  expanded.value = [...new Set([...expanded.value, id])]
}

const formGroups = computed(() => props.groupList.filter((g) => g.org_id === form.value.org_id))
const formOrgKind = computed(() => props.orgs.find((o) => o.id === form.value.org_id)?.kind)
const availableRoles = computed(() =>
  Object.entries(roleNames).filter(
    ([r]) =>
      (isSuper.value ? ['SUPER_ADMIN', 'ORG_ADMIN', 'OPERATOR'] : ['OPERATOR']).includes(r) &&
      (r !== 'SUPER_ADMIN' || formOrgKind.value === 'BEIKE')
  )
)
watch(
  () => form.value.org_id,
  () => {
    if (form.value.group_id && !formGroups.value.some((g) => g.id === form.value.group_id))
      form.value.group_id = null
    if (dialog.value === 'user' && !availableRoles.value.some(([r]) => r === form.value.role))
      form.value.role = 'OPERATOR'
  }
)

function validate() {
  const f = form.value
  const errors: Record<string, string> = {}
  if (['user', 'group'].includes(dialog.value) && !f.org_id) errors.org_id = '请选择所属机构'
  if (['organization', 'group'].includes(dialog.value) && !f.name?.trim())
    errors.name = '请输入名称'
  if (dialog.value === 'user') {
    if (!f.username?.trim()) errors.username = '请输入登录账号'
    if (!f.nickname?.trim()) errors.nickname = '请输入昵称'
    if (f.password && byteLength(f.password || '') < 6) errors.password = '密码至少需要 6 字节'
    if (byteLength(f.password || '') > 72) errors.password = '密码不能超过 72 字节'
  }
  formErrors.value = errors
  return !Object.keys(errors).length
}

async function save() {
  if (!validate()) return
  await run(async () => {
    const f = form.value
    const method = f.id ? 'PUT' : 'POST'
    const suffix = f.id ? '/' + f.id : ''
    try {
      if (dialog.value === 'organization')
        await api('/organizations' + suffix, method, { name: f.name, active: f.active })
      if (dialog.value === 'group')
        await api('/groups' + suffix, method, { org_id: f.org_id, name: f.name })
      if (dialog.value === 'user') {
        const saved = await api('/users' + suffix, method, {
          org_id: f.org_id,
          group_id: f.group_id || null,
          username: f.username,
          nickname: f.nickname,
          password: f.password,
          role: f.role,
          active: f.active,
          can_import: f.can_import
        })
        if (saved?.activation_password) {
          await ElMessageBox.alert(
            `账号 ${f.username} 的激活密码：${saved.activation_password}。请单独交给本人，7 天内登录并改密。`,
            '账号已创建',
            { showClose: false, closeOnClickModal: false, closeOnPressEscape: false }
          )
        }
      }
    } catch (e) {
      error.value = (e as Error).message
      return
    }
    const editedSelf = dialog.value === 'user' && f.id === props.me.id
    dialog.value = ''
    if (editedSelf) {
      ElMessage.success('已保存，请重新登录')
      emit('relogin')
      return
    }
    ElMessage.success('已保存')
    emit('changed')
    await refresh()
  })
}

async function removeUser(row: any) {
  try {
    await ElMessageBox.confirm(
      '确认删除账号「' +
        row.username +
        '」？删除后无法恢复。若该账号已有提报、审核或导出记录，将无法删除。',
      '删除用户',
      { type: 'warning', confirmButtonText: '确认删除', cancelButtonText: '取消' }
    )
  } catch {
    return
  }
  await run(async () => {
    await api('/users/' + row.id, 'DELETE')
    emit('changed')
    ElMessage.success('已删除')
    await refresh()
  })
}

async function removeOrganization(row: any, child = false) {
  try {
    await ElMessageBox.confirm(
      '确认删除“' +
        (child ? row.name : showOrg(row.name)) +
        '”？删除后无法恢复；存在关联成员或业务记录时不会删除。',
      '删除' + (child ? '二级机构' : orgLabel.value),
      { type: 'warning', confirmButtonText: '确认删除', cancelButtonText: '取消' }
    )
  } catch {
    return
  }
  await run(async () => {
    await api('/' + (child ? 'groups' : 'organizations') + '/' + row.id, 'DELETE')
    emit('changed')
    ElMessage.success('已删除')
  })
}

const dialogTitles: Record<string, string> = {
  user: '用户',
  organization: '机构',
  group: '二级机构'
}
const dialogTitle = computed(() =>
  dialog.value ? (form.value.id ? '编辑' : '新增') + dialogTitles[dialog.value] : ''
)

defineExpose({ refresh })
</script>

<template>
  <template v-if="page === 'organizations'">
    <section class="organization-reference-heading">
      <div class="organization-heading-copy">
        <h1>{{ isSuper ? '组号管理' : '机构管理' }}</h1>
        <p>
          {{ isSuper ? '管理一级机构与二级机构，右侧可编辑、新增或删除。' : '查看当前机构信息' }}
        </p>
      </div>
      <div class="organization-heading-actions">
        <el-button v-if="isSuper" class="btn-beike-green" @click="edit('organization')"
          >新增{{ orgLabel }}</el-button
        >
        <el-button @click="expandAll">展开全部</el-button>
        <el-button @click="collapseAll">折叠全部</el-button>
      </div>
    </section>
    <section class="organization-reference-list">
      <h3>{{ orgLabel }}列表</h3>
      <div class="organization-reference-body">
        <article v-for="o in orgs" :key="o.id">
          <div class="org-inline-row" @click="toggleOrganization(o.id)">
            <button
              class="org-disclosure"
              :aria-label="(expanded.includes(o.id) ? '折叠' : '展开') + showOrg(o.name)"
              :aria-expanded="expanded.includes(o.id)"
              @click.stop="toggleOrganization(o.id)"
            >
              <svg
                width="14"
                height="14"
                viewBox="0 0 24 24"
                fill="none"
                stroke="currentColor"
                stroke-width="2.2"
                stroke-linecap="round"
                stroke-linejoin="round"
                :style="{
                  transform: expanded.includes(o.id) ? 'rotate(90deg)' : 'rotate(0deg)',
                  transition: 'transform 0.16s ease'
                }"
                aria-hidden="true"
              >
                <polyline points="9 18 15 12 9 6" />
              </svg>
            </button>
            <strong>{{ showOrg(o.name) }} (一级)</strong>
            <span class="org-inline-description">管理员：{{ o.admin_usernames || '未设置' }}</span>
            <span class="org-inline-description"
              >内审员：{{ o.reviewer_usernames || '未设置' }}</span
            >
            <span class="org-child-count"
              >{{ groupList.filter((g) => g.org_id === o.id).length }} 个二级</span
            >
            <div v-if="isSuper" class="org-ops" @click.stop>
              <el-button size="small" class="btn-beike-green" @click="edit('organization', o)"
                >编辑</el-button
              >
              <el-button size="small" class="btn-beike-green" @click="newChildOrganization(o.id)"
                >新增二级</el-button
              >
              <el-button
                v-if="o.kind !== 'BEIKE' && o.id !== me.org_id"
                size="small"
                class="btn-beike-green-soft"
                :disabled="busy"
                @click="removeOrganization(o)"
              >
                删除
              </el-button>
            </div>
          </div>
          <div v-if="expanded.includes(o.id)" class="org-inline-children">
            <div
              v-for="g in groupList.filter((g) => g.org_id === o.id)"
              :key="g.id"
              class="org-inline-row"
            >
              <strong>{{ g.name }} (二级)</strong>
              <span class="org-inline-description"
                >管理员：{{ g.admin_usernames || '未设置' }}</span
              >
              <span class="org-inline-description"
                >内审员：{{ g.reviewer_usernames || '未设置' }}</span
              >
              <div v-if="isSuper" class="org-ops" @click.stop>
                <el-button size="small" class="btn-beike-green" @click="edit('group', g)"
                  >编辑</el-button
                >
                <el-button
                  size="small"
                  class="btn-beike-green-soft"
                  :disabled="busy"
                  @click="removeOrganization(g, true)"
                >
                  删除
                </el-button>
              </div>
            </div>
            <p v-if="!groupList.some((g) => g.org_id === o.id)" class="org-no-children">
              暂无二级机构
            </p>
          </div>
        </article>
        <el-empty v-if="!orgs.length" description="暂无机构" :image-size="60" />
      </div>
    </section>
  </template>

  <section v-if="page === 'users'" class="panel management-users">
    <div class="user-toolbar user-toolbar-compact">
      <div v-if="isSuper || groupList.length" class="user-org-row">
        <div v-if="isSuper" class="user-organization-filters user-org-chips">
          <button :class="{ selected: !userOrgFilter }" @click="filterUsers(0)">全部</button>
          <button
            v-for="o in orgs"
            :key="o.id"
            :class="{ selected: userOrgFilter === o.id }"
            @click="filterUsers(o.id)"
          >
            {{ showOrg(o.name) }}
          </button>
          <el-select
            v-if="groupList.length"
            v-model="userGroupFilter"
            class="user-group-filter"
            @change="loadUsers()"
          >
            <el-option label="全部二级机构" :value="0" />
            <el-option
              v-for="g in groupList.filter((g) => !userOrgFilter || g.org_id === userOrgFilter)"
              :key="g.id"
              :label="g.name"
              :value="g.id"
            />
          </el-select>
        </div>
        <el-select
          v-else-if="groupList.length"
          v-model="userGroupFilter"
          class="user-group-filter"
          @change="loadUsers()"
        >
          <el-option label="全部二级机构" :value="0" />
          <el-option
            v-for="g in groupList.filter((g) => !userOrgFilter || g.org_id === userOrgFilter)"
            :key="g.id"
            :label="g.name"
            :value="g.id"
          />
        </el-select>
      </div>
      <div class="user-toolbar-actions">
        <div class="user-search-row">
          <el-input
            v-model="search"
            :prefix-icon="Search"
            placeholder="搜索账号 / 昵称"
            @keyup.enter="loadUsers()"
          />
          <el-button @click="loadUsers()">查询</el-button>
        </div>
        <div class="user-create-row">
          <el-button
            :class="isSuper ? 'btn-beike-green' : 'btn-supplier-white'"
            :icon="Plus"
            @click="edit('user')"
            >新增用户</el-button
          >
        </div>
      </div>
    </div>
    <el-table v-loading="loading && !users.length" :data="users" stripe>
      <el-table-column prop="username" label="登录账号" min-width="130" />
      <el-table-column prop="nickname" label="昵称" />
      <el-table-column :label="orgLabel" min-width="140">
        <template #default="{ row }">
          {{ showOrg(row.org_name)
          }}<template v-if="row.group_name && row.group_name !== '—'">
            / {{ row.group_name }}</template
          >
        </template>
      </el-table-column>
      <el-table-column label="角色" min-width="130">
        <template #default="{ row }">
          <span class="role-badge" :class="row.role">{{ roleNames[row.role] }}</span>
        </template>
      </el-table-column>
      <el-table-column label="导入权限">
        <template #default="{ row }">
          <el-tag :type="row.can_import ? 'primary' : 'info'">
            {{ row.can_import ? '允许' : '禁止' }}
          </el-tag>
        </template>
      </el-table-column>
      <el-table-column label="状态">
        <template #default="{ row }">
          <span class="status-dot" :class="row.active ? 'on' : 'off'">{{
            row.active ? '启用' : '停用'
          }}</span>
        </template>
      </el-table-column>
      <el-table-column fixed="right" label="操作" width="140" align="right">
        <template #default="{ row }">
          <el-button
            v-if="isSuper || row.role === 'OPERATOR'"
            link
            type="primary"
            @click="edit('user', row)"
          >
            编辑
          </el-button>
          <el-button
            v-if="(isSuper || row.role === 'OPERATOR') && row.id !== me.id"
            link
            type="danger"
            :disabled="busy"
            @click="removeUser(row)"
          >
            删除
          </el-button>
        </template>
      </el-table-column>
    </el-table>
    <p class="muted">最多显示 200 名匹配成员。停用或权限变更会立即撤销该用户的登录会话。</p>
  </section>

  <el-dialog
    :model-value="!!dialog"
    :title="dialogTitle"
    width="min(520px,94vw)"
    :close-on-click-modal="false"
    :close-on-press-escape="!busy"
    :show-close="!busy"
    destroy-on-close
    @close="dialog = ''"
  >
    <el-alert
      v-if="error"
      :title="error"
      type="error"
      :closable="false"
      show-icon
      class="error-alert"
    />
    <el-form label-position="top" @submit.prevent="save">
      <template v-if="dialog === 'organization'">
        <el-form-item label="机构名称" required :error="formErrors.name">
          <el-input v-model="form.name" />
        </el-form-item>
        <el-form-item label="状态">
          <el-switch v-model="form.active" active-text="启用" inactive-text="停用" />
        </el-form-item>
      </template>
      <el-form-item
        v-if="dialog === 'user' || dialog === 'group'"
        label="所属机构"
        required
        :error="formErrors.org_id"
      >
        <el-select
          v-model="form.org_id"
          :disabled="!isSuper || !!form.id"
          @change="form.group_id = null"
        >
          <el-option
            v-for="o in orgs.filter((o) => o.active)"
            :key="o.id"
            :label="showOrg(o.name)"
            :value="o.id"
          />
        </el-select>
      </el-form-item>
      <el-form-item v-if="dialog === 'group'" label="群组名称" required :error="formErrors.name">
        <el-input v-model="form.name" />
      </el-form-item>
      <template v-if="dialog === 'user'">
        <div class="user-dialog-fields">
          <el-form-item label="登录账号" required :error="formErrors.username">
            <el-input v-model="form.username" autocomplete="off" />
          </el-form-item>
          <el-form-item label="昵称" required :error="formErrors.nickname">
            <el-input v-model="form.nickname" />
          </el-form-item>
        </div>
        <el-form-item v-if="form.id" :error="formErrors.password" label="新密码（不修改则留空）">
          <el-input
            v-model="form.password"
            type="password"
            show-password
            autocomplete="new-password"
          />
        </el-form-item>
        <div class="form-grid">
          <el-form-item label="用户等级">
            <el-select v-model="form.role">
              <el-option
                v-for="[key, label] in availableRoles"
                :key="key"
                :value="key"
                :label="label"
              />
            </el-select>
          </el-form-item>
          <el-form-item label="所属二级机构" :error="formErrors.group_id">
            <el-select
              v-model="form.group_id"
              clearable
              :placeholder="formGroups.length ? '选择所属二级机构' : '该机构暂无二级机构'"
            >
              <el-option v-for="g in formGroups" :key="g.id" :label="g.name" :value="g.id" />
            </el-select>
          </el-form-item>
        </div>
        <div class="permission-box">
          <div>
            <b>允许导入数据</b>
            <small>启用后可上传供应商提报，管理员可随时撤销</small>
          </div>
          <el-switch v-model="form.can_import" />
        </div>
      </template>
    </el-form>
    <template #footer>
      <el-button :disabled="busy" @click="dialog = ''">关闭</el-button>
      <el-button
        :class="isSuper ? 'btn-beike-green' : 'btn-supplier-white'"
        :loading="busy"
        @click="save"
        >保存</el-button
      >
    </template>
  </el-dialog>
</template>
