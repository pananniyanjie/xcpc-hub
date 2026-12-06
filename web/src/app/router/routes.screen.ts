import type { RouteRecordRaw } from 'vue-router'

export const screenRoutes: RouteRecordRaw[] = [
  {
    path: '/screen',
    component: () => import('@/layouts/ScreenLayout.vue'),
    redirect: '/screen/venue',
    children: [
      {
        path: 'venue',
        name: 'screen-venue',
        component: () => import('@/pages/screen/VenueScreen.vue'),
        meta: { title: '赛场大屏' },
      },
      {
        path: 'command',
        name: 'screen-command',
        component: () => import('@/pages/screen/CommandScreen.vue'),
        meta: { title: '指挥大屏' },
      },
    ],
  },
]
