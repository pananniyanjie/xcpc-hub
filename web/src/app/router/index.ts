import { createRouter, createWebHistory } from 'vue-router'
import { consoleRoutes } from './routes.console'
import { mobileRoutes } from './routes.mobile'
import { screenRoutes } from './routes.screen'
import { publicRoutes } from './routes.public'
import { installRouterGuards } from './guards'

export const router = createRouter({
  history: createWebHistory(),
  routes: [...consoleRoutes, ...mobileRoutes, ...screenRoutes, ...publicRoutes],
  scrollBehavior() {
    return { top: 0 }
  },
})

installRouterGuards(router)
