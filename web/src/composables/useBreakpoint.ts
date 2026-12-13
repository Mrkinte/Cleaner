import { onMounted, onUnmounted, ref } from 'vue'

const QUERY = '(max-width: 767px)'

// 移动端断点，< 768px 时切换为抽屉导航。
export function useBreakpoint() {
  const isMobile = ref(false)
  let mql: MediaQueryList | null = null

  const update = () => {
    isMobile.value = mql?.matches ?? false
  }

  onMounted(() => {
    mql = window.matchMedia(QUERY)
    update()
    mql.addEventListener('change', update)
  })

  onUnmounted(() => {
    mql?.removeEventListener('change', update)
  })

  return isMobile
}
