<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, reactive, ref, watch } from "vue"
import { useDialog, useMessage } from "naive-ui"
import {
  FunnelOutline,
  SearchOutline,
  StopOutline,
  SwapVerticalOutline,
  TrashOutline,
} from "@vicons/ionicons5"
import { api, subscribeScan } from "@/api/client"
import FailureDialog from "@/components/FailureDialog.vue"
import { useBreakpoint } from "@/composables/useBreakpoint"
import { formatBytes, formatTime } from "@/utils/format"
import { pickDirectory } from "@/utils/trimApp"
import type {
  FailureInfo,
  TargetedEntry,
  TargetedQuery,
  TargetedReport,
  TargetedTarget,
} from "@/types"

const PAGE_SIZE = 200
const MAX_ENTRIES = 5000

const isMobile = useBreakpoint()
const notice = useMessage()
const dialog = useDialog()

const root = ref("")
const patternsText = ref("")
const excludesText = ref("")
const target = ref<TargetedTarget>("file")
const minSize = ref<number | null>(null)
const maxSize = ref<number | null>(null)
const sizeUnit = ref<"KB" | "MB" | "GB">("MB")
const createdRange = ref<[number, number] | null>(null)
const modifiedRange = ref<[number, number] | null>(null)
const maxDepth = ref<number | null>(null)
const skipHidden = ref(true)

const report = ref<TargetedReport | null>(null)
const entries = ref<TargetedEntry[]>([])
const total = ref(0)
const loadingEntries = ref(false)
const listError = ref("")
const sortKey = ref("size")
const sortDesc = ref(true)
const selected = reactive<Record<string, boolean>>({})
const running = ref(false)
const percent = ref(0)
const message = ref("")
const error = ref("")
const canceled = ref(false)
const taskId = ref("")
const warningVisible = ref(false)
const failureVisible = ref(false)
const failures = ref<FailureInfo[]>([])

let unsubscribe: (() => void) | null = null
let scanSeq = 0
let listSeq = 0

const unitOptions = [
  { label: "KB", value: "KB" },
  { label: "MB", value: "MB" },
  { label: "GB", value: "GB" },
]

const unitMultiplier: Record<"KB" | "MB" | "GB", number> = {
  KB: 1024,
  MB: 1024 ** 2,
  GB: 1024 ** 3,
}

const sortOptions = [
  { label: "按大小", value: "size" },
  { label: "按名称", value: "name" },
  { label: "按修改时间", value: "modified" },
  { label: "按创建时间", value: "created" },
]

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

const hasMore = computed(() => entries.value.length < total.value)

const allLoadedSelected = computed(
  () =>
    entries.value.length > 0 &&
    entries.value.every((entry) => selected[entry.path]),
)

const someLoadedSelected = computed(
  () =>
    !allLoadedSelected.value &&
    entries.value.some((entry) => selected[entry.path]),
)

function clearSelected() {
  for (const key of Object.keys(selected)) delete selected[key]
}

function stop() {
  unsubscribe?.()
  unsubscribe = null
}

function splitPatterns(text: string) {
  return text
    .split(/[,，\n]/)
    .map((item) => item.trim())
    .filter(Boolean)
}

function dayRange(range: [number, number] | null): [number, number] {
  if (!range) return [0, 0]
  const from = new Date(range[0])
  from.setHours(0, 0, 0, 0)
  const to = new Date(range[1])
  to.setHours(23, 59, 59, 999)
  return [from.getTime(), to.getTime()]
}

function buildQuery(): TargetedQuery {
  const multiplier = unitMultiplier[sizeUnit.value]
  const [createdFrom, createdTo] = dayRange(createdRange.value)
  const [modifiedFrom, modifiedTo] = dayRange(modifiedRange.value)
  return {
    root: root.value.trim(),
    patterns: splitPatterns(patternsText.value),
    excludes: splitPatterns(excludesText.value),
    target: target.value,
    minSize: minSize.value ? Math.round(minSize.value * multiplier) : 0,
    maxSize: maxSize.value ? Math.round(maxSize.value * multiplier) : 0,
    createdFrom,
    createdTo,
    modifiedFrom,
    modifiedTo,
    maxDepth: maxDepth.value ? Math.floor(maxDepth.value) : 0,
    skipHidden: skipHidden.value,
  }
}

function applyQueryToForm(query: TargetedQuery) {
  root.value = query.root ?? ""
  patternsText.value = (query.patterns ?? []).join(", ")
  excludesText.value = (query.excludes ?? []).join(", ")
  target.value = query.target ?? "file"
  sizeUnit.value = "MB"
  minSize.value = query.minSize
    ? Number((query.minSize / unitMultiplier.MB).toFixed(2))
    : null
  maxSize.value = query.maxSize
    ? Number((query.maxSize / unitMultiplier.MB).toFixed(2))
    : null
  createdRange.value =
    query.createdFrom > 0 && query.createdTo > 0
      ? [query.createdFrom, query.createdTo]
      : null
  modifiedRange.value =
    query.modifiedFrom > 0 && query.modifiedTo > 0
      ? [query.modifiedFrom, query.modifiedTo]
      : null
  maxDepth.value = query.maxDepth > 0 ? query.maxDepth : null
  skipHidden.value = query.skipHidden ?? true
}

async function chooseDirectory() {
  try {
    const path = await pickDirectory("选择要清理的父目录")
    if (path) root.value = path
  } catch (e) {
    const message =
      e instanceof Error ? e.message : typeof e === "string" ? e : ""
    notice.error(message || "选择目录失败")
  }
}

async function loadEntries(reset: boolean) {
  if (!report.value) return
  if (!reset && (loadingEntries.value || !hasMore.value)) return

  const current = reset ? ++listSeq : listSeq
  const offset = reset ? 0 : entries.value.length
  loadingEntries.value = true
  listError.value = ""
  if (reset) {
    entries.value = []
    total.value = 0
  }

  try {
    const page = await api.targetedEntries({
      offset,
      limit: PAGE_SIZE,
      sort: sortKey.value,
      order: sortDesc.value ? "desc" : "asc",
    })
    if (current !== listSeq) return
    const items = page.items ?? []
    entries.value = reset ? items : [...entries.value, ...items]
    total.value = page.total ?? 0
  } catch (e) {
    if (current !== listSeq) return
    listError.value = e instanceof Error ? e.message : String(e)
  } finally {
    if (current === listSeq) loadingEntries.value = false
  }
}

function onScroll(event: Event) {
  const target = event.target as HTMLElement | null
  if (!target || loadingEntries.value || !hasMore.value) return
  if (target.scrollTop + target.clientHeight >= target.scrollHeight - 120) {
    void loadEntries(false)
  }
}

function toggleAllLoaded(value: boolean) {
  for (const entry of entries.value) {
    selected[entry.path] = value
  }
}

function clearList() {
  listSeq++
  entries.value = []
  total.value = 0
  loadingEntries.value = false
  listError.value = ""
  clearSelected()
}

async function startScan() {
  if (running.value) return
  if (!root.value.trim()) {
    error.value = "请选择或填写要清理的父目录"
    return
  }
  const query = buildQuery()
  if (query.maxSize > 0 && query.minSize > query.maxSize) {
    error.value = "最小大小不能大于最大大小"
    return
  }

  stop()
  scanSeq++
  const seq = scanSeq
  clearList()
  report.value = null
  running.value = true
  error.value = ""
  canceled.value = false
  percent.value = 0
  message.value = "正在启动扫描"

  try {
    const { taskId: id } = await api.startTargetedScan(query)
    if (seq !== scanSeq) return
    taskId.value = id
    unsubscribe = subscribeScan(id, (snap) => {
      if (seq !== scanSeq) return
      percent.value = snap.percent
      message.value = snap.message
      if (snap.status === "running") return

      running.value = false
      stop()
      if (snap.status === "done") {
        report.value = snap.result as TargetedReport
        void loadEntries(true)
      } else if (snap.status === "canceled") {
        message.value = "扫描已取消"
        canceled.value = true
      } else {
        error.value = snap.error ?? "扫描失败"
      }
    })
  } catch (e) {
    if (seq !== scanSeq) return
    error.value = e instanceof Error ? e.message : String(e)
    running.value = false
  }
}

async function cancelScan() {
  if (!running.value || !taskId.value) return
  try {
    await api.cancelTargetedScan(taskId.value)
  } catch (e) {
    error.value = e instanceof Error ? e.message : String(e)
  }
}

async function refreshAfterMove() {
  try {
    report.value = await api.targetedReport()
  } catch {
    report.value = null
  }
  clearList()
  if (report.value) await loadEntries(true)
}

function moveSelected() {
  const paths = selectedPaths.value
  if (paths.length === 0) return
  const bytes = selectedBytes.value
  dialog.warning({
    title: "移至回收站",
    content: `将把 ${paths.length} 项（约 ${formatBytes(bytes)}）移至回收站。`,
    positiveText: "移至回收站",
    negativeText: "取消",
    onPositiveClick: async () => {
      try {
        const result = await api.targetedMoveToTrash(paths)
        if (result.moved > 0) {
          notice.success(`已将 ${result.moved} 项移至回收站`)
        }
        if (result.rejected > 0) {
          notice.warning(`${result.rejected} 项不在扫描结果中，已忽略`)
        }
        if (result.failed > 0) {
          failures.value = result.failedItems ?? []
          failureVisible.value = true
        }
        await refreshAfterMove()
      } catch (e) {
        notice.error(e instanceof Error ? e.message : String(e))
      }
    },
  })
}

watch([sortKey, sortDesc], () => {
  if (!report.value) return
  clearSelected()
  void loadEntries(true)
})

onMounted(async () => {
  try {
    report.value = await api.targetedReport()
    applyQueryToForm(report.value.query)
    await loadEntries(true)
  } catch {
    report.value = null
  }
})

onBeforeUnmount(() => {
  scanSeq++
  listSeq++
  stop()
})
</script>

<template>
  <n-card :bordered="false" style="flex: 1">
    <n-flex vertical :size="16">
      <n-form label-placement="top" :show-feedback="false">
        <n-flex vertical :size="12">
          <n-form-item label="父目录">
            <n-input-group>
              <n-input
                v-model:value="root"
                placeholder="例如 /vol1/1000/Downloads"
                clearable
                :disabled="running"
              />
              <n-button :disabled="running" @click="chooseDirectory">
                选择目录
              </n-button>
            </n-input-group>
          </n-form-item>

          <n-grid :cols="isMobile ? 1 : 3" :x-gap="16" :y-gap="12">
            <n-grid-item>
              <n-form-item label="名称通配符">
                <n-input
                  v-model:value="patternsText"
                  placeholder="*.log 或 关键字，留空匹配全部"
                  clearable
                  :disabled="running"
                />
              </n-form-item>
            </n-grid-item>
            <n-grid-item>
              <n-form-item label="排除规则">
                <n-input
                  v-model:value="excludesText"
                  placeholder="node_modules 或 *.bak"
                  clearable
                  :disabled="running"
                />
              </n-form-item>
            </n-grid-item>
            <n-grid-item>
              <n-form-item label="匹配对象">
                <n-radio-group v-model:value="target" :disabled="running">
                  <n-radio-button value="file">仅文件</n-radio-button>
                  <n-radio-button value="dir">仅目录</n-radio-button>
                  <n-radio-button value="both">文件和目录</n-radio-button>
                </n-radio-group>
              </n-form-item>
            </n-grid-item>
            <n-grid-item>
              <n-form-item label="大小范围">
                <n-flex
                  align="center"
                  :wrap="false"
                  :size="8"
                  style="width: 100%"
                >
                  <n-input-number
                    v-model:value="minSize"
                    :min="0"
                    :show-button="false"
                    placeholder="最小"
                    :disabled="running"
                    style="flex: 1; min-width: 0"
                  />
                  <n-input-number
                    v-model:value="maxSize"
                    :min="0"
                    :show-button="false"
                    placeholder="最大"
                    :disabled="running"
                    style="flex: 1; min-width: 0"
                  />
                  <n-select
                    v-model:value="sizeUnit"
                    :options="unitOptions"
                    :disabled="running"
                    style="width: 78px; flex: none"
                  />
                </n-flex>
              </n-form-item>
            </n-grid-item>
            <n-grid-item>
              <n-form-item label="创建日期">
                <n-date-picker
                  v-model:value="createdRange"
                  type="daterange"
                  clearable
                  :disabled="running"
                  style="width: 100%"
                />
              </n-form-item>
            </n-grid-item>
            <n-grid-item>
              <n-form-item label="修改日期">
                <n-date-picker
                  v-model:value="modifiedRange"
                  type="daterange"
                  clearable
                  :disabled="running"
                  style="width: 100%"
                />
              </n-form-item>
            </n-grid-item>
            <n-grid-item>
              <n-form-item label="最大扫描深度">
                <n-input-number
                  v-model:value="maxDepth"
                  :min="0"
                  :show-button="false"
                  placeholder="0 表示不限"
                  :disabled="running"
                  style="width: 100%"
                />
              </n-form-item>
            </n-grid-item>
            <n-grid-item>
              <n-form-item label="隐藏项">
                <n-checkbox
                  v-model:checked="skipHidden"
                  :disabled="running"
                  size="large"
                >
                  跳过隐藏文件与目录（以 . 开头）
                </n-checkbox>
              </n-form-item>
            </n-grid-item>
          </n-grid>
        </n-flex>
      </n-form>

      <n-flex align="center" justify="space-between" :wrap="true" :size="12">
        <n-flex align="center" :size="12">
          <n-button
            type="primary"
            size="large"
            :loading="running"
            @click="startScan"
          >
            <template #icon>
              <n-icon :component="SearchOutline" />
            </template>
            开始扫描
          </n-button>
          <n-button v-if="running" size="large" @click="cancelScan">
            <template #icon>
              <n-icon :component="StopOutline" />
            </template>
            取消
          </n-button>
        </n-flex>
        <n-text v-if="running" depth="3">{{ message }}</n-text>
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
      <n-alert
        v-if="!running && canceled"
        type="info"
        :bordered="false"
        closable
        @close="canceled = false"
      >
        扫描已取消
      </n-alert>

      <template v-if="report">
        <n-flex align="center" justify="space-between" :wrap="true" :size="12">
          <n-flex align="center" :size="48">
            <n-statistic label="匹配条目" :value="report.totalCount" />
            <n-statistic
              label="匹配大小"
              :value="formatBytes(report.totalBytes)"
            />
            <n-statistic label="已选大小" :value="formatBytes(selectedBytes)" />
          </n-flex>
          <n-button
            type="primary"
            size="large"
            :disabled="selectedPaths.length === 0 || running"
            @click="moveSelected"
          >
            <template #icon>
              <n-icon :component="TrashOutline" />
            </template>
            移至回收站
          </n-button>
        </n-flex>

        <n-alert v-if="report.truncated" type="warning" :bordered="false">
          匹配结果超过 {{ MAX_ENTRIES }} 项，仅保留前 {{ MAX_ENTRIES }}
          项，请缩小筛选范围后重新扫描。
        </n-alert>
        <n-alert
          v-if="report.warnings.length > 0"
          type="warning"
          :bordered="false"
          style="cursor: pointer"
          @click="warningVisible = true"
        >
          有 {{ report.warnings.length }}
          条目录无法读取，已跳过，点击查看明细
        </n-alert>

        <n-flex
          v-if="entries.length > 0"
          align="center"
          justify="space-between"
          :wrap="true"
          :size="12"
        >
          <n-flex align="center" :size="8">
            <n-checkbox
              :checked="allLoadedSelected"
              :indeterminate="someLoadedSelected"
              size="large"
              @update:checked="toggleAllLoaded"
            >
              全选已加载
            </n-checkbox>
            <n-text depth="3">
              已加载 {{ entries.length }} / {{ total }} 项
            </n-text>
          </n-flex>
          <n-flex align="center" :size="8">
            <n-select
              v-model:value="sortKey"
              :options="sortOptions"
              style="width: 130px"
            />
            <n-tooltip>
              <template #trigger>
                <n-button quaternary @click="sortDesc = !sortDesc">
                  <template #icon>
                    <n-icon :component="SwapVerticalOutline" />
                  </template>
                </n-button>
              </template>
              {{
                sortDesc ? "当前降序，点击切换升序" : "当前升序，点击切换降序"
              }}
            </n-tooltip>
          </n-flex>
        </n-flex>

        <n-list
          v-if="entries.length > 0"
          hoverable
          :show-divider="false"
          class="targeted-view__list"
        >
          <n-virtual-list
            :items="entries"
            :item-size="64"
            :item-resizable="false"
            key-field="path"
            :on-scroll="onScroll"
            style="height: 100%"
          >
            <template #default="{ item }">
              <n-list-item style="height: 64px">
                <n-flex
                  align="center"
                  :wrap="false"
                  :size="10"
                  style="width: 100%; min-width: 0"
                >
                  <n-checkbox
                    v-model:checked="selected[item.path]"
                    size="large"
                    style="flex: none"
                  />
                  <n-flex vertical :size="2" style="flex: 1; min-width: 0">
                    <n-flex
                      align="center"
                      :wrap="false"
                      :size="6"
                      style="min-width: 0"
                    >
                      <n-ellipsis
                        style="font-size: 13px; line-height: 18px"
                        :tooltip="{
                          contentStyle: {
                            maxWidth: '520px',
                            wordBreak: 'break-all',
                          },
                        }"
                      >
                        {{ item.name }}
                      </n-ellipsis>
                      <n-tag
                        v-if="item.isDir"
                        size="small"
                        type="warning"
                        :bordered="false"
                        style="flex: none"
                      >
                        目录
                      </n-tag>
                    </n-flex>
                    <n-text
                      depth="3"
                      style="font-size: 11px; line-height: 16px"
                    >
                      <n-ellipsis
                        :tooltip="{
                          contentStyle: {
                            maxWidth: '520px',
                            wordBreak: 'break-all',
                          },
                        }"
                      >
                        {{ item.path }}
                      </n-ellipsis>
                    </n-text>
                  </n-flex>
                  <n-flex vertical align="end" :size="2" style="flex: none">
                    <n-text depth="3" class="targeted-view__size">
                      {{ formatBytes(item.sizeBytes) }}
                    </n-text>
                    <n-text
                      depth="3"
                      style="
                        font-size: 11px;
                        line-height: 16px;
                        white-space: nowrap;
                      "
                    >
                      修改 {{ formatTime(item.modifiedAt) }}
                    </n-text>
                  </n-flex>
                </n-flex>
              </n-list-item>
            </template>
          </n-virtual-list>
        </n-list>

        <n-flex v-if="entries.length > 0 && loadingEntries" justify="center">
          <n-spin size="small" />
        </n-flex>
        <n-flex v-else-if="entries.length > 0 && listError" justify="center">
          <n-button text type="error" size="small" @click="loadEntries(false)">
            {{ listError }}，点击重试
          </n-button>
        </n-flex>
        <n-flex v-else-if="entries.length > 0 && !hasMore" justify="center">
          <n-text depth="3" style="font-size: 12px">已加载全部</n-text>
        </n-flex>

        <n-flex
          v-if="entries.length === 0 && loadingEntries"
          justify="center"
          style="padding: 32px 0"
        >
          <n-spin size="small" />
        </n-flex>
        <n-empty
          v-else-if="entries.length === 0 && !loadingEntries"
          :description="listError || '没有符合条件的文件或目录'"
          style="margin: 48px 0"
        >
          <template #icon>
            <n-icon :component="SearchOutline" />
          </template>
        </n-empty>
      </template>

      <n-empty
        v-else-if="!running"
        description="设置筛选条件后开始扫描"
        style="margin: 48px 0"
      >
        <template #icon>
          <n-icon :component="FunnelOutline" />
        </template>
      </n-empty>
    </n-flex>
  </n-card>

  <n-modal
    v-model:show="warningVisible"
    preset="card"
    title="无法读取的路径"
    :bordered="false"
    style="width: 620px; max-width: calc(100vw - 32px)"
  >
    <n-scrollbar style="max-height: 50vh">
      <div
        v-for="(warning, index) in report?.warnings ?? []"
        :key="index"
        class="targeted-view__warning"
      >
        {{ warning }}
      </div>
    </n-scrollbar>
  </n-modal>

  <FailureDialog v-model:show="failureVisible" :items="failures" />
</template>

<style scoped>
.targeted-view__list {
  height: 420px;
  overflow: hidden;
}

.targeted-view__size {
  font-size: 12px;
  font-variant-numeric: tabular-nums;
  white-space: nowrap;
}

.targeted-view__warning {
  padding: 4px 0;
  font-size: 12px;
  color: var(--n-text-color-2);
  word-break: break-all;
}

@media (max-width: 767px) {
  .targeted-view__list {
    height: 360px;
  }
}
</style>
