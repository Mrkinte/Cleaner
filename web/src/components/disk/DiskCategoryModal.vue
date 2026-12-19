<script setup lang="ts">
import { nextTick, ref, watch } from "vue"
import { TrashOutline } from "@vicons/ionicons5"
import type { ScrollbarInst } from "naive-ui"
import { api } from "@/api/client"
import type { DiskCategory } from "@/types"

interface DraftCategory {
  uid: number
  key: string
  name: string
  exts: string[]
  color: string
}

const EXT_PATTERN = /^[a-z0-9][a-z0-9._+-]*$/
const COLOR_PATTERN = /^#[0-9a-f]{6}$/
const CATEGORY_PALETTE = [
  "#0aa3b5",
  "#da1d23",
  "#ebb40f",
  "#187a2f",
  "#ad213e",
  "#e65832",
  "#a87b64",
  "#da0d68",
  "#7c4dff",
  "#00897b",
  "#c2185b",
  "#5c6bc0",
  "#8d6e63",
  "#00acc1",
  "#9c27b0",
  "#f4511e",
]

const props = defineProps<{
  show: boolean
  categories: DiskCategory[]
}>()

const emit = defineEmits<{
  (event: "update:show", value: boolean): void
  (event: "saved", categories: DiskCategory[]): void
}>()

const draft = ref<DraftCategory[]>([])
const error = ref("")
const saving = ref(false)
const listScroll = ref<ScrollbarInst | null>(null)
let uidSeed = 0

function normalizeExt(raw: string): string {
  return raw.trim().toLowerCase().replace(/^\.+/, "").replace(/\.+$/, "")
}

function buildPayload(): DiskCategory[] | null {
  if (draft.value.length > 50) {
    error.value = "分类数量不能超过 50 个"
    return null
  }
  const names = new Set<string>()
  const extOwners = new Map<string, string>()
  const result: DiskCategory[] = []
  for (const item of draft.value) {
    const name = item.name.trim()
    if (!name) {
      error.value = "分类名称不能为空"
      return null
    }
    if (name === "其他") {
      error.value = "「其他」为保留分类，不能自定义"
      return null
    }
    if (names.has(name)) {
      error.value = `分类名称重复: ${name}`
      return null
    }
    names.add(name)

    const exts: string[] = []
    const seen = new Set<string>()
    for (const raw of item.exts) {
      const ext = normalizeExt(raw)
      if (!ext) continue
      if (ext.length > 32 || !EXT_PATTERN.test(ext)) {
        error.value = `分类「${name}」的后缀无效: ${raw}`
        return null
      }
      if (seen.has(ext)) continue
      seen.add(ext)
      const owner = extOwners.get(ext)
      if (owner) {
        error.value = `后缀 ${ext} 同时属于「${owner}」和「${name}」`
        return null
      }
      extOwners.set(ext, name)
      exts.push(ext)
    }
    const color = (item.color || "").trim().toLowerCase()
    if (!COLOR_PATTERN.test(color)) {
      error.value = `分类「${name}」的颜色无效`
      return null
    }
    result.push({
      key: item.key,
      name,
      exts,
      color,
    })
  }
  return result
}

function pickColor(used: Set<string>): string {
  for (const color of CATEGORY_PALETTE) {
    if (!used.has(color)) return color
  }
  return CATEGORY_PALETTE[used.size % CATEGORY_PALETTE.length]
}

function populate() {
  const used = new Set<string>()
  draft.value = props.categories.map((item) => {
    const color = (item.color || "").toLowerCase()
    if (COLOR_PATTERN.test(color)) used.add(color)
    return {
      uid: ++uidSeed,
      key: item.key,
      name: item.name,
      exts: [...item.exts],
      color,
    }
  })
  for (const item of draft.value) {
    if (!COLOR_PATTERN.test(item.color)) {
      item.color = pickColor(used)
      used.add(item.color)
    }
  }
  error.value = ""
}

async function addCategory() {
  const used = new Set(
    draft.value
      .map((item) => item.color.toLowerCase())
      .filter((color) => COLOR_PATTERN.test(color)),
  )
  draft.value.push({
    uid: ++uidSeed,
    key: "",
    name: "",
    exts: [],
    color: pickColor(used),
  })
  await nextTick()
  listScroll.value?.scrollTo({
    top: Number.MAX_SAFE_INTEGER,
    behavior: "smooth",
  })
}

function setColor(index: number, value: string | null) {
  draft.value[index].color = value ?? ""
}

function removeCategory(index: number) {
  draft.value.splice(index, 1)
}

async function save() {
  error.value = ""
  const payload = buildPayload()
  if (!payload) return
  saving.value = true
  try {
    const result = await api.saveDiskCategories(payload)
    emit("saved", result.categories)
    emit("update:show", false)
  } catch (e) {
    error.value = e instanceof Error ? e.message : String(e)
  } finally {
    saving.value = false
  }
}

watch(
  () => [props.show, props.categories] as const,
  ([show]) => {
    if (show) populate()
  },
)
</script>

<template>
  <n-modal
    :show="show"
    preset="card"
    title="管理文件类型分类"
    :bordered="false"
    style="width: 760px; max-width: calc(100vw - 32px)"
    @update:show="emit('update:show', $event)"
  >
    <n-flex vertical :size="12">
      <n-text depth="3" style="font-size: 12px; line-height: 1.5">
        同一后缀只能属于一个分类，支持复合后缀（如tar.gz），未匹配的文件归入“其他”。
      </n-text>
      <n-alert
        v-if="error"
        type="error"
        :bordered="false"
        closable
        @close="error = ''"
      >
        {{ error }}
      </n-alert>
      <n-scrollbar ref="listScroll" style="height: 50vh">
        <n-flex vertical :size="8" style="padding: 8px 12px">
          <n-card v-for="(item, index) in draft" :key="item.uid" size="small">
            <n-flex vertical :size="8">
              <n-flex align="center" :wrap="false" :size="8">
                <n-color-picker
                  :value="item.color || null"
                  :show-alpha="false"
                  :modes="['hex']"
                  :swatches="CATEGORY_PALETTE"
                  size="small"
                  style="width: 96px; flex: none"
                  @update:value="setColor(index, $event)"
                />
                <n-input
                  v-model:value="item.name"
                  size="small"
                  placeholder="分类名称"
                  style="flex: 1"
                />
                <n-button
                  quaternary
                  type="error"
                  size="small"
                  aria-label="删除分类"
                  @click="removeCategory(index)"
                >
                  <template #icon>
                    <n-icon :component="TrashOutline" />
                  </template>
                </n-button>
              </n-flex>
              <n-dynamic-tags v-model:value="item.exts" size="small" />
            </n-flex>
          </n-card>
          <n-empty
            v-if="draft.length === 0"
            description="暂无分类，未匹配文件将归入其他"
          />
        </n-flex>
      </n-scrollbar>
      <n-flex align="center" justify="space-between" :size="8">
        <n-button @click="addCategory">新增分类</n-button>
        <n-flex :size="8">
          <n-button @click="emit('update:show', false)"> 取消 </n-button>
          <n-button type="primary" :loading="saving" @click="save">
            保存
          </n-button>
        </n-flex>
      </n-flex>
    </n-flex>
  </n-modal>
</template>
