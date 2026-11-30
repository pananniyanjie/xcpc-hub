import { createRouter, createWebHistory } from 'vue-router'

export const router = createRouter({
  history: createWebHistory('/'),
  scrollBehavior(to, from, savedPosition) {
    if (savedPosition) return savedPosition
    if (to.name === 'home' && to.hash) {
      const target = document.getElementById(to.hash.slice(1))
      if (target) {
        const offset = parseFloat(window.getComputedStyle(target).scrollMarginTop) || 0
        return { el: target, top: offset }
      }
    }
    if (to.name === 'home' || to.path !== from.path) return { top: 0 }
  },
  routes: [
    {
      path: '/',
      name: 'home',
      component: () => import('@/modules/landing/LandingView.vue'),
      meta: { title: '竞赛协同平台', hideNavbar: true },
    },
    {
      path: '/portal',
      name: 'portal',
      component: () => import('@/modules/portal/PortalView.vue'),
      meta: { title: '公众门户 & 寻座导航 & 实时榜' },
    },
    {
      path: '/downloads',
      name: 'downloads',
      component: () => import('@/modules/downloads/DownloadsView.vue'),
      meta: { title: '客户端与工具统一网页下载中心 (LAN P2P)' },
    },
    {
      path: '/login',
      name: 'login',
      component: () => import('@/modules/auth/LoginView.vue'),
      meta: { title: '统一角色身份登录' },
    },
    {
      path: '/team',
      name: 'team',
      component: () => import('@/modules/views/TeamView.vue'),
      meta: { title: '参赛队伍专属工作台' },
    },
    {
      path: '/coach',
      name: 'coach',
      component: () => import('@/modules/views/CoachView.vue'),
      meta: { title: '带队教练专属视图' },
    },
    {
      path: '/proctor',
      name: 'proctor',
      component: () => import('@/modules/views/ProctorView.vue'),
      meta: { title: '智能监考与视频取证台' },
    },
    {
      path: '/photo',
      name: 'photo',
      component: () => import('@/modules/views/PhotoView.vue'),
      meta: { title: '摄影中心冲奖清单与实拍上传' },
    },
    {
      path: '/admin',
      name: 'admin',
      component: () => import('@/modules/admin/AdminView.vue'),
      meta: { title: '综合赛务与超级控制后台' },
    },
    {
      path: '/screen/command',
      name: 'screen-command',
      component: () => import('@/modules/screen/CommandScreenView.vue'),
      meta: { title: '指挥中心三口轮播监控大屏' },
    },
    {
      path: '/screen',
      name: 'screen',
      component: () => import('@/modules/screen/VenueScreenView.vue'),
      meta: { title: '赛场与直播多场景播控大屏' },
    },
    {
      path: '/rider',
      name: 'rider',
      component: () => import('@/modules/rider/RiderView.vue'),
      meta: { title: '骑手与志愿者扫码计球终端' },
    },
    {
      path: '/:pathMatch(.*)*',
      redirect: '/',
    },
  ],
})

router.afterEach((to) => {
  const title = to.meta?.title ? `${to.meta.title} - XCPC-Hub` : 'XCPC-Hub 全流程数字化办赛协同中枢'
  document.title = title
})
