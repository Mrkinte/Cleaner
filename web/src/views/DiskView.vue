<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from "vue"
import { useRoute, useRouter } from "vue-router"
import {
  ArrowUpOutline,
  RefreshOutline,
  SettingsOutline,
  StopOutline,
} from "@vicons/ionicons5"
import { useDialog, useMessage } from "naive-ui"
import type { ScrollbarInst } from "naive-ui"
import { api, subscribeScan } from "@/api/client"
import DiskCategoryModal from "@/components/disk/DiskCategoryModal.vue"
import DiskChart from "@/components/disk/DiskChart.vue"
import DiskList from "@/components/disk/DiskList.vue"
import DiskTypeChart from "@/components/disk/DiskTypeChart.vue"
import DiskTypeFilesModal from "@/components/disk/DiskTypeFilesModal.vue"
import { useBreakpoint } from "@/composables/useBreakpoint"
import { fileTypeLabel } from "@/utils/fileTypes"
import { formatBytes, formatTime } from "@/utils/format"
import { openInFileManager } from "@/utils/trimApp"
import type {
  DiskCategory,
  DiskNode,
  DiskReport,
  DiskSortKey,
  DiskTypeReport,
} from "@/types"

const isMobile = useBreakpoint()
const route = useRoute()
const router = useRouter()
const notice = useMessage()
const dialog = useDialog()

const LIST_LIMIT = 100

const virtual = ref<DiskNode | null>(null)
const trail = ref<DiskNode[]>([])
const report = ref<DiskReport | null>(null)
const selectedPath = ref("")
const hoveredPath = ref("")
const running = ref(false)
const drilling = ref(false)
const loadingOverview = ref(false)
const percent = ref(0)
const message = ref("")
const error = ref("")
const canceled = ref(false)
const taskId = ref("")
const warningVisible = ref(false)
const crumbScroll = ref<ScrollbarInst | null>(null)

const listRows = ref<DiskNode[]>([])
const listTotal = ref(0)
const listLoading = ref(false)
const listSortKey = ref<DiskSortKey>("size")
const listSortDesc = ref(true)

const chartMode = ref<"tree" | "type">("tree")
const typeReport = ref<DiskTypeReport | null>(null)
const typeLoading = ref(false)
const typeError = ref("")
const typeModalVisible = ref(false)
const typeModalCategory = ref("")
const typeModalPath = ref("")

const categories = ref<DiskCategory[]>([])
const categoryModalVisible = ref(false)

let unsubscribe: (() => void) | null = null
let scanSeq = 0
let drillSeq = 0
let listSeq = 0
let typeSeq = 0
let pendingDrill = false
let pendingChildRefresh = false

const viewNode = computed(() =>
  trail.value.length > 0 ? trail.value[trail.value.length - 1] : virtual.value,
)

const crumbs = computed(() => {
  const items = [{ label: "存储空间", index: -2 }]
  const root = virtual.value
  // 单卷时以卷为根，避免多出一层。
  if (root && root.path !== "") {
    items.push({ label: root.name, index: -1 })
  }
  trail.value.forEach((node, index) => {
    items.push({ label: node.name, index })
  })
  return items
})

const warningCount = computed(() => report.value?.warnings?.length ?? 0)
const lastScanText = computed(() =>
  report.value?.finishedAt ? formatTime(report.value.finishedAt) : "",
)
const listHasMore = computed(() => listRows.value.length < listTotal.value)

async function scrollCrumbsToEnd() {
  await nextTick()
  crumbScroll.value?.scrollTo({ left: Number.MAX_SAFE_INTEGER })
}

watch(
  () => viewNode.value?.path,
  () => void scrollCrumbsToEnd(),
)

async function loadTypes() {
  const node = viewNode.value
  const seq = ++typeSeq
  typeError.value = ""
  if (!node) {
    typeReport.value = null
    typeLoading.value = false
    return
  }
  typeReport.value = null
  typeLoading.value = true
  try {
    const result = await api.diskTypes(node.path)
    if (seq !== typeSeq) return
    typeReport.value = result
  } catch (e) {
    if (seq !== typeSeq) return
    typeReport.value = null
    typeError.value = e instanceof Error ? e.message : String(e)
  } finally {
    if (seq === typeSeq) typeLoading.value = false
  }
}

watch(
  () => [chartMode.value, viewNode.value?.path ?? "", report.value?.id ?? ""],
  () => {
    if (chartMode.value === "type") void loadTypes()
  },
)

function openTypeFiles(category: string) {
  typeModalPath.value = viewNode.value?.path ?? ""
  typeModalCategory.value = category
  typeModalVisible.value = true
}

async function loadCategories() {
  try {
    const result = await api.diskCategories()
    categories.value = result.categories ?? []
  } catch (e) {
    error.value = e instanceof Error ? e.message : String(e)
  }
}

function onCategoriesSaved(list: DiskCategory[]) {
  categories.value = list
  if (chartMode.value === "type") void loadTypes()
}

function handleCategoryQuery() {
  if (route.query.categories !== "1") return
  categoryModalVisible.value = true
  const rest = { ...route.query }
  delete rest.categories
  void router.replace({ path: route.path, query: rest })
}

watch(() => route.query.categories, handleCategoryQuery)

const hasChartData = computed(() => {
  const node = viewNode.value
  if (!node) return false
  return (node.children?.length ?? 0) > 0
})

const hasTypeData = computed(
  () =>
    (typeReport.value?.totalBytes ?? 0) > 0 &&
    (typeReport.value?.types.length ?? 0) > 0,
)

const typeModalTitle = computed(
  () => `${fileTypeLabel(typeModalCategory.value, categories.value)}文件`,
)

const emptyChartText = computed(() => {
  if (running.value || loadingOverview.value) return message.value
  const node = viewNode.value
  if (node && node.isDir && node.itemCount > 0) {
    return "子项占比均小于最小显示角度，请在列表中查看"
  }
  return "该目录没有内容"
})

function buildVirtual(nodes: DiskNode[], rep: DiskReport): DiskNode {
  return {
    name: "存储空间",
    path: "",
    sizeBytes: rep.totalBytes,
    itemCount: rep.totalCount,
    modTime: rep.finishedAt,
    isDir: true,
    children: nodes,
  }
}

function stop() {
  unsubscribe?.()
  unsubscribe = null
}

async function loadList(reset: boolean) {
  const node = viewNode.value
  if (!node) {
    listRows.value = []
    listTotal.value = 0
    return
  }
  if (
    !reset &&
    (listLoading.value || listRows.value.length >= listTotal.value)
  ) {
    return
  }
  if (reset) {
    listRows.value = []
    listTotal.value = 0
  }
  const seq = ++listSeq
  const offset = reset ? 0 : listRows.value.length
  listLoading.value = true
  try {
    const page = await api.diskChildren({
      path: node.path,
      sort: listSortKey.value,
      desc: listSortDesc.value,
      offset,
      limit: LIST_LIMIT,
    })
    if (seq !== listSeq) return
    const items = page.items ?? []
    listRows.value = reset ? items : [...listRows.value, ...items]
    listTotal.value = page.total ?? 0
  } catch (e) {
    if (seq !== listSeq) return
    if (reset) {
      listRows.value = []
      listTotal.value = 0
    }
    error.value = e instanceof Error ? e.message : String(e)
  } finally {
    if (seq === listSeq) listLoading.value = false
  }
}

function resetList() {
  void loadList(true)
}

async function reloadCurrentView() {
  if (trail.value.length === 0) {
    try {
      const overview = await api.diskOverview()
      if (overview.scanned && overview.report) {
        report.value = overview.report
        const roots = overview.report.roots ?? []
        virtual.value =
          roots.length === 1 ? roots[0] : buildVirtual(roots, overview.report)
        resetList()
      }
    } catch (e) {
      error.value = e instanceof Error ? e.message : String(e)
    }
    return
  }
  await goCrumb(trail.value.length - 1)
}

function applyReport(rep: DiskReport) {
  report.value = rep
  const roots = rep.roots ?? []

  if (pendingChildRefresh) {
    void reloadCurrentView()
    return
  }

  if (pendingDrill) {
    const node = roots[0]
    trail.value = node
      ? [...trail.value.slice(0, -1), node]
      : trail.value.slice(0, -1)
    resetList()
    return
  }

  virtual.value = roots.length === 1 ? roots[0] : buildVirtual(roots, rep)
  trail.value = []
  selectedPath.value = ""
  hoveredPath.value = ""
  resetList()
}

function rollbackDrill() {
  if (pendingDrill) trail.value = trail.value.slice(0, -1)
  pendingDrill = false
  pendingChildRefresh = false
}

async function start(root: string, drill: boolean, keepView = false) {
  if (running.value) return
  stop()

  const seq = ++scanSeq
  drillSeq++
  running.value = true
  canceled.value = false
  error.value = ""
  percent.value = 0
  message.value = "正在启动扫描"
  pendingDrill = drill
  pendingChildRefresh = keepView

  try {
    const { taskId: id } = await api.startDiskScan(root)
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
        applyReport(snap.result as DiskReport)
        pendingDrill = false
        pendingChildRefresh = false
      } else if (snap.status === "canceled") {
        canceled.value = true
        message.value = "扫描已取消"
        rollbackDrill()
      } else {
        error.value = snap.error ?? "扫描失败"
        rollbackDrill()
      }
    })
  } catch (e) {
    if (seq !== scanSeq) return
    error.value = e instanceof Error ? e.message : String(e)
    running.value = false
    rollbackDrill()
  }
}

function refresh() {
  if (running.value || drilling.value) return
  void start("", false)
}

function refreshPath(path: string) {
  if (running.value || drilling.value) return
  if (!path) return
  selectedPath.value = ""
  hoveredPath.value = ""
  const current = viewNode.value?.path ?? ""
  if (path === current) {
    if (trail.value.length > 0) {
      void start(path, true)
    } else {
      void start(path, false, true)
    }
    return
  }
  void start(path, false, true)
}

function recyclePathIssue(path: string) {
  const parts = path.split("/").filter(Boolean)
  if (parts.length < 3 || !/^vol\d+$/.test(parts[0])) {
    return "该位置不建议删除，如确需删除，请前往文件管理器中操作。"
  }
  if (!/^\d+$/.test(parts[1])) {
    return "该位置不建议删除，如确需删除，请前往文件管理器中操作。"
  }
  if (
    parts[2].startsWith(".") ||
    parts[2].startsWith("@") ||
    parts.includes(".@#local")
  ) {
    return "该位置不建议删除，如确需删除，请前往文件管理器中操作。"
  }
  return ""
}

function moveToTrash(path: string) {
  const issue = recyclePathIssue(path)
  if (issue) {
    dialog.warning({
      title: "不建议删除",
      content: issue,
      positiveText: "知道了",
    })
    return
  }
  const name = path.slice(path.lastIndexOf("/") + 1)
  dialog.warning({
    title: "移至回收站",
    content: `确定将「${name}」移至回收站？`,
    positiveText: "移至回收站",
    negativeText: "取消",
    onPositiveClick: async () => {
      try {
        await api.diskMoveToTrash(path)
        notice.success(`已将「${name}」移至回收站`)
        selectedPath.value = ""
        hoveredPath.value = ""
        const current = viewNode.value?.path ?? ""
        if (current) {
          refreshPath(current)
        } else {
          void reloadCurrentView()
        }
      } catch (e) {
        notice.error(e instanceof Error ? e.message : String(e))
      }
    },
  })
}

async function openManager(path: string) {
  try {
    await openInFileManager(path)
  } catch (e) {
    notice.error(e instanceof Error ? e.message : String(e))
  }
}

async function cancel() {
  if (!running.value || !taskId.value) return
  try {
    await api.cancelDiskScan(taskId.value)
  } catch (e) {
    error.value = e instanceof Error ? e.message : String(e)
  }
}

function select(path: string) {
  selectedPath.value = path
}

function onSort(key: DiskSortKey) {
  if (listSortKey.value === key) {
    listSortDesc.value = !listSortDesc.value
  } else {
    listSortKey.value = key
    listSortDesc.value = key !== "name"
  }
  void loadList(true)
}

function loadMore() {
  void loadList(false)
}

function chainTo(root: DiskNode | null, path: string): DiskNode[] | null {
  if (!root) return null
  if (root.path === path) return [root]
  for (const child of root.children ?? []) {
    const chain = chainTo(child, path)
    if (chain) return [root, ...chain]
  }
  return null
}

async function drillByPath(path: string) {
  if (running.value || drilling.value) return
  const view = viewNode.value
  if (!view) return
  const chain = chainTo(view, path)
  const target = chain ? chain[chain.length - 1] : null
  if (target && !target.isDir) return

  if (!chain) {
    const idx = path.lastIndexOf("/")
    const parent = idx <= 0 ? "" : path.slice(0, idx)
    if (parent !== view.path) return
  }

  selectedPath.value = path
  drilling.value = true
  const seq = ++drillSeq

  try {
    // 完整树在数据库内，按目录取 5 层窗口。
    const window = await api.diskWindow(path)
    if (seq !== drillSeq) return
    if (!window.isDir) return
    if (chain) {
      const entries = chain.slice(1)
      trail.value = [...trail.value, ...entries.slice(0, -1), window]
    } else {
      trail.value = [...trail.value, window]
    }
    resetList()
  } catch {
    if (seq !== drillSeq) return
    if (chain) {
      const entries = chain.slice(1)
      trail.value = [...trail.value, ...entries]
    } else {
      const name = path.slice(path.lastIndexOf("/") + 1)
      trail.value = [
        ...trail.value,
        {
          name,
          path,
          sizeBytes: 0,
          itemCount: 0,
          modTime: "",
          isDir: true,
        },
      ]
    }
    resetList()
    void start(path, true)
  } finally {
    if (seq === drillSeq) drilling.value = false
  }
}

function goUp() {
  if (trail.value.length === 0) return
  void goCrumb(trail.value.length - 2)
}

async function goCrumb(index: number) {
  if (running.value) return
  const seq = ++drillSeq
  selectedPath.value = ""
  hoveredPath.value = ""

  if (index < 0) {
    trail.value = []
    drilling.value = false
    resetList()
    return
  }
  if (index >= trail.value.length) return

  const target = trail.value[index]
  trail.value = trail.value.slice(0, index + 1)
  drilling.value = true
  try {
    const window = await api.diskWindow(target.path)
    if (seq !== drillSeq) return
    trail.value = [...trail.value.slice(0, index), window]
    resetList()
  } catch {
    // 取窗口失败时保留已有节点。
  } finally {
    if (seq === drillSeq) drilling.value = false
  }
}

async function init() {
  loadingOverview.value = true
  message.value = "正在读取分析数据"
  try {
    const overview = await api.diskOverview()
    if (overview.scanned && overview.report) {
      applyReport(overview.report)
      return
    }
  } catch {
    // 概览读取失败时继续尝试扫描。
  } finally {
    loadingOverview.value = false
  }
  void start("", false)
}

onMounted(() => {
  handleCategoryQuery()
  void loadCategories()
  void init()
})

onBeforeUnmount(() => {
  scanSeq++
  drillSeq++
  listSeq++
  typeSeq++
  stop()
})
</script>

<template>
  <n-card
    :bordered="false"
    style="flex: 1; min-height: 0; overflow: hidden"
    content-style="min-height: 0"
  >
    <n-flex vertical :size="12" style="height: 100%; min-height: 0">
      <n-flex align="center" justify="end" :size="12">
        <n-text v-if="report" depth="3" class="disk-view__summary">
          {{ formatBytes(report.totalBytes) }} ·
          {{ report.totalCount.toLocaleString("zh-CN") }} 项
        </n-text>
        <n-text v-if="lastScanText" depth="3" class="disk-view__summary">
          上次扫描 {{ lastScanText }}
        </n-text>
        <n-button :loading="running" size="large" @click="refresh">
          <template #icon>
            <n-icon :component="RefreshOutline" />
          </template>
          重新扫描
        </n-button>
        <n-button v-if="running" size="large" @click="cancel">
          <template #icon>
            <n-icon :component="StopOutline" />
          </template>
          取消
        </n-button>
      </n-flex>

      <n-progress
        v-if="running"
        type="line"
        :percentage="percent"
        :show-indicator="false"
      />

      <n-alert
        v-if="error"
        type="error"
        :bordered="false"
        closable
        @close="error = ''"
      >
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
      <n-alert
        v-if="!running && warningCount > 0"
        type="warning"
        :bordered="false"
        style="cursor: pointer"
        @click="warningVisible = true"
      >
        有 {{ warningCount }} 条目录无法读取，已跳过，点击查看明细
      </n-alert>

      <div
        class="disk-view__body"
        :class="{ 'disk-view__body--mobile': isMobile }"
      >
        <div class="disk-view__pane">
          <n-flex
            align="center"
            style="
              padding: 0 8px;
              width: 100%;
              box-sizing: border-box;
              height: 40px;
            "
            :wrap="false"
            :size="8"
          >
            <n-tooltip>
              <template #trigger>
                <n-button
                  quaternary
                  style="width: 32px; height: 32px; margin: 4px 0"
                  :disabled="trail.length === 0 || running"
                  @click="goUp"
                >
                  <template #icon>
                    <n-icon :size="20" :component="ArrowUpOutline" />
                  </template>
                </n-button>
              </template>
              返回上一级
            </n-tooltip>
            <n-scrollbar
              ref="crumbScroll"
              x-scrollable
              :content-style="{
                display: 'flex',
                alignItems: 'center',
                height: '100%',
              }"
              style="
                flex: 1 1 auto;
                height: 32px;
                background-color: var(--n-border-color);
                border-radius: 8px;
                padding: 0 4px;
              "
            >
              <n-breadcrumb>
                <n-breadcrumb-item
                  v-for="(crumb, index) in crumbs"
                  :key="index"
                >
                  <span class="disk-view__crumb" @click="goCrumb(crumb.index)">
                    {{ crumb.label }}
                  </span>
                </n-breadcrumb-item>
              </n-breadcrumb>
            </n-scrollbar>
          </n-flex>
          <DiskList
            v-if="viewNode"
            :parent="viewNode"
            :rows="listRows"
            :total="listTotal"
            :loading="listLoading"
            :has-more="listHasMore"
            :sort-key="listSortKey"
            :sort-desc="listSortDesc"
            :selected-path="selectedPath"
            :hovered-path="hoveredPath"
            :refresh-disabled="running || drilling"
            @select="select"
            @drill="drillByPath"
            @hover="hoveredPath = $event"
            @sort="onSort"
            @load-more="loadMore"
            @refresh="refreshPath"
            @open-manager="openManager"
            @move-to-trash="moveToTrash"
          />
          <n-empty
            v-else
            :description="running || loadingOverview ? message : '尚未扫描'"
            style="margin: auto"
          />
        </div>

        <div class="disk-view__pane disk-view__pane--chart">
          <n-flex justify="space-between" style="margin-bottom: 8px">
            <n-radio-group
              v-model:value="chartMode"
              size="small"
              class="disk-view__chart-mode"
            >
              <n-radio-button value="tree">目录</n-radio-button>
              <n-radio-button value="type">类型</n-radio-button>
            </n-radio-group>
            <n-button
              v-if="chartMode === 'type'"
              size="small"
              @click="categoryModalVisible = true"
            >
              <template #icon>
                <n-icon :component="SettingsOutline" />
              </template>
              管理分类
            </n-button>
          </n-flex>

          <div class="disk-view__chart-canvas">
            <template v-if="chartMode === 'tree'">
              <DiskChart
                v-if="viewNode && hasChartData"
                :node="viewNode"
                :selected-path="selectedPath"
                @drill="drillByPath"
                @up="goUp"
                @hover="hoveredPath = $event"
              />
              <n-empty
                v-else-if="viewNode"
                :description="emptyChartText"
                style="margin: auto"
              />
              <n-empty
                v-else
                :description="running || loadingOverview ? message : '尚未扫描'"
                style="margin: auto"
              />
            </template>
            <template v-else>
              <DiskTypeChart
                v-if="viewNode && typeReport && hasTypeData"
                :report="typeReport"
                :categories="categories"
                @select="openTypeFiles"
              />
              <n-empty
                v-else-if="typeLoading"
                description="正在统计文件类型"
                style="margin: auto"
              />
              <n-empty
                v-else-if="typeError"
                :description="typeError"
                style="margin: auto"
              />
              <n-empty
                v-else-if="viewNode"
                :description="
                  typeReport && typeReport.totalCount > 0
                    ? '文件均为空文件'
                    : '没有可统计的文件'
                "
                style="margin: auto"
              />
              <n-empty
                v-else
                :description="running || loadingOverview ? message : '尚未扫描'"
                style="margin: auto"
              />
            </template>
          </div>
        </div>
      </div>
    </n-flex>
  </n-card>

  <n-modal
    v-model:show="warningVisible"
    preset="card"
    title="无法读取的目录"
    :bordered="false"
    style="width: 620px; max-width: calc(100vw - 32px)"
  >
    <n-scrollbar style="max-height: 50vh">
      <div
        v-for="(warning, index) in report?.warnings ?? []"
        :key="index"
        class="disk-view__warning-line"
      >
        {{ warning }}
      </div>
    </n-scrollbar>
  </n-modal>

  <DiskTypeFilesModal
    v-model:show="typeModalVisible"
    :path="typeModalPath"
    :category="typeModalCategory"
    :title="typeModalTitle"
    :version="report?.id ?? ''"
    @open-manager="openManager"
  />

  <DiskCategoryModal
    v-model:show="categoryModalVisible"
    :categories="categories"
    @saved="onCategoriesSaved"
  />
</template>

<style scoped>
.disk-view__body {
  display: grid;
  grid-template-columns: minmax(0, 1.15fr) minmax(0, 1fr);
  grid-template-rows: minmax(0, 1fr);
  gap: 12px;
  flex: 1;
  min-height: 0;
  overflow: hidden;
}

.disk-view__body--mobile {
  display: flex;
  flex-direction: column;
  min-height: 0;
}

.disk-view__pane {
  display: flex;
  flex-direction: column;
  min-width: 0;
  min-height: 0;
  border: 1px solid var(--n-border-color);
  border-radius: 8px;
  overflow: hidden;
}

.disk-view__body--mobile .disk-view__pane {
  flex: 1;
  min-height: 0;
}

.disk-view__pane--chart {
  padding: 8px 10px 10px;
}

.disk-view__chart-mode {
  flex: none;
}

.disk-view__chart-canvas {
  display: flex;
  flex: 1;
  min-height: 0;
}

.disk-view__crumb {
  cursor: pointer;
}

.disk-view__crumb:hover {
  color: #18a058;
}

.disk-view__summary {
  font-variant-numeric: tabular-nums;
}

.disk-view__warning-line {
  padding: 4px 0;
  font-size: 12px;
  color: var(--n-text-color-2);
  word-break: break-all;
}

@media (max-width: 767px) {
  .disk-view__summary {
    display: none;
  }
}
</style>
