<script setup lang="ts">
import { computed, h, reactive } from "vue"
import type { Component } from "vue"
import { NIcon, useMessage } from "naive-ui"
import type { MenuOption } from "naive-ui"
import {
  CaretDownOutline,
  CaretUpOutline,
  CopyOutline,
  DocumentOutline,
  FolderOpenOutline,
  FolderOutline,
  RefreshOutline,
  TrashOutline,
} from "@vicons/ionicons5"
import { chartColorMap } from "@/utils/chartColors"
import { formatBytes } from "@/utils/format"
import type { DiskNode, DiskSortKey } from "@/types"

const props = defineProps<{
  parent: DiskNode
  rows: DiskNode[]
  total: number
  loading: boolean
  hasMore: boolean
  sortKey: DiskSortKey
  sortDesc: boolean
  selectedPath: string
  hoveredPath: string
  refreshDisabled: boolean
}>()

const emit = defineEmits<{
  (event: "select", path: string): void
  (event: "drill", path: string): void
  (event: "hover", path: string): void
  (event: "sort", key: DiskSortKey): void
  (event: "load-more"): void
  (event: "refresh", path: string): void
  (event: "open-manager", path: string): void
  (event: "move-to-trash", path: string): void
}>()

const notice = useMessage()

const menu = reactive({
  show: false,
  x: 0,
  y: 0,
  openPath: "",
  copyPath: "",
  refreshPath: "",
  trashPath: "",
  isItem: false,
  canRefresh: false,
})

const rowColors = computed(() => chartColorMap(props.parent.children ?? []))
const FALLBACK_BAR_COLOR = "#8c8c8c"

function rowColor(path: string) {
  return rowColors.value.get(path) ?? FALLBACK_BAR_COLOR
}

function renderIcon(component: Component) {
  return () => h(NIcon, null, { default: () => h(component) })
}

const menuOptions = computed<MenuOption[]>(() => {
  const options: MenuOption[] = []
  if (menu.openPath) {
    options.push({
      label: "在文件管理中打开",
      key: "open-manager",
      icon: renderIcon(FolderOpenOutline),
    })
  }
  if (menu.copyPath) {
    options.push({
      label: "复制路径到剪贴板",
      key: "copy-path",
      icon: renderIcon(CopyOutline),
    })
  }
  if (menu.canRefresh) {
    options.push({
      label: menu.isItem ? "刷新选中目录" : "刷新当前目录",
      key: "refresh",
      icon: renderIcon(RefreshOutline),
      disabled: props.refreshDisabled,
    })
  }
  if (menu.trashPath) {
    options.push({
      label: "移至回收站",
      key: "move-to-trash",
      icon: renderIcon(TrashOutline),
    })
  }
  return options
})

function parentDir(path: string) {
  const index = path.lastIndexOf("/")
  return index <= 0 ? "/" : path.slice(0, index)
}

function openMenu(
  event: MouseEvent,
  options: {
    openPath: string
    copyPath?: string
    refreshPath?: string
    trashPath?: string
    isItem: boolean
  },
) {
  menu.openPath = options.openPath
  menu.copyPath = options.copyPath ?? ""
  menu.refreshPath = options.refreshPath ?? ""
  menu.trashPath = options.trashPath ?? ""
  menu.canRefresh = Boolean(options.refreshPath)
  menu.isItem = options.isItem
  menu.x = event.clientX
  menu.y = event.clientY
  menu.show = true
}

function onRowContextMenu(event: MouseEvent, row: DiskNode) {
  event.preventDefault()
  event.stopPropagation()
  openMenu(event, {
    openPath: row.isDir ? row.path : parentDir(row.path),
    copyPath: row.path,
    refreshPath: row.isDir ? row.path : "",
    trashPath: row.path,
    isItem: true,
  })
}

function onBackgroundContextMenu(event: MouseEvent) {
  event.preventDefault()
  event.stopPropagation()
  if (!props.parent.path) return
  openMenu(event, {
    openPath: props.parent.path,
    copyPath: props.parent.path,
    refreshPath: props.parent.path,
    isItem: false,
  })
}

async function copyPath(path: string) {
  try {
    await navigator.clipboard.writeText(path)
    notice.success("已复制路径")
    return
  } catch {
    // 非安全上下文下 clipboard API 不可用，使用临时文本框兜底。
  }
  const textarea = document.createElement("textarea")
  textarea.value = path
  textarea.style.position = "fixed"
  textarea.style.opacity = "0"
  document.body.appendChild(textarea)
  textarea.select()
  const ok = document.execCommand("copy")
  document.body.removeChild(textarea)
  if (ok) {
    notice.success("已复制路径")
  } else {
    notice.error("复制路径失败")
  }
}

function onMenuSelect(key: string | number) {
  menu.show = false
  if (key === "open-manager" && menu.openPath) {
    emit("open-manager", menu.openPath)
  }
  if (key === "copy-path" && menu.copyPath) {
    void copyPath(menu.copyPath)
  }
  if (key === "refresh" && menu.canRefresh && !props.refreshDisabled) {
    emit("refresh", menu.refreshPath)
  }
  if (key === "move-to-trash" && menu.trashPath) {
    emit("move-to-trash", menu.trashPath)
  }
}

function sortBy(key: DiskSortKey) {
  emit("sort", key)
}

function onRowClick(row: DiskNode) {
  if (row.isDir) {
    emit("drill", row.path)
    return
  }
  emit("select", row.path)
}

function percentOf(bytes: number) {
  const total = props.parent.sizeBytes
  if (!total) return 0
  return (bytes / total) * 100
}

function percentLabel(bytes: number) {
  const percent = percentOf(bytes)
  if (percent <= 0) return "0%"
  if (percent < 0.1) return "<0.1%"
  return `${percent >= 10 ? percent.toFixed(0) : percent.toFixed(1)}%`
}

function dateLabel(iso: string) {
  const date = new Date(iso)
  if (!iso || Number.isNaN(date.getTime())) return "-"
  const year = String(date.getFullYear()).padStart(4, "0")
  const month = String(date.getMonth() + 1).padStart(2, "0")
  const day = String(date.getDate()).padStart(2, "0")
  return `${year}/${month}/${day}`
}

function onScroll(event: Event) {
  menu.show = false
  const target = event.target as HTMLElement | null
  if (!target || !props.hasMore || props.loading) return
  if (target.scrollTop + target.clientHeight >= target.scrollHeight - 100) {
    emit("load-more")
  }
}
</script>

<template>
  <div class="disk-list" @contextmenu="onBackgroundContextMenu">
    <div class="disk-list__head">
      <n-button
        text
        size="tiny"
        class="disk-list__sort disk-list__sort--name"
        @click="sortBy('name')"
      >
        名称
        <n-icon
          v-if="sortKey === 'name'"
          :component="sortDesc ? CaretDownOutline : CaretUpOutline"
        />
      </n-button>
      <n-button
        text
        size="tiny"
        class="disk-list__sort disk-list__sort--size"
        @click="sortBy('size')"
      >
        大小
        <n-icon
          v-if="sortKey === 'size'"
          :component="sortDesc ? CaretDownOutline : CaretUpOutline"
        />
      </n-button>
      <n-button
        text
        size="tiny"
        class="disk-list__sort disk-list__sort--items"
        @click="sortBy('items')"
      >
        内容
        <n-icon
          v-if="sortKey === 'items'"
          :component="sortDesc ? CaretDownOutline : CaretUpOutline"
        />
      </n-button>
      <n-button
        text
        size="tiny"
        class="disk-list__sort disk-list__sort--time"
        @click="sortBy('time')"
      >
        已修改
        <n-icon
          v-if="sortKey === 'time'"
          :component="sortDesc ? CaretDownOutline : CaretUpOutline"
        />
      </n-button>
    </div>

    <n-scrollbar class="disk-list__body" @scroll="onScroll">
      <div
        v-for="row in rows"
        :key="row.path"
        class="disk-list__row"
        :class="{
          'disk-list__row--selected': row.path === selectedPath,
          'disk-list__row--hovered': row.path === hoveredPath,
        }"
        @click="onRowClick(row)"
        @contextmenu="onRowContextMenu($event, row)"
        @mouseenter="emit('hover', row.path)"
        @mouseleave="emit('hover', '')"
      >
        <div class="disk-list__name">
          <div
            class="disk-list__bar"
            :style="{
              width: `${percentOf(row.sizeBytes)}%`,
              backgroundColor: rowColor(row.path),
            }"
          />
          <n-icon
            class="disk-list__icon"
            :component="row.isDir ? FolderOutline : DocumentOutline"
            :size="16"
          />
          <n-ellipsis class="disk-list__label">{{ row.name }}</n-ellipsis>
          <span class="disk-list__percent">{{
            percentLabel(row.sizeBytes)
          }}</span>
        </div>
        <div class="disk-list__cell disk-list__cell--size">
          {{ formatBytes(row.sizeBytes) }}
        </div>
        <div class="disk-list__cell disk-list__cell--items">
          {{ row.itemCount.toLocaleString("zh-CN") }} 项
        </div>
        <div class="disk-list__cell disk-list__cell--time">
          {{ dateLabel(row.modTime) }}
        </div>
      </div>

      <div v-if="loading || hasMore" class="disk-list__footer">
        <n-button
          text
          size="tiny"
          :loading="loading"
          :disabled="loading"
          @click="emit('load-more')"
        >
          {{
            loading
              ? "加载中"
              : `加载更多（共 ${total.toLocaleString("zh-CN")} 项）`
          }}
        </n-button>
      </div>
      <div v-else-if="rows.length > 0" class="disk-list__footer">
        共 {{ total.toLocaleString("zh-CN") }} 项
      </div>

      <n-empty
        v-if="!loading && rows.length === 0"
        description="没有可分析的条目"
        style="margin: 48px 0"
      />
    </n-scrollbar>

    <n-dropdown
      trigger="manual"
      :show="menu.show"
      :x="menu.x"
      :y="menu.y"
      :options="menuOptions"
      @select="onMenuSelect"
      @clickoutside="menu.show = false"
    />
  </div>
</template>

<style scoped>
.disk-list {
  display: flex;
  flex-direction: column;
  height: 100%;
  min-height: 0;
  overflow: hidden;
}

.disk-list__head,
.disk-list__row {
  display: grid;
  grid-template-columns: minmax(0, 1fr) 88px 88px 104px;
  align-items: center;
}

.disk-list__head {
  flex: none;
  height: 34px;
  padding: 0 12px;
  border-top: 1px solid var(--n-border-color);
  border-bottom: 1px solid var(--n-border-color);
  font-size: 12px;
  color: var(--n-text-color-3);
}

.disk-list__sort {
  justify-self: end;
}

.disk-list__sort--name {
  justify-self: start;
}

.disk-list__body {
  flex: 1;
  min-height: 0;
}

.disk-list__row {
  height: 36px;
  padding: 0 12px;
  cursor: pointer;
}

.disk-list__row:hover,
.disk-list__row--hovered {
  background: rgba(128, 128, 128, 0.12);
}

.disk-list__row--selected {
  background: rgba(24, 160, 88, 0.16);
}

.disk-list__name {
  position: relative;
  display: flex;
  align-items: center;
  gap: 6px;
  min-width: 0;
  height: 100%;
}

.disk-list__bar {
  position: absolute;
  left: 0;
  bottom: 1px;
  height: 3px;
  max-width: 100%;
  border-radius: 2px;
  background: #8c8c8c;
}

.disk-list__icon {
  flex: none;
  color: var(--n-text-color-3);
}

.disk-list__label {
  flex: 0 1 auto;
  min-width: 0;
  font-size: 13px;
}

.disk-list__percent {
  flex: none;
  font-size: 11px;
  color: var(--n-text-color-3);
  font-variant-numeric: tabular-nums;
}

.disk-list__cell {
  font-size: 12px;
  color: var(--n-text-color-3);
  text-align: right;
  font-variant-numeric: tabular-nums;
  white-space: nowrap;
}

.disk-list__footer {
  padding: 10px 0;
  text-align: center;
  font-size: 12px;
  color: var(--n-text-color-3);
}

@media (max-width: 1199px) {
  .disk-list__head,
  .disk-list__row {
    grid-template-columns: minmax(0, 1fr) 88px 88px;
  }

  .disk-list__sort--time,
  .disk-list__cell--time {
    display: none;
  }
}

@media (max-width: 767px) {
  .disk-list__head,
  .disk-list__row {
    grid-template-columns: minmax(0, 1fr) 88px;
  }

  .disk-list__sort--items,
  .disk-list__cell--items {
    display: none;
  }
}
</style>
