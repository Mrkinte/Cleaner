import type { DiskNode } from "@/types"

export const CHART_COLORS = [
  "#da1d23",
  "#ebb40f",
  "#187a2f",
  "#0aa3b5",
  "#ad213e",
  "#a87b64",
  "#e65832",
  "#da0d68",
  "#c94930",
]

export function chartColorMap(nodes: DiskNode[]): Map<string, string> {
  const colors = new Map<string, string>()
  nodes.forEach((node, index) => {
    colors.set(node.path, CHART_COLORS[index % CHART_COLORS.length])
  })
  return colors
}

function hexToHsl(hex: string) {
  const value = hex.replace("#", "")
  const r = parseInt(value.slice(0, 2), 16) / 255
  const g = parseInt(value.slice(2, 4), 16) / 255
  const b = parseInt(value.slice(4, 6), 16) / 255
  const max = Math.max(r, g, b)
  const min = Math.min(r, g, b)
  const l = (max + min) / 2
  if (max === min) return { h: 0, s: 0, l: l * 100 }

  const d = max - min
  const s = l > 0.5 ? d / (2 - max - min) : d / (max + min)
  let h: number
  if (max === r) h = (g - b) / d + (g < b ? 6 : 0)
  else if (max === g) h = (b - r) / d + 2
  else h = (r - g) / d + 4
  return { h: h * 60, s: s * 100, l: l * 100 }
}

export function chartBranchColor(
  base: string,
  ring: number,
  darkMode: boolean,
) {
  if (ring === 1) return base
  const hsl = hexToHsl(base)
  const lift = darkMode ? 4 : 0
  const saturation = Math.max(28, hsl.s - (ring - 1) * 9)
  const lightness = Math.min(82, hsl.l + (ring - 1) * 7 + lift)
  return `hsl(${hsl.h.toFixed(1)}, ${saturation.toFixed(1)}%, ${lightness.toFixed(1)}%)`
}
