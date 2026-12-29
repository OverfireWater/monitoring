<template>
  <el-main class="layout-main">
    <router-view v-slot="{ Component }">
      <transition name="fade">
        <component :is="Component" v-if="flag"></component>
      </transition>
    </router-view>
  </el-main>
</template>

<script setup lang="ts">
import {watch, ref, nextTick} from "vue";
import useLayoutSettingStore from "@/store/modules/setting.ts";

let layoutSettingStore = useLayoutSettingStore();
// 是否刷新
let flag = ref(true)
// 监听是否刷新
watch(() => layoutSettingStore.refresh, () => {
  flag.value = false
  nextTick(() => {
    flag.value = true
  })
})
</script>

<style scoped lang="scss">
.layout-main {
  height: calc(100vh - 60px);
}

.fade-enter-from {
  opacity: 0;
}

.fade-enter-active {
  transition: all 1s;
}

.fade-enter-to {
  opacity: 1;
}
</style>
