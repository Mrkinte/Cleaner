import { defineStore } from "pinia"
import { ref } from "vue"
import { api, subscribeScan } from "@/api/client"
import type { Report } from "@/types"

// 扫描是后台长任务，进度通过 SSE 推送，store 只维护当前这次扫描的视图状态。
export const useScanStore = defineStore("scan", () => {
  const running = ref(false)
  const percent = ref(0)
  const message = ref("")
  const error = ref("")
  const report = ref<Report | null>(null)
  const taskId = ref("")

  let unsubscribe: (() => void) | null = null

  function stop() {
    unsubscribe?.()
    unsubscribe = null
  }

  async function start() {
    if (running.value) return

    stop()
    running.value = true
    error.value = ""
    percent.value = 0
    message.value = "正在启动扫描"

    try {
      const { taskId: id } = await api.startScan()
      taskId.value = id

      unsubscribe = subscribeScan(id, (snap) => {
        percent.value = snap.percent
        message.value = snap.message

        if (snap.status === "done") {
          report.value = (snap.result as Report | undefined) ?? null
          running.value = false
          stop()
        } else if (snap.status === "failed") {
          error.value = snap.error ?? "扫描失败"
          running.value = false
          stop()
        }
      })
    } catch (e) {
      error.value = e instanceof Error ? e.message : String(e)
      running.value = false
    }
  }

  return { running, percent, message, error, report, taskId, start, stop }
})
