import type { App } from 'vue'
import zhCn from 'element-plus/es/locale/lang/zh-cn'
// 注意：仅全局安装反馈服务与登录/壳层基础组件；页面重组件（Table、DatePicker、Drawer 等）在所属视图按需局部导入，避免首屏冗余打包。
import { provideGlobalConfig } from 'element-plus/es/components/config-provider/index'
import { ElLoading } from 'element-plus/es/components/loading/index'
import { ElMessage } from 'element-plus/es/components/message/index'
import { ElMessageBox } from 'element-plus/es/components/message-box/index'
import { ElAlert } from 'element-plus/es/components/alert/index'
import { ElButton } from 'element-plus/es/components/button/index'
import { ElForm, ElFormItem } from 'element-plus/es/components/form/index'
import { ElIcon } from 'element-plus/es/components/icon/index'
import { ElInput } from 'element-plus/es/components/input/index'

// 与全局组件及反馈弹窗对应的样式，确保 ElMessage / ElMessageBox / v-loading 样式始终生效。
import 'element-plus/es/components/base/style/css'
import 'element-plus/es/components/alert/style/css'
import 'element-plus/es/components/button/style/css'
import 'element-plus/es/components/form/style/css'
import 'element-plus/es/components/form-item/style/css'
import 'element-plus/es/components/icon/style/css'
import 'element-plus/es/components/input/style/css'
import 'element-plus/es/components/loading/style/css'
import 'element-plus/es/components/message/style/css'
import 'element-plus/es/components/message-box/style/css'

export { ElMessage, ElMessageBox }

const plugins = [
  ElAlert,
  ElButton,
  ElForm,
  ElFormItem,
  ElIcon,
  ElInput,
  ElLoading,
  ElMessage,
  ElMessageBox
]

export function installElement(app: App) {
  provideGlobalConfig({ locale: zhCn }, app, true)
  for (const plugin of plugins) app.use(plugin)
}
