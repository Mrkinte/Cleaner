<script setup lang="ts">
import { nextTick, onBeforeUnmount, onMounted, ref, watch } from "vue"
import * as echarts from "echarts/core"
import type { ECElementEvent } from "echarts/core"
import { SunburstChart } from "echarts/charts"
import { GraphicComponent, TooltipComponent } from "echarts/components"
import { CanvasRenderer } from "echarts/renderers"
import { useTheme } from "@/composables/useTheme"
import {
  CHART_COLORS,
  chartBranchColor,
  chartColorMap,
} from "@/utils/chartColors"
import { formatBytes } from "@/utils/format"
import type { DiskNode } from "@/types"

echarts.use([SunburstChart, TooltipComponent, GraphicComponent, CanvasRenderer])

const props = defineProps<{
  node: DiskNode
  selectedPath: string
}>()

const emit = defineEmits<{
  (event: "drill", path: string): void
  (event: "up"): void
  (event: "hover", path: string): void
}>()

const { mode } = useTheme()

const PRIMARY = "#18a058"

interface ChartDatum {
  name: string
  value: number
  path?: string
  hidden?: boolean
  continued?: boolean
  tooltip?: Record<string, unknown>
  emphasis?: Record<string, unknown>
  itemStyle?: Record<string, unknown>
  label?: Record<string, unknown>
  children?: ChartDatum[]
}

const host = ref<HTMLDivElement | null>(null)
let chart: ReturnType<typeof echarts.init> | null = null
let observer: ResizeObserver | null = null

// 展示圈数，1-5，由滚轮调节。
const depth = ref(5)

let currentData: ChartDatum[] = []

function branchColor(base: string, ring: number) {
  return chartBranchColor(base, ring, mode.value === "dark")
}

function buildChildren(
  parent: DiskNode,
  depth: number,
  ring: number,
  colorOf: (child: DiskNode) => string,
): ChartDatum[] {
  const items: ChartDatum[] = []
  let visibleBytes = 0

  for (const child of parent.children ?? []) {
    visibleBytes += child.sizeBytes
    items.push(mapNode(child, depth - 1, ring + 1, colorOf(child)))
  }

  // 后端按最小角度筛掉了过小的子项，用透明占位保持各扇区的真实比例。
  const hiddenBytes = parent.sizeBytes - visibleBytes
  if (items.length > 0 && hiddenBytes > 0) {
    items.push({
      name: "",
      value: hiddenBytes,
      hidden: true,
      itemStyle: { color: "transparent", borderWidth: 0 },
      tooltip: { show: false },
      emphasis: { disabled: true },
    })
  }
  return items
}

function mapNode(
  node: DiskNode,
  depth: number,
  ring: number,
  base: string,
): ChartDatum {
  const datum: ChartDatum = {
    name: node.name,
    value: node.sizeBytes,
    path: node.path,
    itemStyle: { color: branchColor(base, ring) },
  }
  if (node.path === props.selectedPath) {
    datum.itemStyle = {
      ...datum.itemStyle,
      borderColor: PRIMARY,
      borderWidth: 2,
    }
  }
  if (depth > 0) {
    const children = buildChildren(node, depth, ring, () => base)
    if (children.length) datum.children = children
  } else if (node.isDir && node.itemCount > 0) {
    datum.continued = true
  }
  return datum
}

function chartData(): ChartDatum[] {
  const children = props.node.children ?? []
  const colors = chartColorMap(children)
  // buildChildren 的 depth 即生成圈数，其内部会再减 1 传给 mapNode。
  return buildChildren(
    props.node,
    depth.value,
    0,
    (child) => colors.get(child.path) ?? CHART_COLORS[0],
  )
}

function textColor() {
  return mode.value === "dark" ? "#c9cdd4" : "#333639"
}

function backgroundColor() {
  return mode.value === "dark" ? "#18181c" : "#ffffff"
}

function tooltip() {
  return {
    trigger: "item",
    backgroundColor: mode.value === "dark" ? "#2a2a30" : "#ffffff",
    borderColor: mode.value === "dark" ? "#3a3a40" : "#e5e7eb",
    textStyle: { color: textColor(), fontSize: 12 },
    formatter: (params: { name: string; value: number; data?: ChartDatum }) => {
      if (params.data?.hidden) return ""
      const total = props.node.sizeBytes || 1
      const percent = ((params.value ?? 0) / total) * 100
      let html = `${params.name}<br/>${formatBytes(params.value ?? 0)} · ${percent.toFixed(1)}%`
      if (params.data?.continued) {
        html += '<br/><span style="opacity: 0.65">还有更深内容，点击下钻</span>'
      }
      return html
    },
  }
}

function centerGraphic(): unknown[] {
  return [
    {
      type: "text",
      left: "center",
      top: "center",
      silent: true,
      style: {
        text: formatBytes(props.node.sizeBytes),
        fill: textColor(),
        fontSize: 14,
        fontFamily: "JetBrains Mono, monospace",
        textAlign: "center",
      },
    },
  ]
}

// 外圈固定，内径随层数减少而增大；各层在内外径之间平分。
const INNER_RADIUS = 20
const OUTER_RADIUS = 100
const MAX_DEPTH = 5
const INNER_GROWTH = 10
const LABEL_FONT_SIZE = 10
const LABEL_HEIGHT = 12
const LABEL_GAP = 4
const LABEL_MIN_WIDTH = LABEL_FONT_SIZE * 2 + 4

function innerRadius(count: number) {
  return INNER_RADIUS + (MAX_DEPTH - count) * INNER_GROWTH
}

function ringLevels(count: number) {
  const levels: Record<string, unknown>[] = [{}]
  const inner = innerRadius(count)
  const step = (OUTER_RADIUS - inner) / count

  for (let index = 0; index < count; index++) {
    levels.push({
      r0: `${(inner + index * step).toFixed(1)}%`,
      r: `${(inner + (index + 1) * step).toFixed(1)}%`,
      label: {
        show: true,
        fontSize: LABEL_FONT_SIZE,
        height: LABEL_HEIGHT,
        minAngle: 15,
        ellipsis: "…",
        color: "black",
        overflow: "truncate",
        lineOverflow: "truncate",
        rotate: "tangential",
      },
    })
  }
  return levels
}

function sectorLabelWidth(r0: number, r1: number, angle: number) {
  const radius = (r0 + r1) / 2
  const halfHeight = LABEL_HEIGHT / 2
  if (radius - halfHeight < r0) return 0

  const outer = Math.sqrt(Math.max(0, r1 * r1 - (radius + halfHeight) ** 2))
  const sides =
    angle < Math.PI
      ? (radius - halfHeight) * Math.tan(angle / 2)
      : Number.POSITIVE_INFINITY
  return Math.min(outer, sides) * 2 - LABEL_GAP * 2
}

function fitLabels(
  data: ChartDatum[],
  total: number,
  ring: number,
  radiusScale: number,
) {
  const count = depth.value
  const inner = innerRadius(count)
  const step = (OUTER_RADIUS - inner) / count
  const r0 = (inner + ring * step) * radiusScale
  const r1 = (inner + (ring + 1) * step) * radiusScale

  for (const datum of data) {
    if (datum.hidden) {
      datum.label = { show: false }
      continue
    }
    const angle =
      total > 0 ? (Math.max(0, datum.value) / total) * Math.PI * 2 : 0
    const width = sectorLabelWidth(r0, r1, angle)

    datum.label =
      width >= LABEL_MIN_WIDTH
        ? { ...datum.label, width: Math.floor(width) }
        : { ...datum.label, show: false }

    if (datum.children?.length) {
      fitLabels(datum.children, total, ring + 1, radiusScale)
    }
  }
}

function applyLabelWidths() {
  if (!chart || currentData.length === 0) return

  const size = Math.min(chart.getWidth(), chart.getHeight())
  const radiusScale = size / 2 / 100
  const total = currentData.reduce((sum, item) => sum + item.value, 0)
  fitLabels(currentData, total, 0, radiusScale)
}

function sunburstOption(animate: boolean) {
  return {
    backgroundColor: "transparent",
    tooltip: tooltip(),
    graphic: centerGraphic(),
    series: [
      {
        type: "sunburst",
        data: currentData,
        radius: [`${innerRadius(depth.value)}%`, `${OUTER_RADIUS}%`],
        center: ["50%", "50%"],
        sort: null,
        nodeClick: false,
        animation: animate,
        animationDuration: animate ? 350 : 0,
        animationDurationUpdate: animate ? 350 : 0,
        itemStyle: {
          borderColor: backgroundColor(),
          borderWidth: 1,
        },
        label: {
          show: false,
        },
        levels: ringLevels(depth.value),
        emphasis: {
          focus: "none",
          itemStyle: { borderColor: PRIMARY, borderWidth: 2 },
        },
      },
    ],
  }
}

function render(animate = true) {
  if (!chart) return
  currentData = chartData()
  applyLabelWidths()
  chart.setOption(sunburstOption(animate), true)
}

function resize() {
  if (!chart) return
  const width = chart.getWidth()
  const height = chart.getHeight()
  chart.resize()
  if (chart.getWidth() !== width || chart.getHeight() !== height) {
    render(false)
  }
}

function onClick(params: ECElementEvent) {
  const data = params.data as ChartDatum | undefined
  if (!data?.path || data.hidden) return
  emit("drill", data.path)
}

// 空白区域只有 zrender 层能收到点击。
function onBlankClick(event: { offsetX: number; offsetY: number }) {
  if (!chart) return
  const cx = chart.getWidth() / 2
  const cy = chart.getHeight() / 2
  const radius =
    (Math.min(chart.getWidth(), chart.getHeight()) / 2) *
    (innerRadius(depth.value) / 100)
  if (Math.hypot(event.offsetX - cx, event.offsetY - cy) <= radius) {
    emit("up")
  }
}

// 触控板小步滚动需累计到阈值后再切换。
let wheelAcc = 0

function onWheel(event: WheelEvent) {
  if (!event.deltaY) return
  event.preventDefault()

  wheelAcc += event.deltaY
  if (Math.abs(wheelAcc) < 40) return

  const step = wheelAcc > 0 ? -1 : 1
  wheelAcc = 0
  depth.value = Math.min(MAX_DEPTH, Math.max(1, depth.value + step))
}

function onOver(params: ECElementEvent) {
  const data = params.data as ChartDatum | undefined
  if (data?.path && !data.hidden) emit("hover", data.path)
}

function onOut() {
  emit("hover", "")
}

onMounted(async () => {
  await nextTick()
  if (!host.value) return

  chart = echarts.init(host.value)
  chart.on("click", onClick)
  chart.on("mouseover", onOver)
  chart.on("mouseout", onOut)
  chart.getZr().on("click", onBlankClick)
  host.value.addEventListener("wheel", onWheel, { passive: false })

  observer = new ResizeObserver(resize)
  observer.observe(host.value)
  render()
})

onBeforeUnmount(() => {
  host.value?.removeEventListener("wheel", onWheel)
  observer?.disconnect()
  observer = null
  chart?.dispose()
  chart = null
})

watch(
  () => [props.node, props.selectedPath, mode.value],
  () => render(true),
)

// 滚轮只改圈数，不播动画。
watch(depth, () => render(false))
</script>

<template>
  <div ref="host" class="disk-chart__canvas" />
</template>

<style scoped>
.disk-chart__canvas {
  width: 100%;
  height: 100%;
  min-height: 280px;
}
</style>
