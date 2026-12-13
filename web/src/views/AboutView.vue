<script setup lang="ts">
import { onMounted, ref } from "vue";
import { api } from "@/api/client";
import UpdateDialog from "@/components/UpdateDialog.vue";

const version = ref("dev");
const updateVisible = ref(false);

onMounted(async () => {
  try {
    const health = await api.health();
    version.value = health.version ?? "dev";
  } catch {
    version.value = "dev";
  }
});
</script>

<template>
  <n-card :bordered="false" title="关于">
    <n-descriptions :column="1" label-placement="left" bordered>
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

  <UpdateDialog v-model:show="updateVisible" />
</template>
