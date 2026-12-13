import type {
  Batch,
  CleanupResult,
  DockerPruneResult,
  JunkDeleteResult,
  JunkReport,
  PurgeResult,
  RuntimeConfig,
  SystemInfo,
  TaskSnapshot,
  UpdateInfo,
} from '@/types'
import { appBase } from '@/utils/base'

const base = `${appBase()}api`

async function request<T>(path: string, init?: RequestInit): Promise<T> {
  const res = await fetch(base + path, {
    headers: { 'Content-Type': 'application/json' },
    ...init,
  })
  if (!res.ok) {
    throw new Error(`${res.status} ${await res.text()}`)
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
  health: () => request<{ status: string; version: string; time: string }>('/health'),
  checkUpdate: (refresh = false) =>
    request<UpdateInfo>(`/update/check${refresh ? '?refresh=true' : ''}`),
  system: () => request<SystemInfo>('/system'),
  config: () => request<RuntimeConfig>('/config'),
  updateConfig: (cfg: RuntimeConfig) =>
    request<RuntimeConfig>('/config', { method: 'PUT', body: JSON.stringify(cfg) }),
  startScan: () => request<{ taskId: string }>('/scan', { method: 'POST' }),
  cleanup: (payload: CleanupPayload) =>
    request<CleanupResult>('/cleanup', { method: 'POST', body: JSON.stringify(payload) }),
  batches: () => request<Batch[]>('/batches'),
  restoreBatch: (id: string) => request<Batch>(`/batches/${id}/restore`, { method: 'POST' }),
  purgeBatch: (id: string) => request<Batch>(`/batches/${id}/purge`, { method: 'POST' }),
  deleteBatch: (id: string) =>
    request<{ deleted: string }>(`/batches/${id}`, { method: 'DELETE' }),
  clearBatches: () =>
    request<{ deleted: number; skipped: number; failed: number }>('/batches', {
      method: 'DELETE',
    }),
  trashDelete: (paths: string[], dryRun: boolean) =>
    request<PurgeResult>('/trash/purge', {
      method: 'POST',
      body: JSON.stringify({ paths, dryRun }),
    }),
  dockerPrune: (containers: string[], images: string[], dryRun: boolean) =>
    request<{ result: DockerPruneResult; rejected: number }>('/docker/prune', {
      method: 'POST',
      body: JSON.stringify({ containers, images, dryRun }),
    }),
  startJunkScan: () => request<{ taskId: string }>('/junk/scan', { method: 'POST' }),
  junkReport: () => request<JunkReport>('/junk'),
  junkDelete: (paths: string[], execute: boolean) =>
    request<JunkDeleteResult>('/junk/delete', {
      method: 'POST',
      body: JSON.stringify({ paths, execute }),
    }),
}

// 订阅扫描进度。返回取消函数，组件卸载时必须调用。
export function subscribeScan(id: string, onEvent: (snap: TaskSnapshot) => void): () => void {
  const source = new EventSource(`${base}/scans/${id}/events`)

  source.addEventListener('progress', (event) => {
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
