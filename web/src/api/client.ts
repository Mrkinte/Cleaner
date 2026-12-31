import type {
  Batch,
  BugReport,
  CleanupResult,
  DiskCategories,
  DiskCategory,
  DiskChildrenPage,
  DiskChildrenQuery,
  DiskNode,
  DiskOverview,
  DiskStatus,
  DiskTypeFilesPage,
  DiskTypeFilesQuery,
  DiskTypeReport,
  DockerPruneResult,
  JunkDeleteResult,
  JunkReport,
  PurgeResult,
  RuntimeConfig,
  SystemInfo,
  TargetedEntryPage,
  TargetedMoveResult,
  TargetedQuery,
  TargetedReport,
  TaskSnapshot,
  TrashEntry,
  UpdateInfo,
  UserDeleteResult,
} from "@/types"
import { appBase } from "@/utils/base"

const base = `${appBase()}api`

async function request<T>(path: string, init?: RequestInit): Promise<T> {
  const res = await fetch(base + path, {
    headers: { "Content-Type": "application/json" },
    ...init,
  })
  if (!res.ok) {
    const text = await res.text()
    let detail = text
    try {
      const data = JSON.parse(text) as { error?: string }
      if (data.error) detail = data.error
    } catch {
      // 非 JSON 响应保留原文
    }
    throw new Error(detail || `请求失败 (${res.status})`)
  }
  return (await res.json()) as T
}

export interface CleanupPayload {
  scanId: string
  paths?: string[]
  onlySafe?: boolean
  dryRun?: boolean
}

export const api = {
  health: () =>
    request<{ status: string; version: string; time: string }>("/health"),
  checkUpdate: (refresh = false) =>
    request<UpdateInfo>(`/update/check${refresh ? "?refresh=true" : ""}`),
  bugs: () => request<BugReport>("/bugs"),
  system: () => request<SystemInfo>("/system"),
  config: () => request<RuntimeConfig>("/config"),
  updateConfig: (cfg: RuntimeConfig) =>
    request<RuntimeConfig>("/config", {
      method: "PUT",
      body: JSON.stringify(cfg),
    }),
  startScan: () => request<{ taskId: string }>("/scan", { method: "POST" }),
  cleanup: (payload: CleanupPayload) =>
    request<CleanupResult>("/cleanup", {
      method: "POST",
      body: JSON.stringify(payload),
    }),
  batches: () => request<Batch[]>("/batches"),
  restoreBatch: (id: string) =>
    request<Batch>(`/batches/${id}/restore`, { method: "POST" }),
  purgeBatch: (id: string) =>
    request<Batch>(`/batches/${id}/purge`, { method: "POST" }),
  deleteBatch: (id: string) =>
    request<{ deleted: string }>(`/batches/${id}`, { method: "DELETE" }),
  clearBatches: () =>
    request<{ deleted: number; skipped: number; failed: number }>("/batches", {
      method: "DELETE",
    }),
  trashEntries: (path: string) =>
    request<TrashEntry[]>(`/trash/entries?path=${encodeURIComponent(path)}`),
  trashDelete: (paths: string[], dryRun: boolean) =>
    request<PurgeResult>("/trash/purge", {
      method: "POST",
      body: JSON.stringify({ paths, dryRun }),
    }),
  dockerPrune: (containers: string[], images: string[], dryRun: boolean) =>
    request<{ result: DockerPruneResult; rejected: number }>("/docker/prune", {
      method: "POST",
      body: JSON.stringify({ containers, images, dryRun }),
    }),
  startJunkScan: () =>
    request<{ taskId: string }>("/junk/scan", { method: "POST" }),
  junkReport: () => request<JunkReport>("/junk"),
  junkDelete: (paths: string[], execute: boolean) =>
    request<JunkDeleteResult>("/junk/delete", {
      method: "POST",
      body: JSON.stringify({ paths, execute }),
    }),
  deleteUsers: (scanId: string, usernames: string[]) =>
    request<UserDeleteResult>("/users/delete", {
      method: "POST",
      body: JSON.stringify({ scanId, usernames }),
    }),
  startDiskScan: (root = "") =>
    request<{ taskId: string }>("/disk/scan", {
      method: "POST",
      body: JSON.stringify({ root }),
    }),
  cancelDiskScan: (taskId: string) =>
    request<{ canceled: boolean }>(`/disk/scan/${taskId}/cancel`, {
      method: "POST",
    }),
  diskWindow: (path: string) =>
    request<DiskNode>(`/disk/window?path=${encodeURIComponent(path)}`),
  diskOverview: () => request<DiskOverview>("/disk/overview"),
  diskStatus: () => request<DiskStatus>("/disk/status"),
  diskChildren: (query: DiskChildrenQuery) => {
    const params = new URLSearchParams()
    params.set("path", query.path)
    if (query.sort) params.set("sort", query.sort)
    if (query.desc !== undefined)
      params.set("order", query.desc ? "desc" : "asc")
    if (query.offset) params.set("offset", String(query.offset))
    if (query.limit) params.set("limit", String(query.limit))
    return request<DiskChildrenPage>(`/disk/children?${params.toString()}`)
  },
  diskTypes: (path: string) =>
    request<DiskTypeReport>(`/disk/types?path=${encodeURIComponent(path)}`),
  diskTypeFiles: (query: DiskTypeFilesQuery) => {
    const params = new URLSearchParams()
    params.set("path", query.path)
    params.set("category", query.category)
    if (query.offset) params.set("offset", String(query.offset))
    if (query.limit) params.set("limit", String(query.limit))
    return request<DiskTypeFilesPage>(`/disk/type-files?${params.toString()}`)
  },
  diskCategories: () => request<DiskCategories>("/disk/categories"),
  saveDiskCategories: (categories: DiskCategory[]) =>
    request<DiskCategories>("/disk/categories", {
      method: "PUT",
      body: JSON.stringify({ categories }),
    }),
  diskClear: () =>
    request<{ cleared: boolean }>("/disk/data", { method: "DELETE" }),
  diskMoveToTrash: (path: string) =>
    request<{ path: string; trashPath: string }>("/disk/move-to-trash", {
      method: "POST",
      body: JSON.stringify({ path }),
    }),
  startTargetedScan: (query: TargetedQuery) =>
    request<{ taskId: string }>("/targeted/scan", {
      method: "POST",
      body: JSON.stringify(query),
    }),
  cancelTargetedScan: (taskId: string) =>
    request<{ canceled: boolean }>(`/targeted/scan/${taskId}/cancel`, {
      method: "POST",
    }),
  targetedReport: () => request<TargetedReport>("/targeted"),
  targetedEntries: (query: {
    offset: number
    limit: number
    sort: string
    order: "asc" | "desc"
  }) => {
    const params = new URLSearchParams()
    params.set("offset", String(query.offset))
    params.set("limit", String(query.limit))
    params.set("sort", query.sort)
    params.set("order", query.order)
    return request<TargetedEntryPage>(`/targeted/entries?${params.toString()}`)
  },
  targetedMoveToTrash: (paths: string[]) =>
    request<TargetedMoveResult>("/targeted/move-to-trash", {
      method: "POST",
      body: JSON.stringify({ paths }),
    }),
}

// 订阅扫描进度。返回取消函数，组件卸载时必须调用。
export function subscribeScan(
  id: string,
  onEvent: (snap: TaskSnapshot) => void,
): () => void {
  const source = new EventSource(`${base}/scans/${id}/events`)

  source.addEventListener("progress", (event) => {
    try {
      onEvent(JSON.parse((event as MessageEvent).data) as TaskSnapshot)
    } catch {
      // 忽略无法解析的帧
    }
  })

  source.onerror = () => {
    source.close()
  }

  return () => source.close()
}
