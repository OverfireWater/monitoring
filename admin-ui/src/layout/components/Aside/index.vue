<template>
  <el-aside class="layout-aside" :class="{fold: layoutSettingStore.fold}" @transitionend="scheduleUpdate">
    <div class="logo" v-if="!setting.logoHidden">
      <img :src="setting.logo" alt="LOGO">
      <p v-show="!layoutSettingStore.fold">{{ setting.title }}</p>
    </div>
    <el-scrollbar class="scrollbar">
      <!-- 菜单：选中态为可滑动的胶囊块（tab 点击反馈） -->
      <div ref="menuWrap" class="menu-wrap">
        <span class="menu-slider" :style="sliderStyle" aria-hidden="true"></span>
        <el-menu :collapse="layoutSettingStore.fold" :default-active="$route.path">
          <Menu :menuList="userStore.menuRoutes"></Menu>
        </el-menu>
      </div>
    </el-scrollbar>
  </el-aside>
</template>

<script setup lang="ts">
import {nextTick, onBeforeUnmount, onMounted, ref, watch} from "vue";
import setting from "@/setting.ts";
import Menu from "../Menu/index.vue";
import useUserStore from "@/store/modules/user.ts";
import {useRoute} from "vue-router";
import useLayoutSettingStore from "@/store/modules/setting.ts";

let userStore = useUserStore();
let $route = useRoute();
let layoutSettingStore = useLayoutSettingStore();

const menuWrap = ref<HTMLElement | null>(null);
const sliderStyle = ref({transform: "translateY(0px)", left: "0px", width: "0px", height: "0px", opacity: 0});
let resizeObserver: ResizeObserver | null = null;
let menuMutationObserver: MutationObserver | null = null;

/** 把胶囊滑块移动到当前激活的菜单项（用 getBoundingClientRect 差值，避免 offsetParent 差异）。 */
const updateSlider = () => {
  const wrap = menuWrap.value;
  if (!wrap) return;
  const active = wrap.querySelector<HTMLElement>(".el-menu-item.is-active");
  if (!active) {
    sliderStyle.value = {...sliderStyle.value, opacity: 0};
    return;
  }
  const wrapRect = wrap.getBoundingClientRect();
  const itemRect = active.getBoundingClientRect();
  sliderStyle.value = {
    transform: `translateY(${itemRect.top - wrapRect.top}px)`,
    left: `${itemRect.left - wrapRect.left}px`,
    width: `${itemRect.width}px`,
    height: `${itemRect.height}px`,
    opacity: 1,
  };
};

const scheduleUpdate = () => {
  nextTick(() => requestAnimationFrame(updateSlider));
};

watch(() => $route.path, scheduleUpdate);
watch(() => layoutSettingStore.fold, scheduleUpdate);
onMounted(() => {
  scheduleUpdate();
  window.addEventListener("resize", scheduleUpdate);
  // 折叠宽度动画结束后，菜单项宽度才稳定；用 ResizeObserver 重新对齐滑块
  if (typeof ResizeObserver !== "undefined" && menuWrap.value) {
    resizeObserver = new ResizeObserver(() => updateSlider());
    resizeObserver.observe(menuWrap.value);
  }
  // 折叠/展开时 Element Plus 的 horizontal-collapse-transition 会替换 .el-menu 节点：
  // transitionend 在旧节点移除前触发，新节点宽度在替换后才生效，这里在节点替换后再对齐一次
  if (typeof MutationObserver !== "undefined" && menuWrap.value) {
    menuMutationObserver = new MutationObserver(() => scheduleUpdate());
    menuMutationObserver.observe(menuWrap.value, {childList: true});
  }
});
onBeforeUnmount(() => {
  window.removeEventListener("resize", scheduleUpdate);
  resizeObserver?.disconnect();
  resizeObserver = null;
  menuMutationObserver?.disconnect();
  menuMutationObserver = null;
});
</script>

<style scoped lang="scss">
$logo-padding: 12px;
$img-size: 32px;
$aside-width: 200px;

.layout-aside {
  width: $aside-width;
  background-color: $base-menu-aslide-background;
  color: var(--el-text-color-primary);
  border-right: 1px solid var(--el-border-color-light);
  transition: width 0.3s cubic-bezier(0.4, 0, 0.2, 1);
  overflow: hidden;

  &.fold {
    width: 60px;
  }

  .logo {
    display: flex;
    align-items: center;
    width: 100%;
    height: 60px;
    padding: 0 $logo-padding;
    box-sizing: border-box;
    color: var(--el-text-color-primary);
    gap: 10px;

    img {
      width: $img-size;
      height: $img-size;
      flex-shrink: 0;
    }

    p {
      font-size: 17px;
      font-weight: 600;
      letter-spacing: 0.01em;
      white-space: nowrap;
      color: var(--el-text-color-primary);
    }
  }

  .scrollbar {
    width: 100%;
    height: calc(100vh - 60px);

    .el-menu {
      border: unset;
      background-color: transparent;
      --el-menu-bg-color: transparent;
      --el-menu-hover-bg-color: transparent;
      --el-menu-active-color: var(--el-color-primary);
    }
  }

  .menu-wrap {
    position: relative;
    padding: 6px 0 12px;

    .menu-slider {
      position: absolute;
      left: 0;
      top: 0;
      z-index: 0;
      border-radius: 999px;
      background: color-mix(in srgb, var(--el-color-primary) 12%, transparent);
      box-shadow: inset 0 0 0 1px color-mix(in srgb, var(--el-color-primary) 18%, transparent);
      transition: transform 0.28s cubic-bezier(0.16, 1, 0.3, 1), height 0.28s cubic-bezier(0.16, 1, 0.3, 1), opacity 0.2s;
      pointer-events: none;
      will-change: transform;
    }

    :deep(.el-menu) {
      position: relative;
      z-index: 1;
    }

    :deep(.el-menu-item) {
      position: relative;
      z-index: 1;
      height: 44px;
      line-height: 44px;
      margin: 4px 10px;
      padding: 0 14px !important;
      border-radius: 999px;
      color: var(--el-text-color-regular);
      font-size: 14px;
      transition: color 0.2s, transform 0.12s;

      .el-icon {
        color: inherit;
        margin-right: 10px;
        transition: color 0.2s;
      }

      &:hover {
        color: var(--el-color-primary);
        background: transparent;
      }

      &:active {
        transform: scale(0.98);
      }

      &.is-active {
        color: var(--el-color-primary);
        font-weight: 600;
        background: transparent;
      }
    }
  }

  &.fold {
    .logo {
      justify-content: center;
      padding: 0;
    }

    .menu-wrap {
      :deep(.el-menu-item) {
        margin: 4px 6px;
        padding: 0 !important;
        justify-content: center;

        .el-icon {
          margin-right: 0;
        }
      }
    }
  }
}

@media (prefers-reduced-motion: reduce) {
  .layout-aside,
  .menu-wrap .menu-slider,
  .menu-wrap :deep(.el-menu-item) {
    transition: none;
  }
}
</style>
