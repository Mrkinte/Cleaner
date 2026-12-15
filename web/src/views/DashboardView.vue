<script setup lang="ts">
import { computed, onMounted, reactive, ref, watch } from "vue";
import { storeToRefs } from "pinia";
import { useDialog, useMessage } from "naive-ui";
import {
  CheckmarkCircleOutline,
  FlashOutline,
  RefreshOutline,
} from "@vicons/ionicons5";
import { api } from "@/api/client";
import FailureDialog from "@/components/FailureDialog.vue";
import { useScanStore } from "@/stores/scan";
import { formatBytes } from "@/utils/format";
import type { FailureInfo, Item } from "@/types";

const store = useScanStore();
const { running, percent, message, error, report } = storeToRefs(store);
const notice = useMessage();
const dialog = useDialog();

const failures = ref<FailureInfo[]>([]);
const failureVisible = ref(false);

const groups = [
  { key: "app", title: "应用文件", categories: ["@appdata", "app"] },
  {
    key: "conf",
    title: "配置与主目录",
    categories: ["@appconf", "@apphome", "@appshare"],
  },
  { key: "meta", title: "元数据", categories: ["@appmeta"] },
];

const selected = reactive<Record<string, boolean>>({});

const candidates = computed(() =>
  (report.value?.items ?? []).filter((item) => item.risk !== "forbidden"),
);

const grouped = computed(() =>
  groups.map((group) => {
    const rows = candidates.value.filter((item) =>
      group.categories.includes(item.category),
    );
    const bytes = rows.reduce((sum, row) => sum + row.sizeBytes, 0);
    return { ...group, rows, bytes };
  }),
);

const selectedPaths = computed(() =>
  candidates.value
    .filter((item) => selected[item.path])
    .map((item) => item.path),
);

const selectedBytes = computed(() =>
  candidates.value
    .filter((item) => selected[item.path])
    .reduce((sum, item) => sum + item.sizeBytes, 0),
);

watch(candidates, (list) => {
  for (const key of Object.keys(selected)) delete selected[key];
  for (const item of list) selected[item.path] = item.risk === "safe";
});

function isChecked(rows: Item[]) {
  return rows.length > 0 && rows.every((row) => selected[row.path]);
}

function isIndeterminate(rows: Item[]) {
  const count = rows.filter((row) => selected[row.path]).length;
  return count > 0 && count < rows.length;
}

function toggleGroup(rows: Item[], value: boolean) {
  for (const row of rows) selected[row.path] = value;
}

function clean() {
  if (!report.value || selectedPaths.value.length === 0) return;
  const count = selectedPaths.value.length;
  dialog.warning({
    title: "确认删除",
    content: `将把 ${count} 项移入隔离区，可在「隔离区」页面还原。`,
    positiveText: "移入隔离区",
    negativeText: "取消",
    onPositiveClick: async () => {
      try {
        const result = await api.cleanup({
          scanId: report.value!.id,
          paths: selectedPaths.value,
          dryRun: false,
        });
        const moved = (result.batch.entries ?? []).filter(
          (entry) => entry.status === "moved",
        ).length;
        notice.success(`已移入隔离区 ${moved} 项`);

        failures.value = [
          ...(result.batch.entries ?? [])
            .filter((entry) => entry.status === "failed")
            .map((entry) => ({
              path: entry.originalPath,
              reason: entry.error || "未知原因",
            })),
          ...(result.problems ?? []),
        ];
        failureVisible.value = failures.value.length > 0;

        await store.start();
      } catch (e) {
        notice.error(e instanceof Error ? e.message : String(e));
      }
    },
  });
}

onMounted(() => {
  if (!report.value && !running.value) {
    void store.start();
  }
});
</script>

<template>
  <n-card :bordered="false" style="flex: 1">
    <n-flex vertical :size="12">
      <n-flex justify="space-between">
        <n-flex align="center" :size="64">
          <n-statistic label="候选残留" :value="candidates.length" />
          <n-statistic label="预计可释放" :value="formatBytes(selectedBytes)" />
        </n-flex>

        <n-flex align="center">
          <n-button
            type="primary"
            size="large"
            :loading="running"
            :disabled="selectedPaths.length === 0"
            @click="clean"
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
          :size="20"
        />
        <n-text depth="3">
          {{
            running
              ? message
              : report
                ? `扫描完成 · 共找到 ${candidates.length} 项残留`
                : "尚未扫描"
          }}
        </n-text>
      </n-flex>

      <n-collapse
        :key="report?.id ?? 'empty'"
        :default-expanded-names="['app', 'conf', 'meta']"
        style="margin-top: 12px"
      >
        <n-collapse-item
          v-for="group in grouped"
          :key="group.key"
          :name="group.key"
        >
          <template #header>
            <n-flex align="center">
              <n-checkbox
                size="large"
                :checked="isChecked(group.rows)"
                :indeterminate="isIndeterminate(group.rows)"
                :disabled="group.rows.length === 0"
                @click.stop
                @update:checked="
                  (value: boolean) => toggleGroup(group.rows, value)
                "
              />
              <n-text strong>{{ group.title }}</n-text>
              <n-text depth="3"
                >{{ group.rows.length }} 项 ·
                {{ formatBytes(group.bytes) }}</n-text
              >
            </n-flex>
          </template>

          <n-empty v-if="group.rows.length === 0" description="无残留" />
          <n-list v-else hoverable>
            <n-list-item v-for="row in group.rows" :key="row.path">
              <n-flex
                align="center"
                justify="space-between"
                :wrap="false"
                style="margin-left: 2px; min-width: 0"
              >
                <n-flex
                  align="center"
                  :wrap="false"
                  style="flex: 1; min-width: 0"
                >
                  <n-checkbox
                    v-model:checked="selected[row.path]"
                    size="large"
                    style="flex: none"
                  />
                  <n-ellipsis
                    style="flex: 0 1 auto; min-width: 0"
                    :tooltip="{
                      contentStyle: {
                        maxWidth: '520px',
                        wordBreak: 'break-all',
                      },
                    }"
                  >
                    {{ row.path }}
                  </n-ellipsis>
                  <n-tag
                    v-if="row.risk === 'review'"
                    type="warning"
                    :bordered="false"
                    style="flex: none"
                  >
                    需确认
                  </n-tag>
                </n-flex>
                <n-text depth="3" style="flex: none">
                  {{ formatBytes(row.sizeBytes) }}
                </n-text>
              </n-flex>
            </n-list-item>
          </n-list>
        </n-collapse-item>
      </n-collapse>
    </n-flex>
  </n-card>

  <FailureDialog v-model:show="failureVisible" :items="failures" />
</template>
