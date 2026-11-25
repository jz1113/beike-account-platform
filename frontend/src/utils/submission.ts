/** 与服务端完整主页规则一致；仅用于提报校验，不影响旧数据链接展示。 */
export function homepageIssue(raw: string, platform?: string): string {
  try {
    const url = new URL(raw.trim())
    const host = url.hostname.toLowerCase().replace(/^www\./, '')
    const site =
      host === 'douyin.com'
        ? '抖音'
        : host === 'xiaohongshu.com'
          ? '小红书'
          : url.hostname === 'space.bilibili.com'
            ? 'B站'
            : ''
    const path = url.pathname.replace(/\/$/, '')
    const pattern =
      site === '抖音'
        ? /^\/user\/[^/\s]+$/
        : site === 'B站'
          ? /^\/[0-9]+$/
          : /^\/user\/profile\/[^/\s]+$/
    if (
      url.protocol !== 'https:' ||
      url.username ||
      url.password ||
      url.port ||
      !site ||
      !pattern.test(decodeURI(path)) ||
      raw.length > 2048
    )
      return '请填写完整 HTTPS 用户主页，短链接和作品链接不支持'
    if (platform && platform !== site) return '所选平台与主页链接不一致，请核对'
    return ''
  } catch {
    return '请填写完整 HTTPS 用户主页，短链接和作品链接不支持'
  }
}

export function uploadFileIssue(
  file: Pick<File, 'name' | 'size'>,
  kind: 'book' | 'zip' | 'customer' | 'shot'
): string {
  if (!file.size) return '文件为空，请重新选择'
  if (kind === 'shot') {
    if (!/\.(jpe?g|png|gif|webp)$/i.test(file.name))
      return '截图仅支持 JPG、PNG、GIF、WebP，请转换后重新选择'
    if (file.size > 8 * 1024 * 1024) return '单张截图不能超过 8MB，请压缩后重新选择'
  } else if (kind === 'zip') {
    if (!/\.zip$/i.test(file.name)) return '截图压缩包仅支持 .zip'
  } else if (kind === 'customer') {
    if (!/\.(xlsx|csv)$/i.test(file.name)) return '请选择 .xlsx 或 .csv 客户授权表'
    if (file.size > 50 * 1024 * 1024) return '授权表不能超过 50MB，请拆分后上传'
  } else {
    if (!/\.xlsx$/i.test(file.name)) return '请选择 .xlsx 格式的 Excel 工作簿'
    if (file.size > 50 * 1024 * 1024) return '工作簿不能超过 50MB，请拆分后上传'
  }
  return ''
}
