<script setup lang="ts">
import { computed, h, reactive, ref, watch } from "vue"
import type { Component } from "vue"
import { NIcon } from "naive-ui"
import type { MenuOption } from "naive-ui"
import { FolderOpenOutline } from "@vicons/ionicons5"
import { api } from "@/api/client"
import { formatBytes } from "@/utils/format"
import type { DiskNode } from "@/types"

const PAGE_SIZE = 200

const props = defineProps<{
  show: boolean
  path: string
  category: string
  title: string
  version?: string
}>()

const emit = defineEmits<{
  (event: "update:show", value: boolean): void
  (event: "open-manager", path: string): void
}>()

const items = ref<DiskNode[]>([])
const total = ref(0)
const loading = ref(false)
const error = ref("")
let seq = 0

const hasMore = computed(() => items.value.length < total.value)

const menu = reactive({
  show: false,
  x: 0,
  y: 0,
  openPath: "",
})

const menuOptions = computed<MenuOption[]>(() => [
  {
    label: "在文件管理中打开",
    key: "open-manager",
    icon: renderIcon(FolderOpenOutline),
  },
])

function renderIcon(component: Component) {
  return () => h(NIcon, null, { default: () => h(component) })
}

function parentDir(path: string) {
  const index = path.lastIndexOf("/")
  return index <= 0 ? "/" : path.slice(0, index)
}

function onContextMenu(event: MouseEvent, item: DiskNode) {
  event.preventDefault()
  event.stopPropagation()
  menu.openPath = parentDir(item.path)
  menu.x = event.clientX
  menu.y = event.clientY
  menu.show = true
}

function onMenuSelect(key: string | number) {
  menu.show = false
  if (key === "open-manager" && menu.openPath) {
    emit("open-manager", menu.openPath)
  }
}

async function load(reset: boolean) {
  if (!props.category) return
  if (!reset && (loading.value || !hasMore.value)) return

  const current = reset ? ++seq : seq
  const offset = reset ? 0 : items.value.length
  loading.value = true
  if (reset) {
    items.value = []
    total.value = 0
    error.value = ""
  }

  try {
    const page = await api.diskTypeFiles({
      path: props.path,
      category: props.category,
      offset,
      limit: PAGE_SIZE,
    })
    if (current !== seq) return
    const next = page.items ?? []
    items.value = reset ? next : [...items.value, ...next]
    total.value = page.total ?? 0
  } catch (e) {
    if (current !== seq) return
    error.value = e instanceof Error ? e.message : String(e)
  } finally {
    if (current === seq) loading.value = false
  }
}

function onScroll(event: Event) {
  menu.show = false
  const target = event.target as HTMLElement | null
  if (!target || loading.value || !hasMore.value) return
  if (target.scrollTop + target.clientHeight >= target.scrollHeight - 120) {
    void load(false)
  }
}

watch(
  () => [props.show, props.path, props.category, props.version] as const,
  ([show]) => {
    menu.show = false
    if (show) {
      void load(true)
      return
    }
    seq++
    loading.value = false
  },
)
</script>

<template>
  <n-modal
    :show="show"
    preset="card"
    :title="title"
    :bordered="false"
    style="width: 720px; max-width: calc(100vw - 32px)"
    @update:show="emit('update:show', $event)"
  >
    <n-flex vertical :size="8">
      <n-text depth="3"> 共 {{ total.toLocaleString("zh-CN") }} 个文件 </n-text>

      <n-list
        v-if="items.length > 0"
        hoverable
        :show-divider="false"
        style="height: 50vh; overflow: hidden"
      >
        <n-virtual-list
          :items="items"
          :item-size="60"
          :item-resizable="false"
          key-field="path"
          :on-scroll="onScroll"
          style="height: 100%"
        >
          <template #default="{ item }">
            <n-list-item
              style="height: 60px"
              @contextmenu="onContextMenu($event, item)"
            >
              <n-flex vertical :size="2" style="min-width: 0">
                <n-ellipsis style="font-size: 13px; line-height: 18px">
                  {{ item.name }}
                </n-ellipsis>
                <n-text depth="3" style="font-size: 11px; line-height: 16px">
                  <n-ellipsis>{{ item.path }}</n-ellipsis>
                </n-text>
              </n-flex>
              <template #suffix>
                <n-text
                  depth="3"
                  style="
                    font-size: 12px;
                    font-variant-numeric: tabular-nums;
                    white-space: nowrap;
                  "
                >
                  {{ formatBytes(item.sizeBytes) }}
                </n-text>
              </template>
            </n-list-item>
          </template>
        </n-virtual-list>
      </n-list>

      <n-flex v-else-if="loading" justify="center">
        <n-spin size="small" />
      </n-flex>
      <n-empty v-else-if="error" :description="error" />
      <n-empty v-else description="没有该类型的文件" />

      <n-flex v-if="loading && items.length > 0" justify="center">
        <n-spin size="small" />
      </n-flex>
      <n-flex v-else-if="error && items.length > 0" justify="center">
        <n-button text type="error" size="small" @click="load(false)">
          {{ error }}，点击重试
        </n-button>
      </n-flex>
      <n-flex v-else-if="items.length > 0 && !hasMore" justify="center">
        <n-text depth="3" style="font-size: 12px">已加载全部</n-text>
      </n-flex>

      <n-dropdown
        trigger="manual"
        :show="menu.show"
        :x="menu.x"
        :y="menu.y"
        :options="menuOptions"
        @select="onMenuSelect"
        @clickoutside="menu.show = false"
      />
    </n-flex>
  </n-modal>
</template>
