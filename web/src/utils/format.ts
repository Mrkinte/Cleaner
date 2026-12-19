export function formatBytes(value: number): string {
  if (!value) return "0 B"
  const units = ["B", "KB", "MB", "GB", "TB"]
  let size = value
  let index = 0
  while (size >= 1024 && index < units.length - 1) {
    size /= 1024
    index++
  }
  return `${size.toFixed(index === 0 ? 0 : 1)} ${units[index]}`
}

function pad2(value: number): string {
  return String(value).padStart(2, "0")
}

function parseDate(iso: string): Date | null {
  if (!iso) return null
  const date = new Date(iso)
  return Number.isNaN(date.getTime()) ? null : date
}

export function formatDate(iso: string, fallback = "-"): string {
  const date = parseDate(iso)
  if (!date) return fallback
  return `${String(date.getFullYear()).padStart(4, "0")}/${pad2(date.getMonth() + 1)}/${pad2(date.getDate())}`
}

export function formatDateTime(
  iso: string,
  fallback = "0000/00/00 00:00:00",
): string {
  const date = parseDate(iso)
  if (!date) return fallback
  return `${formatDate(iso)} ${pad2(date.getHours())}:${pad2(date.getMinutes())}:${pad2(date.getSeconds())}`
}

export function formatTime(iso: string): string {
  return formatDateTime(iso, "-")
}
