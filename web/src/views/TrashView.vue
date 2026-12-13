<script setup lang="ts">
import { computed, onMounted, ref, watch } from "vue";
import { storeToRefs } from "pinia";
import { useDialog, useMessage } from "naive-ui";
import type { DataTableColumns, DataTableRowKey } from "naive-ui";
import {
  FlashOutline,
  TrashOutline,
  RefreshOutline,
  CheckmarkCircleOutline,
} from "@vicons/ionicons5";
import { api } from "@/api/client";
import { useScanStore } from "@/stores/scan";
import { formatBytes, formatTimeZero } from "@/utils/format";
import type { TrashEntry } from "@/types";

const store = useScanStore();
const { running, percent, message, error, report } = storeToRefs(store);
const notice = useMessage();
const dialog = useDialog();

const busy = ref(false);
const checked = ref<DataTableRowKey[]>([]);

const rows = computed(() => report.value?.trash ?? []);
const totalBytes = computed(() => report.value?.stats.trashBytes ?? 0);

const columns: DataTableColumns<TrashEntry> = [
  { type: "selection" },
  { title: "名称", key: "name", ellipsis: { tooltip: true } },
  { title: "共享目录", key: "share", width: 120 },
  {
    title: "占用",
    key: "sizeBytes",
    width: 96,
    render: (row) => formatBytes(row.sizeBytes),
  },
  {
    title: "删除时间",
    key: "modTime",
    width: 168,
    render: (row) => formatTimeZero(row.modTime),
  },
];

watch(rows, (list) => {
  const living = new Set(list.map((row) => row.path));
  checked.value = checked.value.filter((key) => living.has(String(key)));
});

onMounted(() => {
  if (!report.value && !running.value) {
    void store.start();
  }
});

function removeSelected() {
  const paths = checked.value.map(String);
  if (paths.length === 0) return;
  dialog.warning({
    title: "确认删除",
    content: `将永久删除 ${paths.length} 项，该操作不可恢复。`,
    positiveText: "永久删除",
    negativeText: "取消",
    onPositiveClick: async () => {
      busy.value = true;
      try {
        const result = await api.trashDelete(paths, false);
        notice.success(
          `已删除 ${result.removed} 项，释放 ${formatBytes(result.bytes)}`,
        );
        if (result.failed > 0) {
          notice.warning(`${result.failed} 项删除失败`);
        }
        checked.value = [];
        await store.start();
      } catch (e) {
        notice.error(e instanceof Error ? e.message : String(e));
      } finally {
        busy.value = false;
      }
    },
  });
}
</script>

<template>
  <n-card :bordered="false" style="flex: 1">
    <n-flex vertical :size="12">
      <n-flex justify="space-between">
        <n-flex align="center" :size="64">
          <n-statistic label="条目" :value="rows.length" />
          <n-statistic label="占用" :value="formatBytes(totalBytes)" />
        </n-flex>

        <n-flex align="center">
          <n-button
            type="error"
            size="large"
            :loading="busy"
            :disabled="checked.length === 0"
            @click="removeSelected"
          >
            <template #icon>
              <n-icon :component="FlashOutline" />
            </template>
            删除所选
          </n-button>
          <n-button size="large" :loading="running" @click="store.start()">
            <template #icon>
              <n-icon :component="RefreshOutline" />
            </template>
            重新扫描
          </n-button>
        </n-flex>
      </n-flex>

      <n-progress
        v-if="running"
        type="line"
        :percentage="percent"
        :show-indicator="false"
      />
      <n-alert v-if="error" type="error" :bordered="false">
        {{ error }}
      </n-alert>
      <n-flex align="center">
        <n-icon
          v-if="!running && report"
          :component="CheckmarkCircleOutline"
          color="#18a058"
        />
        <n-text depth="3">
          {{
            running
              ? message
              : report
                ? `扫描完成 · 回收站 ${rows.length} 项`
                : "尚未扫描"
          }}
        </n-text>
      </n-flex>

      <n-data-table
        v-if="rows.length"
        style="margin-top: 12px"
        :columns="columns"
        :data="rows"
        :bordered="false"
        :scroll-x="560"
        :checked-row-keys="checked"
        :row-key="(row: TrashEntry) => row.path"
        @update:checked-row-keys="(keys: DataTableRowKey[]) => (checked = keys)"
      />
      <n-empty
        v-else
        :description="running ? '扫描中' : '回收站为空'"
        style="
          position: absolute;
          top: 50%;
          left: 50%;
          transform: translate(-50%, -50%);
        "
      >
        <template #icon>
          <n-icon :component="TrashOutline" />
        </template>
      </n-empty>
    </n-flex>
  </n-card>
</template>
