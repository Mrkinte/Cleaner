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
