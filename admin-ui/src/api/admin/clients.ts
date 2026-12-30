import {http} from "@/utils/request";

export interface ClientItem {
    id: number
    clientNo: string
    fpShort: string
    model: string
    osVersion: string
    appVersion: string
    macMasked: string
    status: number
    disabledReason?: string
    approvedAt?: string
    lastSeenAt?: string
    createdAt: string
}

export interface ClientListResponse {
    items: ClientItem[]
    total: number
    page: number
    size: number
}

export interface ClientListQuery {
    page?: number
    size?: number
    status?: number
}

export interface ClientDeviceAccessItem {
    deviceId: number
    alias: string
    status: number
    authorized: boolean
    grantedAt?: string
}

export interface ClientDeviceAccessResponse {
    items: ClientDeviceAccessItem[]
}

export interface ClientDeviceAccessResult {
    clientId: number
    deviceId: number
    authorized: boolean
}

export const listClients = (params: ClientListQuery) => http.get<ClientListResponse>('/clients', {params})

export const approveClient = (id: number) => http.post<{ id: number; status: string }>(`/clients/${id}/approve`)

export const disableClient = (id: number, reason: string) =>
    http.post<{ id: number; status: string }>(`/clients/${id}/disable`, {reason})

export const resetClient = (id: number) => http.post<{ id: number; status: string }>(`/clients/${id}/reset`)

export const listClientDevices = (id: number) =>
    http.get<ClientDeviceAccessResponse>(`/clients/${id}/devices`)

export const authorizeClientDevice = (clientId: number, deviceId: number) =>
    http.post<ClientDeviceAccessResult>(`/clients/${clientId}/devices/${deviceId}/authorize`)

export const revokeClientDevice = (clientId: number, deviceId: number) =>
    http.delete<ClientDeviceAccessResult>(`/clients/${clientId}/devices/${deviceId}`)
