import type { DiskCategory } from "@/types"

export interface FileTypeMeta {
  label: string
  color: string
}

const OTHER_TYPE_META: FileTypeMeta = {
  label: "其他",
  color: "#8c8c8c",
}

export function categoryMetaMap(
  categories: DiskCategory[],
): Record<string, FileTypeMeta> {
  const map: Record<string, FileTypeMeta> = { other: OTHER_TYPE_META }
  for (const category of categories) {
    map[category.key] = {
      label: category.name,
      color: category.color || OTHER_TYPE_META.color,
    }
  }
  return map
}

export function fileTypeMeta(
  category: string,
  map: Record<string, FileTypeMeta>,
): FileTypeMeta {
  return map[category] ?? OTHER_TYPE_META
}

export function fileTypeLabel(
  category: string,
  categories: DiskCategory[],
): string {
  if (category === "other") return OTHER_TYPE_META.label
  return (
    categories.find((item) => item.key === category)?.name ??
    OTHER_TYPE_META.label
  )
}
