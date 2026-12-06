import type { RouteRecordRaw } from 'vue-router'

export const consoleRoutes: RouteRecordRaw[] = [
  {
    path: '/console',
    component: () => import('@/layouts/ConsoleLayout.vue'),
    meta: { requiresAuth: true },
    redirect: '/console/overview',
    children: [
      // 赛中运行
      {
        path: 'overview',
        name: 'console-overview',
        component: () => import('@/pages/console/OverviewPage.vue'),
        meta: { title: '赛况总览', perm: 'overview.view' },
      },
      {
        path: 'schedule',
        name: 'console-schedule',
        component: () => import('@/pages/console/SchedulePage.vue'),
        meta: { title: '赛程控制', perm: 'schedule.view' },
      },
      {
        path: 'proctor',
        name: 'console-proctor',
        component: () => import('@/pages/console/ProctorPage.vue'),
        meta: { title: '监考中心', perm: 'proctor.wall' },
      },
      {
        path: 'alerts',
        name: 'console-alerts',
        component: () => import('@/pages/console/AlertsPage.vue'),
        meta: { title: '告警研判', perm: 'alert.view' },
      },
      {
        path: 'tickets',
        name: 'console-tickets',
        component: () => import('@/pages/console/TicketsPage.vue'),
        meta: { title: '求助工单', perm: 'ticket.view' },
      },
      {
        path: 'broadcast',
        name: 'console-broadcast',
        component: () => import('@/pages/console/BroadcastPage.vue'),
        meta: { title: '广播与澄清', perm: 'broadcast.send.room' },
      },
      {
        path: 'screens',
        name: 'console-screens',
        component: () => import('@/pages/console/ScreensPage.vue'),
        meta: { title: '大屏播控', perm: 'screen.control' },
      },
      {
        path: 'balloons',
        name: 'console-balloons',
        component: () => import('@/pages/console/BalloonsPage.vue'),
        meta: { title: '气球派送', perm: 'balloon.view' },
      },
      {
        path: 'prints',
        name: 'console-prints',
        component: () => import('@/pages/console/PrintsPage.vue'),
        meta: { title: '代码打印', perm: 'print.view' },
      },
      {
        path: 'devices',
        name: 'console-devices',
        component: () => import('@/pages/console/DevicesPage.vue'),
        meta: { title: '设备管理', perm: 'device.view' },
      },

      // 赛前准备
      {
        path: 'contest',
        name: 'console-contest',
        component: () => import('@/pages/console/ContestPage.vue'),
        meta: { title: '赛事设置', perm: 'contest.view' },
      },
      {
        path: 'teams',
        name: 'console-teams',
        component: () => import('@/pages/console/TeamsPage.vue'),
        meta: { title: '队伍与报名', perm: 'team.view' }, // copy-ok: ConsoleLayout 按 terms.teamsNav 替换导航与标签页标题
      },
      {
        path: 'teams/:id',
        name: 'console-team-dossier',
        component: () => import('@/pages/console/TeamDossierPage.vue'),
        meta: { title: '参赛档案', perm: 'dossier.view' },
      },
      {
        path: 'groups',
        name: 'console-groups',
        component: () => import('@/pages/console/GroupsPage.vue'),
        meta: { title: '分组与标签', perm: 'contest.view' },
      },
      {
        path: 'orgs',
        name: 'console-orgs',
        component: () => import('@/pages/console/OrgsPage.vue'),
        meta: { title: '学校与单位', perm: 'team.view' },
      },
      {
        path: 'rooms',
        name: 'console-rooms',
        component: () => import('@/pages/console/RoomsPage.vue'),
        meta: { title: '机房与机位', perm: 'room.view' },
      },
      {
        path: 'seating',
        name: 'console-seating',
        component: () => import('@/pages/console/SeatingPage.vue'),
        meta: { title: '排座', perm: 'seat.assign' },
      },
      {
        path: 'materials',
        name: 'console-materials',
        component: () => import('@/pages/console/MaterialsPage.vue'),
        meta: { title: '物料打印', perm: 'team.view' },
      },
      {
        path: 'policy',
        name: 'console-policy',
        component: () => import('@/pages/console/PolicyPage.vue'),
        meta: { title: '考试端策略', perm: 'policy.view' },
      },
      {
        path: 'upstream',
        name: 'console-upstream',
        component: () => import('@/pages/console/UpstreamPage.vue'),
        meta: { title: '评测系统对接', perm: 'contest.edit' },
      },
      {
        path: 'integrations',
        name: 'console-integrations',
        component: () => import('@/pages/console/IntegrationsPage.vue'),
        meta: { title: '转播与外部工具', perm: 'integration.manage' },
      },

      // 赛后归档
      {
        path: 'awards',
        name: 'console-awards',
        component: () => import('@/pages/console/AwardsPage.vue'),
        meta: { title: '评奖', perm: 'award.view' },
      },
      {
        path: 'certs',
        name: 'console-certs',
        component: () => import('@/pages/console/CertsPage.vue'),
        meta: { title: '证书', perm: 'cert.issue' },
      },
      {
        path: 'media',
        name: 'console-media',
        component: () => import('@/pages/console/MediaPage.vue'),
        meta: { title: '影像中心', perm: 'photo.review' },
      },
      {
        path: 'ceremony',
        name: 'console-ceremony',
        component: () => import('@/pages/console/CeremonyPage.vue'),
        meta: { title: '滚榜与颁奖', perm: 'screen.control' },
      },
      {
        path: 'archive',
        name: 'console-archive',
        redirect: { path: '/console/media', query: { tab: 'arch' } },
      },
      {
        path: 'export',
        name: 'console-export',
        component: () => import('@/pages/console/ExportPage.vue'),
        meta: { title: '数据导出', perm: 'export.data' },
      },

      // 系统管理
      {
        path: 'accounts',
        name: 'console-accounts',
        component: () => import('@/pages/console/AccountsPage.vue'),
        meta: { title: '账号与角色', perm: 'account.view' },
      },
      {
        path: 'distribution',
        name: 'console-distribution',
        component: () => import('@/pages/console/DistributionPage.vue'),
        meta: { title: '客户端分发', perm: 'distribution.manage' },
      },
      {
        path: 'audit',
        name: 'console-audit',
        component: () => import('@/pages/console/AuditPage.vue'),
        meta: { title: '操作日志', perm: 'audit.view' },
      },
      {
        path: 'system',
        name: 'console-system',
        component: () => import('@/pages/console/SystemPage.vue'),
        meta: { title: '系统状态', perm: 'system.view' },
      },
    ],
  },
]
