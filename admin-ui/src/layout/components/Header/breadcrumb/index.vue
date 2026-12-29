<template>
  <el-icon @click="changIcon">
    <component :is="layoutSettingStore.fold ? 'Fold': 'Expand'"></component>
  </el-icon>
  <el-breadcrumb separator-icon="ArrowRight">
    <el-breadcrumb-item class="breadcrumb" v-for="(item, index) in $route.matched" :key="index" v-show="item.meta.title" :to="item.path">
      <el-icon>
        <component :is="item.meta.icon"></component>
      </el-icon>
      <span>{{ item.meta.title }}</span>
    </el-breadcrumb-item>
  </el-breadcrumb>
</template>

<script setup lang="ts">
import useLayoutSettingStore from "@/store/modules/setting.ts";
import {useRoute} from "vue-router";

let $route = useRoute()
let layoutSettingStore = useLayoutSettingStore();

const changIcon = () => {
  layoutSettingStore.fold = !layoutSettingStore.fold;
}
</script>

<style scoped lang="scss">
.breadcrumb {
  display: flex;
  align-items: center;
  .el-icon {
    margin-right: 5px;
  }
}
</style>
