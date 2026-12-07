import type { RouteRecordRaw } from 'vue-router'

export const mobileRoutes: RouteRecordRaw[] = [
  {
    path: '/m',
    component: () => import('@/layouts/MobileLayout.vue'),
    meta: { requiresAuth: true },
    children: [
      {
        path: '',
        name: 'mobile-home',
        component: () => import('@/pages/mobile/MobileHome.vue'),
        meta: { title: '现场工作台' },
      },
      {
        path: 'runner',
        name: 'mobile-runner',
        component: () => import('@/pages/mobile/RunnerPage.vue'),
        meta: { title: '气球派送', perm: ['balloon.deliver', 'print.view'] },
      },
      {
        path: 'balloon/:id',
        name: 'mobile-balloon',
        component: () => import('@/pages/mobile/BalloonDetailPage.vue'),
        meta: { title: '送达定位', perm: ['balloon.deliver', 'balloon.view'] },
      },
      {
        path: 'alerts/:id',
        name: 'mobile-alert',
        component: () => import('@/pages/mobile/AlertDetailPage.vue'),
        meta: { title: '告警详情', perm: 'alert.view' },
      },
      {
        path: 'photo',
        name: 'mobile-photo',
        component: () => import('@/pages/mobile/PhotoPage.vue'),
        meta: { title: '拍摄清单', perm: 'photo.upload' },
      },
      {
        path: 'proctor',
        name: 'mobile-proctor',
        component: () => import('@/pages/mobile/MobileProctor.vue'),
        meta: { title: '我的机房', perm: 'proctor.wall' },
      },
      {
        path: 'inbox',
        name: 'mobile-inbox',
        component: () => import('@/pages/mobile/InboxPage.vue'),
        meta: { title: '消息与工单' },
      },
      {
        path: 'overview',
        name: 'mobile-overview',
        component: () => import('@/pages/mobile/MobileOverview.vue'),
        meta: { title: '赛事应急', perm: 'overview.view' },
      },
      {
        path: 'coach',
        name: 'mobile-coach',
        component: () => import('@/pages/mobile/CoachPage.vue'),
        meta: { title: '教练工作台', perm: 'coach.view' },
      },
      {
        path: 'seat-swap',
        name: 'mobile-seat-swap',
        component: () => import('@/pages/mobile/SeatSwapPage.vue'),
        meta: { title: '换座 / 绑定机位', perm: 'seat.swap' },
      },
      {
        path: 'scan',
        name: 'mobile-scan',
        component: () => import('@/pages/mobile/ScanPage.vue'),
        meta: { title: '现场扫码' },
      },
      {
        path: 'me',
        name: 'mobile-me',
        component: () => import('@/pages/mobile/MePage.vue'),
        meta: { title: '个人中心' },
      },
    ],
  },
]
