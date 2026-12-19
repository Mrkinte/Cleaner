const raw = typeof window === "undefined" ? "/" : window.__APP_BASE__ || "/"

// 应用访问前缀，带结尾斜杠。统一网关下为 /app/cleaner/，独立端口或开发环境为 /。
export function appBase(): string {
  const path = raw.startsWith("/") ? raw : `/${raw}`
  return path.endsWith("/") ? path : `${path}/`
}

declare global {
  interface Window {
    __APP_BASE__?: string
  }
}
