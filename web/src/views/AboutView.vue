<script setup lang="ts">
import { onMounted, ref } from "vue"
import { api } from "@/api/client"
import UpdateDialog from "@/components/UpdateDialog.vue"
import type { BugItem } from "@/types"

const REPO_URL = "https://github.com/Mrkinte/Cleaner"
const ISSUES_URL = `${REPO_URL}/issues`

type BugDisplayStatus = "planned" | "fixing" | "pending" | "fixed"

const bugStatusMeta: Record<
  BugDisplayStatus,
  { label: string; type: "warning" | "info" | "default" | "success" }
> = {
  planned: { label: "待修复", type: "warning" },
  fixing: { label: "修复中", type: "info" },
  pending: { label: "待发布", type: "default" },
  fixed: { label: "已修复", type: "success" },
}

const version = ref("dev")
const updateVisible = ref(false)
const bugs = ref<BugItem[]>([])
const bugsAvailable = ref(false)
const bugsLoading = ref(true)

const junkGroups = [
  {
    os: "Windows",
    items: [
      { name: "Thumbs.db", usage: "缩略图缓存" },
      { name: "ehthumbs.db", usage: "缩略图缓存" },
      { name: "ehthumbs_vista.db", usage: "缩略图缓存" },
      { name: "desktop.ini", usage: "文件夹显示配置" },
    ],
  },
  {
    os: "macOS",
    items: [
      { name: ".DS_Store", usage: "Finder 窗口显示配置" },
      { name: "._*", usage: "AppleDouble 资源分支，保存扩展属性" },
      { name: ".Spotlight-V100", usage: "Spotlight 搜索索引目录" },
      { name: ".fseventsd", usage: "文件系统事件记录目录" },
      { name: ".TemporaryItems", usage: "文件操作临时目录" },
      { name: ".localized", usage: "文件夹本地化名称标记" },
      { name: ".apdisk", usage: "AFP 网络共享挂载信息" },
    ],
  },
  {
    os: "Linux",
    items: [{ name: ".directory", usage: "文件夹显示配置" }],
  },
]

function parseVersion(value: string): number[] | null {
  const core = value.trim().replace(/^[vV]/, "").split(/[-+]/)[0]
  if (!core) return null
  const parts = core.split(".")
  if (parts.length > 4) return null
  const nums: number[] = []
  for (const part of parts) {
    if (!/^\d+$/.test(part)) return null
    nums.push(Number(part))
  }
  while (nums.length < 3) nums.push(0)
  return nums
}

function compareVersions(left: string, right: string): number | null {
  const a = parseVersion(left)
  const b = parseVersion(right)
  if (!a || !b) return null
  const length = Math.max(a.length, b.length)
  for (let i = 0; i < length; i++) {
    const diff = (a[i] ?? 0) - (b[i] ?? 0)
    if (diff !== 0) return diff
  }
  return 0
}

function displayStatus(bug: BugItem): BugDisplayStatus {
  if (bug.status === "fixed") return "fixed"
  if (bug.status === "pending" && bug.fixedIn) {
    const cmp = compareVersions(version.value, bug.fixedIn)
    if (cmp !== null && cmp >= 0) return "fixed"
  }
  return bug.status
}

function issueURL(issue: number) {
  return `${REPO_URL}/issues/${issue}`
}

function openIssues() {
  window.open(ISSUES_URL, "_blank", "noopener,noreferrer")
}

onMounted(async () => {
  const [healthResult, bugsResult] = await Promise.allSettled([
    api.health(),
    api.bugs(),
  ])
  if (healthResult.status === "fulfilled") {
    version.value = healthResult.value.version ?? "dev"
  }
  if (bugsResult.status === "fulfilled" && bugsResult.value.available) {
    bugs.value = bugsResult.value.items
    bugsAvailable.value = true
  } else {
    bugs.value = []
    bugsAvailable.value = false
  }
  bugsLoading.value = false
})
</script>

<template>
  <n-card :bordered="false" title="关于">
    <n-descriptions
      :column="1"
      label-placement="left"
      bordered
      label-style="width: 160px"
    >
      <n-descriptions-item label="版本">
        <n-flex align="center" justify="space-between">
          <n-tag>{{ version }}</n-tag>
          <n-button @click="updateVisible = true">检查更新</n-button>
        </n-flex>
      </n-descriptions-item>
      <n-descriptions-item label="作者">Mrkinte</n-descriptions-item>
      <n-descriptions-item label="仓库">
        <n-a href="https://github.com/Mrkinte/Cleaner" target="_blank">
          https://github.com/Mrkinte/Cleaner
        </n-a>
      </n-descriptions-item>
    </n-descriptions>
  </n-card>

  <n-card :bordered="false" title="BUG 反馈" style="margin-top: 16px">
    <template #header-extra>
      <n-button @click="openIssues" style="margin-right: 16px"
        >反馈问题</n-button
      >
    </template>
    <n-list v-if="bugs.length" hoverable>
      <n-list-item v-for="bug in bugs" :key="bug.id || bug.title">
        <n-flex align="center" :wrap="true" :size="8">
          <n-a v-if="bug.issue" :href="issueURL(bug.issue)" target="_blank">
            {{ bug.title }}
          </n-a>
          <n-text v-else>{{ bug.title }}</n-text>
          <n-tag
            size="small"
            :bordered="false"
            :type="bugStatusMeta[displayStatus(bug)].type"
          >
            {{ bugStatusMeta[displayStatus(bug)].label }}
          </n-tag>
        </n-flex>
      </n-list-item>
    </n-list>
    <n-empty
      v-else
      :description="
        bugsLoading
          ? '加载中'
          : bugsAvailable
            ? '暂无已排期的 BUG'
            : '暂时无法获取排期列表'
      "
      style="margin: 32px 0"
    />
  </n-card>

  <n-card
    :bordered="false"
    title="支持的跨系统遗留文件"
    style="margin-top: 16px"
  >
    <n-descriptions
      :column="1"
      label-placement="left"
      bordered
      label-style="width: 160px"
    >
      <n-descriptions-item
        v-for="group in junkGroups"
        :key="group.os"
        :label="group.os"
      >
        <n-flex align="center" size="small">
          <n-tooltip
            v-for="item in group.items"
            :key="item.name"
            trigger="hover"
          >
            <template #trigger>
              <n-tag size="small" :bordered="false">{{ item.name }}</n-tag>
            </template>
            {{ item.usage }}
          </n-tooltip>
        </n-flex>
      </n-descriptions-item>
      <n-descriptions-item label="说明">
        <n-text depth="3">
          按上述精确文件名与前缀匹配，并校验文件头，同名但内容不符的文件会跳过。以
          @ 开头的应用目录，以及 $RECYCLE.BIN、System Volume
          Information、#snapshot、#recycle、.Trashes
          等回收站与快照目录不会被扫描。
        </n-text>
      </n-descriptions-item>
    </n-descriptions>
  </n-card>

  <UpdateDialog v-model:show="updateVisible" />
</template>
