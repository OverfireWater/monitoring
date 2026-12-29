import {http} from "@/utils/request";
import type {AuditItem} from "@/api/admin/audit";

export interface OverviewResponse {
    devicesTotal: number
    devicesEnabled: number
    clientsPending: number
    clientsTotal: number
    liveActive: number
    liveBytesMonth: number
    recentAudits: AuditItem[]
}

export const getOverview = () => http.get<OverviewResponse>('/overview')
