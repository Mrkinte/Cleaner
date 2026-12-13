<script setup lang="ts">
import { computed, onMounted, reactive, watch } from "vue";
import { storeToRefs } from "pinia";
import { useDialog, useMessage } from "naive-ui";
import {
  CheckmarkCircleOutline,
  CubeOutline,
  FlashOutline,
  RefreshOutline,
} from "@vicons/ionicons5";
import { api } from "@/api/client";
import { useScanStore } from "@/stores/scan";
import { formatBytes } from "@/utils/format";
import type { DockerKind, DockerResource } from "@/types";

const store = useScanStore();
const { running, percent, message, error, report } = storeToRefs(store);
const notice = useMessage();
const dialog = useDialog();

const ellipsisTooltip = {
  contentStyle: { maxWidth: "520px", wordBreak: "break-all" },
} as const;

const groups: Array<{ key: DockerKind; title: string }> = [
  { key: "container", title: "容器" },
  { key: "image", title: "镜像" },
  { key: "volume", title: "数据卷" },
];

const selected = reactive<Record<string, boolean>>({});

const resources = computed(() => report.value?.docker ?? []);

const usable = (rows: DockerResource[]) =>
  rows.filter((row) => row.risk !== "forbidden");

const candidates = computed(() => usable(resources.value));

const grouped = computed(() =>
  groups
    .map((group) => {
      const rows = candidates.value.filter((row) => row.kind === group.key);
      const bytes = rows.reduce((sum, row) => sum + row.sizeBytes, 0);
      return { ...group, rows, bytes };
    })
    .filter((group) => group.rows.length > 0),
);

const selectedRows = computed(() =>
  resources.value.filter((row) => selected[row.id]),
);

const selectedBytes = computed(() =>
  selectedRows.value.reduce((sum, row) => sum + row.sizeBytes, 0),
);

watch(resources, (list) => {
  for (const key of Object.keys(selected)) delete selected[key];
  for (const item of list) {
    if (item.risk !== "forbidden") selected[item.id] = item.risk === "safe";
  }
});

function isChecked(rows: DockerResource[]) {
  const list = usable(rows);
  return list.length > 0 && list.every((row) => selected[row.id]);
}

function isIndeterminate(rows: DockerResource[]) {
  const list = usable(rows);
  const count = list.filter((row) => selected[row.id]).length;
  return count > 0 && count < list.length;
}

function toggleGroup(rows: DockerResource[], value: boolean) {
  for (const row of usable(rows)) selected[row.id] = value;
}

function shortId(row: DockerResource) {
  return row.kind === "volume" ? row.id : row.id.slice(0, 12);
}

function metaText(row: DockerResource) {
  const parts = [shortId(row)];
  if (row.kind === "container") {
    if (row.status) parts.push(row.status);
  } else {
    parts.push(...row.reasons);
  }
  return parts.join(" · ");
}

function riskLabel(row: DockerResource) {
  if (row.risk === "forbidden") return "保留";
  if (row.risk === "review") return "需确认";
  return "";
}

function riskTagType(row: DockerResource): "success" | "warning" {
  return row.risk === "forbidden" ? "success" : "warning";
}

function prune() {
  if (selectedRows.value.length === 0) return;
  const containers = selectedRows.value
    .filter((row) => row.kind === "container")
    .map((row) => row.id);
  const images = selectedRows.value
    .filter((row) => row.kind === "image")
    .map((row) => row.id);

  dialog.warning({
    title: "确认删除",
    content: `将删除 ${containers.length} 个容器、${images.length} 个镜像，数据卷不受影响。`,
    positiveText: "永久删除",
    negativeText: "取消",
    onPositiveClick: async () => {
      try {
        const response = await api.dockerPrune(containers, images, false);
        notice.success(`已删除 ${response.result.removed} 项`);
        if (response.rejected > 0) {
          notice.warning(`${response.rejected} 项已失效，已跳过`);
        }
        if (response.result.failed > 0) {
          notice.warning(`${response.result.failed} 项删除失败`);
        }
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
          <n-statistic label="候选资源" :value="candidates.length" />
          <n-statistic label="预计可释放" :value="formatBytes(selectedBytes)" />
        </n-flex>

        <n-flex align="center">
          <n-button
            type="primary"
            size="large"
            :loading="running"
            :disabled="selectedRows.length === 0"
            @click="prune"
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
                ? `扫描完成 · 共找到 ${candidates.length} 项可删除资源`
                : "尚未扫描"
          }}
        </n-text>
      </n-flex>

      <n-collapse
        :key="report?.id ?? 'empty'"
        :default-expanded-names="['container', 'image', 'volume']"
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
                @click.stop
                @update:checked="
                  (value: boolean) => toggleGroup(group.rows, value)
                "
              />
              <n-text strong>{{ group.title }}</n-text>
              <n-text depth="3"
                >{{ group.rows.length }} 项{{
                  group.bytes > 0 ? ` · ${formatBytes(group.bytes)}` : ""
                }}</n-text
              >
            </n-flex>
          </template>

          <n-list hoverable>
            <n-list-item v-for="row in group.rows" :key="row.id">
              <div class="docker-row">
                <n-checkbox
                  v-model:checked="selected[row.id]"
                  :disabled="row.risk === 'forbidden'"
                  size="large"
                  class="docker-row__check"
                />
                <div class="docker-row__body">
                  <div class="docker-row__title">
                    <n-ellipsis
                      class="docker-row__name"
                      :tooltip="ellipsisTooltip"
                    >
                      {{ row.name }}
                    </n-ellipsis>
                    <n-tag
                      v-if="riskLabel(row)"
                      size="small"
                      :type="riskTagType(row)"
                      :bordered="false"
                    >
                      {{ riskLabel(row) }}
                    </n-tag>
                  </div>
                  <n-text depth="3" class="docker-row__meta">
                    <n-ellipsis
                      class="docker-row__meta-text"
                      :tooltip="ellipsisTooltip"
                    >
                      {{ metaText(row) }}
                    </n-ellipsis>
                    <span v-if="row.sizeBytes > 0" class="docker-row__size">
                      {{ formatBytes(row.sizeBytes) }}
                    </span>
                  </n-text>
                </div>
              </div>
            </n-list-item>
          </n-list>
        </n-collapse-item>
      </n-collapse>

      <n-empty
        v-if="!running && candidates.length === 0"
        description="没有可清理的 Docker 资源"
        style="
          position: absolute;
          top: 50%;
          left: 50%;
          transform: translate(-50%, -50%);
        "
      >
        <template #icon>
          <n-icon :component="CubeOutline" />
        </template>
      </n-empty>
    </n-flex>
  </n-card>
</template>

<style scoped>
.docker-row {
  display: flex;
  align-items: center;
  gap: 8px;
  margin-left: 2px;
  min-width: 0;
}

.docker-row__check {
  flex: none;
}

.docker-row__body {
  display: flex;
  flex-direction: column;
  gap: 4px;
  flex: 1;
  min-width: 0;
  margin-left: 4px;
}

.docker-row__title {
  display: flex;
  align-items: center;
  gap: 8px;
  min-width: 0;
}

.docker-row__title .n-tag {
  flex: none;
}

.docker-row__name {
  flex: 0 1 auto;
  min-width: 0;
}

.docker-row__meta {
  display: flex;
  align-items: center;
  gap: 8px;
  font-size: 12px;
  line-height: 1.5;
  min-width: 0;
}

.docker-row__meta-text {
  flex: 1;
  min-width: 0;
}

.docker-row__size {
  flex: none;
  font-variant-numeric: tabular-nums;
}
</style>
