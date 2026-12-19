<script setup lang="ts">
import { computed, h } from "vue"
import { NIcon } from "naive-ui"
import type { MenuOption } from "naive-ui"
import { MoonOutline, SunnyOutline } from "@vicons/ionicons5"
import { useTheme } from "@/composables/useTheme"

const { mode, setMode } = useTheme()

withDefaults(defineProps<{ iconOnly?: boolean; collapsed?: boolean }>(), {
  iconOnly: false,
  collapsed: false,
})

const dark = computed(() => mode.value === "dark")

const options = computed<MenuOption[]>(() => [
  {
    key: "theme",
    label: dark.value ? "亮色模式" : "暗色模式",
    icon: () =>
      h(NIcon, null, {
        default: () => h(dark.value ? SunnyOutline : MoonOutline),
      }),
  },
])

function toggle() {
  setMode(dark.value ? "light" : "dark")
}
</script>

<template>
  <n-button v-if="iconOnly" quaternary @click="toggle">
    <template #icon>
      <n-icon :component="dark ? SunnyOutline : MoonOutline" />
    </template>
  </n-button>
  <n-menu
    v-else
    :value="null"
    :options="options"
    :collapsed="collapsed"
    :collapsed-width="64"
    :collapsed-icon-size="22"
    @update:value="toggle"
  />
</template>
