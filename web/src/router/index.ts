import { createRouter, createWebHistory } from "vue-router"
import type { RouteRecordRaw } from "vue-router"
import { appBase } from "@/utils/base"

const routes: RouteRecordRaw[] = [
  {
    path: "/",
    name: "dashboard",
    component: () => import("@/views/DashboardView.vue"),
  },
  {
    path: "/docker",
    name: "docker",
    component: () => import("@/views/DockerView.vue"),
  },
  {
    path: "/junk",
    name: "junk",
    component: () => import("@/views/JunkView.vue"),
  },
  {
    path: "/disk",
    name: "disk",
    component: () => import("@/views/DiskView.vue"),
  },
  {
    path: "/targeted",
    name: "targeted",
    component: () => import("@/views/TargetedView.vue"),
  },
  {
    path: "/trash",
    name: "trash",
    component: () => import("@/views/TrashView.vue"),
  },
  {
    path: "/quarantine",
    name: "quarantine",
    component: () => import("@/views/QuarantineView.vue"),
  },
  {
    path: "/settings",
    name: "settings",
    component: () => import("@/views/SettingsView.vue"),
  },
  {
    path: "/about",
    name: "about",
    component: () => import("@/views/AboutView.vue"),
  },
]

export default createRouter({
  history: createWebHistory(appBase()),
  routes,
})
