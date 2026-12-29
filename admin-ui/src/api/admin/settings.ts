import {http} from "@/utils/request";

export interface SettingItem {
    key: string
    value: string
    updatedAt?: string
}

export interface SettingListResponse {
    items: SettingItem[]
}

export const getSettings = () => http.get<SettingListResponse>('/settings')

export const updateSettings = (values: Record<string, string>) =>
    http.put<{ updated: boolean }>('/settings', {values})
