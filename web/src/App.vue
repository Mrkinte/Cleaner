<script setup lang="ts">
import { computed, h, onMounted, ref } from "vue"
import type { Component } from "vue"
import { useRoute, useRouter } from "vue-router"
import { NIcon, dateZhCN, zhCN } from "naive-ui"
import type { MenuOption } from "naive-ui"
import {
  ArchiveOutline,
  CubeOutline,
  FileTrayOutline,
  SearchOutline,
  PieChartOutline,
  TrashBinOutline,
  InformationCircleOutline,
  MenuOutline,
  SettingsOutline,
  TrashOutline,
} from "@vicons/ionicons5"
import BrandBlock from "@/components/BrandBlock.vue"
import ThemeToggle from "@/components/ThemeToggle.vue"
import { useBreakpoint } from "@/composables/useBreakpoint"
import { loadPrimaryColor, useTheme } from "@/composables/useTheme"

const SIDEBAR_COLLAPSED_KEY = "cleaner.sidebarCollapsed"

const isMobile = useBreakpoint()
const drawer = ref(false)
const collapsed = ref(localStorage.getItem(SIDEBAR_COLLAPSED_KEY) === "true")
const route = useRoute()
const router = useRouter()
const { theme, themeOverrides } = useTheme()

onMounted(() => {
  void loadPrimaryColor()
})

function renderIcon(component: Component) {
  return () => h(NIcon, null, { default: () => h(component) })
}

const menuOptions: MenuOption[] = [
  { label: "卸载残留", key: "dashboard", icon: renderIcon(TrashBinOutline) },
  { label: "Docker", key: "docker", icon: renderIcon(CubeOutline) },
  { label: "垃圾文件", key: "junk", icon: renderIcon(FileTrayOutline) },
  { label: "定向清理", key: "targeted", icon: renderIcon(SearchOutline) },
  { label: "空间分析", key: "disk", icon: renderIcon(PieChartOutline) },
  { label: "回收站", key: "trash", icon: renderIcon(TrashOutline) },
  { label: "隔离区", key: "quarantine", icon: renderIcon(ArchiveOutline) },
  { label: "设置", key: "settings", icon: renderIcon(SettingsOutline) },
  { label: "关于", key: "about", icon: renderIcon(InformationCircleOutline) },
]

const active = computed(() => String(route.name ?? "dashboard"))

const siderContentStyle = computed(() =>
  collapsed.value ? "padding: 16px 0" : "padding: 16px 8px",
)
const fixedHeight = computed(() => route.name === "disk")
const desktopContentStyle = computed(() =>
  fixedHeight.value
    ? "padding: 24px; height: 100%; box-sizing: border-box; display: flex; flex-direction: column; overflow: hidden"
    : "padding: 24px; min-height: 100%; display: flex; flex-direction: column",
)
const mobileContentStyle = computed(() =>
  fixedHeight.value
    ? "padding: 16px 8px; height: 100%; box-sizing: border-box; display: flex; flex-direction: column; overflow: hidden"
    : "padding: 16px 8px; min-height: 100%; display: flex; flex-direction: column",
)

function navigate(key: string) {
  drawer.value = false
  void router.push({ name: key })
}

function setCollapsed(value: boolean) {
  collapsed.value = value
  localStorage.setItem(SIDEBAR_COLLAPSED_KEY, String(value))
}
</script>

<template>
  <n-config-provider
    :theme="theme"
    :theme-overrides="themeOverrides"
    :locale="zhCN"
    :date-locale="dateZhCN"
  >
    <n-global-style />
    <n-message-provider>
      <n-dialog-provider>
        <n-layout
          v-if="!isMobile"
          has-sider
          class="app"
          @contextmenu.prevent=""
        >
          <n-layout-sider
            class="app__sider"
            bordered
            :collapsed="collapsed"
            :collapsed-width="64"
            :width="208"
            collapse-mode="width"
            show-trigger="bar"
            :native-scrollbar="false"
            :content-style="siderContentStyle"
            @update:collapsed="setCollapsed"
          >
            <n-flex
              vertical
              justify="space-between"
              style="height: calc(100vh - 32px)"
            >
              <n-flex vertical>
                <BrandBlock :collapsed="collapsed" />
                <n-menu
                  :collapsed="collapsed"
                  :collapsed-width="64"
                  :collapsed-icon-size="22"
                  :value="active"
                  :options="menuOptions"
                  @update:value="navigate"
                />
              </n-flex>
              <ThemeToggle :collapsed="collapsed" />
            </n-flex>
          </n-layout-sider>
          <n-layout
            :native-scrollbar="false"
            :content-style="desktopContentStyle"
          >
            <router-view />
          </n-layout>
        </n-layout>

        <n-layout v-else class="app" :native-scrollbar="false">
          <n-layout-header bordered>
            <n-flex
              align="center"
              justify="space-between"
              style="margin: 0 12px"
            >
              <BrandBlock />
              <n-flex align="center">
                <ThemeToggle icon-only />
                <n-button quaternary @click="drawer = true">
                  <template #icon>
                    <n-icon :component="MenuOutline" />
                  </template>
                </n-button>
              </n-flex>
            </n-flex>
          </n-layout-header>
          <n-layout
            :native-scrollbar="false"
            :content-style="mobileContentStyle"
          >
            <router-view />
          </n-layout>
        </n-layout>

        <n-drawer v-model:show="drawer" :width="240" placement="left">
          <n-drawer-content body-content-style="padding: 8px">
            <n-menu
              :value="active"
              :options="menuOptions"
              @update:value="navigate"
            />
          </n-drawer-content>
        </n-drawer>
      </n-dialog-provider>
    </n-message-provider>
  </n-config-provider>
</template>

<style scoped>
.app__sider :deep(.n-layout-toggle-bar) {
  height: 48px;
  top: calc(50% - 24px);
}

.app__sider :deep(.n-layout-toggle-bar__top),
.app__sider :deep(.n-layout-toggle-bar__bottom) {
  height: 26px;
}

.app__sider :deep(.n-layout-toggle-bar__bottom) {
  top: 22px;
}
</style>
