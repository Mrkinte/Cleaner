<script setup lang="ts">
import { useTheme } from "@/composables/useTheme";

const { effectivePrimaryColor } = useTheme();
</script>

<template>
  <n-flex align="center" justify="center">
    <span
      class="brand-icon"
      :style="{ backgroundColor: effectivePrimaryColor }"
    />
    <n-flex vertical align="center" :size="0">
      <n-text strong class="brand-title">Cleaner</n-text>
      <n-text depth="3">释放存储空间</n-text>
    </n-flex>
  </n-flex>
</template>

<style scoped>
.brand-icon {
  display: block;
  width: 48px;
  height: 48px;
  -webkit-mask: url("/favicon.svg") center / contain no-repeat;
  mask: url("/favicon.svg") center / contain no-repeat;
}

.brand-title {
  font-size: 24px;
  font-family: "JetBrains Mono", monospace;
}
</style>
