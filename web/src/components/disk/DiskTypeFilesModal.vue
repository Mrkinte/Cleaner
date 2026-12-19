<script setup lang="ts">
import { computed, h, reactive, ref, watch } from "vue"
import type { Component } from "vue"
import { NIcon } from "naive-ui"
import type { DataTableColumns, MenuOption } from "naive-ui"
import { FolderOpenOutline } from "@vicons/ionicons5"
import { api } from "@/api/client"
import { formatBytes, formatDateTime } from "@/utils/format"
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

const columns: DataTableColumns<DiskNode> = [
  { title: "名称", key: "name", minWidth: 160, ellipsis: { tooltip: true } },
  { title: "路径", key: "path", minWidth: 220, ellipsis: { tooltip: true } },
  {
    title: "占用",
    key: "sizeBytes",
    width: 96,
    render: (row) => formatBytes(row.sizeBytes),
  },
  {
    title: "修改时间",
    key: "modTime",
    width: 168,
    render: (row) => formatDateTime(row.modTime),
  },
]

function rowProps(row: DiskNode) {
  return {
    onContextmenu: (event: MouseEvent) => onContextMenu(event, row),
  }
}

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

      <n-data-table
        v-if="items.length > 0"
        :columns="columns"
        :data="items"
        :bordered="false"
        max-height="50vh"
        :row-key="(row: DiskNode) => row.path"
        :row-props="rowProps"
        :on-scroll="onScroll"
      />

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
