<script setup lang="ts">
import { ref } from "vue"
import AppPanel from "@/components/AppPanel.vue"
import AppUserPanel from "@/components/AppUserPanel.vue"
import DockerPanel from "@/components/DockerPanel.vue"

const tab = ref<"app" | "docker">("app")
</script>

<template>
  <n-flex vertical>
    <n-card :bordered="false">
      <n-flex vertical :size="12">
        <n-flex justify="space-between" align="center">
          <n-radio-group v-model:value="tab">
            <n-radio-button value="app">原生App</n-radio-button>
            <n-radio-button value="docker">Docker</n-radio-button>
          </n-radio-group>
        </n-flex>

        <AppPanel v-if="tab === 'app'" />
        <DockerPanel v-else />
      </n-flex>
    </n-card>

    <AppUserPanel v-if="tab === 'app'" />
  </n-flex>
</template>
