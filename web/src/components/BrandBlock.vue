<script setup lang="ts">
import { useTheme } from "@/composables/useTheme"

withDefaults(defineProps<{ collapsed?: boolean }>(), { collapsed: false })

const { effectivePrimaryColor } = useTheme()
</script>

<template>
  <n-flex align="center" justify="center">
    <span
      class="brand-block__icon"
      :style="{ backgroundColor: effectivePrimaryColor }"
    />
    <n-text v-if="!collapsed" strong class="brand-block__title">
      Cleaner
    </n-text>
  </n-flex>
</template>

<style scoped>
.brand-block__icon {
  display: block;
  width: 48px;
  height: 48px;
  -webkit-mask: url("/favicon.svg") center / contain no-repeat;
  mask: url("/favicon.svg") center / contain no-repeat;
}

.brand-block__title {
  font-size: 24px;
  font-family: "JetBrains Mono", monospace;
}
</style>
