<script setup lang="ts">
import {computed,ref,onMounted,watch} from 'vue'
import {ElMessage} from 'element-plus'
import {Filter,Document,HomeFilled,Download,Check,Close} from '@element-plus/icons-vue'
import {api,download} from './api'
const props=defineProps<{mode:string,user:any,organizations:any[]}>()
const emit=defineEmits<{navigate:[page:string]}>()
const decision=ref(''),downloading=ref(false)
async function downloadLogs(){if(downloading.value)return;downloading.value=true;try{await download('/review-logs.xlsx?decision='+decision.value,'审核日志-'+(decision.value==='APPROVED'?'通过':decision.value==='REJECTED'?'驳回':'全部')+'.xlsx')}catch(e){ElMessage.error((e as Error).message)}finally{downloading.value=false}}
const lastResult=ref(''),filtersOpen=ref(false),org=ref(0),start=ref(''),end=ref('')
const hasFilters=computed(()=>!!(applied.value.org||applied.value.start||applied.value.end))
function resetFilters(){org.value=0;start.value='';end.value='';applied.value={org:0,start:'',end:''};search()}
const rejectOpen=ref(false),rejectReasons=ref<string[]>([]),rejectCustom=ref('')
const rejectionOptions=['粉丝数不符合要求','作品数不符合要求','主页链接无法访问','主页信息与提报不符','账号内容不符合要求','账号已注销或异常','账号内容重复','账号资料不完整']
const rejectionNote=computed(()=>[...rejectReasons.value,rejectCustom.value.trim()].filter(Boolean).join('；'))
function openReject(){if(saving.value||loading.value||!selected.value)return;rejectReasons.value=[];rejectCustom.value='';rejectOpen.value=true}
function toggleReason(reason:string){if(saving.value)return;rejectReasons.value=rejectReasons.value.includes(reason)?rejectReasons.value.filter(r=>r!==reason):[...rejectReasons.value,reason]}
async function submitReject(){if(!rejectionNote.value){ElMessage.warning('请选择驳回原因或填写说明');return}if(rejectionNote.value.length>1000){ElMessage.warning('驳回原因合计不能超过1000字');return}await decide('REJECTED',rejectionNote.value)}

const applied=ref({org:0,start:'',end:''})
const reviewLoadTimeout=30_000
const orgName=computed(()=>props.organizations.find(o=>o.id===applied.value.org)?.name||'全部机构')
function applyFilters(){if(start.value&&end.value&&start.value>end.value){ElMessage.warning('结束日期不能早于开始日期');return}applied.value={org:org.value,start:start.value||'',end:end.value||''};search()}

const items=ref<any[]>([]),selected=ref<any>(null),error=ref(''),loading=ref(false),saving=ref(false),before=ref(0),trail=ref<number[]>([])
const currentAccount=computed(()=>selected.value||{id:0,platform:'',nickname:'',account_id:'',followers:null,works:'',imported_at:'',homepage:''})
let sequence=0
async function load() {
 const seq=++sequence
 loading.value=true
 error.value=''
 if(props.mode==='reviews') selected.value=null
 const params=new URLSearchParams(props.mode==='reviews'
  ? {org_id:String(applied.value.org),start_date:applied.value.start,end_date:applied.value.end}
  : {decision:decision.value,before:String(before.value)})
 try {
  const data=await api((props.mode==='reviews'?'/reviews?':'/review-logs?')+params,'GET',undefined,undefined,reviewLoadTimeout)
  if(seq!==sequence)return
  items.value=data||[]
  selected.value=items.value[0]||null
 } catch(e) {
  if(seq===sequence){items.value=[];selected.value=null;error.value=(e as Error).message}
 } finally {
  if(seq===sequence)loading.value=false
 }
}
function search(){if(saving.value)return;before.value=0;trail.value=[];void load()}
async function decide(decision:string,reviewNote=''){if(saving.value||loading.value||!selected.value)return;if(decision==='REJECTED'&&!reviewNote.trim()){ElMessage.warning('请填写驳回原因');return}saving.value=true;error.value='';try{await api('/accounts/'+selected.value.id+'/review','POST',{decision,note:reviewNote});rejectOpen.value=false;lastResult.value=selected.value.nickname+(decision==='APPROVED'?' · 已通过':' · 已驳回');await load()}catch(e){error.value=(e as Error).message}finally{saving.value=false}}
function next(){if(loading.value||!items.value.length)return;trail.value.push(before.value);before.value=items.value[items.value.length-1].id;void load()}
function previous(){if(loading.value||!trail.value.length)return;before.value=trail.value.pop()||0;void load()}
const date=(value:string)=>new Date(value).toLocaleString('zh-CN',{timeZone:'Asia/Shanghai',hour12:false})
watch(()=>props.mode,search);onMounted(load)
</script>
<template>
<section class="review-page" :class="{'review-workspace':mode==='reviews'}">
 <section v-if="mode==='reviews'" class="review-context">
  <div class="context-pill current-user"><span class="review-user-avatar" aria-hidden="true">{{(user.nickname||user.username).slice(0,1)}}</span><span class="review-user-name"><b>{{user.nickname||user.username}}</b><small>{{user.org_name||'未分配机构'}} · 高级管理员</small></span></div>
  <nav class="context-navigation" aria-label="审核导航"><el-button :icon="Filter" type="primary" :aria-expanded="filtersOpen" :disabled="saving" @click="filtersOpen=!filtersOpen">数据筛选</el-button><el-button :icon="Document" :disabled="saving" @click="emit('navigate','review-logs')">审核日志</el-button><el-button :icon="HomeFilled" :disabled="saving" @click="emit('navigate','accounts')">返回首页</el-button></nav>

  <div class="context-pill filter-summary"><span>筛选</span><b>{{orgName}}</b><span class="pill-divider">|</span><span>{{applied.start||applied.end ? (applied.start||'不限')+' 至 '+(applied.end||'不限') : '全部日期'}}</span></div>
  <div v-if="filtersOpen" class="review-filter-fields"><label>机构<el-select v-model="org" :disabled="saving"><el-option label="全部机构" :value="0"/><el-option v-for="o in organizations.filter(o=>o.kind==='SUPPLIER')" :key="o.id" :label="o.name" :value="o.id"/></el-select></label><label>导入开始日期<el-date-picker v-model="start" type="date" value-format="YYYY-MM-DD" placeholder="开始日期" placement="bottom-start" :disabled="saving"/></label><label>导入结束日期<el-date-picker v-model="end" type="date" value-format="YYYY-MM-DD" placeholder="结束日期" placement="bottom-start" :disabled="saving"/></label><div class="filter-buttons"><el-button type="primary" :disabled="saving" :loading="loading" @click="applyFilters">应用筛选</el-button><el-button :disabled="saving||loading" @click="org=0;start='';end='';applyFilters()">重置</el-button></div><small>按导入时间筛选 · 北京时间</small></div>
  <p v-if="lastResult" class="last-result" role="status" aria-live="polite">{{lastResult}}</p>
 </section>
 <div v-else class="review-heading"><div><p>{{user.role==='SUPER_ADMIN'?'全部机构审核记录':'本机构审核记录'}} · 按审核时间倒序</p></div><div class="log-result-tools"><el-select v-model="decision" aria-label="审核结果" :disabled="downloading" @change="search"><el-option label="全部结果" value=""/><el-option label="通过" value="APPROVED"/><el-option label="驳回" value="REJECTED"/></el-select><el-button :icon="Download" type="primary" :loading="downloading" @click="downloadLogs">下载数据</el-button></div></div>
 <el-alert class="review-error" v-if="error" :title="error" type="error" :closable="false"/>
 <div v-if="mode==='reviews'" class="review-layout" :aria-busy="loading">

  <section v-show="selected" class="panel review-detail"><div class="review-detail-heading"><div class="account-identity"><span class="account-platform-icon" :class="{'is-douyin': currentAccount.platform === '抖音'}"><img v-show="currentAccount.platform === '抖音' || currentAccount.platform === '小红书'" :src="currentAccount.platform === '抖音' ? '/platforms/douyin.png' : '/platforms/xiaohongshu.png'" :alt="currentAccount.platform" /><span v-show="currentAccount.platform !== '抖音' && currentAccount.platform !== '小红书'">{{currentAccount.platform || '账号'}}</span></span><div><h2>{{currentAccount.nickname}}</h2></div></div></div>
   <dl class="review-facts"><div><dt>账号 ID</dt><dd>{{currentAccount.account_id}}</dd></div><div><dt>粉丝数</dt><dd>{{currentAccount.followers==null?'未提供':Number(currentAccount.followers).toLocaleString()}}</dd></div><div><dt>作品数</dt><dd>{{currentAccount.works?.trim()||'未提供'}}</dd></div><div><dt>类目</dt><dd>{{currentAccount.category||'未提供'}}</dd></div><div><dt>提报人</dt><dd>{{currentAccount.reporter||'未提供'}}</dd></div><div><dt>导入时间</dt><dd>{{date(currentAccount.imported_at)}}</dd></div></dl>
   <div class="review-homepage"><div class="homepage-caption"><span class="homepage-link-icon" aria-hidden="true"><svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linecap="round"><path d="m10 13 4-4m-6 6-1 1a4 4 0 0 1-6-6l4-4a4 4 0 0 1 6 0m2 2 1-1a4 4 0 0 1 6 6l-4 4a4 4 0 0 1-6 0" transform="translate(1 1)"/></svg></span><div><h3>账号主页</h3><a v-show="/^https?:\/\//.test(currentAccount.homepage)" class="homepage-url" :href="currentAccount.homepage" target="_blank" rel="noopener noreferrer">{{currentAccount.homepage}}</a><p v-show="!/^https?:\/\//.test(currentAccount.homepage)">未提供有效主页链接</p></div></div><a v-show="/^https?:\/\//.test(currentAccount.homepage)" :href="currentAccount.homepage" target="_blank" rel="noopener noreferrer" :aria-label="'访问'+currentAccount.nickname+'的主页（新窗口打开）'">访问主页 <span aria-hidden="true">↗</span></a><span v-show="!/^https?:\/\//.test(currentAccount.homepage)" class="homepage-unavailable">暂无有效链接</span></div>

   <footer class="review-actions"><span>提交后将自动切换至下一位待审账号</span><el-button :icon="Close" type="danger" :disabled="saving||loading" @click="openReject">审核驳回</el-button><el-button :icon="Check" type="success" :loading="saving" :disabled="loading" @click="decide('APPROVED')">审核通过</el-button></footer>
  </section><section v-show="!selected" class="panel review-detail review-idle" aria-live="polite">
 <div class="idle-topline"><span>审核任务</span><span class="sync-label">{{error?'加载异常':loading?'正在同步':'已同步'}}</span></div>
 <div class="idle-content"><div class="idle-symbol" :class="{warning:error,loading}" aria-hidden="true"><span v-show="loading" class="review-spinner"></span><span v-show="!loading">{{error?'!':hasFilters?'⌕':'✓'}}</span></div><h2>{{error?'暂时无法加载账号':loading?'正在获取待审账号':hasFilters?'没有匹配的待审账号':'待审任务已清空'}}</h2><p>{{error?'请重试加载，已保存的审核结果不受影响。':hasFilters?'试试调整机构或日期，查看其他待审账号。':'新账号入库后，即可在这里继续审核。'}}</p><div class="idle-buttons"><el-button v-show="hasFilters&&!error" type="primary" :disabled="loading" @click="resetFilters">清空筛选</el-button><el-button v-show="error" type="primary" :loading="loading" @click="search">重新加载</el-button><el-button v-show="!hasFilters&&!error&&!loading" type="primary" @click="emit('navigate','review-logs')">查看审核日志</el-button><el-button v-show="!loading" @click="emit('navigate','dashboard')">数据看板 ↗</el-button></div></div>

 </section>
 </div>
 <section v-else class="panel review-log-results" :aria-busy="loading"><div v-if="loading" class="review-log-loading" role="status"><span class="review-spinner" aria-hidden="true"></span>正在加载审核记录</div><el-table :data="items" max-height="58vh" empty-text="暂无审核记录"><el-table-column prop="nickname" label="账号昵称" min-width="150"/><el-table-column prop="account_id" label="账号 ID" min-width="150"/><el-table-column prop="org_name" label="机构" min-width="110"/><el-table-column prop="reviewer" label="审核人" min-width="100"/><el-table-column label="结果" width="90"><template #default="{row}"><el-tag :type="row.decision==='APPROVED'?'success':'danger'">{{row.decision==='APPROVED'?'通过':'驳回'}}</el-tag></template></el-table-column><el-table-column prop="note" label="审核意见" min-width="240"/><el-table-column label="审核时间" width="175"><template #default="{row}">{{date(row.created_at)}}</template></el-table-column></el-table><div class="pager"><el-button :disabled="!trail.length||loading" @click="previous">上一页</el-button><span>第 {{trail.length+1}} 页</span><el-button :disabled="items.length<50||loading" @click="next">下一页</el-button></div></section>
 <el-dialog v-model="rejectOpen" title="请选择驳回理由（或填写自定义）" width="min(760px, 94vw)" top="8vh" append-to-body :close-on-click-modal="false" :close-on-press-escape="!saving" :show-close="!saving" :before-close="(done:any)=>{if(!saving)done()}">
  <p class="reject-account">正在驳回：<strong>{{selected?.nickname}}</strong><span>可选择多个原因</span></p>
  <div class="reject-options"><button v-for="reason in rejectionOptions" :key="reason" :class="{selected:rejectReasons.includes(reason)}" :aria-pressed="rejectReasons.includes(reason)" :disabled="saving" @click="toggleReason(reason)">{{reason}}</button></div>
  <label class="reject-label" for="reject-custom">自定义驳回理由（可选）</label><el-input id="reject-custom" v-model="rejectCustom" :disabled="saving" type="textarea" :rows="3" maxlength="1000" show-word-limit placeholder="填写更具体的说明，可与上方原因组合使用"/>
  <p class="reject-hint">{{rejectionNote.length}} / 1000 字 · 提交后记录原因并切换至下一位待审账号</p>
  <template #footer><el-button :disabled="saving" @click="rejectOpen=false">取消</el-button><el-button type="danger" :loading="saving" :disabled="loading||!rejectionNote||rejectionNote.length>1000" @click="submitReject">提交驳回</el-button></template>
 </el-dialog>

</section>
</template>
<style scoped>
.review-page{width:100%;min-width:0;margin:0 auto;color:#293b53;box-sizing:border-box}
.review-workspace{max-width:1120px;display:flex;flex-direction:column;align-items:stretch;gap:24px;padding:0 0 32px}
.review-context{box-sizing:border-box;width:100%;background:#ffffff;border:1px solid #e5eaf1;border-radius:16px;padding:24px 28px;display:grid;grid-template-columns:minmax(0,1fr) auto;gap:14px 20px;box-shadow:0 3px 16px #283c5605}
.current-user{display:flex;align-items:center;gap:11px;min-width:0}.review-user-avatar{width:36px;height:36px;display:grid;place-items:center;border-radius:11px;background:#eef3fb;color:#6783ae;font-size:16px;font-weight:600}.review-user-name{display:flex;flex-direction:column;gap:4px}.review-user-name b{font-size:15px;font-weight:600}.review-user-name small{font-size:12px;color:#8b98aa}
.context-navigation{display:flex;align-items:center;gap:8px;flex-wrap:wrap}.context-navigation :deep(.el-button){margin:0;height:40px;border-radius:10px;box-shadow:none;padding:0 16px;font-size:14px}.context-navigation :deep(.el-button--primary){background:#edf3ff;color:#456fb0;border-color:#cfddf4}
.filter-summary{display:flex;align-items:center;flex-wrap:wrap;gap:8px;font-size:13px;color:#8391a5;grid-column:1/-1}.filter-summary b{font-weight:500;color:#50657f}.pill-divider{color:#ccd4df}.last-result{grid-column:1/-1;margin:0;color:#46876c;font-size:11px;padding-top:10px;border-top:1px solid #edf1f6}
.review-filter-fields{grid-column:1/-1;display:grid;grid-template-columns:repeat(3,minmax(0,1fr));gap:12px;padding-top:16px;border-top:1px solid #edf1f6}.review-filter-fields label{display:flex;flex-direction:column;gap:8px;font-size:12px;color:#7f8da2}.review-filter-fields :deep(.el-select),.review-filter-fields :deep(.el-date-editor){width:100%}.review-filter-fields small{grid-column:1/-1;color:#92a0b0;font-size:11px}
.review-layout{width:100%;min-width:0}.review-detail{box-sizing:border-box;width:100%;padding:0!important;margin:0!important;border:1px solid #dfe6f0;border-radius:18px;overflow:hidden;background:#fff;box-shadow:0 10px 35px #263e5c07;animation:review-enter .22s ease-out}
.review-detail-heading{display:flex;align-items:center;justify-content:space-between;gap:20px;padding:clamp(30px,4vh,48px) 36px;background:radial-gradient(ellipse at 10% 0%,#edf3ff 0%,#f9fbff 48%,#fff 85%);border-bottom:1px solid #edf1f6}.account-identity{display:flex;align-items:center;gap:16px;min-width:0}.account-identity>div{min-width:0}.review-detail-heading h2{font-size:32px;line-height:1.3;margin:0;letter-spacing:-.5px;overflow-wrap:anywhere;color:#293d59}
.review-facts{display:grid;grid-template-columns:1.1fr 1fr .8fr 1.4fr;margin:0 36px;padding:clamp(30px,4vh,46px) 0;border-bottom:1px solid #edf1f6;gap:20px}.review-facts>div{min-width:0;position:relative}.review-facts>div+div::before{content:"";position:absolute;left:-10px;top:0;bottom:0;width:1px;background:#e6ecf4}.review-facts dt{font-size:14px;color:#8d9bae;margin-bottom:9px}.review-facts dd{font-size:17px;line-height:1.5;color:#4c617c;margin:0;overflow-wrap:anywhere;font-variant-numeric:tabular-nums}.review-facts>div:nth-child(2) dd{font-size:32px;font-weight:600;color:#345580;white-space:nowrap;line-height:1.2}.review-facts>div:nth-child(4) dd{font-size:15px}
.review-homepage{margin:0 36px;display:flex;align-items:center;justify-content:space-between;gap:20px;padding:clamp(28px,4vh,44px) 0;background:transparent}.homepage-caption{display:flex;align-items:center;gap:12px}.homepage-link-icon{width:36px;height:36px;display:grid;place-items:center;border-radius:10px;background:#f0f4fa;color:#7086a8}.homepage-link-icon svg{width:19px;height:19px}.review-homepage h3{font-size:16px;margin:0 0 4px;font-weight:600;color:#354a66}.review-homepage p{margin:0;font-size:11px;color:#8a99ad;line-height:1.6}.review-homepage a{display:inline-flex;align-items:center;gap:14px;white-space:nowrap;color:#3568c5;background:#f5f8ff;border:1px solid #dce6f8;padding:13px 20px;border-radius:10px;font-size:14px;font-weight:600;text-decoration:none;transition:background .16s,border-color .16s}.review-homepage a span{font-size:17px;line-height:1}.review-homepage a:hover{background:#eaf1ff;border-color:#adc6f0}.review-homepage a:focus-visible{outline:2px solid #628cee;outline-offset:3px}.homepage-unavailable{font-size:12px;color:#98a3b3}


.review-actions{margin-top:0;display:flex;align-items:center;justify-content:flex-end;gap:10px;padding:26px 36px;background:#fafbfd;border-top:1px solid #eaf0f6}.review-actions>span{margin-right:auto;color:#98a5b7;font-size:13px;line-height:1.6}.review-actions :deep(.el-button){height:46px;min-width:132px;font-size:15px;margin:0;border-radius:8px;box-shadow:none;font-weight:500}.review-actions :deep(.el-button--success){background:#3c826c;color:#fff;border-color:#3c826c}.review-actions :deep(.el-button--success:hover){background:#31715d}.review-actions :deep(.el-button--danger){background:#fff;color:#bc7381;border-color:#e7d4d9}
.idle-topline{display:flex;justify-content:space-between;padding:18px 26px;border-bottom:1px solid #edf1f6;font-size:12px;color:#8494aa}.idle-content{text-align:center;padding:55px 25px 60px}.idle-symbol{display:grid;place-items:center;width:52px;height:52px;border-radius:16px;margin:0 auto 18px;background:#edf6f0;color:#4d9476;font-size:25px}.idle-symbol.warning{background:#fff4e9;color:#b68751}.idle-symbol.loading{background:#eef4ff;color:#4b78d5}.review-spinner{display:block;width:22px;height:22px;border:2px solid #dce7fa;border-top-color:#4b78d5;border-radius:50%;animation:review-spin .75s linear infinite}.idle-topline .sync-label{display:inline-flex;align-items:center;gap:7px}.idle-topline .sync-label::before{content:"";width:7px;height:7px;border-radius:50%;background:#8fb0ef}@keyframes review-spin{to{transform:rotate(360deg)}}.review-log-results{position:relative}.review-log-loading{display:flex;align-items:center;justify-content:center;gap:10px;min-height:54px;color:#7186a5;font-size:13px;border-bottom:1px solid #edf1f6}.review-log-loading .review-spinner{width:16px;height:16px;border-width:2px}.idle-content h2{font-size:20px;margin:0 0 12px}.idle-content p{font-size:12px;line-height:1.8;color:#8c9cb1;margin:0 auto 24px;max-width:450px}.idle-buttons{display:flex;gap:10px;justify-content:center;flex-wrap:wrap}.idle-buttons :deep(.el-button){margin:0;border-radius:8px}.review-heading{display:flex;align-items:center;justify-content:space-between;gap:20px;margin-bottom:18px}.review-heading p{font-size:12px;color:#8999ae;margin:0}.log-result-tools{display:flex;gap:12px;align-items:center}.log-result-tools .el-select{width:150px}
@keyframes review-enter{from{opacity:0;transform:translateY(5px)}to{opacity:1;transform:translateY(0)}}
@media(prefers-reduced-motion:reduce){.review-detail{animation:none}.review-homepage a{transition:none}}
@media(max-width:760px){.review-context{grid-template-columns:1fr;padding:18px}.context-navigation{grid-column:1}.review-filter-fields{grid-template-columns:1fr}.review-detail-heading{padding:22px 20px}.review-detail-heading h2{font-size:22px}.review-facts{grid-template-columns:repeat(2,minmax(0,1fr));margin:0 20px;gap:20px}.review-facts>div:nth-child(3)::before{display:none}.review-homepage{margin:0 20px;flex-wrap:wrap}.review-actions{padding:16px 20px;flex-wrap:wrap}.review-actions>span{width:100%}.review-heading{align-items:flex-start;flex-direction:column}}
.reject-account{display:flex;align-items:center;gap:6px;color:#71839a;font-size:13px;margin:0 0 18px}.reject-account strong{color:#34475f}.reject-account>span{margin-left:auto;font-size:11px;color:#95a2b3}.reject-options{display:grid;grid-template-columns:repeat(2,minmax(0,1fr));gap:12px;margin-bottom:22px}.reject-options button{display:flex;align-items:center;justify-content:space-between;text-align:left;font:inherit;font-size:14px;line-height:1.5;color:#41536c;background:white;border:1px solid #e1e8f2;border-radius:10px;padding:16px;cursor:pointer;box-shadow:none}.reject-options button:hover{border-color:#b7cbe9;background:#f8faff}.reject-options button.selected{border-color:#da8694;background:#fff5f6;color:#b95b6e}.reject-options button:focus-visible{outline:2px solid #678fc5;outline-offset:2px}.reject-label{display:block;font-size:12px;color:#71839a;margin-bottom:9px}.reject-hint{font-size:11px;color:#94a1b2;line-height:1.6;margin:12px 0 0}@media(max-width:540px){.reject-options{grid-template-columns:1fr;gap:8px}.reject-options button{padding:12px}.reject-account{flex-wrap:wrap}}
.account-platform-icon{width:64px;height:64px;flex:none;display:flex;align-items:center;justify-content:center;overflow:hidden;border-radius:15px;background:#eef3fb;color:#6783ae;font-size:12px}
.account-platform-icon img{display:block;width:100%;height:100%;object-fit:contain;flex:none}
.account-platform-icon.is-douyin{border-radius:50%;background:#000}
.account-platform-icon.is-douyin img{width:127%;height:127%;max-width:none}
@media(max-width:760px){.account-platform-icon{width:44px;height:44px;border-radius:12px}}
.homepage-caption{min-width:0;flex:1}.homepage-caption>div{min-width:0}.homepage-link-icon{flex-shrink:0}
.review-homepage .homepage-url{display:block;white-space:normal;overflow-wrap:anywhere;padding:0;border:0;border-radius:0;background:transparent;font-size:14px;line-height:1.6;font-weight:400;color:#6584af}
.review-homepage .homepage-url:hover{background:transparent;text-decoration:underline;color:#3268d5}
@media(max-width:760px){
 .review-detail-heading h2{font-size:25px}
 .review-facts{padding:24px 0}.review-facts dd{font-size:15px}.review-facts>div:nth-child(2) dd{font-size:27px}
 .review-homepage{padding:24px 0}.review-actions{padding:20px}.review-actions :deep(.el-button){min-width:116px;height:42px}
 .context-navigation :deep(.el-button){height:36px;padding:0 12px;font-size:13px}
}
</style>
