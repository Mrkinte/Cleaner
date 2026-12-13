<script setup lang="ts">
import { computed, ref, watch } from "vue";
import { api } from "@/api/client";
import { renderMarkdown } from "@/utils/markdown";
import type { UpdateInfo } from "@/types";

const show = defineModel<boolean>("show", { required: true });

const update = ref<UpdateInfo | null>(null);
const checking = ref(false);
const error = ref("");

const notesHtml = computed(() =>
  update.value?.releaseNotes ? renderMarkdown(update.value.releaseNotes) : "",
);

const isDev = computed(() => /(^|[.-])dev/i.test(update.value?.currentVersion ?? ""));

const statusText = computed(() => {
  if (checking.value) return "正在检查…";
  if (error.value) return error.value;
  if (!update.value) return "尚未检查";

  if (isDev.value) {
    return `当前为开发版，最新发布 ${update.value.latestVersion}`;
  }

  if (update.value.updateAvailable) {
    const published = formatDate(update.value.publishedAt);
    return `发现新版本 ${update.value.latestVersion}${published ? ` · ${published}` : ""}`;
  }

  return `已是最新版本 ${update.value.latestVersion}`;
});

const statusType = computed<"info" | "success">(() =>
  update.value?.updateAvailable && !isDev.value ? "info" : "success",
);

function formatDate(value: string | null): string {
  if (!value) return "";
  const date = new Date(value);
  return Number.isNaN(date.getTime()) ? "" : date.toLocaleDateString("zh-CN");
}

/** 请求层把错误包成 "状态码 响应体"，这里取出后端的中文提示。 */
function errorText(value: unknown): string {
  if (!(value instanceof Error)) return String(value);
  const raw = value.message.replace(/^\d{3}\s*/, "");
  try {
    const data = JSON.parse(raw) as { error?: string };
    if (data.error) return data.error;
  } catch {
    // 响应体不是 JSON 时直接展示文本
  }
  return raw || "检查更新失败";
}

async function check() {
  if (checking.value) return;

  checking.value = true;
  error.value = "";

  try {
    update.value = await api.checkUpdate(true);
  } catch (e) {
    error.value = errorText(e);
  } finally {
    checking.value = false;
  }
}

function openRelease() {
  if (update.value?.releaseUrl) {
    window.open(update.value.releaseUrl, "_blank", "noopener,noreferrer");
  }
}

watch(show, (visible) => {
  if (visible) void check();
});
</script>

<template>
  <n-modal
    v-model:show="show"
    preset="card"
    :bordered="false"
    :closable="!checking"
    :mask-closable="!checking"
    title="检查更新"
    style="width: 560px; max-width: calc(100vw - 32px)"
  >
    <n-spin :show="checking">
      <n-flex vertical>
        <n-alert v-if="error" :bordered="false" type="error">
          {{ error }}
        </n-alert>

        <template v-if="update">
          <n-descriptions
            :column="1"
            size="small"
            label-placement="left"
            bordered
          >
            <n-descriptions-item label="当前版本">
              {{ update.currentVersion }}
            </n-descriptions-item>
            <n-descriptions-item label="最新版本">
              {{ update.latestVersion }}
            </n-descriptions-item>
            <n-descriptions-item v-if="update.publishedAt" label="发布时间">
              {{ formatDate(update.publishedAt) }}
            </n-descriptions-item>
          </n-descriptions>

          <n-alert :bordered="false" :type="statusType">
            {{ statusText }}
          </n-alert>

          <n-scrollbar v-if="notesHtml" style="max-height: 45vh">
            <div class="update-notes" v-html="notesHtml" />
          </n-scrollbar>
          <n-text v-else-if="update.updateAvailable" depth="3">
            该版本没有发布说明
          </n-text>
        </template>

        <n-text v-else-if="!error" depth="3">正在检查…</n-text>
      </n-flex>
    </n-spin>

    <template #footer>
      <n-flex justify="end">
        <n-button v-if="update?.releaseUrl" type="primary" @click="openRelease">
          查看发布页
        </n-button>
        <n-button @click="show = false">关闭</n-button>
      </n-flex>
    </template>
  </n-modal>
</template>

<style scoped>
.update-notes :deep(h1),
.update-notes :deep(h2),
.update-notes :deep(h3),
.update-notes :deep(h4) {
  margin: 16px 0 8px;
  font-weight: 600;
}

.update-notes :deep(p) {
  margin: 8px 0;
}

.update-notes :deep(ul),
.update-notes :deep(ol) {
  margin: 8px 0;
  padding-left: 1.4em;
}

.update-notes :deep(a) {
  color: inherit;
  text-decoration: underline;
}

.update-notes :deep(code) {
  padding: 1px 4px;
  background: rgba(128, 128, 128, 0.16);
  border-radius: 4px;
}

.update-notes :deep(pre) {
  margin: 8px 0;
  padding: 10px 12px;
  overflow-x: auto;
  background: rgba(128, 128, 128, 0.12);
  border-radius: 6px;
}

.update-notes :deep(pre code) {
  padding: 0;
  background: none;
}

.update-notes :deep(blockquote) {
  margin: 8px 0;
  padding-left: 10px;
  border-left: 3px solid rgba(128, 128, 128, 0.4);
  opacity: 0.8;
}

.update-notes :deep(table) {
  width: 100%;
  margin: 8px 0;
  border-collapse: collapse;
}

.update-notes :deep(th),
.update-notes :deep(td) {
  padding: 4px 8px;
  border: 1px solid rgba(128, 128, 128, 0.3);
}

.update-notes :deep(img) {
  max-width: 100%;
}

.update-notes :deep(hr) {
  margin: 12px 0;
  border: none;
  border-top: 1px solid rgba(128, 128, 128, 0.3);
}
</style>
