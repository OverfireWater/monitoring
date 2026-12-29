import {defineStore} from "pinia";

const useLayoutSettingStore = defineStore('SettingStore', {
    state: ()=>{
        return {
            fold: false, // 菜单折叠按钮
            refresh: false, //刷新按钮
        }
    }
})
export default useLayoutSettingStore
