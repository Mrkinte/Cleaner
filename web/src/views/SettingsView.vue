<script setup lang="ts">
import { computed, onMounted, ref } from "vue"
import { onBeforeRouteLeave, useRouter } from "vue-router"
import { useDialog, useMessage } from "naive-ui"
import { HelpCircleOutline } from "@vicons/ionicons5"
import { api } from "@/api/client"
import { setPrimaryColor, useTheme } from "@/composables/useTheme"
import { formatBytes, formatTime } from "@/utils/format"
import type { DiskStatus, RuntimeConfig, SystemInfo } from "@/types"

const notice = useMessage()
const dialog = useDialog()
const router = useRouter()
const config = ref<RuntimeConfig | null>(null)
const system = ref<SystemInfo | null>(null)
const diskStatus = ref<DiskStatus | null>(null)
const saving = ref(false)
const saved = ref("")
const leaving = ref(false)
const clearing = ref(false)

const { defaultPrimaryColor } = useTheme()
const draftColor = ref<string | null>(null)
const themeColor = computed({
  get: () =>
    config.value?.primaryColor || draftColor.value || defaultPrimaryColor.value,
  set: (value: string | null) => {
    if (!config.value) return
    config.value.primaryColor = value ?? ""
    draftColor.value = value || null
  },
})

function restoreDefaultColor() {
  if (!config.value) return
  config.value.primaryColor = ""
  draftColor.value = null
}

const dirty = computed(
  () => !!config.value && JSON.stringify(config.value) !== saved.value,
)

onMounted(async () => {
  try {
    const [cfg, sys, status] = await Promise.all([
      api.config(),
      api.system(),
      api.diskStatus().catch(() => null),
    ])
    const loaded: RuntimeConfig = {
      ...cfg,
      primaryColor: cfg.primaryColor || "",
    }
    config.value = loaded
    saved.value = JSON.stringify(loaded)
    setPrimaryColor(loaded.primaryColor)
    system.value = sys
    diskStatus.value = status
  } catch (e) {
    notice.error(e instanceof Error ? e.message : String(e))
  }
})

function clearDiskData() {
  dialog.warning({
    title: "清除分析数据",
    content: "将删除已建立的空间分析数据库，下次打开空间分析时会重新全量扫描。",
    positiveText: "清除",
    negativeText: "取消",
    positiveButtonProps: { type: "error" },
    onPositiveClick: async () => {
      clearing.value = true
      try {
        await api.diskClear()
        diskStatus.value = await api.diskStatus().catch(() => null)
        notice.success("分析数据已清除")
      } catch (e) {
        notice.error(e instanceof Error ? e.message : String(e))
      } finally {
        clearing.value = false
      }
    },
  })
}

async function save() {
  if (!config.value) return
  saving.value = true
  try {
    config.value = await api.updateConfig(config.value)
    saved.value = JSON.stringify(config.value)
    setPrimaryColor(config.value.primaryColor)
    notice.success("配置已保存")
  } catch (e) {
    notice.error(e instanceof Error ? e.message : String(e))
  } finally {
    saving.value = false
  }
}

onBeforeRouteLeave((to) => {
  if (leaving.value || !dirty.value) return true
  dialog.warning({
    title: "未保存的修改",
    content: "离开当前页面会丢失未保存的修改。",
    positiveText: "离开",
    negativeText: "留在本页",
    onPositiveClick: () => {
      leaving.value = true
      router.push(to.fullPath)
    },
  })
  return false
})
</script>

<template>
  <n-flex vertical>
    <n-card :bordered="false" title="设置">
      <n-form
        v-if="config"
        label-placement="left"
        label-width="120"
        :show-feedback="false"
      >
        <n-flex vertical>
          <n-form-item label="回收站保留天数" class="settings__form-item">
            <n-input-number
              v-model:value="config.trashRetentionDays"
              :min="1"
              :max="3650"
              :show-button="false"
            />
          </n-form-item>
          <n-form-item label="自动清空回收站" class="settings__form-item">
            <n-switch v-model:value="config.trashAutoPurge" />
          </n-form-item>
          <n-form-item label="隔离区保留天数" class="settings__form-item">
            <n-input-number
              v-model:value="config.quarantineDays"
              :min="1"
              :max="365"
              :show-button="false"
            />
          </n-form-item>
          <n-form-item label="主题色" class="settings__form-item">
            <n-flex align="center">
              <n-color-picker
                v-model:value="themeColor"
                :show-alpha="false"
                :modes="['hex']"
                style="width: 120px"
              />
              <n-button
                tertiary
                :disabled="!config.primaryColor"
                @click="restoreDefaultColor"
              >
                恢复默认
              </n-button>
            </n-flex>
          </n-form-item>
          <n-form-item class="settings__form-item">
            <template #label>
              <n-flex align="center" justify="end" size="small">
                白名单
                <n-tooltip>
                  <template #trigger>
                    <n-icon
                      :component="HelpCircleOutline"
                      color="#909399"
                      style="cursor: help"
                      :size="24"
                    />
                  </template>
                  白名单按应用名精确匹配。命中的应用不会被判定为卸载残留，也不会出现在清理候选中。
                </n-tooltip>
              </n-flex>
            </template>
            <n-dynamic-tags v-model:value="config.whitelist" />
          </n-form-item>
          <n-form-item label=" ">
            <n-flex align="center">
              <n-button
                type="primary"
                :loading="saving"
                :disabled="!dirty"
                @click="save"
              >
                保存
              </n-button>
              <n-text v-if="dirty" type="warning">有未保存的修改</n-text>
            </n-flex>
          </n-form-item>
        </n-flex>
      </n-form>
      <n-empty v-else description="加载中" />
    </n-card>

    <n-card :bordered="false" title="系统环境">
      <n-descriptions
        v-if="system"
        :column="1"
        label-placement="left"
        label-style="width: 160px"
        bordered
      >
        <n-descriptions-item label="特权执行">
          {{
            system.isRoot
              ? `root（uid ${system.uid}）`
              : `uid ${system.uid}（非 root，特权操作不可用）`
          }}
        </n-descriptions-item>
        <n-descriptions-item label="Web 服务">
          {{ system.serviceUser }}（uid {{ system.serviceUid }}）
        </n-descriptions-item>
        <n-descriptions-item>
          <template #label>
            <n-flex align="center" size="small">
              存储空间
              <n-tooltip>
                <template #trigger>
                  <n-icon
                    :component="HelpCircleOutline"
                    color="#909399"
                    style="cursor: help"
                    :size="24"
                  />
                </template>
                从挂载信息识别出的 /volN
                数据空间。未挂载的存储不会出现在此列表，也不会被扫描。
              </n-tooltip>
            </n-flex>
          </template>
          <n-flex>
            <n-tag
              v-for="volume in system.volumes"
              :key="volume"
              :bordered="false"
            >
              {{ volume }}
            </n-tag>
          </n-flex>
        </n-descriptions-item>
        <n-descriptions-item label="外部命令">
          <n-flex>
            <n-tag
              v-for="(ok, name) in system.capabilities"
              :key="name"
              :type="ok ? 'success' : 'error'"
              :bordered="false"
            >
              {{ name }}
            </n-tag>
          </n-flex>
        </n-descriptions-item>
        <n-descriptions-item>
          <template #label>
            <n-flex align="center" size="small">
              受管目录
              <n-tooltip>
                <template #trigger>
                  <n-icon
                    :component="HelpCircleOutline"
                    color="#909399"
                    style="cursor: help"
                    :size="24"
                  />
                </template>
                清理卸载残留时允许扫描与清理的目录根。清理前会校验目标位于这些目录内，且不能是根目录本身。
              </n-tooltip>
            </n-flex>
          </template>
          <n-flex vertical>
            <n-text v-for="root in system.roots" :key="root.path" depth="3">
              {{ root.path }}
            </n-text>
          </n-flex>
        </n-descriptions-item>
      </n-descriptions>
    </n-card>

    <n-card :bordered="false" title="空间分析数据">
      <n-flex vertical :size="12">
        <n-descriptions
          v-if="diskStatus"
          :column="1"
          label-placement="left"
          label-style="width: 160px"
          bordered
        >
          <n-descriptions-item label="数据库占用">
            {{ formatBytes(diskStatus.dbSizeBytes) }}
          </n-descriptions-item>
          <n-descriptions-item label="上次扫描">
            {{
              diskStatus.snapshot?.finishedAt
                ? formatTime(diskStatus.snapshot.finishedAt)
                : "尚未扫描"
            }}
          </n-descriptions-item>
          <n-descriptions-item label="分析条目">
            {{
              diskStatus.scanned
                ? `${formatBytes(diskStatus.snapshot?.totalBytes ?? 0)} · ${(diskStatus.snapshot?.totalCount ?? 0).toLocaleString("zh-CN")} 项`
                : "-"
            }}
          </n-descriptions-item>
        </n-descriptions>
        <n-empty v-else description="加载中" />
        <n-flex>
          <n-button
            @click="router.push({ path: '/disk', query: { categories: '1' } })"
          >
            管理文件类型分类
          </n-button>
          <n-button
            type="error"
            :loading="clearing"
            :disabled="!diskStatus?.scanned"
            @click="clearDiskData"
          >
            清除分析数据
          </n-button>
        </n-flex>
      </n-flex>
    </n-card>
  </n-flex>
</template>

<style scoped>
.settings__form-item {
  margin-bottom: 8px;
}
</style>
