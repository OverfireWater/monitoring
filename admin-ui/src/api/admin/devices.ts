import {http} from "@/utils/request";

export interface DeviceItem {
    id: number
    brand: string
    uid: string
    serial: string
    alias: string
    devType: string
    connectMode: string
    capabilities: number
    capabilityNames: string[]
    channelCount: number
    ptzEnabled: boolean
    liveBridgeEnabled: boolean
    status: number
    lastSeenAt?: string
    createdAt: string
}

export interface DeviceListResponse {
    items: DeviceItem[]
    total: number
    page: number
    size: number
}

export interface DeviceListQuery {
    page?: number
    size?: number
    alias?: string
    status?: number
}

export interface DevicePatchRequest {
    alias?: string
    status?: number
    ptzEnabled?: boolean
    liveBridgeEnabled?: boolean
    capabilities?: number
    channelCount?: number
}

export const listDevices = (params: DeviceListQuery) => http.get<DeviceListResponse>('/devices', {params})

export const patchDevice = (id: number, data: DevicePatchRequest) =>
    http.patch<{ id: number }>(`/devices/${id}`, data)
