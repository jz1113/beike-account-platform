/** 待办提示不合并关联状态、渠道结果和账号标签。 */
export function quarkNextStep(record: any, global: boolean, confirmationId = 0) {
  if (global && confirmationId)
    return {
      title: '有待人工确认的归属记录',
      description:
        '有导入行匹配了多个档案，请核对来源行与候选档案后确认；当前授权状态不会因此自动改变。',
      action: 'confirm'
    }
  const linked = !!record.linked_at
  const result = record.platform_auth || ''
  if (result === '解除授权')
    return {
      title: '核对解除授权原因',
      description: `${linked ? '档案已关联。' : '档案仍待关联。'}请联系账号负责人核对解除原因；需要恢复时，应按原授权流程处理。`,
      action: global ? 'records' : ''
    }
  if (result === '授权失败')
    return {
      title: '跟进渠道授权失败',
      description: `${linked ? '档案已关联不代表渠道授权成功。' : '档案关联与渠道授权均需跟进。'}请联系账号负责人核对失败原因及授权材料。`,
      action: global ? 'records' : ''
    }
  if (!linked)
    return {
      title: '跟进档案关联',
      description: `${result === '授权成功' ? '渠道已授权成功，但档案尚未关联；两个状态相互独立。' : '档案尚未关联。'}${global ? '请核对登记资料与客户返回的关联时间，必要时同步更新后的客户授权表。' : '请联系本机构负责人核对登记资料，由平台管理员同步关联结果。'}`,
      action: global ? 'sync' : ''
    }
  if (!result)
    return {
      title: '等待渠道结果同步',
      description: global
        ? '档案已关联，但所属平台尚无渠道结果。收到客户返回表后，可上传同步。'
        : '档案已关联，等待平台管理员同步所属平台的渠道结果。',
      action: global ? 'sync' : ''
    }
  return {
    title: '关联与渠道授权均已完成',
    description: '可在下方核对关联时间、各渠道结果和授权截图。账号标签单独保留，不影响上述状态。',
    action: ''
  }
}
