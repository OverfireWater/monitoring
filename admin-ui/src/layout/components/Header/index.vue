<template>
  <el-header class="layout-header">
    <div class="layout-header-left">
      <breadcrumb></breadcrumb>
    </div>
    <div class="layout-header-right">
      <setting></setting>
    </div>
  </el-header>
</template>

<script setup lang="ts">
import breadcrumb from "./breadcrumb/index.vue";
import setting from "./setting/index.vue";
</script>

<style lang="scss">
.layout-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  background-color: #fff;
  border-bottom: 1px solid var(--el-border-color-light);

  .layout-header-left {
    display: flex;
    align-items: center;
    gap: 10px;
  }

  .layout-header-right {
    display: flex;
    align-items: center;
  }
}
</style>
