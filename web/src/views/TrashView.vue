<script setup lang="ts">
import { computed, ref, watch } from "vue"
import { storeToRefs } from "pinia"
import { useDialog, useMessage } from "naive-ui"
import type { DataTableColumns, DataTableRowKey } from "naive-ui"
import {
  FlashOutline,
  TrashOutline,
  CheckmarkCircleOutline,
} from "@vicons/ionicons5"
import { api } from "@/api/client"
import { useScanStore } from "@/stores/scan"
import { formatBytes, formatDateTime } from "@/utils/format"
import type { TrashEntry } from "@/types"

interface TrashNode extends TrashEntry {
  isLeaf?: boolean
  children?: TrashNode[]
}

const store = useScanStore()
const { running, percent, message, error, report } = storeToRefs(store)
const notice = useMessage()
const dialog = useDialog()

const busy = ref(false)
const checked = ref<DataTableRowKey[]>([])
const expandedKeys = ref<DataTableRowKey[]>([])
const treeRows = ref<TrashNode[]>([])

const rows = computed(() => report.value?.trash ?? [])
const totalBytes = computed(() => report.value?.stats.trashBytes ?? 0)

const columns: DataTableColumns<TrashNode> = [
  { type: "selection" },
  { title: "文件名", key: "name", tree: true, ellipsis: { tooltip: true } },
  {
    title: "删除时间",
    key: "modTime",
    width: 168,
    render: (row) => formatDateTime(row.modTime),
  },
  {
    title: "大小",
    key: "sizeBytes",
    width: 96,
    render: (row) => (row.isDir ? "-" : formatBytes(row.sizeBytes)),
  },
  {
    title: "原始位置",
    key: "originalPath",
    ellipsis: { tooltip: true },
    render: (row) => originalLocation(row),
  },
  {
    title: "类型",
    key: "kind",
    width: 88,
    render: (row) => (row.isDir ? "文件夹" : "文件"),
  },
]

function toNode(entry: TrashEntry): TrashNode {
  return { ...entry, isLeaf: !entry.isDir }
}

function originalLocation(entry: TrashEntry) {
  const raw =
    entry.originalPath || entry.path.replace(/\/\.@#local\/trash(?=\/|$)/, "")
  const match = /^\/vol(\d+)\/[^/]+\/(.*)$/.exec(raw)
  if (!match) return raw
  return `存储空间 ${match[1]}/我的文件/${match[2]}`
}

watch(
  rows,
  (list) => {
    treeRows.value = list.map(toNode)
    checked.value = []
    expandedKeys.value = []
  },
  { immediate: true },
)

async function loadChildren(raw: Record<string, unknown>) {
  const row = raw as unknown as TrashNode
  try {
    const entries = await api.trashEntries(row.path)
    row.children = entries.map(toNode)
    row.isLeaf = row.children.length === 0
  } catch (e) {
    notice.error(e instanceof Error ? e.message : String(e))
  }
}

function selectedPaths(keys: DataTableRowKey[]) {
  const paths = Array.from(new Set(keys.map(String))).sort(
    (a, b) => a.length - b.length,
  )
  const result: string[] = []
  for (const path of paths) {
    if (result.some((parent) => path.startsWith(`${parent}/`))) continue
    result.push(path)
  }
  return result
}

function removeSelected() {
  const paths = selectedPaths(checked.value)
  if (paths.length === 0) return
  dialog.warning({
    title: "确认删除",
    content: `将永久删除 ${paths.length} 项，该操作不可恢复。`,
    positiveText: "永久删除",
    negativeText: "取消",
    positiveButtonProps: { type: "error" },
    onPositiveClick: async () => {
      busy.value = true
      try {
        const result = await api.trashDelete(paths, false)
        notice.success(
          `已删除 ${result.removed} 项，释放 ${formatBytes(result.bytes)}`,
        )
        if (result.failed > 0) {
          notice.warning(`${result.failed} 项删除失败`)
        }
        checked.value = []
        await store.start()
      } catch (e) {
        notice.error(e instanceof Error ? e.message : String(e))
      } finally {
        busy.value = false
      }
    },
  })
}
</script>

<template>
  <n-card :bordered="false" style="flex: 1">
    <n-flex vertical :size="12">
      <n-flex justify="space-between">
        <n-flex align="center" :size="64">
          <n-statistic label="条目" :value="rows.length" />
          <n-statistic label="占用" :value="formatBytes(totalBytes)" />
        </n-flex>

        <n-flex align="center">
          <n-button
            type="error"
            :loading="busy"
            :disabled="checked.length === 0"
            @click="removeSelected"
          >
            <template #icon>
              <n-icon :component="TrashOutline" />
            </template>
            删除所选
          </n-button>
          <n-button :loading="running" @click="store.start()">
            <template #icon>
              <n-icon :component="FlashOutline" />
            </template>
            开始扫描
          </n-button>
        </n-flex>
      </n-flex>

      <n-progress
        v-if="running"
        type="line"
        :percentage="percent"
        :show-indicator="false"
      />
      <n-alert v-if="error" type="error" :bordered="false">
        {{ error }}
      </n-alert>
      <n-flex align="center">
        <n-icon
          v-if="!running && report"
          :component="CheckmarkCircleOutline"
          color="#18a058"
          :size="20"
        />
        <n-text depth="3">
          {{
            running
              ? message
              : report
                ? `扫描完成 · 回收站 ${rows.length} 项`
                : "尚未扫描"
          }}
        </n-text>
      </n-flex>

      <n-data-table
        v-if="treeRows.length"
        style="margin-top: 12px"
        :columns="columns"
        :data="treeRows"
        :bordered="false"
        :scroll-x="640"
        :checked-row-keys="checked"
        :expanded-row-keys="expandedKeys"
        :row-key="(row: TrashNode) => row.path"
        :allow-checking-not-loaded="true"
        :on-load="loadChildren"
        @update:checked-row-keys="(keys: DataTableRowKey[]) => (checked = keys)"
        @update:expanded-row-keys="
          (keys: DataTableRowKey[]) => (expandedKeys = keys)
        "
      />
      <n-empty
        v-else
        :description="running ? '扫描中' : report ? '回收站为空' : '尚未扫描'"
        style="margin: 64px 0"
      >
        <template #icon>
          <n-icon :component="TrashOutline" />
        </template>
      </n-empty>
    </n-flex>
  </n-card>
</template>
