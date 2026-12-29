<template>
  <div class="layout-container">
    <el-container>
      <Aside></Aside>
      <el-container direction="vertical">
        <Header></Header>
        <Main></Main>
      </el-container>
    </el-container>
  </div>
</template>

<script setup lang="ts">
import Aside from "@/layout/components/Aside/index.vue";
import Header from "@/layout/components/Header/index.vue";
import Main from "@/layout/components/Main/index.vue";
</script>

<style scoped lang="scss">
</style>
