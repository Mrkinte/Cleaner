import TrimApp from "@trimjs/web-app"

let sdk: TrimApp | null = null

async function getApp() {
  if (!sdk) sdk = new TrimApp()
  await sdk.ready()
  return sdk
}

export async function openInFileManager(path: string) {
  const app = await getApp()
  if (app.isStandaloneWeb) {
    throw new Error("请在飞牛系统中打开文件管理器")
  }
  await app.openFileManager(path)
}

function isPickerCancel(err: unknown) {
  if (err == null) return true
  if (typeof err === "object") {
    const record = err as { code?: unknown; msg?: unknown; message?: unknown }
    if (record.code === -1) return true
    err = record.msg ?? record.message ?? ""
  }
  if (typeof err !== "string") return false
  const text = err.toLowerCase()
  return text === "cancel" || text === "cancelled"
}

export async function pickDirectory(title: string) {
  const app = await getApp()
  if (app.isStandaloneWeb) {
    throw new Error("请在飞牛系统中选择目录，或手动填写路径")
  }
  try {
    const paths = await app.pickFile({
      directory: true,
      multiple: false,
      sidebarGroup: ["myFiles", "storage", "external"],
      title,
    })
    return paths?.[0] ?? ""
  } catch (err) {
    if (isPickerCancel(err)) return ""
    throw err instanceof Error ? err : new Error("选择目录失败")
  }
}
