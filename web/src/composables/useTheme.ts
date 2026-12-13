import { computed, ref } from "vue";
import { darkTheme } from "naive-ui";
import type { GlobalThemeOverrides } from "naive-ui";
import { api } from "@/api/client";

export type ThemeMode = "light" | "dark";

// NaiveUI 亮色与暗色主题的内置主色，主题色为空时跟随它们。
const NAIVE_PRIMARY_LIGHT = "#18a058";
const NAIVE_PRIMARY_DARK = "#63e2b7";

const MODE_KEY = "cleaner.themeMode";
const HEX_COLOR = /^#[0-9a-fA-F]{6}$/;

function readMode(): ThemeMode {
  return localStorage.getItem(MODE_KEY) === "dark" ? "dark" : "light";
}

const mode = ref<ThemeMode>(readMode());
const primaryColor = ref("");
let loaded: Promise<void> | null = null;

// 把颜色按比例混向目标通道值，用于生成 hover / pressed 变体。
function shade(hex: string, target: number, ratio: number): string {
  const value = parseInt(hex.slice(1), 16);
  const channels = [(value >> 16) & 0xff, (value >> 8) & 0xff, value & 0xff];
  return (
    "#" +
    channels
      .map((channel) => Math.round(channel + (target - channel) * ratio))
      .map((channel) => channel.toString(16).padStart(2, "0"))
      .join("")
  );
}

// 设置主题色，空值恢复 NaiveUI 默认主题色，非法值被忽略。
export function setPrimaryColor(color: string | null) {
  if (!color) {
    primaryColor.value = "";
    return;
  }
  if (HEX_COLOR.test(color)) {
    primaryColor.value = color;
  }
}

// 从后端读取主题色，仅首次调用会真正请求。
export function loadPrimaryColor() {
  if (!loaded) {
    loaded = api
      .config()
      .then((cfg) => setPrimaryColor(cfg.primaryColor))
      .catch(() => {});
  }
  return loaded;
}

// 主题状态：亮色/暗色只保存在前端，主题色由后端下发。
export function useTheme() {
  const theme = computed(() => (mode.value === "dark" ? darkTheme : null));

  // 当前亮/暗模式下 NaiveUI 的内置主色。
  const defaultPrimaryColor = computed(() =>
    mode.value === "dark" ? NAIVE_PRIMARY_DARK : NAIVE_PRIMARY_LIGHT,
  );

  // 未自定义主题色时返回 NaiveUI 内置主色。
  const effectivePrimaryColor = computed(
    () => primaryColor.value || defaultPrimaryColor.value,
  );

  const themeOverrides = computed<GlobalThemeOverrides>(() => {
    const common: GlobalThemeOverrides["common"] = { borderRadius: "8px" };
    if (primaryColor.value) {
      common.primaryColor = primaryColor.value;
      common.primaryColorHover = shade(primaryColor.value, 255, 0.15);
      common.primaryColorPressed = shade(primaryColor.value, 0, 0.15);
      common.primaryColorSuppl = shade(primaryColor.value, 255, 0.15);
    }
    return {
      common,
      Card: {
        titleFontWeight: "700",
      },
    };
  });

  function setMode(next: ThemeMode) {
    mode.value = next;
    localStorage.setItem(MODE_KEY, next);
  }

  return {
    mode,
    defaultPrimaryColor,
    effectivePrimaryColor,
    theme,
    themeOverrides,
    setMode,
  };
}
