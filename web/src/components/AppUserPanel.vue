<script setup lang="ts">
import { computed, reactive, ref, watch } from "vue"
import { storeToRefs } from "pinia"
import { useDialog, useMessage } from "naive-ui"
import { HelpCircleOutline, TrashOutline } from "@vicons/ionicons5"
import { api } from "@/api/client"
import FailureDialog from "@/components/FailureDialog.vue"
import { useScanStore } from "@/stores/scan"
import type { AppUser, FailureInfo } from "@/types"

const ellipsisTooltip = {
  contentStyle: { maxWidth: "520px", wordBreak: "break-all" },
} as const

const store = useScanStore()
const { report } = storeToRefs(store)
const notice = useMessage()
const dialog = useDialog()

const failures = ref<FailureInfo[]>([])
const failureVisible = ref(false)

const userCandidates = computed(() =>
  (report.value?.users ?? []).filter((user) => user.risk !== "forbidden"),
)

const selectableCandidates = computed(() =>
  userCandidates.value.filter((user) => user.risk === "safe"),
)

const selectedUsers = reactive<Record<string, boolean>>({})

const selectedUsernames = computed(() =>
  selectableCandidates.value
    .filter((user) => selectedUsers[user.username])
    .map((user) => user.username),
)

watch(
  userCandidates,
  (list) => {
    for (const key of Object.keys(selectedUsers)) delete selectedUsers[key]
    for (const user of list) selectedUsers[user.username] = user.risk === "safe"
  },
  { immediate: true },
)

function isUserChecked(rows: AppUser[]) {
  return rows.length > 0 && rows.every((row) => selectedUsers[row.username])
}

function isUserIndeterminate(rows: AppUser[]) {
  const count = rows.filter((row) => selectedUsers[row.username]).length
  return count > 0 && count < rows.length
}

function toggleUsers(rows: AppUser[], value: boolean) {
  for (const row of rows) selectedUsers[row.username] = value
}

function userMeta(row: AppUser) {
  const parts: string[] = []
  if (row.groupname) parts.push(`同名组 ${row.groupname}`)
  if (row.groups.length > 0) parts.push(`附加组 ${row.groups.join("、")}`)
  if (row.appName) parts.push(`关联应用 ${row.appName}`)
  if (row.reasons.length > 0) parts.push(row.reasons.join("；"))
  return parts.join(" · ")
}

function cleanUsers() {
  if (!report.value || selectedUsernames.value.length === 0) return
  const names = [...selectedUsernames.value]
  dialog.warning({
    title: "确认清理用户",
    content: `将删除 ${names.length} 个残留系统用户及同名用户组，删除不可恢复；残留文件将保留原数字 UID，重装同名应用时会重新创建用户并可能分配新 UID。`,
    positiveText: "删除用户",
    negativeText: "取消",
    positiveButtonProps: { type: "error" },
    onPositiveClick: async () => {
      try {
        const result = await api.deleteUsers(report.value!.id, names)
        if (result.removed > 0) {
          notice.success(`已删除 ${result.removed} 个用户`)
        } else {
          notice.warning("没有用户被删除")
        }
        failures.value = (result.failedItems ?? []).map((item) => ({
          path: item.username,
          reason: item.reason,
        }))
        failureVisible.value = failures.value.length > 0
        await store.start()
      } catch (e) {
        notice.error(e instanceof Error ? e.message : String(e))
      }
    },
  })
}
</script>

<template>
  <n-card :bordered="false">
    <template #header>
      <n-flex align="center" :size="8">
        <n-text strong>残留用户</n-text>
        <n-tag size="small" type="info" :bordered="false">Beta</n-tag>
        <n-tooltip>
          <template #trigger>
            <n-icon
              :component="HelpCircleOutline"
              color="#909399"
              style="cursor: help"
              :size="24"
            />
          </template>
          为避免误删，仅支持选择完全孤立的用户和用户组。
        </n-tooltip>
      </n-flex>
    </template>
    <template #header-extra>
      <n-button
        type="error"
        :disabled="selectedUsernames.length === 0"
        @click="cleanUsers"
      >
        <template #icon>
          <n-icon :component="TrashOutline" />
        </template>
        清理所选用户
      </n-button>
    </template>

    <n-empty v-if="!report" description="尚未扫描" />
    <n-empty v-else-if="userCandidates.length === 0" description="无残留用户" />
    <n-collapse v-else :key="report.id" :default-expanded-names="['users']">
      <n-collapse-item name="users">
        <template #header>
          <n-flex align="center">
            <n-checkbox
              size="large"
              :checked="isUserChecked(selectableCandidates)"
              :indeterminate="isUserIndeterminate(selectableCandidates)"
              :disabled="selectableCandidates.length === 0"
              @click.stop
              @update:checked="
                (value: boolean) => toggleUsers(selectableCandidates, value)
              "
            />
            <n-text strong>系统用户</n-text>
            <n-text depth="3">{{ userCandidates.length }} 项</n-text>
          </n-flex>
        </template>

        <n-list hoverable>
          <n-list-item v-for="row in userCandidates" :key="row.username">
            <n-flex vertical :size="4" style="min-width: 0">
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
                  <n-tooltip v-if="row.risk === 'review'">
                    <template #trigger>
                      <span style="display: inline-flex; flex: none">
                        <n-checkbox :checked="false" disabled size="large" />
                      </span>
                    </template>
                    该用户可能还在被使用，需要先卸载对应App并清理卸载残留。
                  </n-tooltip>
                  <n-checkbox
                    v-else
                    v-model:checked="selectedUsers[row.username]"
                    size="large"
                    style="flex: none"
                  />
                  <n-ellipsis
                    style="flex: 0 1 auto; min-width: 0"
                    :tooltip="ellipsisTooltip"
                  >
                    {{ row.username }}
                  </n-ellipsis>
                  <n-tag
                    v-if="row.risk === 'review'"
                    size="small"
                    type="warning"
                    :bordered="false"
                    style="flex: none"
                  >
                    需确认
                  </n-tag>
                </n-flex>
                <n-text depth="3" style="flex: none">
                  uid {{ row.uid }}
                </n-text>
              </n-flex>
              <n-text
                depth="3"
                style="margin-left: 30px; font-size: 12px; min-width: 0"
              >
                <n-ellipsis :tooltip="ellipsisTooltip">
                  {{ userMeta(row) }}
                </n-ellipsis>
              </n-text>
            </n-flex>
          </n-list-item>
        </n-list>
      </n-collapse-item>
    </n-collapse>
  </n-card>

  <FailureDialog v-model:show="failureVisible" :items="failures" />
</template>
