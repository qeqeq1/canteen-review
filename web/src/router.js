import { createRouter, createWebHashHistory } from 'vue-router'

// 使用 hash 路由的原因：
//   1. 产物既可由 Go 托管，也可放在校园网任意子目录
//   2. App WebView 内不需要服务端做 history fallback
const routes = [
  { path: '/', name: 'home', component: () => import('./views/HomeView.vue') },
  {
    path: '/canteen/:id',
    name: 'canteen',
    component: () => import('./views/CanteenView.vue'),
    props: true,
  },
  {
    path: '/stall/:id',
    name: 'stall',
    component: () => import('./views/StallView.vue'),
    props: true,
  },
  { path: '/auth', name: 'auth', component: () => import('./views/AuthView.vue') },
  { path: '/:pathMatch(.*)*', redirect: '/' },
]

export default createRouter({
  history: createWebHashHistory(),
  routes,
  scrollBehavior(to, from, saved) {
    if (saved) return saved
    return { top: 0 }
  },
})
