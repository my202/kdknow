<template>
  <div class="wecom-admin-panel">
    <t-loading :loading="loading">
      <!-- 1. 登录方式与防锁死开关 -->
      <div class="wecom-card">
        <div class="wecom-card__header">
          <div>
            <h3>{{ t('wecom.admin.switchCardTitle') }}</h3>
            <p>{{ t('wecom.admin.switchCardDesc') }}</p>
          </div>
          <t-tag v-if="form.force_password_env" theme="warning" variant="light">
            {{ t('wecom.admin.forcePasswordEnvTag') }}
          </t-tag>
        </div>

        <t-alert theme="info" :message="t('wecom.admin.antiLockoutHint')" class="wecom-alert" />

        <div class="wecom-row">
          <div class="wecom-row__info">
            <div class="wecom-row__label">{{ t('wecom.admin.enableWeComLabel') }}</div>
            <div class="wecom-row__desc">{{ t('wecom.admin.enableWeComDesc') }}</div>
          </div>
          <div class="wecom-row__ctrl">
            <t-switch v-model="form.enabled" />
          </div>
        </div>

        <div class="wecom-row">
          <div class="wecom-row__info">
            <div class="wecom-row__label">{{ t('wecom.admin.enablePasswordLabel') }}</div>
            <div class="wecom-row__desc">{{ t('wecom.admin.enablePasswordDesc') }}</div>
          </div>
          <div class="wecom-row__ctrl">
            <t-switch v-model="form.password_login_enabled" :disabled="form.force_password_env" />
          </div>
        </div>
      </div>

      <!-- 2. 企业微信自建应用凭证 -->
      <div class="wecom-card">
        <div class="wecom-card__header">
          <div>
            <h3>{{ t('wecom.admin.appCardTitle') }}</h3>
            <p>{{ t('wecom.admin.appCardDesc') }}</p>
          </div>
        </div>

        <div class="wecom-form-grid">
          <div class="wecom-field wecom-field--full">
            <label>{{ t('wecom.admin.callbackDomainLabel') }}</label>
            <div class="callback-ref-box">
              <code>{{ callbackDomainRef }}</code>
              <span class="callback-sep">·</span>
              <code>{{ callbackUrlRef }}</code>
              <t-button size="small" variant="text" @click="copyCallbackUrl">
                <template #icon><t-icon name="file-copy" /></template>
                {{ t('common.copy') }}
              </t-button>
            </div>
          </div>

          <div class="wecom-field">
            <label>{{ t('wecom.admin.corpIdLabel') }} <span class="req">*</span></label>
            <t-input v-model="form.corp_id" :placeholder="t('wecom.admin.corpIdPlaceholder')" clearable />
          </div>

          <div class="wecom-field">
            <label>{{ t('wecom.admin.agentIdLabel') }} <span class="req">*</span></label>
            <t-input v-model="form.agent_id" :placeholder="t('wecom.admin.agentIdPlaceholder')" clearable />
          </div>

          <div class="wecom-field">
            <label>{{ t('wecom.admin.corpSecretLabel') }} <span class="req">*</span></label>
            <t-input
              v-model="draftCorpSecret"
              type="password"
              clearable
              :placeholder="
                form.has_corp_secret
                  ? t('wecom.admin.corpSecretPlaceholderSaved')
                  : t('wecom.admin.corpSecretPlaceholderEmpty')
              "
            />
          </div>

          <div class="wecom-field">
            <label>{{ t('wecom.admin.contactsSecretLabel') }}</label>
            <t-input
              v-model="draftContactsSecret"
              type="password"
              clearable
              :placeholder="
                form.has_contacts_secret
                  ? t('wecom.admin.contactsSecretPlaceholderSaved')
                  : t('wecom.admin.contactsSecretPlaceholderEmpty')
              "
            />
            <p class="field-hint">{{ t('wecom.admin.contactsSecretDesc') }}</p>
            <t-checkbox v-if="form.has_contacts_secret" v-model="clearContactsSecret" class="clear-secret-chk">
              {{ t('wecom.admin.clearContactsSecret') }}
            </t-checkbox>
          </div>

          <div class="wecom-field">
            <label>{{ t('wecom.admin.apiBaseUrlLabel') }}</label>
            <t-input v-model="form.api_base_url" :placeholder="t('wecom.admin.apiBaseUrlPlaceholder')" />
          </div>

          <div class="wecom-field">
            <label>{{ t('wecom.admin.defaultEmailDomainLabel') }}</label>
            <t-input v-model="form.default_email_domain" placeholder="wecom.local" />
          </div>
        </div>

        <div class="wecom-row">
          <div class="wecom-row__info">
            <div class="wecom-row__label">{{ t('wecom.admin.autoLinkEmailLabel') }}</div>
            <div class="wecom-row__desc">{{ t('wecom.admin.autoLinkEmailDesc') }}</div>
          </div>
          <div class="wecom-row__ctrl">
            <t-switch v-model="form.auto_link_by_email" />
          </div>
        </div>

        <t-alert
          v-if="testResult"
          :theme="testResult.success ? 'success' : 'error'"
          :message="testResult.message + (testResult.warning ? ` (${testResult.warning})` : '')"
          class="wecom-alert"
        />

        <div class="wecom-card__actions">
          <t-button variant="outline" :loading="testing" @click="handleTestConnection">
            <template #icon><t-icon name="link" /></template>
            {{ t('wecom.admin.testConnectionBtn') }}
          </t-button>
          <t-button theme="primary" :loading="saving" @click="handleSaveSettings">
            {{ t('wecom.admin.saveSettingsBtn') }}
          </t-button>
        </div>
      </div>

      <!-- 3. 组织架构与通讯录定时同步 -->
      <div class="wecom-card">
        <div class="wecom-card__header">
          <div>
            <h3>{{ t('wecom.admin.syncCardTitle') }}</h3>
            <p>{{ t('wecom.admin.syncCardDesc') }}</p>
          </div>
          <t-button theme="primary" variant="outline" :loading="syncing || syncStatus.running" @click="handleSyncNow">
            <template #icon><t-icon name="refresh" /></template>
            {{ syncing || syncStatus.running ? t('wecom.admin.syncRunning') : t('wecom.admin.syncNowBtn') }}
          </t-button>
        </div>

        <div class="sync-stats">
          <div class="sync-stat-box">
            <div class="sync-stat-box__label">{{ t('wecom.admin.deptCountLabel') }}</div>
            <div class="sync-stat-box__val">{{ syncStatus.department_count }}</div>
          </div>
          <div class="sync-stat-box">
            <div class="sync-stat-box__label">{{ t('wecom.admin.memberCountLabel') }}</div>
            <div class="sync-stat-box__val">{{ syncStatus.member_count }}</div>
          </div>
          <div class="sync-stat-box sync-stat-box--wide">
            <div class="sync-stat-box__label">{{ t('wecom.admin.lastSyncAtLabel') }}</div>
            <div class="sync-stat-box__val sync-stat-box__val--time">
              {{ formatSyncTime(syncStatus.last_sync_at) }}
            </div>
          </div>
        </div>

        <t-alert
          v-if="syncStatus.last_sync_error"
          theme="error"
          :message="syncStatus.last_sync_error"
          class="wecom-alert"
        />
        <t-alert
          v-else-if="syncStatus.last_warning"
          theme="warning"
          :message="syncStatus.last_warning"
          class="wecom-alert"
        />

        <div class="wecom-row">
          <div class="wecom-row__info">
            <div class="wecom-row__label">{{ t('wecom.admin.syncIntervalLabel') }}</div>
          </div>
          <div class="wecom-row__ctrl">
            <t-input-number v-model="form.sync_interval_minutes" :min="1" :max="1440" theme="normal" />
          </div>
        </div>
      </div>

      <!-- 4. 目标工作空间与部门/成员角色并集规则 -->
      <div class="wecom-card">
        <div class="wecom-card__header">
          <div>
            <h3>{{ t('wecom.admin.roleCardTitle') }}</h3>
            <p>{{ t('wecom.admin.roleCardDesc') }}</p>
          </div>
          <t-button theme="primary" variant="outline" @click="openAddRuleModal">
            <template #icon><t-icon name="add" /></template>
            {{ t('wecom.admin.addRuleBtn') }}
          </t-button>
        </div>

        <div class="wecom-form-grid">
          <div class="wecom-field">
            <label>{{ t('wecom.admin.targetWorkspaceLabel') }}</label>
            <t-select
              v-model="form.target_tenant_id"
              :options="workspaceSelectOptions"
              :placeholder="t('wecom.admin.targetWorkspacePlaceholder')"
              @change="loadRoleRules"
            />
          </div>

          <div class="wecom-field">
            <label>{{ t('wecom.admin.defaultRoleLabel') }}</label>
            <t-select v-model="form.default_role" :options="roleOptions" />
          </div>
        </div>

        <div class="wecom-card__actions wecom-card__actions--compact">
          <t-button theme="primary" size="small" :loading="saving" @click="handleSaveSettings">
            {{ t('wecom.admin.saveSettingsBtn') }}
          </t-button>
        </div>

        <div class="rules-table-wrap">
          <div v-if="roleRules.length === 0" class="rules-empty">
            {{ t('wecom.admin.ruleEmpty') }}
          </div>
          <table v-else class="rules-table">
            <thead>
              <tr>
                <th>{{ t('wecom.admin.ruleTargetCol') }}</th>
                <th>{{ t('wecom.admin.ruleRoleCol') }}</th>
                <th>{{ t('wecom.admin.ruleSysAdminCol') }}</th>
                <th>{{ t('wecom.admin.ruleActionsCol') }}</th>
              </tr>
            </thead>
            <tbody>
              <tr v-for="rule in roleRules" :key="rule.id">
                <td>
                  <div class="rule-target-cell">
                    <t-tag
                      size="small"
                      :theme="rule.target_type === 'wecom_dept' ? 'primary' : 'success'"
                      variant="light"
                    >
                      {{
                        rule.target_type === 'wecom_dept'
                          ? t('wecom.admin.ruleDeptTag')
                          : t('wecom.admin.ruleUserTag')
                      }}
                    </t-tag>
                    <span class="rule-target-name">{{ rule.target_name || rule.target_id }}</span>
                    <code class="rule-target-id">#{{ rule.target_id }}</code>
                  </div>
                </td>
                <td>
                  <t-tag size="small" variant="outline">{{ formatTenantRole(rule.tenant_role) }}</t-tag>
                </td>
                <td>
                  <t-tag v-if="rule.is_system_admin" theme="danger" variant="light" size="small">
                    {{ t('wecom.admin.ruleSysAdminYes') }}
                  </t-tag>
                  <span v-else class="text-muted">{{ t('wecom.admin.ruleSysAdminNo') }}</span>
                </td>
                <td>
                  <t-popconfirm :content="t('common.confirmDelete')" @confirm="handleDeleteRule(rule)">
                    <t-button variant="text" theme="danger" size="small">
                      {{ t('common.delete') }}
                    </t-button>
                  </t-popconfirm>
                </td>
              </tr>
            </tbody>
          </table>
        </div>
      </div>
    </t-loading>

    <!-- 新增角色映射规则弹窗 -->
    <t-dialog
      v-model:visible="ruleDialogVisible"
      :header="t('wecom.admin.ruleModalTitle')"
      :confirm-btn="{ content: t('common.confirm'), loading: ruleSaving }"
      :cancel-btn="t('common.cancel')"
      width="520px"
      @confirm="handleConfirmSaveRule"
    >
      <div class="rule-dialog-form">
        <div class="wecom-field">
          <label>{{ t('wecom.admin.ruleTargetTypeLabel') }}</label>
          <t-radio-group v-model="newRule.target_type" variant="default-filled">
            <t-radio-button value="wecom_dept">{{ t('wecom.admin.ruleDeptTag') }}</t-radio-button>
            <t-radio-button value="wecom_user">{{ t('wecom.admin.ruleUserTag') }}</t-radio-button>
          </t-radio-group>
        </div>

        <div v-if="newRule.target_type === 'wecom_dept'" class="wecom-field">
          <label>{{ t('wecom.admin.ruleTargetCol') }}</label>
          <t-select
            v-if="flatDeptOptions.length > 0"
            v-model="newRule.target_id"
            filterable
            :options="flatDeptOptions"
            :placeholder="t('wecom.admin.ruleSelectDeptPlaceholder')"
            @change="onSelectRuleDept"
          />
          <t-input
            v-else
            v-model="newRule.target_id"
            :placeholder="t('wecom.admin.ruleSelectDeptPlaceholder')"
          />
        </div>

        <div v-else class="wecom-field">
          <label>{{ t('wecom.admin.ruleTargetCol') }}</label>
          <t-select
            v-if="memberSelectOptions.length > 0"
            v-model="newRule.target_id"
            filterable
            creatable
            :options="memberSelectOptions"
            :placeholder="t('wecom.admin.ruleSelectUserPlaceholder')"
            @change="onSelectRuleMember"
          />
          <t-input
            v-else
            v-model="newRule.target_id"
            :placeholder="t('wecom.admin.ruleSelectUserPlaceholder')"
          />
        </div>

        <div class="wecom-field">
          <label>{{ t('wecom.admin.ruleRoleCol') }}</label>
          <t-select v-model="newRule.tenant_role" :options="roleOptions" />
        </div>

        <div class="wecom-row wecom-row--bordered">
          <div class="wecom-row__info">
            <div class="wecom-row__label">{{ t('wecom.admin.ruleGrantSysAdminLabel') }}</div>
            <div class="wecom-row__desc">{{ t('wecom.admin.ruleGrantSysAdminDesc') }}</div>
          </div>
          <div class="wecom-row__ctrl">
            <t-switch v-model="newRule.is_system_admin" />
          </div>
        </div>
      </div>
    </t-dialog>
  </div>
</template>

<script setup lang="ts">
import { ref, reactive, computed, watch, onMounted } from 'vue'
import { useI18n } from 'vue-i18n'
import { MessagePlugin } from 'tdesign-vue-next'
import { getApiBaseUrl } from '@/utils/api-base'
import {
  getWeComAdminSettings,
  updateWeComAdminSettings,
  testWeComConnection,
  triggerWeComContactsSync,
  listWeComRoleRules,
  saveWeComRoleRule,
  deleteWeComRoleRule,
  getWeComContactsTree,
  searchWeComContactsMembers,
  type WeComRuntimeSettings,
  type WeComSyncStatus,
  type WeComWorkspaceOption,
  type WeComConnectionTestResponse,
  type WeComRoleRule,
  type WeComDepartmentNode,
  type WeComMemberItem,
  type WeComTenantRole,
} from '@/api/wecom'

const props = defineProps<{
  active?: boolean
}>()

const { t } = useI18n()

const loading = ref(false)
const saving = ref(false)
const testing = ref(false)
const syncing = ref(false)

const form = reactive<WeComRuntimeSettings>({
  enabled: false,
  password_login_enabled: true,
  force_password_env: false,
  corp_id: '',
  agent_id: '',
  has_corp_secret: false,
  has_contacts_secret: false,
  api_base_url: 'https://qyapi.weixin.qq.com',
  default_email_domain: 'wecom.local',
  auto_link_by_email: true,
  target_tenant_id: 0,
  default_role: 'viewer',
  sync_interval_minutes: 15,
})

const draftCorpSecret = ref('')
const draftContactsSecret = ref('')
const clearContactsSecret = ref(false)

const syncStatus = reactive<WeComSyncStatus>({
  running: false,
  last_sync_success: false,
  department_count: 0,
  member_count: 0,
})

const workspaces = ref<WeComWorkspaceOption[]>([])
const testResult = ref<WeComConnectionTestResponse | null>(null)
const roleRules = ref<WeComRoleRule[]>([])
const deptTree = ref<WeComDepartmentNode[]>([])
const memberCandidates = ref<WeComMemberItem[]>([])

const callbackDomainRef = computed(() => window.location.host)
const callbackUrlRef = computed(
  () => `${window.location.origin}${getApiBaseUrl()}/api/v1/auth/wecom/callback`,
)

const workspaceSelectOptions = computed(() =>
  workspaces.value.map((ws) => ({
    label: `${ws.name} (#${ws.id})`,
    value: ws.id,
  })),
)

const roleOptions = computed(() => [
  { label: t('tenantMember.role.viewer'), value: 'viewer' },
  { label: t('tenantMember.role.contributor'), value: 'contributor' },
  { label: t('tenantMember.role.admin'), value: 'admin' },
])

function formatTenantRole(role: string): string {
  if (role === 'admin') return t('tenantMember.role.admin')
  if (role === 'contributor') return t('tenantMember.role.contributor')
  if (role === 'owner') return t('tenantMember.role.owner')
  return t('tenantMember.role.viewer')
}

function formatSyncTime(iso?: string): string {
  if (!iso) return t('wecom.admin.neverSynced')
  try {
    return new Date(iso).toLocaleString()
  } catch {
    return iso
  }
}

async function copyCallbackUrl() {
  try {
    await navigator.clipboard.writeText(callbackUrlRef.value)
    MessagePlugin.success(t('common.copied'))
  } catch {
    MessagePlugin.warning(callbackUrlRef.value)
  }
}

function applySettingsResponse(st: WeComRuntimeSettings) {
  Object.assign(form, st)
  draftCorpSecret.value = ''
  draftContactsSecret.value = ''
  clearContactsSecret.value = false
}

async function loadAll() {
  loading.value = true
  try {
    const resp = await getWeComAdminSettings()
    if (resp?.success) {
      if (resp.settings) applySettingsResponse(resp.settings)
      if (resp.sync_status) Object.assign(syncStatus, resp.sync_status)
      workspaces.value = Array.isArray(resp.workspaces) ? resp.workspaces : []
      if (!form.target_tenant_id && workspaces.value.length > 0) {
        form.target_tenant_id = workspaces.value[0]!.id
      }
      await loadRoleRules()
      void loadContactsCacheForRulePicker()
    }
  } catch (err: any) {
    MessagePlugin.error(err?.message || t('wecom.admin.saveFailed'))
  } finally {
    loading.value = false
  }
}

async function loadRoleRules() {
  try {
    const resp = await listWeComRoleRules(form.target_tenant_id || undefined)
    if (resp?.success) {
      roleRules.value = Array.isArray(resp.data) ? resp.data : []
    }
  } catch (err) {
    console.warn('[KDKnow] Failed to load WeCom role rules:', err)
  }
}

async function loadContactsCacheForRulePicker() {
  try {
    const [tResp, mResp] = await Promise.all([
      getWeComContactsTree(),
      searchWeComContactsMembers({ limit: 300 }),
    ])
    if (tResp?.success && Array.isArray(tResp.departments)) {
      deptTree.value = tResp.departments
    }
    if (mResp?.success && Array.isArray(mResp.members)) {
      memberCandidates.value = mResp.members
    }
  } catch {
    // non-fatal before first sync
  }
}

async function handleTestConnection() {
  testing.value = true
  testResult.value = null
  try {
    const res = await testWeComConnection({
      corp_id: form.corp_id,
      agent_id: form.agent_id,
      corp_secret: draftCorpSecret.value || undefined,
      contacts_secret: draftContactsSecret.value || undefined,
      api_base_url: form.api_base_url,
    })
    testResult.value = res
    if (res.success) {
      MessagePlugin.success(res.message || t('wecom.admin.testSuccess'))
    } else {
      MessagePlugin.error(res.message || t('wecom.admin.testFailed'))
    }
  } catch (err: any) {
    MessagePlugin.error(err?.message || t('wecom.admin.testFailed'))
  } finally {
    testing.value = false
  }
}

async function handleSaveSettings() {
  saving.value = true
  try {
    const resp = await updateWeComAdminSettings({
      enabled: form.enabled,
      password_login_enabled: form.password_login_enabled,
      corp_id: form.corp_id,
      agent_id: form.agent_id,
      corp_secret: draftCorpSecret.value.trim() || undefined,
      contacts_secret: draftContactsSecret.value.trim() || undefined,
      clear_contacts_secret: clearContactsSecret.value || undefined,
      api_base_url: form.api_base_url,
      default_email_domain: form.default_email_domain,
      auto_link_by_email: form.auto_link_by_email,
      target_tenant_id: form.target_tenant_id,
      default_role: form.default_role,
      sync_interval_minutes: form.sync_interval_minutes,
    })
    if (resp?.success && resp.settings) {
      applySettingsResponse(resp.settings)
      MessagePlugin.success(t('wecom.admin.savedSuccess'))
    }
  } catch (err: any) {
    MessagePlugin.error(err?.message || t('wecom.admin.saveFailed'))
    // Reload canonical state so anti-lockout rejected switch snaps back cleanly
    await loadAll()
  } finally {
    saving.value = false
  }
}

async function handleSyncNow() {
  syncing.value = true
  try {
    const resp = await triggerWeComContactsSync()
    if (resp?.success && resp.sync_status) {
      Object.assign(syncStatus, resp.sync_status)
      if (resp.sync_status.last_sync_error) {
        MessagePlugin.error(resp.sync_status.last_sync_error)
      } else {
        MessagePlugin.success(t('wecom.admin.syncDone'))
        void loadContactsCacheForRulePicker()
      }
    }
  } catch (err: any) {
    MessagePlugin.error(err?.message || t('wecom.admin.syncFailed'))
  } finally {
    syncing.value = false
  }
}

// ── Role Rule Dialog ──
const ruleDialogVisible = ref(false)
const ruleSaving = ref(false)
const newRule = reactive<{
  target_type: 'wecom_dept' | 'wecom_user'
  target_id: string
  target_name: string
  tenant_role: WeComTenantRole
  is_system_admin: boolean
}>({
  target_type: 'wecom_dept',
  target_id: '',
  target_name: '',
  tenant_role: 'contributor',
  is_system_admin: false,
})

const flatDeptOptions = computed(() => {
  const opts: Array<{ label: string; value: string; rawName: string }> = []
  const walk = (nodes: WeComDepartmentNode[], prefix: string) => {
    for (const n of nodes) {
      const fullName = prefix ? `${prefix} / ${n.name}` : n.name
      opts.push({
        label: `${fullName} (#${n.dept_id})`,
        value: String(n.dept_id),
        rawName: n.name,
      })
      if (n.children?.length) walk(n.children, fullName)
    }
  }
  walk(deptTree.value, '')
  return opts
})

const memberSelectOptions = computed(() =>
  memberCandidates.value.map((m) => ({
    label: `${m.name || m.wecom_user_id} (@${m.wecom_user_id})`,
    value: m.wecom_user_id,
    rawName: m.name || m.wecom_user_id,
  })),
)

function onSelectRuleDept(val: unknown) {
  const found = flatDeptOptions.value.find((o) => o.value === String(val))
  if (found) newRule.target_name = found.rawName
}

function onSelectRuleMember(val: unknown) {
  const found = memberSelectOptions.value.find((o) => o.value === String(val))
  newRule.target_name = found ? found.rawName : String(val || '')
}

function openAddRuleModal() {
  newRule.target_type = deptTree.value.length > 0 ? 'wecom_dept' : 'wecom_user'
  newRule.target_id = ''
  newRule.target_name = ''
  newRule.tenant_role = 'contributor'
  newRule.is_system_admin = false
  ruleDialogVisible.value = true
}

async function handleConfirmSaveRule() {
  const tid = String(newRule.target_id || '').trim()
  if (!tid) return
  ruleSaving.value = true
  try {
    const resp = await saveWeComRoleRule({
      tenant_id: form.target_tenant_id,
      target_type: newRule.target_type,
      target_id: tid,
      target_name: newRule.target_name || tid,
      tenant_role: newRule.tenant_role,
      is_system_admin: newRule.is_system_admin,
    })
    if (resp?.success) {
      MessagePlugin.success(t('wecom.admin.ruleSaved'))
      ruleDialogVisible.value = false
      await loadRoleRules()
    }
  } catch (err: any) {
    MessagePlugin.error(err?.message || t('wecom.admin.saveFailed'))
  } finally {
    ruleSaving.value = false
  }
}

async function handleDeleteRule(rule: WeComRoleRule) {
  if (!rule.id) return
  try {
    await deleteWeComRoleRule(rule.id, rule.tenant_id)
    MessagePlugin.success(t('wecom.admin.ruleDeleted'))
    await loadRoleRules()
  } catch (err: any) {
    MessagePlugin.error(err?.message || t('common.failed'))
  }
}

watch(
  () => props.active,
  (isActive) => {
    if (isActive) void loadAll()
  },
)

onMounted(() => {
  if (props.active !== false) {
    void loadAll()
  }
})
</script>

<style scoped lang="less">
.wecom-admin-panel {
  display: flex;
  flex-direction: column;
  gap: 16px;
  padding-bottom: 24px;
}

.wecom-card {
  padding: 18px 20px;
  border: 1px solid var(--td-component-stroke);
  border-radius: var(--app-radius-lg);
  background: var(--td-bg-color-container);
  margin-bottom: 16px;

  &__header {
    display: flex;
    align-items: flex-start;
    justify-content: space-between;
    gap: 16px;
    margin-bottom: 14px;

    h3 {
      margin: 0 0 4px;
      font-size: var(--app-text-lg);
      font-weight: 600;
      color: var(--td-text-color-primary);
    }

    p {
      margin: 0;
      font-size: var(--app-text-md);
      color: var(--td-text-color-secondary);
      line-height: 1.5;
    }
  }

  &__actions {
    display: flex;
    justify-content: flex-end;
    gap: 10px;
    margin-top: 16px;
    padding-top: 14px;
    border-top: 1px solid var(--td-component-stroke);

    &--compact {
      margin-top: 10px;
      margin-bottom: 12px;
      padding-top: 0;
      border-top: none;
    }
  }
}

.wecom-alert {
  margin-bottom: 12px;
}

.wecom-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 16px;
  padding: 12px 0;
  border-top: 1px solid var(--td-component-stroke);

  &--bordered {
    padding: 12px;
    border: 1px solid var(--td-component-stroke);
    border-radius: var(--app-radius-md);
  }

  &__label {
    font-size: var(--app-text-base);
    font-weight: 500;
    color: var(--td-text-color-primary);
  }

  &__desc {
    margin-top: 2px;
    font-size: var(--app-text-sm);
    color: var(--td-text-color-secondary);
  }
}

.wecom-form-grid {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 14px;
  margin-bottom: 12px;

  @media (max-width: 720px) {
    grid-template-columns: 1fr;
  }
}

.wecom-field {
  display: flex;
  flex-direction: column;
  gap: 6px;

  &--full {
    grid-column: 1 / -1;
  }

  label {
    font-size: var(--app-text-md);
    font-weight: 500;
    color: var(--td-text-color-primary);
  }

  .req {
    color: var(--td-error-color);
  }

  .field-hint {
    margin: 2px 0 0;
    font-size: var(--app-text-sm);
    color: var(--td-text-color-placeholder);
  }
}

.clear-secret-chk {
  margin-top: 2px;
}

.callback-ref-box {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 8px;
  padding: 8px 12px;
  border-radius: var(--app-radius-sm);
  background: var(--td-bg-color-secondarycontainer);
  font-size: var(--app-text-sm);

  code {
    color: var(--td-brand-color);
    word-break: break-all;
  }
}

.callback-sep {
  color: var(--td-text-color-placeholder);
}

.sync-stats {
  display: grid;
  grid-template-columns: 140px 140px minmax(0, 1fr);
  gap: 12px;
  margin-bottom: 14px;

  @media (max-width: 680px) {
    grid-template-columns: 1fr;
  }
}

.sync-stat-box {
  padding: 12px 14px;
  border-radius: var(--app-radius-md);
  background: var(--td-bg-color-secondarycontainer);

  &__label {
    font-size: var(--app-text-sm);
    color: var(--td-text-color-secondary);
    margin-bottom: 4px;
  }

  &__val {
    font-size: var(--app-text-3xl);
    font-weight: 600;
    color: var(--td-text-color-primary);

    &--time {
      font-size: var(--app-text-base);
      font-weight: 500;
    }
  }
}

.rules-table-wrap {
  border: 1px solid var(--td-component-stroke);
  border-radius: var(--app-radius-md);
  overflow: hidden;
}

.rules-empty {
  padding: 24px 16px;
  text-align: center;
  font-size: var(--app-text-md);
  color: var(--td-text-color-placeholder);
}

.rules-table {
  width: 100%;
  border-collapse: collapse;
  font-size: var(--app-text-md);

  th,
  td {
    padding: 10px 14px;
    text-align: left;
    border-bottom: 1px solid var(--td-component-stroke);
  }

  th {
    background: var(--td-bg-color-secondarycontainer);
    font-weight: 600;
    color: var(--td-text-color-secondary);
  }

  tbody tr:last-child td {
    border-bottom: none;
  }
}

.rule-target-cell {
  display: flex;
  align-items: center;
  gap: 8px;
}

.rule-target-name {
  font-weight: 500;
}

.rule-target-id {
  font-size: var(--app-text-sm);
  color: var(--td-text-color-placeholder);
}

.text-muted {
  color: var(--td-text-color-placeholder);
}

.rule-dialog-form {
  display: flex;
  flex-direction: column;
  gap: 14px;
}
</style>
