import { get, post, put, del } from '../../utils/request'

export type ResourceScopeMode = 'all' | 'restricted'
export type ResourceScopeTargetType = 'wecom_dept' | 'wecom_user' | 'local_user'
export type WeComTenantRole = 'viewer' | 'contributor' | 'admin' | 'owner'

export interface WeComRuntimeSettings {
  enabled: boolean
  password_login_enabled: boolean
  force_password_env: boolean
  corp_id: string
  agent_id: string
  has_corp_secret: boolean
  has_contacts_secret: boolean
  api_base_url: string
  default_email_domain: string
  auto_link_by_email: boolean
  target_tenant_id: number
  default_role: WeComTenantRole
  sync_interval_minutes: number
}

export interface WeComAdminSettingsUpdatePayload {
  enabled?: boolean
  password_login_enabled?: boolean
  corp_id?: string
  agent_id?: string
  corp_secret?: string
  clear_contacts_secret?: boolean
  contacts_secret?: string
  api_base_url?: string
  default_email_domain?: string
  auto_link_by_email?: boolean
  target_tenant_id?: number
  default_role?: WeComTenantRole
  sync_interval_minutes?: number
}

export interface WeComSyncStatus {
  running: boolean
  last_sync_at?: string
  last_sync_success: boolean
  last_sync_error?: string
  last_warning?: string
  department_count: number
  member_count: number
}

export interface WeComWorkspaceOption {
  id: number
  name: string
}

export interface WeComAdminSettingsResponse {
  success: boolean
  settings: WeComRuntimeSettings
  sync_status: WeComSyncStatus
  workspaces: WeComWorkspaceOption[]
}

export interface WeComConnectionTestRequest {
  corp_id?: string
  agent_id?: string
  corp_secret?: string
  contacts_secret?: string
  api_base_url?: string
}

export interface WeComConnectionTestResponse {
  success: boolean
  agent_name?: string
  department_count?: number
  warning?: string
  message: string
}

export interface WeComDepartmentNode {
  dept_id: number
  parent_id: number
  name: string
  order_num: number
  member_count: number
  children?: WeComDepartmentNode[]
}

export interface WeComMemberItem {
  corp_id: string
  wecom_user_id: string
  name: string
  alias?: string
  position?: string
  avatar?: string
  email?: string
  status: number
  department_ids: number[]
  department_names?: string[]
  local_user_id?: string
}

export interface LocalUserItem {
  id: string
  username: string
  email: string
  avatar?: string
}

export interface WeComRoleRule {
  id?: string
  tenant_id: number
  target_type: 'wecom_dept' | 'wecom_user'
  target_id: string
  target_name: string
  tenant_role: WeComTenantRole
  is_system_admin: boolean
  created_at?: string
  updated_at?: string
}

export interface ResourceScopeTargetView {
  target_type: ResourceScopeTargetType
  target_id: string
  target_name?: string
  extra?: string
}

export interface ResourceAccessScopeView {
  resource_type: 'agent' | 'knowledge_base'
  resource_id: string
  scope_mode: ResourceScopeMode
  targets: ResourceScopeTargetView[]
}

export interface UpdateResourceAccessScopePayload {
  scope_mode: ResourceScopeMode
  targets: Array<{
    target_type: ResourceScopeTargetType
    target_id: string
  }>
}

// ── SystemAdmin Enterprise WeChat Configuration & Sync APIs ──

export async function getWeComAdminSettings(): Promise<WeComAdminSettingsResponse> {
  return (await get('/api/v1/system/admin/wecom/settings')) as unknown as WeComAdminSettingsResponse
}

export async function updateWeComAdminSettings(
  payload: WeComAdminSettingsUpdatePayload,
): Promise<{ success: boolean; settings: WeComRuntimeSettings }> {
  return (await put('/api/v1/system/admin/wecom/settings', payload)) as unknown as {
    success: boolean
    settings: WeComRuntimeSettings
  }
}

export async function testWeComConnection(
  payload: WeComConnectionTestRequest,
): Promise<WeComConnectionTestResponse> {
  return (await post('/api/v1/system/admin/wecom/test-connection', payload)) as unknown as WeComConnectionTestResponse
}

export async function triggerWeComContactsSync(): Promise<{
  success: boolean
  sync_status: WeComSyncStatus
}> {
  return (await post('/api/v1/system/admin/wecom/sync', {})) as unknown as {
    success: boolean
    sync_status: WeComSyncStatus
  }
}

export async function getWeComContactsSyncStatus(): Promise<{
  success: boolean
  sync_status: WeComSyncStatus
}> {
  return (await get('/api/v1/system/admin/wecom/sync-status')) as unknown as {
    success: boolean
    sync_status: WeComSyncStatus
  }
}

export async function listWeComRoleRules(tenantId?: number): Promise<{
  success: boolean
  data: WeComRoleRule[]
}> {
  const qs = tenantId && tenantId > 0 ? `?tenant_id=${encodeURIComponent(String(tenantId))}` : ''
  return (await get(`/api/v1/system/admin/wecom/role-rules${qs}`)) as unknown as {
    success: boolean
    data: WeComRoleRule[]
  }
}

export async function saveWeComRoleRule(rule: WeComRoleRule): Promise<{
  success: boolean
  data: WeComRoleRule
}> {
  return (await post('/api/v1/system/admin/wecom/role-rules', rule)) as unknown as {
    success: boolean
    data: WeComRoleRule
  }
}

export async function deleteWeComRoleRule(ruleId: string, tenantId?: number): Promise<{ success: boolean }> {
  const qs = tenantId && tenantId > 0 ? `?tenant_id=${encodeURIComponent(String(tenantId))}` : ''
  return (await del(`/api/v1/system/admin/wecom/role-rules/${encodeURIComponent(ruleId)}${qs}`)) as unknown as {
    success: boolean
  }
}

// ── Workspace Contacts Picker APIs (Contributor+) ──

export async function getWeComContactsTree(): Promise<{
  success: boolean
  wecom_enabled: boolean
  departments: WeComDepartmentNode[]
  sync_status: WeComSyncStatus
}> {
  return (await get('/api/v1/wecom/contacts/tree')) as unknown as {
    success: boolean
    wecom_enabled: boolean
    departments: WeComDepartmentNode[]
    sync_status: WeComSyncStatus
  }
}

export async function searchWeComContactsMembers(params: {
  q?: string
  dept_id?: number
  limit?: number
  include_local?: boolean
}): Promise<{
  success: boolean
  members: WeComMemberItem[]
  local_users?: LocalUserItem[]
}> {
  const sp = new URLSearchParams()
  if (params.q) sp.set('q', params.q)
  if (params.dept_id && params.dept_id > 0) sp.set('dept_id', String(params.dept_id))
  if (params.limit && params.limit > 0) sp.set('limit', String(params.limit))
  if (params.include_local) sp.set('include_local', 'true')
  const qs = sp.toString() ? `?${sp.toString()}` : ''
  return (await get(`/api/v1/wecom/contacts/members${qs}`)) as unknown as {
    success: boolean
    members: WeComMemberItem[]
    local_users?: LocalUserItem[]
  }
}

// ── Unified Agent & Knowledge Base Visibility Scope APIs ──

export async function getAgentAccessScope(agentId: string): Promise<{
  success: boolean
  data: ResourceAccessScopeView
}> {
  return (await get(`/api/v1/agents/${encodeURIComponent(agentId)}/access-scope`)) as unknown as {
    success: boolean
    data: ResourceAccessScopeView
  }
}

export async function updateAgentAccessScope(
  agentId: string,
  payload: UpdateResourceAccessScopePayload,
): Promise<{
  success: boolean
  data: ResourceAccessScopeView
}> {
  return (await put(`/api/v1/agents/${encodeURIComponent(agentId)}/access-scope`, payload)) as unknown as {
    success: boolean
    data: ResourceAccessScopeView
  }
}

export async function getKBAccessScope(kbId: string): Promise<{
  success: boolean
  data: ResourceAccessScopeView
}> {
  return (await get(`/api/v1/knowledge-bases/${encodeURIComponent(kbId)}/access-scope`)) as unknown as {
    success: boolean
    data: ResourceAccessScopeView
  }
}

export async function updateKBAccessScope(
  kbId: string,
  payload: UpdateResourceAccessScopePayload,
): Promise<{
  success: boolean
  data: ResourceAccessScopeView
}> {
  return (await put(`/api/v1/knowledge-bases/${encodeURIComponent(kbId)}/access-scope`, payload)) as unknown as {
    success: boolean
    data: ResourceAccessScopeView
  }
}
