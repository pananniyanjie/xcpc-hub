import type { RouteRecordRaw } from 'vue-router'

export const publicRoutes: RouteRecordRaw[] = [
  {
    path: '/login',
    name: 'login',
    component: () => import('@/pages/public/LoginPage.vue'),
    meta: { title: '工作人员登录' },
  },
  {
    path: '/403',
    name: 'forbidden',
    component: () => import('@/pages/ForbiddenPage.vue'),
    meta: { title: '无权访问' },
  },
  {
    path: '/',
    component: () => import('@/layouts/PublicLayout.vue'),
    children: [
      {
        path: '',
        name: 'portal-home',
        component: () => import('@/pages/public/PortalHome.vue'),
        meta: { title: '赛事主页' },
      },
      {
        path: 'seat',
        name: 'portal-seat',
        component: () => import('@/pages/public/SeatLookupPage.vue'),
        meta: { title: '寻座导航' },
      },
      {
        path: 'board',
        name: 'portal-board',
        component: () => import('@/pages/public/PublicBoardPage.vue'),
        meta: { title: '实时榜单' },
      },
      {
        path: 'photo-live',
        name: 'portal-photo-live',
        component: () => import('@/pages/public/PhotoLivePage.vue'),
        meta: { title: '照片直播' },
      },
      {
        path: 'register',
        name: 'portal-register',
        component: () => import('@/pages/public/RegisterPage.vue'),
        meta: { title: '参赛报名' },
      },
      {
        path: 'verify',
        name: 'portal-verify',
        component: () => import('@/pages/public/VerifyCertPage.vue'),
        meta: { title: '证书核验' },
      },
      {
        path: 'archive/:slug',
        name: 'portal-archive',
        component: () => import('@/pages/public/PublicArchivePage.vue'),
        meta: { title: '赛事公开归档' },
      },
      {
        path: 'downloads',
        name: 'portal-downloads',
        component: () => import('@/pages/public/DownloadsPage.vue'),
        meta: { title: '客户端下载' },
      },
    ],
  },
  { path: '/:pathMatch(.*)*', redirect: '/' },
]
