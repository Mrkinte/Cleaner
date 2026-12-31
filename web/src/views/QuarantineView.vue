<script setup lang="ts">
import { computed, onMounted, ref } from "vue"
import { useRouter } from "vue-router"
import { useMessage } from "naive-ui"
import {
  ArchiveOutline,
  ArrowBackOutline,
  InformationCircleOutline,
  RefreshOutline,
  TrashOutline,
} from "@vicons/ionicons5"
import { api } from "@/api/client"
import FailureDialog from "@/components/FailureDialog.vue"
import { formatBytes, formatTime } from "@/utils/format"
import type { Batch, BatchStatus, FailureInfo } from "@/types"

const notice = useMessage()
const router = useRouter()
const batches = ref<Batch[]>([])
const loading = ref(false)
const failures = ref<FailureInfo[]>([])
const failureVisible = ref(false)

const statusText: Record<BatchStatus, string> = {
  active: "已隔离",
  partial: "部分完成",
  restored: "已还原",
  purged: "已释放",
  failed: "失败",
}

const statusType: Record<
  BatchStatus,
  "success" | "warning" | "info" | "default" | "error"
> = {
  active: "warning",
  partial: "warning",
  restored: "success",
  purged: "default",
  failed: "error",
}

function batchBytes(batch: Batch) {
  return batch.entries.reduce((sum, entry) => sum + entry.sizeBytes, 0)
}

function canRestore(batch: Batch) {
  return batch.entries.some((entry) => entry.status === "moved")
}

function canPurge(batch: Batch) {
  return canRestore(batch)
}

function failedEntries(batch: Batch) {
  return batch.entries.filter((entry) => entry.status === "failed")
}

function showFailures(batch: Batch) {
  failures.value = failedEntries(batch).map((entry) => ({
    path: entry.originalPath,
    reason: entry.error || "未知原因",
  }))
  failureVisible.value = failures.value.length > 0
}

function canDeleteRecord(batch: Batch) {
  return batch.status !== "active" && batch.status !== "partial"
}

const finishedCount = computed(
  () => batches.value.filter(canDeleteRecord).length,
)

async function load() {
  loading.value = true
  try {
    batches.value = await api.batches()
  } catch (e) {
    notice.error(e instanceof Error ? e.message : String(e))
  } finally {
    loading.value = false
  }
}

async function restore(id: string) {
  try {
    await api.restoreBatch(id)
    notice.success("已还原到原始位置")
    await load()
  } catch (e) {
    notice.error(e instanceof Error ? e.message : String(e))
  }
}

async function purge(id: string) {
  try {
    await api.purgeBatch(id)
    notice.success("已释放隔离空间")
    await load()
  } catch (e) {
    notice.error(e instanceof Error ? e.message : String(e))
  }
}

async function forget(id: string) {
  try {
    await api.deleteBatch(id)
    notice.success("已删除记录")
    await load()
  } catch (e) {
    notice.error(e instanceof Error ? e.message : String(e))
  }
}

async function clearRecords() {
  try {
    const result = await api.clearBatches()
    if (result.deleted > 0) {
      notice.success(`已删除 ${result.deleted} 条记录`)
    } else {
      notice.info("没有可删除的记录")
    }
    if (result.skipped > 0) {
      notice.warning(`${result.skipped} 条记录仍在隔离中，已保留`)
    }
    if (result.failed > 0) {
      notice.error(`${result.failed} 条记录删除失败`)
    }
    await load()
  } catch (e) {
    notice.error(e instanceof Error ? e.message : String(e))
  }
}

function goBack() {
  void router.push({ name: "dashboard" })
}

onMounted(load)
</script>

<template>
  <n-card :bordered="false" style="flex: 1">
    <template #header>
      <n-flex align="center" :size="8">
        <n-button quaternary @click="goBack">
          <template #icon>
            <n-icon :component="ArrowBackOutline" />
          </template>
        </n-button>
        <n-text strong style="font-size: 18px">隔离区</n-text>
      </n-flex>
    </template>
    <template #header-extra>
      <n-flex>
        <n-button :loading="loading" size="large" @click="load">
          <template #icon>
            <n-icon :component="RefreshOutline" />
          </template>
          刷新
        </n-button>
        <n-popconfirm
          :positive-button-props="{ type: 'error' }"
          @positive-click="clearRecords"
        >
          <template #trigger>
            <n-button
              type="error"
              size="large"
              :disabled="finishedCount === 0 || loading"
            >
              <template #icon>
                <n-icon :component="TrashOutline" />
              </template>
              删除所有记录
            </n-button>
          </template>
          将删除
          {{ finishedCount }} 条已结束的记录，不影响仍在隔离中的条目。继续？
        </n-popconfirm>
      </n-flex>
    </template>
    <n-flex align="center" style="margin-bottom: 12px" :wrap="false">
      <n-icon :component="InformationCircleOutline" color="orange" :size="20" />
      <n-text style="color: orange">
        为避免应用数据被误删，清理卸载残留时会先移入此处，超期后自动释放。但Docker、垃圾文件、回收站的数据会被直接删除，请谨慎对待。
      </n-text>
    </n-flex>

    <n-list v-if="batches.length" hoverable>
      <n-list-item v-for="batch in batches" :key="batch.id">
        <n-flex justify="space-between">
          <n-flex vertical>
            <n-flex align="center">
              <n-tag
                :type="statusType[batch.status]"
                size="small"
                :bordered="false"
              >
                {{ statusText[batch.status] }}
              </n-tag>
              <n-text>{{ batch.id }}</n-text>
              <n-button
                v-if="failedEntries(batch).length"
                text
                type="error"
                size="small"
                @click="showFailures(batch)"
              >
                {{ failedEntries(batch).length }} 项未删除
              </n-button>
            </n-flex>
            <n-text depth="3">
              {{ batch.entries.length }} 项 · 共
              {{ formatBytes(batchBytes(batch)) }} · 保留至
              {{ formatTime(batch.expiresAt) }}
            </n-text>
          </n-flex>

          <n-flex align="center">
            <n-popconfirm @positive-click="restore(batch.id)">
              <template #trigger>
                <n-button :disabled="!canRestore(batch)">还原</n-button>
              </template>
              确认把该批次的条目还原到原始位置？
            </n-popconfirm>
            <n-popconfirm
              :positive-button-props="{ type: 'error' }"
              @positive-click="purge(batch.id)"
            >
              <template #trigger>
                <n-button type="error" tertiary :disabled="!canPurge(batch)">
                  释放
                </n-button>
              </template>
              释放后无法恢复，确认继续？
            </n-popconfirm>
            <n-popconfirm
              :positive-button-props="{ type: 'error' }"
              @positive-click="forget(batch.id)"
            >
              <template #trigger>
                <n-button
                  type="error"
                  tertiary
                  :disabled="!canDeleteRecord(batch)"
                >
                  删除记录
                </n-button>
              </template>
              仅删除这条历史记录，不影响已还原或已释放的数据。
            </n-popconfirm>
          </n-flex>
        </n-flex>
      </n-list-item>
    </n-list>

    <n-empty
      v-else
      :description="loading ? '加载中' : '隔离区为空'"
      style="margin: 64px 0"
    >
      <template #icon>
        <n-icon :component="ArchiveOutline" />
      </template>
    </n-empty>
  </n-card>

  <FailureDialog v-model:show="failureVisible" :items="failures" />
</template>
