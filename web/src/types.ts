export type Risk = "safe" | "review" | "forbidden"

export interface Item {
  path: string
  appName: string
  category: string
  scope: string
  volume: string
  sizeBytes: number
  modTime: string
  owner: string
  risk: Risk
  reasons: string[]
}

export interface AppUser {
  username: string
  uid: number
  groups: string[]
  groupname?: string
  home: string
  shell: string
  appName?: string
  risk: Risk
  reasons: string[]
}

export interface UserFailure {
  username: string
  reason: string
}

export interface UserDeleteResult {
  removed: number
  failed: number
  failedItems?: UserFailure[]
  rejected: number
}

export interface InstalledApp {
  name: string
  display: string
  version: string
  status: string
  source: string
}

export interface UpdateInfo {
  currentVersion: string
  latestVersion: string
  updateAvailable: boolean
  isPrerelease: boolean
  publishedAt: string | null
  releaseNotes: string
  releaseUrl: string
  checkedAt: string
}

export type BugStatus = "planned" | "fixing" | "pending" | "fixed"

export interface BugItem {
  id: string
  title: string
  status: BugStatus
  fixedIn?: string
  issue?: number
}

export interface BugReport {
  items: BugItem[]
  available: boolean
  stale: boolean
}

export interface TrashEntry {
  path: string
  originalPath?: string
  volume: string
  userId: string
  name: string
  isDir: boolean
  sizeBytes: number
  modTime: string
}

export interface Stats {
  residualCount: number
  residualBytes: number
  trashCount: number
  trashBytes: number
  dockerCount: number
  dockerBytes: number
}

export type DockerKind = "container" | "image" | "volume"

export interface DockerResource {
  kind: DockerKind
  id: string
  name: string
  image?: string
  status?: string
  sizeBytes: number
  risk: Risk
  reasons: string[]
}

export interface DockerPruneResult {
  removed: number
  failed: number
  failedItems?: string[]
  dryRun: boolean
}

export interface Report {
  id: string
  startedAt: string
  finishedAt: string
  volumes: string[]
  installed: InstalledApp[]
  items: Item[]
  users: AppUser[]
  docker: DockerResource[]
  trash: TrashEntry[]
  warnings: string[]
  stats: Stats
}

export type TaskStatus = "running" | "done" | "failed" | "canceled"

export interface TaskSnapshot {
  id: string
  kind: string
  status: TaskStatus
  percent: number
  message: string
  error?: string
  startedAt: string
  finishedAt?: string
  result?: unknown
}

export interface SystemInfo {
  uid: number
  isRoot: boolean
  serviceUid: number
  serviceUser: string
  volumes: string[]
  roots: Array<{
    path: string
    category: string
    volume: string
    scope: string
  }>
  capabilities: Record<string, boolean>
}

export interface RuntimeConfig {
  listen: string
  dataDir: string
  trashRetentionDays: number
  trashAutoPurge: boolean
  quarantineDays: number
  whitelist: string[]
  primaryColor: string
}

export type BatchStatus =
  "active" | "partial" | "restored" | "purged" | "failed"

export type EntryStatus = "pending" | "moved" | "restored" | "purged" | "failed"

export interface QuarantineEntry {
  id: string
  appName: string
  category: string
  volume: string
  originalPath: string
  storedPath: string
  sizeBytes: number
  status: EntryStatus
  error?: string
  movedAt?: string
}

export interface Batch {
  id: string
  status: BatchStatus
  createdAt: string
  updatedAt: string
  expiresAt: string
  entries: QuarantineEntry[]
}

export interface PurgeResult {
  removed: number
  bytes: number
  buckets: number
  failed: number
  dryRun: boolean
  retentionDays: number
  failedPaths?: string[]
}

export interface CleanupProblem {
  path: string
  reason: string
}

export interface FailureInfo {
  path: string
  reason: string
}

export interface CleanupResult {
  batch: Batch
  problems: CleanupProblem[]
  executed: boolean
}

export type JunkKind =
  | "windows-thumb"
  | "windows-ini"
  | "macos-finder"
  | "macos-appledouble"
  | "macos-meta"
  | "macos-index"
  | "linux-meta"

export interface JunkEntry {
  path: string
  name: string
  kind: JunkKind
  volume: string
  sizeBytes: number
  isDir: boolean
  modTime: string
}

export interface JunkSkip {
  path: string
  name: string
  isDir: boolean
}

export interface JunkReport {
  id: string
  startedAt: string
  finishedAt: string
  volumes: string[]
  entries: JunkEntry[]
  warnings: string[]
  skipped: JunkSkip[]
  skippedCount: number
  totalCount: number
  totalBytes: number
}

export interface JunkDeleteResult {
  removed: number
  bytes: number
  failed: number
  failedPaths?: string[]
  failedItems?: FailureInfo[]
  executed: boolean
  rejected: number
}

export interface DiskNode {
  name: string
  path: string
  sizeBytes: number
  itemCount: number
  modTime: string
  isDir: boolean
  children?: DiskNode[]
}

export interface DiskReport {
  id: string
  startedAt: string
  finishedAt: string
  roots: DiskNode[]
  totalBytes: number
  totalCount: number
  warnings: string[]
}

export interface DiskSnapshot {
  id: number
  root: string
  status: string
  startedAt: string
  finishedAt: string
  totalBytes: number
  totalCount: number
  warnings?: string[]
  message?: string
}

export interface DiskOverview {
  scanned: boolean
  snapshot?: DiskSnapshot
  report?: DiskReport
  dbSizeBytes: number
}

export interface DiskStatus {
  scanned: boolean
  snapshot?: DiskSnapshot
  dbSizeBytes: number
}

export type DiskSortKey = "size" | "items" | "time" | "name"

export interface DiskChildrenQuery {
  path: string
  sort?: DiskSortKey
  desc?: boolean
  offset?: number
  limit?: number
}

export interface DiskTypeStat {
  category: string
  sizeBytes: number
  count: number
}

export interface DiskTypeReport {
  path: string
  totalBytes: number
  totalCount: number
  types: DiskTypeStat[]
}

export interface DiskTypeFilesQuery {
  path: string
  category: string
  offset?: number
  limit?: number
}

export interface DiskTypeFilesPage {
  items: DiskNode[]
  total: number
}

export interface DiskCategory {
  key: string
  name: string
  exts: string[]
  color: string
}

export interface DiskCategories {
  categories: DiskCategory[]
}

export interface DiskChildrenPage {
  parent: DiskNode
  items: DiskNode[]
  total: number
}

export type TargetedTarget = "file" | "dir" | "both"

export interface TargetedQuery {
  root: string
  patterns: string[]
  excludes: string[]
  target: TargetedTarget
  minSize: number
  maxSize: number
  createdFrom: number
  createdTo: number
  modifiedFrom: number
  modifiedTo: number
  maxDepth: number
  skipHidden: boolean
}

export interface TargetedEntry {
  path: string
  name: string
  isDir: boolean
  sizeBytes: number
  createdAt: string
  modifiedAt: string
}

export interface TargetedReport {
  id: string
  startedAt: string
  finishedAt: string
  query: TargetedQuery
  entries?: TargetedEntry[]
  totalCount: number
  totalBytes: number
  truncated: boolean
  warnings: string[]
}

export interface TargetedEntryPage {
  items: TargetedEntry[]
  total: number
}

export interface TargetedMoveResult {
  moved: number
  bytes: number
  failed: number
  failedItems?: FailureInfo[]
  rejected: number
}
