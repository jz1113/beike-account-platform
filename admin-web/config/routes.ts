/**
 * 贝壳AIGC内容管理平台 - 纯净业务作业 + 独立治理 + 中台总控四分区路由配置
 */
export default [
  {
    path: '/user',
    layout: false,
    routes: [
      {
        path: '/user/login',
        name: '登录',
        component: './user/login',
      },
      {
        path: '/user',
        redirect: '/user/login',
      },
      {
        component: './exception/404',
        path: '/user/*',
      },
    ],
  },
  {
    path: '/dashboard/workplace',
    name: '工作台',
    component: './dashboard/workplace',
  },
  {
    path: '/dashboard',
    redirect: '/dashboard/workplace',
  },

  // 1. 阿里业务 -> 子项目：夸克引入（纯粹业务作业）
  {
    path: '/ali',
    name: '阿里业务',
    icon: 'cloudSync',
    access: 'canViewAli',
    routes: [
      {
        path: '/ali',
        redirect: '/ali/quark/accounts',
      },
      {
        path: '/ali/quark',
        name: '夸克引入',
        icon: 'cloudSync',
        access: 'canViewQuark',
        routes: [
          {
            path: '/ali/quark',
            redirect: '/ali/quark/accounts',
          },
          {
            name: '账号提报',
            icon: 'userAdd',
            path: '/ali/quark/accounts',
            component: './quark/accounts',
          },
          {
            name: '终审工作台',
            path: '/ali/quark/review',
            hideInMenu: true,
            access: 'canQuarkInternalAudit',
            component: './quark/review',
          },
          {
            name: '客户评级校准',
            path: '/ali/quark/distribution',
            hideInMenu: true,
            access: 'canQuarkInternalAudit',
            component: './quark/distribution',
          },
          {
            name: '夸克授权',
            icon: 'audit',
            path: '/ali/quark/auth',
            component: './quark/auth',
          },
          {
            name: '高价值账号',
            icon: 'star',
            path: '/ali/quark/highvalue',
            component: './quark/highvalue',
          },
        ],
      },
    ],
  },

  // 2. 美团业务 -> 子项目：美团小说（纯粹业务作业）
  {
    path: '/meituan',
    name: '美团业务',
    icon: 'book',
    access: 'canViewMeituan',
    routes: [
      {
        path: '/meituan',
        redirect: '/meituan/novel/books',
      },
      {
        path: '/meituan/novel',
        name: '美团小说',
        icon: 'read',
        routes: [
          {
            path: '/meituan/novel',
            redirect: '/meituan/novel/books',
          },
          {
            name: '书籍管理',
            icon: 'book',
            path: '/meituan/novel/books',
            component: './novel/books',
          },
          {
            name: '卷与章节',
            icon: 'unorderedList',
            path: '/meituan/novel/chapters',
            component: './novel/chapters',
          },
          {
            name: '在线阅读',
            icon: 'fileText',
            path: '/meituan/novel/reader',
            hideInMenu: true,
            component: './novel/reader',
          },
        ],
      },
    ],
  },

  // 3. 京东业务 -> 子项目：京东图文 / 京东视频（二级直达纯业务作业）
  {
    path: '/jd',
    name: '京东业务',
    icon: 'shopping',
    access: 'canViewJd',
    routes: [
      {
        path: '/jd',
        redirect: '/jd/graphic',
      },
      {
        name: '京东图文',
        icon: 'picture',
        path: '/jd/graphic',
        access: 'canViewJdGraphic',
        component: './jd/graphic',
      },
      {
        name: '图文质检工作台',
        path: '/jd/graphic/audit',
        hideInMenu: true,
        access: 'canAuditData',
        component: './jd/graphic/audit',
      },
      {
        name: '京东视频',
        icon: 'videoCamera',
        path: '/jd/video',
        access: 'canViewJdVideo',
        component: './jd/video',
      },
      {
        name: '视频质检工作台',
        path: '/jd/video/audit',
        hideInMenu: true,
        access: 'canAuditData',
        component: './jd/video/audit',
      },
    ],
  },

  // 4. 独立业务治理区（业务侧与超管侧统一为「2 项供应商管理 + 2 项业务规则」标准样板）
  {
    path: '/suppliers',
    name: '供应商管理',
    access: 'canViewGovernanceSuppliers',
    routes: [
      {
        path: '/suppliers',
        redirect: '/suppliers/orgs',
      },
      {
        name: '合作机构',
        path: '/suppliers/orgs',
        component: './governance/suppliers/orgs',
      },
      {
        name: '人员账号',
        path: '/suppliers/members',
        component: './governance/suppliers/members',
      },
    ],
  },
  {
    path: '/rules',
    name: '业务规则',
    access: 'canViewGovernanceRules',
    routes: [
      {
        path: '/rules',
        redirect: '/rules/config',
      },
      {
        name: '规则与模板',
        path: '/rules/config',
        component: './governance/rules/config',
      },
      {
        name: '数据底库',
        path: '/rules/databank',
        access: 'canViewGovernanceRules',
        component: './governance/rules/databank',
      },
    ],
  },

  // 旧路径平滑兼容重定向（精确透传对应业务线参数，严防 404）
  { path: '/suppliers/overview', redirect: '/suppliers/orgs?biz=all' },
  { path: '/rules/admission', redirect: '/rules/config' },
  { path: '/rules/templates', redirect: '/rules/config?tab=templates' },
  { path: '/rules/distribution', redirect: '/ali/quark/distribution' },
  { path: '/rules/history', redirect: '/rules/databank?tab=history' },
  {
    path: '/rules/dedup-check',
    redirect: '/rules/databank?tab=history&dedup=1',
  },
  { path: '/rules/library', redirect: '/rules/databank?tab=library' },
  { path: '/ali/quark/dashboard', redirect: '/dashboard/workplace' },
  { path: '/ali/quark/records', redirect: '/ali/quark/accounts' },
  { path: '/ali/quark/manage', redirect: '/suppliers/orgs?biz=quark_account' },
  { path: '/ali/quark/manage/logs', redirect: '/admin/logs' },
  {
    path: '/ali/quark/manage/rules',
    redirect: '/rules/config?biz=quark_account',
  },
  {
    path: '/ali/quark/manage/suppliers',
    redirect: '/suppliers/orgs?biz=quark_account',
  },
  { path: '/ali/quark/database', redirect: '/rules/databank' },
  { path: '/ali/quark/orgs', redirect: '/suppliers/orgs?biz=quark_account' },
  { path: '/meituan/novel/dashboard', redirect: '/dashboard/workplace' },
  {
    path: '/meituan/novel/manage',
    redirect: '/suppliers/orgs?biz=meituan_novel',
  },
  {
    path: '/meituan/novel/manage/suppliers',
    redirect: '/suppliers/orgs?biz=meituan_novel',
  },
  { path: '/meituan/novel/manage/logs', redirect: '/admin/logs' },
  {
    path: '/meituan/novel/manage/rules',
    redirect: '/rules/config?biz=meituan_novel',
  },
  { path: '/jd/graphic/contents', redirect: '/jd/graphic' },
  { path: '/jd/graphic/dashboard', redirect: '/dashboard/workplace' },
  { path: '/jd/graphic/manage', redirect: '/suppliers/orgs?biz=jd_graphic' },
  {
    path: '/jd/graphic/manage/suppliers',
    redirect: '/suppliers/orgs?biz=jd_graphic',
  },
  { path: '/jd/graphic/manage/logs', redirect: '/admin/logs' },
  {
    path: '/jd/graphic/manage/rules',
    redirect: '/rules/config?biz=jd_graphic',
  },
  { path: '/jd/video/contents', redirect: '/jd/video' },
  { path: '/jd/video/dashboard', redirect: '/dashboard/workplace' },
  { path: '/jd/video/manage', redirect: '/suppliers/orgs?biz=jd_video' },
  {
    path: '/jd/video/manage/suppliers',
    redirect: '/suppliers/orgs?biz=jd_video',
  },
  { path: '/jd/video/manage/logs', redirect: '/admin/logs' },
  {
    path: '/jd/video/manage/rules',
    redirect: '/rules/config?biz=jd_video',
  },
  { path: '/quark-account', redirect: '/ali/quark/accounts' },
  { path: '/quark-account/accounts', redirect: '/ali/quark/accounts' },
  { path: '/quark-account/review', redirect: '/ali/quark/review' },
  { path: '/quark-account/auth', redirect: '/ali/quark/auth' },
  { path: '/quark-account/highvalue', redirect: '/ali/quark/highvalue' },
  { path: '/quark-account/dashboard', redirect: '/dashboard/workplace' },
  { path: '/quark-account/database', redirect: '/rules/databank' },
  {
    path: '/quark-account/orgs',
    redirect: '/suppliers/orgs?biz=quark_account',
  },
  { path: '/quark-account/distribution', redirect: '/ali/quark/distribution' },
  {
    path: '/quark-account/templates',
    redirect: '/rules/config?biz=quark_account',
  },
  { path: '/meituan-novel', redirect: '/meituan/novel/books' },
  { path: '/meituan-novel/books', redirect: '/meituan/novel/books' },
  { path: '/meituan-novel/chapters', redirect: '/meituan/novel/chapters' },
  { path: '/meituan-novel/reader', redirect: '/meituan/novel/reader' },
  { path: '/novel/books', redirect: '/meituan/novel/books' },
  { path: '/novel/chapters', redirect: '/meituan/novel/chapters' },
  { path: '/novel/reader', redirect: '/meituan/novel/reader' },
  { path: '/jd-graphic', redirect: '/jd/graphic' },
  { path: '/jd-graphic/contents', redirect: '/jd/graphic' },
  { path: '/jd-graphic/audit', redirect: '/jd/graphic/audit' },
  { path: '/jd-video', redirect: '/jd/video' },
  { path: '/jd-video/contents', redirect: '/jd/video' },
  { path: '/jd-video/audit', redirect: '/jd/video/audit' },
  { path: '/admin/suppliers', redirect: '/suppliers/orgs?biz=all' },

  // 5. AGI中心（平台管理部 + 内部业务线负责人按项目隔离可见）
  {
    path: '/datacenter',
    name: 'AGI中心',
    access: 'canViewDataCenter',
    routes: [
      {
        path: '/datacenter',
        redirect: '/datacenter/skills',
      },
      {
        name: 'Skill总控',
        path: '/datacenter/skills',
        component: './datacenter/skills',
      },
      {
        name: 'AI知识库',
        path: '/datacenter/materials',
        component: './datacenter/materials',
      },
    ],
  },
  { path: '/datacenter/projects', redirect: '/tech/ai/projects' },
  { path: '/ai-center', redirect: '/datacenter/skills' },
  { path: '/ai-center/skills', redirect: '/datacenter/skills' },
  { path: '/ai-center/materials', redirect: '/datacenter/materials' },

  // 6. API（仅平台管理部可见，将 AI 接口拆分为 4 项二级子菜单 + 平台接口，去掉重复算力页）
  {
    path: '/tech',
    name: 'API',
    access: 'canViewTechCenter',
    routes: [
      {
        path: '/tech',
        redirect: '/tech/ai/channels',
      },
      {
        name: 'AI接口',
        path: '/tech/ai',
        routes: [
          {
            path: '/tech/ai',
            redirect: '/tech/ai/channels',
          },
          {
            name: '渠道与密钥',
            path: '/tech/ai/channels',
            component: './tech/ai',
          },
          {
            name: '模型与定价',
            path: '/tech/ai/models',
            component: './tech/ai',
          },
          {
            name: '项目AI配置',
            path: '/tech/ai/projects',
            component: './tech/ai',
          },
          {
            name: '算力卡密',
            path: '/tech/ai/keys',
            component: './tech/ai',
          },
        ],
      },
      {
        name: '平台接口',
        path: '/tech/platform',
        component: './tech/platform',
      },
      {
        path: '/tech/commercial',
        redirect: '/tech/ai/keys',
      },
      {
        path: '/tech/models',
        redirect: '/tech/ai/models',
      },
      {
        path: '/tech/tasks',
        redirect: '/tech/ai/channels',
      },
      {
        path: '/tech/gateway',
        redirect: '/tech/platform',
      },
      {
        path: '/tech/keys',
        redirect: '/tech/platform?tab=registry',
      },
      {
        path: '/tech/debug',
        redirect: '/tech/platform?tab=meituan&sub=debug',
      },
      {
        path: '/tech/logs',
        redirect: '/admin/logs?category=api',
      },
    ],
  },

  // 个人页已收纳至右上角头像弹窗，旧地址平滑回到工作台
  { path: '/account', redirect: '/dashboard/workplace' },
  { path: '/account/center', redirect: '/dashboard/workplace' },
  { path: '/account/settings', redirect: '/dashboard/workplace' },

  // 7. 系统管理（仅平台管理部可见）
  {
    path: '/admin',
    name: '系统管理',
    access: 'canAdmin',
    routes: [
      {
        path: '/admin',
        redirect: '/admin/users',
      },
      {
        path: '/admin/users',
        name: '内部部门与账号',
        component: './admin/users',
      },
      {
        path: '/admin/logs',
        name: '全平台操作日志',
        component: './admin/logs',
      },
      {
        path: '/admin/settings',
        name: '注册与邮件设置',
        component: './admin/c-users',
      },
      {
        path: '/admin/c-users',
        redirect: '/admin/settings',
      },
    ],
  },

  {
    path: '/',
    redirect: '/dashboard/workplace',
  },
  {
    component: './exception/404',
    path: '/*',
  },
];
