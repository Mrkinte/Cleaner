<script setup lang="ts">
import { onMounted, ref } from "vue"
import { api } from "@/api/client"
import UpdateDialog from "@/components/UpdateDialog.vue"

const version = ref("dev")
const updateVisible = ref(false)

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

onMounted(async () => {
  try {
    const health = await api.health()
    version.value = health.version ?? "dev"
  } catch {
    version.value = "dev"
  }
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

  <n-card :bordered="false" title="支持的垃圾文件" style="margin-top: 16px">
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
