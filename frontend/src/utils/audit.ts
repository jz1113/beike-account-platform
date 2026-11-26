import { importKindNames, roleNames } from '../constants/labels'

const fieldNames: Record<string, string> = {
  batch_id: '导入批次',
  export_id: '导出批次',
  source_org: '来源机构',
  kind: '类型',
  template: '模板',
  version: '版本',
  uploaded: '上传 Excel',
  restored: '恢复默认',
  total: '总行数',
  accepted: '有效',
  rejected: '异常',
  duplicates: '重复',
  keys_added: '新增查重键',
  id: '编号',
  name: '名称',
  user_id: '用户编号',
  role: '角色',
  can_import: '允许导入',
  active: '启用',
  min_followers_douyin: '抖音最低粉丝量',
  min_followers_xiaohongshu: '小红书最低粉丝量',
  min_followers_bilibili: '哔哩哔哩最低粉丝量',
  min_works: '最低作品数',
  MinFollowersDouyin: '抖音最低粉丝量',
  MinFollowersXiaohongshu: '小红书最低粉丝量',
  MinFollowersBilibili: '哔哩哔哩最低粉丝量',
  MinWorks: '最低作品数'
}

/** 把操作日志的 detail 对象转成可读的一行文字。 */
export function auditDetail(detail: Record<string, unknown>) {
  return Object.entries(detail || {})
    .map(([k, v]) => {
      const shown =
        typeof v === 'boolean'
          ? v
            ? '是'
            : '否'
          : roleNames[String(v)] || importKindNames[String(v)] || String(v)
      return `${fieldNames[k] || k}：${shown}`
    })
    .join(' · ')
}
