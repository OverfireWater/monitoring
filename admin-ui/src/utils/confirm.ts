import {ElMessageBox} from "element-plus";

// 写操作二次确认：取消/关闭返回 false（5 号 M4）
export async function confirmAction(message: string): Promise<boolean> {
    try {
        await ElMessageBox.confirm(message, '确认', {
            confirmButtonText: '确定',
            cancelButtonText: '取消',
            type: 'warning'
        })
        return true
    } catch {
        return false
    }
}
