// 管理端公开地址以 /manage/ 为基准。历史路径由两端共用的导航表归一化。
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
        component: './routeFallback',
        hideInMenu: true,
      },
      {
        component: './exception/404',
        path: '/user/*',
      },
    ],
  },
  {
    path: '/',
    name: '工作台',
    component: './dashboard/workplace',
  },
  {
    path: '/quark',
    name: '夸克引入',
    icon: 'cloudSync',
    access: 'canViewQuark',
    routes: [
      {
        path: '/quark',
        component: './routeFallback',
        hideInMenu: true,
      },
      {
        name: '账号提报',
        icon: 'userAdd',
        path: '/quark/accounts',
        component: './quark/accounts',
      },
      {
        name: '终审工作台',
        path: '/quark/review',
        hideInMenu: true,
        access: 'canQuarkInternalAudit',
        component: './quark/review',
      },
      {
        name: '客户评级校准',
        path: '/quark/distribution',
        hideInMenu: true,
        access: 'canQuarkInternalAudit',
        component: './quark/distribution',
      },
      {
        name: '夸克授权',
        icon: 'audit',
        path: '/quark/auth',
        component: './quark/auth',
      },
      {
        name: '高价值账号',
        icon: 'star',
        path: '/quark/highvalue',
        component: './quark/highvalue',
      },
      {
        name: '公共账号池',
        icon: 'inbox',
        path: '/quark/public-pool',
        component: './quark/public-pool',
      },
    ],
  },
  {
    path: '/jd',
    name: '京东业务',
    icon: 'shopping',
    access: 'canViewJd',
    routes: [
      {
        path: '/jd',
        component: './routeFallback',
        hideInMenu: true,
      },
      {
        name: '京东图文',
        icon: 'picture',
        path: '/jd/graphic',
        access: 'canViewJdGraphic',
        component: './jd/graphic',
      },
      {
        name: '图文商品采集与画廊详情',
        path: '/jd/graphic/detail',
        hideInMenu: true,
        access: 'canViewJdGraphic',
        component: './jd/graphic/detail',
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
        name: '视频商品采集与工坊详情',
        path: '/jd/video/detail',
        hideInMenu: true,
        access: 'canViewJdVideo',
        component: './jd/video/detail',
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
  {
    path: '/novel',
    name: '美团小说',
    icon: 'read',
    routes: [
      {
        path: '/novel',
        component: './routeFallback',
        hideInMenu: true,
      },
      {
        name: '书籍管理',
        icon: 'book',
        path: '/novel/books',
        component: './novel/books',
      },
      {
        name: '卷与章节',
        icon: 'unorderedList',
        path: '/novel/chapters',
        component: './novel/chapters',
      },
      {
        name: '在线阅读',
        icon: 'fileText',
        path: '/novel/reader',
        hideInMenu: true,
        component: './novel/reader',
      },
    ],
    access: 'canViewMeituan',
  },
  {
    path: '/suppliers',
    name: '供应商管理',
    access: 'canViewGovernanceSuppliers',
    routes: [
      {
        path: '/suppliers',
        component: './routeFallback',
        hideInMenu: true,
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
        component: './routeFallback',
        hideInMenu: true,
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
  {
    path: '/datacenter',
    name: 'AGI中心',
    access: 'canViewDataCenter',
    routes: [
      {
        path: '/datacenter',
        component: './routeFallback',
        hideInMenu: true,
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
  {
    name: 'AI接口',
    path: '/ai',
    routes: [
      {
        path: '/ai',
        component: './routeFallback',
        hideInMenu: true,
      },
      {
        name: '渠道与定价',
        path: '/ai/channels',
        component: './tech/ai',
      },
      {
        name: '模型与定价',
        path: '/ai/models',
        component: './tech/ai',
        hideInMenu: true,
      },
      {
        name: '项目AI配置',
        path: '/ai/projects',
        component: './tech/ai',
      },
    ],
    access: 'canViewTechCenter',
  },
  {
    name: '平台接口',
    path: '/tech/platform',
    component: './tech/platform',
    access: 'canViewTechCenter',
  },
  {
    path: '/admin',
    name: '系统管理',
    access: 'canAdmin',
    routes: [
      {
        path: '/admin',
        component: './routeFallback',
        hideInMenu: true,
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
    ],
  },
  {
    component: './routeFallback',
    path: '/*',
    hideInMenu: true,
  },
];
