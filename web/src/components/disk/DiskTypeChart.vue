<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from "vue"
import * as echarts from "echarts/core"
import type { ECElementEvent } from "echarts/core"
import { PieChart } from "echarts/charts"
import { TooltipComponent } from "echarts/components"
import { CanvasRenderer } from "echarts/renderers"
import { useTheme } from "@/composables/useTheme"
import { formatBytes } from "@/utils/format"
import { categoryMetaMap, fileTypeMeta } from "@/utils/fileTypes"
import type { DiskCategory, DiskTypeReport } from "@/types"

echarts.use([PieChart, TooltipComponent, CanvasRenderer])

const props = defineProps<{
  report: DiskTypeReport
  categories: DiskCategory[]
}>()

const emit = defineEmits<{
  (event: "select", category: string): void
}>()

const { mode } = useTheme()

const PRIMARY = "#18a058"

interface PieDatum {
  name: string
  value: number
  category: string
  itemStyle: { color: string }
}

const host = ref<HTMLDivElement | null>(null)
let chart: ReturnType<typeof echarts.init> | null = null
let observer: ResizeObserver | null = null

const metaMap = computed(() => categoryMetaMap(props.categories))

function metaFor(category: string) {
  return fileTypeMeta(category, metaMap.value)
}

const slices = computed<PieDatum[]>(() =>
  props.report.types
    .filter((item) => item.sizeBytes > 0)
    .map((item) => {
      const meta = metaFor(item.category)
      return {
        name: meta.label,
        value: item.sizeBytes,
        category: item.category,
        itemStyle: { color: meta.color },
      }
    }),
)

function percentLabel(bytes: number) {
  const total = props.report.totalBytes
  if (!total || bytes <= 0) return "0%"
  const percent = (bytes / total) * 100
  if (percent < 0.1) return "<0.1%"
  return `${percent >= 10 ? percent.toFixed(0) : percent.toFixed(1)}%`
}

function textColor() {
  return mode.value === "dark" ? "#c9cdd4" : "#333639"
}

function backgroundColor() {
  return mode.value === "dark" ? "#18181c" : "#ffffff"
}

function chartOption(animate: boolean) {
  return {
    backgroundColor: "transparent",
    tooltip: {
      trigger: "item",
      backgroundColor: mode.value === "dark" ? "#2a2a30" : "#ffffff",
      borderColor: mode.value === "dark" ? "#3a3a40" : "#e5e7eb",
      textStyle: { color: textColor(), fontSize: 12 },
      formatter: (params: { name: string; value: number }) => {
        const total = props.report.totalBytes || 1
        const percent = ((params.value ?? 0) / total) * 100
        return `${params.name}<br/>${formatBytes(params.value ?? 0)} · ${percent.toFixed(1)}%`
      },
    },
    series: [
      {
        type: "pie",
        data: slices.value,
        radius: ["34%", "68%"],
        center: ["50%", "50%"],
        avoidLabelOverlap: false,
        label: { show: false },
        labelLine: { show: false },
        itemStyle: {
          borderColor: backgroundColor(),
          borderWidth: 1,
        },
        emphasis: {
          scale: true,
          scaleSize: 4,
          itemStyle: { borderColor: PRIMARY, borderWidth: 2 },
        },
        animation: animate,
        animationDuration: animate ? 300 : 0,
        animationDurationUpdate: animate ? 300 : 0,
      },
    ],
  }
}

function render(animate = true) {
  if (!chart) return
  chart.setOption(chartOption(animate), true)
}

function resize() {
  chart?.resize()
}

function onClick(params: ECElementEvent) {
  const data = params.data as PieDatum | undefined
  if (data?.category) emit("select", data.category)
}

onMounted(async () => {
  await nextTick()
  if (!host.value) return

  chart = echarts.init(host.value)
  chart.on("click", onClick)

  observer = new ResizeObserver(resize)
  observer.observe(host.value)
  render()
})

onBeforeUnmount(() => {
  observer?.disconnect()
  observer = null
  chart?.dispose()
  chart = null
})

watch(
  () => [props.report, props.categories, mode.value],
  () => render(true),
)
</script>

<template>
  <div class="disk-type-chart">
    <div ref="host" class="disk-type-chart__canvas" />
    <n-flex vertical align="center" class="disk-type-chart__center" :size="2">
      <n-text class="disk-type-chart__total">
        {{ formatBytes(report.totalBytes) }}
      </n-text>
      <n-text depth="3" class="disk-type-chart__count">
        {{ report.totalCount.toLocaleString("zh-CN") }} 个文件
      </n-text>
    </n-flex>
    <n-flex vertical align="flex-end" class="disk-type-chart__legend" :size="4">
      <n-button
        v-for="item in report.types"
        :key="item.category"
        quaternary
        size="tiny"
        class="disk-type-chart__legend-item"
        :title="`${metaFor(item.category).label} · ${formatBytes(item.sizeBytes)} · ${item.count.toLocaleString('zh-CN')} 个`"
        @click="emit('select', item.category)"
      >
        <span class="disk-type-chart__legend-name">
          {{ metaFor(item.category).label }}
        </span>
        <n-text depth="3" class="disk-type-chart__legend-percent">
          {{ percentLabel(item.sizeBytes) }}
        </n-text>
        <span
          class="disk-type-chart__dot"
          :style="{ backgroundColor: metaFor(item.category).color }"
        />
      </n-button>
    </n-flex>
  </div>
</template>

<style scoped>
.disk-type-chart {
  position: relative;
  width: 100%;
  height: 100%;
  min-height: 280px;
}

.disk-type-chart__canvas {
  position: absolute;
  inset: 0;
}

.disk-type-chart__center {
  position: absolute;
  left: 50%;
  top: 50%;
  transform: translate(-50%, -50%);
  pointer-events: none;
}

.disk-type-chart__total {
  font-family: "JetBrains Mono", monospace;
  font-size: 14px;
}

.disk-type-chart__count {
  font-size: 11px;
}

.disk-type-chart__legend {
  position: absolute;
  top: 0;
  right: 0;
  max-height: 100%;
  overflow-y: auto;
}

.disk-type-chart__legend-item {
  max-width: 160px;
}

.disk-type-chart__legend-item :deep(.n-button__content) {
  gap: 6px;
}

.disk-type-chart__dot {
  flex: none;
  width: 8px;
  height: 8px;
  border-radius: 50%;
}

.disk-type-chart__legend-name {
  overflow: hidden;
  text-overflow: ellipsis;
}

.disk-type-chart__legend-percent {
  flex: none;
  font-variant-numeric: tabular-nums;
}
</style>
