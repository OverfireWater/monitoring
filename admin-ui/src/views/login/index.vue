<template>
  <div class="login-container">
    <el-row class="row-container">
      <el-col :span="12" :xs="0"></el-col>
      <el-col :span="12" :xs="24">
        <el-form class="login-form" :model="loginForm" :rules="rules" ref="loginForms" @submit.prevent @keyup.enter="login()">
          <el-form-item>
            <h1>欢迎来到监控管理端</h1>
          </el-form-item>
          <el-form-item prop="username">
            <el-input type="text" v-model="loginForm.username" :prefix-icon="User"
                      placeholder="用户名" autocomplete="username"></el-input>
          </el-form-item>
          <el-form-item prop="password">
            <el-input type="password" v-model="loginForm.password" :prefix-icon="Lock"
                      placeholder="口令" autocomplete="current-password" show-password></el-input>
          </el-form-item>
          <el-form-item v-if="err" class="login-error-item">
            <el-alert :title="err" type="error" :closable="false"></el-alert>
          </el-form-item>
          <el-form-item class="login-button-item">
            <el-button :loading="loading" class="login-button" type="primary" @click="login()">登录
            </el-button>
          </el-form-item>
        </el-form>
      </el-col>
    </el-row>
  </div>
</template>

<script setup lang="ts">
import {User, Lock} from "@element-plus/icons-vue";
import {reactive, ref, useTemplateRef} from "vue";
import useUserStore from "@/store/modules/user.ts";
import {useRoute, useRouter} from "vue-router";
import {ElNotification, type FormInstance, type FormRules} from "element-plus";
import {getTime} from "@/utils/time.ts";
import {errorMessage} from "@/utils/request.ts";

let userStore = useUserStore();
let $router = useRouter()
let $route = useRoute()

// 不预填任何账号或口令（5 号 P7）
let loginForm = reactive({
  username: '',
  password: ''
})

let rules: FormRules = {
  username: [
    {required: true, message: '请输入用户名', trigger: 'blur'}
  ],
  password: [
    {required: true, message: '请输入口令', trigger: 'blur'},
    {min: 8, max: 128, message: '口令长度在 8-128 位', trigger: 'blur'}
  ]
}
// 表单ref引用
let loginFormRef = useTemplateRef<FormInstance>('loginForms')

let loading = ref(false)
let err = ref('')

// 登录按钮回调
const login = async () => {
  try {
    await loginFormRef.value?.validate()
  } catch {
    return
  }
  loading.value = true
  err.value = ''
  try {
    await userStore.login(loginForm)
    let redirect = typeof $route.query.redirect === 'string' ? $route.query.redirect : ''
    await $router.replace(redirect || '/overview')
    ElNotification({
      type: 'success',
      title: `${getTime()}好`,
      message: '欢迎回来'
    })
  } catch (e) {
    err.value = errorMessage(e)
  } finally {
    loading.value = false
  }
}
</script>

<style scoped lang="scss">
.login-container {
  width: 100%;
  height: 100vh;
  background: url("@/assets/images/background.jpg") no-repeat;
  background-size: cover;

  .row-container {
    position: relative;
    top: 40vh;
  }

  .login-form {
    width: 80%;
    padding: 50px 40px;
    background: url("@/assets/images/login_form.png") no-repeat;
    background-size: cover;

    h1 {
      color: white;
      font-size: 30px;
    }

    .login-button-item {
      margin-bottom: 0;

      .login-button {
        width: 100%;
      }
    }
  }
}
</style>
