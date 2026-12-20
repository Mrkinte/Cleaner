<script setup lang="ts">
import { computed, onMounted, reactive, ref } from "vue"
import { useDialog, useMessage } from "naive-ui"
import {
  CheckmarkCircleOutline,
  FileTrayOutline,
  FlashOutline,
  TrashOutline,
} from "@vicons/ionicons5"
import { api, subscribeScan } from "@/api/client"
import { formatBytes } from "@/utils/format"
import type { FailureInfo, JunkEntry, JunkKind, JunkReport } from "@/types"

const notice = useMessage()
const dialog = useDialog()

const report = ref<JunkReport | null>(null)
const running = ref(false)
const percent = ref(0)
const message = ref("")
const error = ref("")
const selected = reactive<Record<string, boolean>>({})
const detailVisible = ref(false)
const detailTitle = ref("")
const detailItems = ref<FailureInfo[]>([])

let unsubscribe: (() => void) | null = null

const kindGroups: Array<{ kind: JunkKind; title: string }> = [
  { kind: "windows-thumb", title: "Windows 缩略图缓存" },
  { kind: "windows-ini", title: "Windows 文件夹配置" },
  { kind: "macos-finder", title: "macOS Finder 配置" },
  { kind: "macos-appledouble", title: "macOS 资源分支" },
  { kind: "macos-index", title: "macOS 索引目录" },
  { kind: "macos-meta", title: "macOS 元数据" },
  { kind: "linux-meta", title: "Linux 文件夹配置" },
]

// 配置与元数据类条目删除后会影响显示效果或扩展属性，默认不选中。
const defaultUnchecked: JunkKind[] = [
  "windows-ini",
  "macos-appledouble",
  "macos-meta",
  "linux-meta",
]

const entries = computed(() => report.value?.entries ?? [])

const groups = computed(() =>
  kindGroups
    .map((group) => {
      const rows = entries.value.filter((entry) => entry.kind === group.kind)
      const bytes = rows.reduce((sum, row) => sum + row.sizeBytes, 0)
      return { ...group, rows, bytes }
    })
    .filter((group) => group.rows.length > 0),
)

const selectedPaths = computed(() =>
  entries.value
    .filter((entry) => selected[entry.path])
    .map((entry) => entry.path),
)

const selectedBytes = computed(() =>
  entries.value
    .filter((entry) => selected[entry.path])
    .reduce((sum, entry) => sum + entry.sizeBytes, 0),
)

function applyReport(next: JunkReport) {
  report.value = next
  detailVisible.value = false
  for (const key of Object.keys(selected)) delete selected[key]
  for (const entry of next.entries ?? []) {
    selected[entry.path] = !defaultUnchecked.includes(entry.kind)
  }
}

function stop() {
  unsubscribe?.()
  unsubscribe = null
}

async function start() {
  if (running.value) return
  stop()
  running.value = true
  error.value = ""
  percent.value = 0
  message.value = "正在启动扫描"

  try {
    const { taskId } = await api.startJunkScan()
    unsubscribe = subscribeScan(taskId, (snap) => {
      percent.value = snap.percent
      message.value = snap.message

      if (snap.status === "done") {
        applyReport(snap.result as JunkReport)
        running.value = false
        stop()
      } else if (snap.status === "failed") {
        error.value = snap.error ?? "扫描失败"
        running.value = false
        stop()
      }
    })
  } catch (e) {
    error.value = e instanceof Error ? e.message : String(e)
    running.value = false
  }
}

function isChecked(rows: JunkEntry[]) {
  return rows.length > 0 && rows.every((row) => selected[row.path])
}

function isIndeterminate(rows: JunkEntry[]) {
  const count = rows.filter((row) => selected[row.path]).length
  return count > 0 && count < rows.length
}

function toggleGroup(rows: JunkEntry[], value: boolean) {
  for (const row of rows) selected[row.path] = value
}

function openDetail(title: string, items: FailureInfo[]) {
  detailTitle.value = title
  detailItems.value = items
  detailVisible.value = true
}

function showSkipped() {
  openDetail(
    `${report.value?.skippedCount ?? 0} 项已跳过`,
    (report.value?.skipped ?? []).map((item) => ({
      path: item.path,
      reason: item.isDir
        ? `目录内缺少 ${item.name} 的特征文件`
        : `文件内容与 ${item.name} 的特征不符`,
    })),
  )
}

function removeSelected() {
  if (!report.value || selectedPaths.value.length === 0) return
  const paths = selectedPaths.value
  const requested = new Set(paths)
  dialog.warning({
    title: "确认删除",
    content: `将直接删除 ${paths.length} 项垃圾文件（约 ${formatBytes(selectedBytes.value)}），删除后无法恢复。`,
    positiveText: "直接删除",
    negativeText: "取消",
    positiveButtonProps: { type: "error" },
    onPositiveClick: async () => {
      try {
        const result = await api.junkDelete(paths, true)
        const failed = new Set(result.failedPaths ?? [])
        if (report.value) {
          report.value.entries = report.value.entries.filter(
            (entry) => failed.has(entry.path) || !requested.has(entry.path),
          )
          report.value.totalCount = report.value.entries.length
          report.value.totalBytes = report.value.entries.reduce(
            (sum, entry) => sum + entry.sizeBytes,
            0,
          )
        }
        for (const path of paths) delete selected[path]
        if (result.removed > 0) {
          notice.success(
            `已删除 ${result.removed} 项，释放 ${formatBytes(result.bytes)}`,
          )
        }
        if (result.failed > 0) {
          openDetail(`${result.failed} 项删除失败`, result.failedItems ?? [])
        }
      } catch (e) {
        notice.error(e instanceof Error ? e.message : String(e))
      }
    },
  })
}

onMounted(async () => {
  try {
    applyReport(await api.junkReport())
  } catch {
    report.value = null
  }
})
</script>

<template>
  <n-card :bordered="false" style="flex: 1">
    <n-flex vertical :size="12">
      <n-flex justify="space-between">
        <n-flex align="center" :size="64">
          <n-statistic label="垃圾文件" :value="entries.length" />
          <n-statistic label="选中大小" :value="formatBytes(selectedBytes)" />
        </n-flex>

        <n-flex align="center">
          <n-button
            type="error"
            size="large"
            :loading="running"
            :disabled="selectedPaths.length === 0"
            @click="removeSelected"
          >
            <template #icon>
              <n-icon :component="TrashOutline" />
            </template>
            删除所选
          </n-button>
          <n-button size="large" :loading="running" @click="start()">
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
                ? `扫描完成 · 共找到 ${entries.length} 项，约 ${formatBytes(report.totalBytes)}`
                : "尚未扫描"
          }}
        </n-text>
      </n-flex>
      <n-alert
        v-if="!running && (report?.skippedCount ?? 0) > 0"
        type="warning"
        :bordered="false"
        style="cursor: pointer"
        @click="showSkipped"
      >
        已跳过 {{ report?.skippedCount }} 个同名但特征不符的条目，点击查看路径
      </n-alert>
      <n-alert
        v-if="!running && (report?.warnings.length ?? 0) > 0"
        type="warning"
        :bordered="false"
      >
        有 {{ report?.warnings.length }} 条目录无法读取，已跳过
      </n-alert>

      <n-collapse
        :key="report?.id ?? 'empty'"
        :default-expanded-names="kindGroups.map((group) => group.kind)"
      >
        <n-collapse-item
          v-for="group in groups"
          :key="group.kind"
          :name="group.kind"
          style="margin-top: 12px"
        >
          <template #header>
            <n-flex align="center">
              <n-checkbox
                size="large"
                :checked="isChecked(group.rows)"
                :indeterminate="isIndeterminate(group.rows)"
                @click.stop
                @update:checked="
                  (value: boolean) => toggleGroup(group.rows, value)
                "
              />
              <n-text strong>{{ group.title }}</n-text>
              <n-tag
                v-if="defaultUnchecked.includes(group.kind)"
                size="small"
                type="info"
                :bordered="false"
              >
                默认未选中
              </n-tag>
              <n-text depth="3"
                >{{ group.rows.length }} 项 ·
                {{ formatBytes(group.bytes) }}</n-text
              >
            </n-flex>
          </template>

          <n-list hoverable>
            <n-list-item v-for="row in group.rows" :key="row.path">
              <n-flex
                align="center"
                justify="space-between"
                :wrap="false"
                style="margin-left: 2px; min-width: 0"
              >
                <n-flex
                  align="center"
                  :wrap="false"
                  style="flex: 1; min-width: 0"
                >
                  <n-checkbox
                    v-model:checked="selected[row.path]"
                    size="large"
                    style="flex: none"
                  />
                  <n-ellipsis
                    style="flex: 0 1 auto; min-width: 0"
                    :tooltip="{
                      contentStyle: {
                        maxWidth: '520px',
                        wordBreak: 'break-all',
                      },
                    }"
                  >
                    {{ row.path }}
                  </n-ellipsis>
                  <n-tag :bordered="false" size="small" style="flex: none">
                    {{ row.volume }}
                  </n-tag>
                  <n-tag
                    v-if="row.isDir"
                    size="small"
                    type="warning"
                    :bordered="false"
                    style="flex: none"
                  >
                    目录
                  </n-tag>
                </n-flex>
                <n-text depth="3" style="flex: none">
                  {{ formatBytes(row.sizeBytes) }}
                </n-text>
              </n-flex>
            </n-list-item>
          </n-list>
        </n-collapse-item>
      </n-collapse>

      <n-empty
        v-if="!running && entries.length === 0"
        description="没有发现垃圾文件"
        style="margin: 64px 0"
      >
        <template #icon>
          <n-icon :component="FileTrayOutline" />
        </template>
      </n-empty>
    </n-flex>
  </n-card>

  <n-modal
    v-model:show="detailVisible"
    preset="card"
    :bordered="false"
    :title="detailTitle"
    style="width: 560px; max-width: calc(100vw - 32px)"
  >
    <n-scrollbar style="max-height: 45vh">
      <n-flex vertical :size="12" style="padding-right: 8px">
        <div
          v-for="(item, index) in detailItems"
          :key="`${item.path}-${index}`"
          class="junk-detail__item"
        >
          <n-text class="junk-detail__path">{{ item.path }}</n-text>
          <n-text depth="3" class="junk-detail__reason">{{
            item.reason
          }}</n-text>
        </div>
      </n-flex>
    </n-scrollbar>

    <template #footer>
      <n-flex justify="end">
        <n-button @click="detailVisible = false">知道了</n-button>
      </n-flex>
    </template>
  </n-modal>
</template>

<style scoped>
.junk-detail__item {
  padding-left: 10px;
  border-left: 3px solid transparent;
}

.junk-detail__path {
  display: block;
  line-height: 1.5;
  word-break: break-all;
}

.junk-detail__reason {
  display: block;
  margin-top: 2px;
  font-size: 12px;
  line-height: 1.5;
  word-break: break-all;
}
</style>
