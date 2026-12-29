import {http} from "@/utils/request";

export interface AuditItem {
    id: number
    actorType: number
    actorId: number
    action: string
    targetType: string
    targetId: string
    result: number
    detail?: string
    ip?: string
    createdAt: string
}

export interface AuditListResponse {
    items: AuditItem[]
    total: number
    page: number
    size: number
}

export interface AuditQuery {
    action?: string
    targetType?: string
    from?: string
    to?: string
    size?: number
}

export const listAudits = (params: AuditQuery) => http.get<AuditListResponse>('/audit', {params})
