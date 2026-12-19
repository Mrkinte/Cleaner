<script setup lang="ts">
import { useThemeVars } from "naive-ui"
import type { FailureInfo } from "@/types"

const show = defineModel<boolean>("show", { required: true })
defineProps<{ items: FailureInfo[] }>()

const theme = useThemeVars()
</script>

<template>
  <n-modal
    v-model:show="show"
    preset="card"
    :bordered="false"
    :title="`${items.length} 项未能删除`"
    style="width: 560px; max-width: calc(100vw - 32px)"
  >
    <n-scrollbar style="max-height: 45vh">
      <n-flex vertical :size="12" style="padding-right: 8px">
        <div
          v-for="(item, index) in items"
          :key="`${item.path}-${index}`"
          class="failure-dialog__item"
          :style="{ borderColor: theme.errorColor }"
        >
          <n-text class="failure-dialog__path">{{ item.path }}</n-text>
          <n-text depth="3" class="failure-dialog__reason">{{
            item.reason
          }}</n-text>
        </div>
      </n-flex>
    </n-scrollbar>

    <template #footer>
      <n-flex justify="end">
        <n-button @click="show = false">知道了</n-button>
      </n-flex>
    </template>
  </n-modal>
</template>

<style scoped>
.failure-dialog__item {
  padding-left: 10px;
  border-left: 3px solid transparent;
}

.failure-dialog__path {
  display: block;
  line-height: 1.5;
  word-break: break-all;
}

.failure-dialog__reason {
  display: block;
  margin-top: 2px;
  font-size: 12px;
  line-height: 1.5;
  word-break: break-all;
}
</style>
