// Persisted tool allowlists and timelines may still use the former name.
export function canonicalToolName(name: string): string {
  return name === 'parse_product_or_social_url' ? 'parse_product_url' : name;
}

export function toolDisplayName(name: string): string {
  switch (canonicalToolName(name)) {
    case 'update_plan':
      return '更新执行计划';
    case 'read_skill':
      return '读取技能';
    case 'read_skill_file':
      return '读取技能资料';
    case 'search_mcp_tools':
      return '检索外部工具';
    case 'load_mcp_tool':
      return '加载外部工具';
    case 'read_tool_result':
      return '读取工具结果';
    case 'execute_code':
      return '运行代码';
    case 'parse_product_url':
      return '解析商品链接';
    case 'read_attached_document':
      return '阅读附件文档';
    case 'list_user_products':
      return '查询商品库';
    case 'query_asset_library':
      return '搜索资产库';
    case 'get_prompt_asset_detail':
      return '读取提示词资产详情';
    case 'deconstruct_image':
      return '反推图片提示词';
    case 'get_workshop_state':
      return '读取工作台状态';
    case 'workspace_navigate':
      return '调度工作台视图';
    case 'workspace_load_workshop_product':
      return '载入电商图文';
    case 'trigger_generate':
      return '准备生图';
    case 'trigger_generate_batch':
      return '请求批量生成';
    case 'run_canvas_workflow':
      return '调度画布工作流';
    case 'inspect_canvas_workflow':
      return '读取画布工作流状态';
    case 'set_workshop_arch':
      return '切换拍摄架构';
    case 'inspect_video_media':
      return '探查视频物理规格';
    case 'extract_video_storyboard':
      return '提取全片故事板九宫格';
    case 'extract_video_detailed_frames':
      return '提取关键镜头特写画面';
    default:
      if (name.startsWith('mcp_')) {
        const tool = name.slice(4).split('__')[1]?.replaceAll('_', ' ').trim();
        return tool ? `外部工具 ${tool}` : '外部工具';
      }
      return name;
  }
}
